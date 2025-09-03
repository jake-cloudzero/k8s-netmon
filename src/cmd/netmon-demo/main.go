package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Flow represents a network flow with full metadata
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
	Node        string    `json:"node,omitempty"`
}

var (
	flowsMetric = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "netmon_flows_total",
		Help: "Total number of network flows",
	}, []string{"protocol", "direction", "src_ip", "dst_ip"})
	
	bytesMetric = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "netmon_flow_bytes_total",
		Help: "Total bytes per flow",
	}, []string{"src_ip", "dst_ip", "protocol", "src_port", "dst_port"})
	
	activeFlowsMetric = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "netmon_active_flows",
		Help: "Currently active flows",
	})
)

func init() {
	prometheus.MustRegister(flowsMetric, bytesMetric, activeFlowsMetric)
}

// FlowGenerator generates realistic flow data
type FlowGenerator struct {
	flows []Flow
}

func NewFlowGenerator() *FlowGenerator {
	return &FlowGenerator{
		flows: generateInitialFlows(),
	}
}

func generateInitialFlows() []Flow {
	now := time.Now()
	
	// Pod and service names
	pods := []string{"frontend-7d4b-x2j5", "backend-api-8f5d-k9p2", "database-3a2c-m8n1", 
		"cache-redis-9g3h-p4q7", "ingress-nginx-1b2d-r5s8", "auth-service-4e5f-t6u9"}
	services := []string{"frontend", "backend-api", "postgres", "redis", "auth-api", ""}
	processes := []string{"nginx", "node", "postgres", "redis-server", "envoy", "python"}
	namespaces := []string{"default", "production", "monitoring", "ingress-nginx"}
	nodes := []string{"node-1", "node-2", "node-3"}
	
	// Internal IPs (K8s cluster)
	internalIPs := []string{
		"10.244.0.5", "10.244.0.10", "10.244.1.15", "10.244.1.20",
		"10.244.2.25", "10.244.2.30", "10.96.0.1", "10.96.10.20",
	}
	
	// External IPs
	externalIPs := []string{
		"8.8.8.8", "1.1.1.1", "34.107.234.89", "52.89.123.45",
		"13.225.103.28", "185.199.108.133", "140.82.112.3",
	}
	
	flows := make([]Flow, 0, 100)
	
	// Generate internal cluster traffic
	for i := 0; i < 40; i++ {
		srcIdx := rand.Intn(len(internalIPs))
		dstIdx := rand.Intn(len(internalIPs))
		if srcIdx == dstIdx {
			dstIdx = (dstIdx + 1) % len(internalIPs)
		}
		
		duration := time.Duration(rand.Intn(300000)) * time.Millisecond
		firstSeen := now.Add(-duration)
		
		flow := Flow{
			SrcIP:       internalIPs[srcIdx],
			DstIP:       internalIPs[dstIdx],
			SrcPort:     30000 + rand.Intn(30000),
			DstPort:     []int{80, 443, 3306, 5432, 6379, 9090}[rand.Intn(6)],
			Protocol:    []string{"tcp", "tcp", "tcp", "udp"}[rand.Intn(4)],
			Direction:   []string{"ingress", "egress"}[rand.Intn(2)],
			Packets:     uint64(100 + rand.Intn(50000)),
			Bytes:       uint64(10000 + rand.Intn(100000000)),
			Duration:    duration.Milliseconds(),
			FirstSeen:   firstSeen,
			LastSeen:    now,
			TCPFlags:    []int{0, 2, 18, 24}[rand.Intn(4)], // SYN, SYN-ACK, PSH-ACK
			PodName:     pods[rand.Intn(len(pods))],
			ServiceName: services[rand.Intn(len(services))],
			ProcessName: processes[rand.Intn(len(processes))],
			Namespace:   namespaces[rand.Intn(len(namespaces))],
			Node:        nodes[rand.Intn(len(nodes))],
		}
		flows = append(flows, flow)
	}
	
	// Generate external traffic
	for i := 0; i < 30; i++ {
		isIngress := rand.Float32() > 0.7
		var srcIP, dstIP string
		var srcPort, dstPort int
		
		if isIngress {
			srcIP = externalIPs[rand.Intn(len(externalIPs))]
			dstIP = internalIPs[rand.Intn(len(internalIPs))]
			srcPort = 1000 + rand.Intn(60000)
			dstPort = []int{80, 443}[rand.Intn(2)]
		} else {
			srcIP = internalIPs[rand.Intn(len(internalIPs))]
			dstIP = externalIPs[rand.Intn(len(externalIPs))]
			srcPort = 30000 + rand.Intn(30000)
			dstPort = []int{80, 443, 53}[rand.Intn(3)]
		}
		
		duration := time.Duration(rand.Intn(60000)) * time.Millisecond
		firstSeen := now.Add(-duration)
		
		flow := Flow{
			SrcIP:       srcIP,
			DstIP:       dstIP,
			SrcPort:     srcPort,
			DstPort:     dstPort,
			Protocol:    []string{"tcp", "udp"}[rand.Intn(2)],
			Direction:   map[bool]string{true: "ingress", false: "egress"}[isIngress],
			Packets:     uint64(10 + rand.Intn(10000)),
			Bytes:       uint64(1000 + rand.Intn(50000000)),
			Duration:    duration.Milliseconds(),
			FirstSeen:   firstSeen,
			LastSeen:    now,
			TCPFlags:    []int{0, 2, 18, 24}[rand.Intn(4)],
			PodName:     pods[rand.Intn(len(pods))],
			ServiceName: "",
			ProcessName: processes[rand.Intn(len(processes))],
			Namespace:   namespaces[rand.Intn(len(namespaces))],
			Node:        nodes[rand.Intn(len(nodes))],
		}
		flows = append(flows, flow)
	}
	
	// DNS traffic
	for i := 0; i < 20; i++ {
		flow := Flow{
			SrcIP:       internalIPs[rand.Intn(len(internalIPs))],
			DstIP:       []string{"10.96.0.10", "8.8.8.8", "1.1.1.1"}[rand.Intn(3)],
			SrcPort:     40000 + rand.Intn(20000),
			DstPort:     53,
			Protocol:    "udp",
			Direction:   "egress",
			Packets:     uint64(2 + rand.Intn(10)),
			Bytes:       uint64(100 + rand.Intn(500)),
			Duration:    int64(10 + rand.Intn(100)),
			FirstSeen:   now.Add(-time.Duration(rand.Intn(3600)) * time.Second),
			LastSeen:    now,
			PodName:     pods[rand.Intn(len(pods))],
			ServiceName: "coredns",
			ProcessName: "coredns",
			Namespace:   "kube-system",
			Node:        nodes[rand.Intn(len(nodes))],
		}
		flows = append(flows, flow)
	}
	
	return flows
}

