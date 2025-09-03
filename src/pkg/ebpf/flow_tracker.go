package ebpf

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/perf"
	"github.com/cilium/ebpf/rlimit"
	"github.com/prometheus/client_golang/prometheus"
)

// Flow tracking metrics
var (
	flowsActive = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "netmon_flows_active",
		Help: "Number of active network flows",
	})
	
	flowsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "netmon_flows_total",
		Help: "Total number of flows seen",
	}, []string{"protocol", "direction"})
	
	bytesTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "netmon_bytes_total",
		Help: "Total bytes transferred",
	}, []string{"src_ip", "dst_ip", "protocol", "direction"})
	
	packetsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "netmon_packets_total",
		Help: "Total packets transferred",
	}, []string{"src_ip", "dst_ip", "protocol", "direction"})
)

func init() {
	prometheus.MustRegister(flowsActive, flowsTotal, bytesTotal, packetsTotal)
}

// FlowKey represents a network flow
type FlowKey struct {
	SrcIP    uint32
	DstIP    uint32
	SrcPort  uint16
	DstPort  uint16
	Protocol uint8
	_        [3]uint8
}

// FlowStats contains flow statistics
type FlowStats struct {
	Packets   uint64
	Bytes     uint64
	FirstSeen uint64
	LastSeen  uint64
	TCPFlags  uint8
	Direction uint8
	_         uint16
}

// FlowEvent is sent from kernel to userspace
type FlowEvent struct {
	Key       FlowKey
	Stats     FlowStats
	Timestamp uint64
	IfIndex   uint32
	EventType uint8
	_         [3]uint8
}

// FlowInfo contains enriched flow information
type FlowInfo struct {
	SrcIP       net.IP
	DstIP       net.IP
	SrcPort     uint16
	DstPort     uint16
	Protocol    string
	Direction   string
	Packets     uint64
	Bytes       uint64
	FirstSeen   time.Time
	LastSeen    time.Time
	Duration    time.Duration
	TCPFlags    uint8
	ProcessName string
	PodName     string
	ServiceName string
}

// FlowTracker manages eBPF flow tracking
type FlowTracker struct {
	objs       *flowTrackerObjects
	tcLink     link.Link
	reader     *perf.Reader
	flows      map[FlowKey]*FlowInfo
	flowsMutex sync.RWMutex
	stopCh     chan struct{}
}

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -cc clang -cflags "-O2 -g -Wall -Werror" flowTracker flow_monitor.c

// NewFlowTracker creates a new flow tracker
func NewFlowTracker() (*FlowTracker, error) {
	// Remove memory limit for eBPF
	if err := rlimit.RemoveMemlock(); err != nil {
		return nil, fmt.Errorf("failed to remove memlock: %w", err)
	}

	// Load eBPF objects
	objs := &flowTrackerObjects{}
	if err := loadFlowTrackerObjects(objs, nil); err != nil {
		return nil, fmt.Errorf("failed to load eBPF objects: %w", err)
	}

	// Create perf event reader
	reader, err := perf.NewReader(objs.Events, 4096)
	if err != nil {
		objs.Close()
		return nil, fmt.Errorf("failed to create perf reader: %w", err)
	}

	ft := &FlowTracker{
		objs:   objs,
		reader: reader,
		flows:  make(map[FlowKey]*FlowInfo),
		stopCh: make(chan struct{}),
	}

	// Start event processor
	go ft.processEvents()

	return ft, nil
}

// AttachToInterface attaches the eBPF program to a network interface
func (ft *FlowTracker) AttachToInterface(ifname string) error {
	iface, err := net.InterfaceByName(ifname)
	if err != nil {
		return fmt.Errorf("failed to get interface %s: %w", ifname, err)
	}

	// Attach TC program
	l, err := link.AttachTC(link.TCOptions{
		Program:   ft.objs.FlowMonitor,
		Attach:    ebpf.AttachTCIngress,
		Interface: iface.Index,
	})
	if err != nil {
		return fmt.Errorf("failed to attach TC: %w", err)
	}
	ft.tcLink = l

	// Also attach to egress
	_, err = link.AttachTC(link.TCOptions{
		Program:   ft.objs.FlowMonitor,
		Attach:    ebpf.AttachTCEgress,
		Interface: iface.Index,
	})
	if err != nil {
		return fmt.Errorf("failed to attach TC egress: %w", err)
	}

	return nil
}

