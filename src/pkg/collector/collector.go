package collector

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/netmon/pkg/config"
	"github.com/netmon/pkg/ebpf"
	"github.com/netmon/pkg/exporter"
	"github.com/netmon/pkg/k8s"
)

// FlowRecord represents an enriched flow record
type FlowRecord struct {
	Key          ebpf.FlowKey
	Stats        ebpf.FlowStats
	SrcPod       *k8s.PodInfo
	DstPod       *k8s.PodInfo
	SrcService   *k8s.ServiceInfo
	DstService   *k8s.ServiceInfo
	NetworkType  string // internal, external
	ServiceName  string // for external services
	ServiceType  string // dns, cloud-provider, etc
}

// K8sInterface defines the methods we need from k8s.Client
type K8sInterface interface {
	GetPodByIP(ip string) *k8s.PodInfo
	GetServiceByIP(ip string) *k8s.ServiceInfo
	Stop()
}

// Collector manages eBPF collection and enrichment
type Collector struct {
	config      *config.Config
	k8sClient   K8sInterface
	exporter    *exporter.PrometheusExporter
	ebpfLoader  *ebpf.Loader
	
	mu          sync.RWMutex
	flows       map[ebpf.FlowKey]*FlowRecord
	
	eventCh     chan ebpf.FlowEvent
	stopCh      chan struct{}
	wg          sync.WaitGroup
}

// NewCollector creates a new collector
func NewCollector(cfg *config.Config, k8sClient K8sInterface, exp *exporter.PrometheusExporter) (*Collector, error) {
	loader, err := ebpf.NewLoader()
	if err != nil {
		return nil, fmt.Errorf("failed to create eBPF loader: %w", err)
	}

	c := &Collector{
		config:     cfg,
		k8sClient:  k8sClient,
		exporter:   exp,
		ebpfLoader: loader,
		flows:      make(map[ebpf.FlowKey]*FlowRecord),
		eventCh:    make(chan ebpf.FlowEvent, cfg.Spec.Collection.EventBufferSize),
		stopCh:     make(chan struct{}),
	}

	return c, nil
}

// Start starts the collector
func (c *Collector) Start(ctx context.Context) error {
	// Load eBPF programs
	if err := c.ebpfLoader.Load(); err != nil {
		return fmt.Errorf("failed to load eBPF programs: %w", err)
	}

	// Attach to default interface (eth0)
	// TODO: Make this configurable
	if err := c.ebpfLoader.AttachTC("eth0"); err != nil {
		return fmt.Errorf("failed to attach TC: %w", err)
	}

	// Attach kprobes
	if err := c.ebpfLoader.AttachKprobes(); err != nil {
		return fmt.Errorf("failed to attach kprobes: %w", err)
	}

	// Start event processing
	c.wg.Add(3)
	go c.processEvents(ctx)
	go c.enrichFlows(ctx)
	go c.exportMetrics(ctx)

	// Start event reader
	events, errs := c.ebpfLoader.ReadEvents()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		for {
			select {
			case event, ok := <-events:
				if !ok {
					return
				}
				c.eventCh <- event
			case err, ok := <-errs:
				if !ok {
					return
				}
				fmt.Printf("Error reading events: %v\n", err)
			case <-ctx.Done():
				return
			}
		}
	}()

	return nil
}

// processEvents processes raw eBPF events
func (c *Collector) processEvents(ctx context.Context) {
	defer c.wg.Done()
	
	ticker := time.NewTicker(time.Duration(c.config.Spec.Collection.FlushInterval) * time.Second)
	defer ticker.Stop()
	
	batch := make([]ebpf.FlowEvent, 0, c.config.Spec.Collection.BatchSize)

	for {
		select {
		case event := <-c.eventCh:
			batch = append(batch, event)
			if len(batch) >= c.config.Spec.Collection.BatchSize {
				c.processBatch(batch)
				batch = batch[:0]
			}
			
		case <-ticker.C:
			if len(batch) > 0 {
				c.processBatch(batch)
				batch = batch[:0]
			}
			
		case <-ctx.Done():
			// Process remaining events
			if len(batch) > 0 {
				c.processBatch(batch)
			}
			return
		}
	}
}

// processBatch processes a batch of events
func (c *Collector) processBatch(events []ebpf.FlowEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, event := range events {
		switch event.EventType {
		case ebpf.EventTypeNew:
			c.handleNewFlow(&event)
		case ebpf.EventTypeUpdate:
			c.handleUpdateFlow(&event)
		case ebpf.EventTypeDestroy:
			c.handleDestroyFlow(&event)
		}
	}
}