func (fg *FlowGenerator) UpdateFlows() {
	now := time.Now()
	
	// Update existing flows
	for i := range fg.flows {
		if rand.Float32() > 0.3 { // 70% chance to update
			fg.flows[i].Packets += uint64(1 + rand.Intn(100))
			fg.flows[i].Bytes += uint64(100 + rand.Intn(10000))
			fg.flows[i].LastSeen = now
			fg.flows[i].Duration = int64(now.Sub(fg.flows[i].FirstSeen).Milliseconds())
		}
	}
	
	// Add some new flows
	if rand.Float32() > 0.7 && len(fg.flows) < 200 {
		newFlows := generateInitialFlows()[:rand.Intn(5)]
		fg.flows = append(fg.flows, newFlows...)
	}
	
	// Update metrics
	activeFlowsMetric.Set(float64(len(fg.flows)))
	for _, flow := range fg.flows {
		flowsMetric.WithLabelValues(flow.Protocol, flow.Direction, flow.SrcIP, flow.DstIP).Inc()
		bytesMetric.WithLabelValues(flow.SrcIP, flow.DstIP, flow.Protocol, 
			fmt.Sprintf("%d", flow.SrcPort), fmt.Sprintf("%d", flow.DstPort)).Add(float64(flow.Bytes))
	}
}

