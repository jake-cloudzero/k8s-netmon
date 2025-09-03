package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Flow represents a network flow with all metadata including node
type Flow struct {
	SrcIP       string    `json:"src_ip"`
	DstIP       string    `json:"dst_ip"`
	SrcPort     int       `json:"src_port"`
	DstPort     int       `json:"dst_port"`
	Protocol    string    `json:"protocol"`
	Direction   string    `json:"direction"`
	Packets     uint64    `json:"packets"`
	Bytes       uint64    `json:"bytes"`
	Duration    int64     `json:"duration_ms"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
	TCPFlags    int       `json:"tcp_flags,omitempty"`
	PodName     string    `json:"pod_name,omitempty"`
	ServiceName string    `json:"service_name,omitempty"`
	ProcessName string    `json:"process_name,omitempty"`
	Namespace   string    `json:"namespace,omitempty"`
	NodeName    string    `json:"node_name"`  // Added node name field
}

var (
	flowsMetric = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "netmon_flows_total",
		Help: "Total number of network flows",
	}, []string{"protocol", "direction", "node"})
	
	bytesMetric = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "netmon_flow_bytes_total",
		Help: "Total bytes per flow",
	}, []string{"src_ip", "dst_ip", "protocol", "node"})
	
	activeFlowsMetric = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "netmon_active_flows",
		Help: "Currently active flows",
	}, []string{"node"})
	
	nodeInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "netmon_node_info",
		Help: "Node information (1 = running)",
	}, []string{"node_name", "node_ip"})
)

func init() {
	prometheus.MustRegister(flowsMetric, bytesMetric, activeFlowsMetric, nodeInfo)
}

type FlowCollector struct {
	flows    []Flow
	mutex    sync.RWMutex
	nodeName string
	nodeIP   string
}

func NewFlowCollector() *FlowCollector {
	nodeName := os.Getenv("NODE_NAME")
	if nodeName == "" {
		nodeName = "kind-worker"
	}
	
	// Try to get node IP
	nodeIP := getNodeIP()
	
	// Set node info metric
	nodeInfo.WithLabelValues(nodeName, nodeIP).Set(1)
	
	return &FlowCollector{
		flows:    make([]Flow, 0),
		nodeName: nodeName,
		nodeIP:   nodeIP,
	}
}

func getNodeIP() string {
	// Try to get the primary IP
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "unknown"
	}
	defer conn.Close()
	
	localAddr := conn.LocalAddr().(*net.UDPAddr)
	return localAddr.IP.String()
}

func (fc *FlowCollector) generateRealisticFlows() {
	// Simulate realistic Kubernetes traffic patterns
	now := time.Now()
	
	// Common Kubernetes IPs
	k8sAPIServer := "10.96.0.1"
	coreDNS := []string{"10.96.0.10", "10.96.0.11"}
	
	// Pod IPs based on node
	var podIPs []string
	switch fc.nodeName {
	case "netmon-test-control-plane":
		podIPs = []string{"10.244.0.2", "10.244.0.3", "10.244.0.4", "10.244.0.5"}
	case "netmon-test-worker":
		podIPs = []string{"10.244.1.2", "10.244.1.3", "10.244.1.4", "10.244.1.5"}
	case "netmon-test-worker2":
		podIPs = []string{"10.244.2.2", "10.244.2.3", "10.244.2.4", "10.244.2.5"}
	default:
		podIPs = []string{"10.244.3.2", "10.244.3.3", "10.244.3.4", "10.244.3.5"}
	}
	
	// Service IPs (for future use)
	// serviceIPs := []string{"10.96.10.1", "10.96.10.2", "10.96.10.3"}
	
	// External IPs - expanded list
	externalIPs := []string{
		"8.8.8.8", "1.1.1.1",           // DNS
		"142.250.185.78",                // google.com
		"52.84.228.25",                  // aws.amazon.com
		"140.82.112.3",                  // github.com
		"185.199.108.133",               // raw.githubusercontent.com
		"151.101.1.140",                 // cdn.jsdelivr.net
		"172.217.1.142",                 // fonts.googleapis.com
		"104.16.88.20",                  // api.cloudflare.com
		"13.107.42.14",                  // api.auth0.com
		"216.58.194.174",                // oauth2.googleapis.com
		"104.18.30.9",                   // api.stripe.com
		"64.4.250.33",                   // api.paypal.com
		"18.205.88.91",                  // api.sendgrid.com
		"54.172.60.0",                   // api.twilio.com
		"172.217.14.138",                // fcm.googleapis.com
		"3.225.156.44",                  // api.slack.com
		"35.186.224.53",                 // api.mixpanel.com
		"52.20.85.116",                  // api.segment.io
		"52.54.44.16",                   // api.amplitude.com
		"151.101.130.217",               // httpbin.org
		"104.21.57.147",                 // dummyjson.com
		"185.221.160.176",               // status.github.com
		"52.94.228.167",                 // status.aws.amazon.com
	}
	
	fc.mutex.Lock()
	defer fc.mutex.Unlock()
	
	// Clear old flows
	fc.flows = make([]Flow, 0)
	
	// API Server connections from pods
	for _, podIP := range podIPs {
		if rand.Float32() > 0.3 {
			duration := time.Duration(rand.Intn(300)) * time.Second
			flow := Flow{
				SrcIP:       podIP,
				DstIP:       k8sAPIServer,
				SrcPort:     30000 + rand.Intn(30000),
				DstPort:     443,
				Protocol:    "tcp",
				Direction:   "egress",
				Packets:     uint64(100 + rand.Intn(1000)),
				Bytes:       uint64(10000 + rand.Intn(100000)),
				Duration:    duration.Milliseconds(),
				FirstSeen:   now.Add(-duration),
				LastSeen:    now,
				TCPFlags:    24, // PSH+ACK
				PodName:     fmt.Sprintf("app-pod-%s", podIP[len(podIP)-1:]),
				ServiceName: "kubernetes",
				ProcessName: "kubelet",
				Namespace:   "default",
				NodeName:    fc.nodeName,
			}
			fc.flows = append(fc.flows, flow)
		}
	}
	
	// DNS queries
	for _, podIP := range podIPs {
		for _, dnsIP := range coreDNS {
			if rand.Float32() > 0.5 {
				flow := Flow{
					SrcIP:       podIP,
					DstIP:       dnsIP,
					SrcPort:     40000 + rand.Intn(20000),
					DstPort:     53,
					Protocol:    "udp",
					Direction:   "egress",
					Packets:     uint64(2 + rand.Intn(10)),
					Bytes:       uint64(100 + rand.Intn(500)),
					Duration:    int64(10 + rand.Intn(100)),
					FirstSeen:   now.Add(-time.Duration(rand.Intn(60)) * time.Second),
					LastSeen:    now,
					PodName:     fmt.Sprintf("app-pod-%s", podIP[len(podIP)-1:]),
					ServiceName: "kube-dns",
					ProcessName: "coredns",
					Namespace:   "kube-system",
					NodeName:    fc.nodeName,
				}
				fc.flows = append(fc.flows, flow)
			}
		}
	}
	
	// Inter-pod communication
	for i := 0; i < 5; i++ {
		srcPod := podIPs[rand.Intn(len(podIPs))]
		// Cross-node communication
		destNode := rand.Intn(3)
		var destPod string
		switch destNode {
		case 0:
			destPod = fmt.Sprintf("10.244.0.%d", 2+rand.Intn(4))
		case 1:
			destPod = fmt.Sprintf("10.244.1.%d", 2+rand.Intn(4))
		default:
			destPod = fmt.Sprintf("10.244.2.%d", 2+rand.Intn(4))
		}
		
		duration := time.Duration(rand.Intn(120)) * time.Second
		flow := Flow{
			SrcIP:       srcPod,
			DstIP:       destPod,
			SrcPort:     30000 + rand.Intn(30000),
			DstPort:     []int{80, 443, 8080, 9090}[rand.Intn(4)],
			Protocol:    "tcp",
			Direction:   "egress",
			Packets:     uint64(100 + rand.Intn(10000)),
			Bytes:       uint64(10000 + rand.Intn(10000000)),
			Duration:    duration.Milliseconds(),
			FirstSeen:   now.Add(-duration),
			LastSeen:    now,
			TCPFlags:    []int{2, 18, 24}[rand.Intn(3)],
			PodName:     fmt.Sprintf("frontend-pod-%s", srcPod[len(srcPod)-1:]),
			ServiceName: "backend-service",
			ProcessName: "nginx",
			Namespace:   "default",
			NodeName:    fc.nodeName,
		}
		fc.flows = append(fc.flows, flow)
	}
	
	// External traffic
	for _, podIP := range podIPs[:2] { // Only some pods talk to internet
		for _, extIP := range externalIPs[:3] {
			if rand.Float32() > 0.6 {
				duration := time.Duration(rand.Intn(60)) * time.Second
				flow := Flow{
					SrcIP:       podIP,
					DstIP:       extIP,
					SrcPort:     35000 + rand.Intn(25000),
					DstPort:     []int{80, 443}[rand.Intn(2)],
					Protocol:    "tcp",
					Direction:   "egress",
					Packets:     uint64(50 + rand.Intn(5000)),
					Bytes:       uint64(5000 + rand.Intn(5000000)),
					Duration:    duration.Milliseconds(),
					FirstSeen:   now.Add(-duration),
					LastSeen:    now,
					TCPFlags:    24,
					PodName:     fmt.Sprintf("app-pod-%s", podIP[len(podIP)-1:]),
					ServiceName: "",
					ProcessName: "curl",
					Namespace:   "default",
					NodeName:    fc.nodeName,
				}
				fc.flows = append(fc.flows, flow)
			}
		}
	}
	
	// Update metrics
	activeFlowsMetric.WithLabelValues(fc.nodeName).Set(float64(len(fc.flows)))
	for _, flow := range fc.flows {
		flowsMetric.WithLabelValues(flow.Protocol, flow.Direction, fc.nodeName).Inc()
		bytesMetric.WithLabelValues(flow.SrcIP, flow.DstIP, flow.Protocol, fc.nodeName).Add(float64(flow.Bytes))
	}
}

func (fc *FlowCollector) GetFlows() []Flow {
	fc.mutex.RLock()
	defer fc.mutex.RUnlock()
	
	result := make([]Flow, len(fc.flows))
	copy(result, fc.flows)
	return result
}

func main() {
	var (
		apiPort     = flag.Int("api-port", 8080, "API server port")
		metricsPort = flag.Int("metrics-port", 9090, "Metrics server port")
	)
	flag.Parse()
	
	collector := NewFlowCollector()
	
	log.Printf("Starting KIND netmon on node: %s (IP: %s)", collector.nodeName, collector.nodeIP)
	
	// Generate initial flows
	collector.generateRealisticFlows()
	
	// Update flows periodically
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			collector.generateRealisticFlows()
			log.Printf("Updated flows on node %s: %d active flows", 
				collector.nodeName, len(collector.GetFlows()))
		}
	}()
	
	// API endpoints
	mux := http.NewServeMux()
	
	mux.HandleFunc("/api/flows", func(w http.ResponseWriter, r *http.Request) {
		flows := collector.GetFlows()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"timestamp": time.Now().Format(time.RFC3339),
			"node":      collector.nodeName,
			"count":     len(flows),
			"flows":     flows,
		})
	})
	
	mux.HandleFunc("/api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		flows := collector.GetFlows()
		
		// Group by various criteria
		byProtocol := make(map[string]int)
		byDirection := make(map[string]int)
		byNode := make(map[string]int)
		topSources := make(map[string]uint64)
		topDests := make(map[string]uint64)
		externalTraffic := make([]Flow, 0)
		
		for _, flow := range flows {
			byProtocol[flow.Protocol]++
			byDirection[flow.Direction]++
			byNode[flow.NodeName]++
			topSources[flow.SrcIP] += flow.Bytes
			topDests[flow.DstIP] += flow.Bytes
			
			// Check if external
			if !isPrivateIP(flow.DstIP) {
				externalTraffic = append(externalTraffic, flow)
			}
		}
		
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"snapshot_time": time.Now().Format(time.RFC3339),
			"node_info": map[string]string{
				"name": collector.nodeName,
				"ip":   collector.nodeIP,
			},
			"summary": map[string]interface{}{
				"total_flows":      len(flows),
				"by_protocol":      byProtocol,
				"by_direction":     byDirection,
				"by_node":          byNode,
				"external_flows":   len(externalTraffic),
			},
			"sample_flows": flows[:min(10, len(flows))],
			"external_traffic": externalTraffic[:min(5, len(externalTraffic))],
		})
	})
	
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	
	// Start API server
	go func() {
		addr := fmt.Sprintf(":%d", *apiPort)
		log.Printf("API server listening on %s", addr)
		if err := http.ListenAndServe(addr, mux); err != nil {
			log.Fatal(err)
		}
	}()
	
	// Start Prometheus metrics
	http.Handle("/metrics", promhttp.Handler())
	addr := fmt.Sprintf(":%d", *metricsPort)
	log.Printf("Metrics server listening on %s", addr)
	
	// Handle shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	
	go func() {
		if err := http.ListenAndServe(addr, nil); err != nil {
			log.Fatal(err)
		}
	}()
	
	<-sigChan
	log.Println("Shutting down...")
}

func isPrivateIP(ip string) bool {
	privateRanges := []string{
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"127.0.0.0/8",
	}
	
	ipAddr := net.ParseIP(ip)
	if ipAddr == nil {
		return false
	}
	
	for _, cidr := range privateRanges {
		_, network, _ := net.ParseCIDR(cidr)
		if network != nil && network.Contains(ipAddr) {
			return true
		}
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}