// handleNewFlow handles new flow events
func (c *Collector) handleNewFlow(event *ebpf.FlowEvent) {
	record := &FlowRecord{
		Key:   event.Key,
		Stats: event.Stats,
	}

	// Classify network type
	srcIP := intToIP(event.Key.SrcIP)
	dstIP := intToIP(event.Key.DstIP)

	if c.config.IsInternal(srcIP) && c.config.IsInternal(dstIP) {
		record.NetworkType = "internal"
	} else {
		record.NetworkType = "external"
		// Get service info for external IPs
		if !c.config.IsInternal(dstIP) {
			record.ServiceName, record.ServiceType = c.config.GetServiceForIP(dstIP)
		}
	}

	c.flows[event.Key] = record
}

// handleUpdateFlow handles flow update events
func (c *Collector) handleUpdateFlow(event *ebpf.FlowEvent) {
	if record, exists := c.flows[event.Key]; exists {
		record.Stats = event.Stats
	}
}

// handleDestroyFlow handles flow destroy events
func (c *Collector) handleDestroyFlow(event *ebpf.FlowEvent) {
	if record, exists := c.flows[event.Key]; exists {
		// Export final metrics
		c.exportFlow(record)
		delete(c.flows, event.Key)
	}
}

// enrichFlows enriches flows with Kubernetes metadata
func (c *Collector) enrichFlows(ctx context.Context) {
	defer c.wg.Done()
	
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			c.enrichBatch()
		case <-ctx.Done():
			return
		}
	}
}

// enrichBatch enriches a batch of flows
func (c *Collector) enrichBatch() {
	c.mu.Lock()
	defer c.mu.Unlock()

	for _, record := range c.flows {
		// Skip if already enriched
		if record.SrcPod != nil || record.DstPod != nil || record.SrcService != nil || record.DstService != nil {
			continue
		}

		srcIP := intToIP(record.Key.SrcIP)
		dstIP := intToIP(record.Key.DstIP)

		// Enrich source
		if c.config.IsInternal(srcIP) {
			record.SrcPod = c.k8sClient.GetPodByIP(srcIP.String())
			record.SrcService = c.k8sClient.GetServiceByIP(srcIP.String())
		}

		// Enrich destination
		if c.config.IsInternal(dstIP) {
			record.DstPod = c.k8sClient.GetPodByIP(dstIP.String())
			record.DstService = c.k8sClient.GetServiceByIP(dstIP.String())
		}
	}
}

// exportMetrics periodically exports metrics
func (c *Collector) exportMetrics(ctx context.Context) {
	defer c.wg.Done()
	
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			c.exportCurrentFlows()
		case <-ctx.Done():
			// Export final metrics
			c.exportCurrentFlows()
			return
		}
	}
}

// exportCurrentFlows exports metrics for all current flows
func (c *Collector) exportCurrentFlows() {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, record := range c.flows {
		c.exportFlow(record)
	}
}

// exportFlow exports metrics for a single flow
func (c *Collector) exportFlow(record *FlowRecord) {
	labels := c.buildLabels(record)
	
	// Update metrics
	c.exporter.UpdateConnectionMetrics(labels, &record.Stats)
}

// buildLabels builds Prometheus labels for a flow
func (c *Collector) buildLabels(record *FlowRecord) map[string]string {
	labels := make(map[string]string)
	
	// Basic labels
	labels["protocol"] = protocolName(record.Key.Protocol)
	labels["network_type"] = record.NetworkType
	
	// Source labels
	if record.SrcPod != nil {
		labels["src_pod"] = record.SrcPod.Name
		labels["src_namespace"] = record.SrcPod.Namespace
		labels["src_node"] = record.SrcPod.Node
	} else {
		labels["src_ip"] = intToIP(record.Key.SrcIP).String()
	}
	
	// Destination labels
	if record.DstPod != nil {
		labels["dst_pod"] = record.DstPod.Name
		labels["dst_namespace"] = record.DstPod.Namespace
	} else if record.ServiceName != "" {
		labels["dst_service"] = record.ServiceName
		labels["dst_service_type"] = record.ServiceType
	} else {
		labels["dst_ip"] = intToIP(record.Key.DstIP).String()
	}
	
	return labels
}

// Stop stops the collector
func (c *Collector) Stop() {
	close(c.stopCh)
	c.wg.Wait()
	c.ebpfLoader.Close()
}

// Helper functions

func intToIP(ip uint32) net.IP {
	result := make(net.IP, 4)
	binary.BigEndian.PutUint32(result, ip)
	return result
}

func protocolName(proto uint8) string {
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