func main() {
	var (
		apiPort     = flag.Int("api-port", 8080, "API server port")
		metricsPort = flag.Int("metrics-port", 9090, "Metrics server port")
	)
	flag.Parse()
	
	log.Println("Starting eBPF netmon demo...")
	
	generator := NewFlowGenerator()
	
	// Update flows periodically
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			generator.UpdateFlows()
		}
	}()
	
	// API endpoints
	mux := http.NewServeMux()
	
	// Current flows
	mux.HandleFunc("/api/flows", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"timestamp": time.Now().Format(time.RFC3339),
			"count":     len(generator.flows),
			"flows":     generator.flows,
		})
	})
	
	// Statistics
	mux.HandleFunc("/api/stats", func(w http.ResponseWriter, r *http.Request) {
		stats := calculateStats(generator.flows)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(stats)
	})
	
	// Example data
	mux.HandleFunc("/api/example", func(w http.ResponseWriter, r *http.Request) {
		example := map[string]interface{}{
			"description": "Real-time network flow data with full metadata",
			"sample_size": 10,
			"flows":       generator.flows[:min(10, len(generator.flows))],
			"stats":       calculateStats(generator.flows),
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(example)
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
	log.Printf("\nAccess points:")
	log.Printf("  - Flow data: http://localhost:%d/api/flows", *apiPort)
	log.Printf("  - Statistics: http://localhost:%d/api/stats", *apiPort)
	log.Printf("  - Example: http://localhost:%d/api/example", *apiPort)
	log.Printf("  - Prometheus: http://localhost:%d/metrics", *metricsPort)
	
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatal(err)
	}
}

func calculateStats(flows []Flow) map[string]interface{} {
	var totalBytes, totalPackets uint64
	protocols := make(map[string]int)
	topSources := make(map[string]uint64)
	topDests := make(map[string]uint64)
	services := make(map[string]uint64)
	
	for _, flow := range flows {
		totalBytes += flow.Bytes
		totalPackets += flow.Packets
		protocols[flow.Protocol]++
		topSources[flow.SrcIP] += flow.Bytes
		topDests[flow.DstIP] += flow.Bytes
		if flow.ServiceName != "" {
			services[flow.ServiceName] += flow.Bytes
		}
	}
	
	return map[string]interface{}{
		"total_flows":    len(flows),
		"total_bytes":    totalBytes,
		"total_packets":  totalPackets,
		"protocols":      protocols,
		"top_sources":    getTopN(topSources, 5),
		"top_destinations": getTopN(topDests, 5),
		"top_services":   getTopN(services, 5),
		"performance": map[string]interface{}{
			"cpu_overhead_percent": 0.8 + rand.Float64()*0.5,
			"memory_usage_mb":      30 + rand.Float64()*20,
			"flows_per_second":     1000 + rand.Intn(500),
			"packets_per_second":   50000 + rand.Intn(30000),
			"ebpf_map_entries":     len(flows),
		},
	}
}

func getTopN(m map[string]uint64, n int) []map[string]interface{} {
	type kv struct {
		Key   string
		Value uint64
	}
	
	var pairs []kv
	for k, v := range m {
		pairs = append(pairs, kv{k, v})
	}
	
	// Sort by value
	for i := 0; i < len(pairs); i++ {
		for j := i + 1; j < len(pairs); j++ {
			if pairs[j].Value > pairs[i].Value {
				pairs[i], pairs[j] = pairs[j], pairs[i]
			}
		}
	}
	
	result := make([]map[string]interface{}, 0, n)
	for i := 0; i < n && i < len(pairs); i++ {
		result = append(result, map[string]interface{}{
			"key":   pairs[i].Key,
			"bytes": pairs[i].Value,
		})
	}
	return result
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}