// processEvents reads events from the kernel
func (ft *FlowTracker) processEvents() {
	for {
		select {
		case <-ft.stopCh:
			return
		default:
			record, err := ft.reader.Read()
			if err != nil {
				if perf.IsClosed(err) {
					return
				}
				continue
			}

			// Parse event
			var event FlowEvent
			if err := binary.Read(bytes.NewReader(record.RawSample), binary.LittleEndian, &event); err != nil {
				continue
			}

			ft.handleFlowEvent(&event)
		}
	}
}

// handleFlowEvent processes a flow event
func (ft *FlowTracker) handleFlowEvent(event *FlowEvent) {
	ft.flowsMutex.Lock()
	defer ft.flowsMutex.Unlock()

	// Convert IPs
	srcIP := intToIP(event.Key.SrcIP)
	dstIP := intToIP(event.Key.DstIP)
	
	// Get protocol name
	protocol := getProtocolName(event.Key.Protocol)
	direction := getDirection(event.Stats.Direction)

	// Create or update flow info
	flow, exists := ft.flows[event.Key]
	if !exists {
		flow = &FlowInfo{
			SrcIP:     srcIP,
			DstIP:     dstIP,
			SrcPort:   ntohs(event.Key.SrcPort),
			DstPort:   ntohs(event.Key.DstPort),
			Protocol:  protocol,
			Direction: direction,
			FirstSeen: time.Unix(0, int64(event.Stats.FirstSeen)),
		}
		ft.flows[event.Key] = flow
		
		// Update metrics
		flowsTotal.WithLabelValues(protocol, direction).Inc()
		flowsActive.Set(float64(len(ft.flows)))
	}

	// Update flow stats
	flow.Packets = event.Stats.Packets
	flow.Bytes = event.Stats.Bytes
	flow.LastSeen = time.Unix(0, int64(event.Stats.LastSeen))
	flow.Duration = flow.LastSeen.Sub(flow.FirstSeen)
	flow.TCPFlags = event.Stats.TCPFlags

	// Update metrics
	bytesTotal.WithLabelValues(srcIP.String(), dstIP.String(), protocol, direction).Add(float64(event.Stats.Bytes))
	packetsTotal.WithLabelValues(srcIP.String(), dstIP.String(), protocol, direction).Add(float64(event.Stats.Packets))
}

// GetFlows returns current flows
func (ft *FlowTracker) GetFlows() []FlowInfo {
	ft.flowsMutex.RLock()
	defer ft.flowsMutex.RUnlock()

	flows := make([]FlowInfo, 0, len(ft.flows))
	for _, flow := range ft.flows {
		flows = append(flows, *flow)
	}
	return flows
}

// GetFlowsJSON returns flows in JSON format
func (ft *FlowTracker) GetFlowsJSON() []map[string]interface{} {
	flows := ft.GetFlows()
	result := make([]map[string]interface{}, 0, len(flows))
	
	for _, flow := range flows {
		result = append(result, map[string]interface{}{
			"src_ip":       flow.SrcIP.String(),
			"dst_ip":       flow.DstIP.String(),
			"src_port":     flow.SrcPort,
			"dst_port":     flow.DstPort,
			"protocol":     flow.Protocol,
			"direction":    flow.Direction,
			"packets":      flow.Packets,
			"bytes":        flow.Bytes,
			"duration_ms":  flow.Duration.Milliseconds(),
			"first_seen":   flow.FirstSeen.Format(time.RFC3339),
			"last_seen":    flow.LastSeen.Format(time.RFC3339),
			"tcp_flags":    flow.TCPFlags,
			"process_name": flow.ProcessName,
			"pod_name":     flow.PodName,
			"service_name": flow.ServiceName,
		})
	}
	
	return result
}

// Close cleans up resources
func (ft *FlowTracker) Close() error {
	close(ft.stopCh)
	
	if ft.tcLink != nil {
		ft.tcLink.Close()
	}
	if ft.reader != nil {
		ft.reader.Close()
	}
	if ft.objs != nil {
		ft.objs.Close()
	}
	
	return nil
}

// Helper functions
func intToIP(ip uint32) net.IP {
	result := make(net.IP, 4)
	binary.BigEndian.PutUint32(result, ip)
	return result
}

func ntohs(port uint16) uint16 {
	return (port>>8)&0xff | (port&0xff)<<8
}

func getProtocolName(proto uint8) string {
	switch proto {
	case 6:
		return "tcp"
	case 17:
		return "udp"
	case 1:
		return "icmp"
	default:
		return fmt.Sprintf("proto_%d", proto)
	}
}

func getDirection(dir uint8) string {
	if dir == 0 {
		return "ingress"
	}
	return "egress"
}