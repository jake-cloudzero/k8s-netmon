package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/netmon/pkg/config"
	"github.com/netmon/pkg/ebpf"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Additional metrics
var (
	cpuUsage = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "netmon_cpu_usage_percent",
		Help: "CPU usage percentage",
	}, []string{"type"})
	
	memoryUsage = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "netmon_memory_bytes",
		Help: "Memory usage in bytes",
	}, []string{"type"})
	
	ebpfMapEntries = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "netmon_ebpf_map_entries",
		Help: "Number of entries in eBPF flow map",
	})
)

func init() {
	prometheus.MustRegister(cpuUsage, memoryUsage, ebpfMapEntries)
}

type Server struct {
	tracker    *ebpf.FlowTracker
	config     *config.Config
	startTime  time.Time
	totalFlows uint64
}

func main() {
	var (
		configPath  = flag.String("config", "/etc/netmon/config.yaml", "Path to configuration file")
		metricsPort = flag.Int("metrics-port", 9090, "Port for Prometheus metrics")
		apiPort     = flag.Int("api-port", 8080, "Port for API server")
		iface       = flag.String("interface", "eth0", "Network interface to monitor")
		logLevel    = flag.String("log-level", "info", "Log level")
	)
	flag.Parse()

	log.Printf("Starting eBPF netmon on interface %s...", *iface)

	// Load config
	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		log.Printf("Warning: failed to load config: %v. Using defaults.", err)
		cfg = &config.Config{}
	}

	// Create flow tracker
	tracker, err := ebpf.NewFlowTracker()
	if err != nil {
		// Fall back to simulation mode on macOS
		if runtime.GOOS == "darwin" {
			log.Printf("eBPF not supported on macOS, running in simulation mode")
			runSimulation(*metricsPort, *apiPort)
			return
		}
		log.Fatalf("Failed to create flow tracker: %v", err)
	}

	// Attach to interface
	if err := tracker.AttachToInterface(*iface); err != nil {
		log.Fatalf("Failed to attach to interface %s: %v", *iface, err)
	}

	server := &Server{
		tracker:   tracker,
		config:    cfg,
		startTime: time.Now(),
	}

	// Start metrics collection
	go server.collectMetrics()

	// Start API server
	go server.startAPIServer(*apiPort)

	// Start Prometheus metrics server
	http.Handle("/metrics", promhttp.Handler())
	go func() {
		addr := fmt.Sprintf(":%d", *metricsPort)
		log.Printf("Starting Prometheus metrics server on %s", addr)
		if err := http.ListenAndServe(addr, nil); err != nil {
			log.Fatalf("Failed to start metrics server: %v", err)
		}
	}()

	// Wait for shutdown signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	log.Println("Shutting down...")
	if err := tracker.Close(); err != nil {
		log.Printf("Error closing tracker: %v", err)
	}
}

func (s *Server) collectMetrics() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		// Get memory stats
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		memoryUsage.WithLabelValues("heap").Set(float64(m.HeapAlloc))
		memoryUsage.WithLabelValues("sys").Set(float64(m.Sys))

		// Update flow count
		flows := s.tracker.GetFlows()
		ebpfMapEntries.Set(float64(len(flows)))
	}
}

func (s *Server) startAPIServer(port int) {
	mux := http.NewServeMux()
	
	// Flow data endpoint
	mux.HandleFunc("/api/flows", func(w http.ResponseWriter, r *http.Request) {
		flows := s.tracker.GetFlowsJSON()
		
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"timestamp": time.Now().Format(time.RFC3339),
			"count":     len(flows),
			"flows":     flows,
		})
	})

	// Stats endpoint
	mux.HandleFunc("/api/stats", func(w http.ResponseWriter, r *http.Request) {
		flows := s.tracker.GetFlows()
		
		var totalBytes, totalPackets uint64
		protocols := make(map[string]int)
		topTalkers := make(map[string]uint64)
		
		for _, flow := range flows {
			totalBytes += flow.Bytes
			totalPackets += flow.Packets
			protocols[flow.Protocol]++
			
			// Track top talkers
			topTalkers[flow.SrcIP.String()] += flow.Bytes
			topTalkers[flow.DstIP.String()] += flow.Bytes
		}
		
		stats := map[string]interface{}{
			"uptime_seconds":   time.Since(s.startTime).Seconds(),
			"total_flows":      s.totalFlows + uint64(len(flows)),
			"active_flows":     len(flows),
			"total_bytes":      totalBytes,
			"total_packets":    totalPackets,
			"protocols":        protocols,
			"top_talkers":      topTalkers,
			"collection_time":  time.Now().Format(time.RFC3339),
		}
		
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(stats)
	})

	// Example data endpoint
	mux.HandleFunc("/api/example", func(w http.ResponseWriter, r *http.Request) {
		example := generateExampleData()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(example)
	})

	addr := fmt.Sprintf(":%d", port)
	log.Printf("Starting API server on %s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Printf("API server error: %v", err)
	}
}

func generateExampleData() map[string]interface{} {
	return map[string]interface{}{
		"description": "Example network flow data captured by eBPF netmon",
		"timestamp":   time.Now().Format(time.RFC3339),
		"sample_flows": []map[string]interface{}{
			{
				"src_ip":       "10.244.1.5",
				"dst_ip":       "10.244.2.10",
				"src_port":     45632,
				"dst_port":     80,
				"protocol":     "tcp",
				"direction":    "egress",
				"packets":      1523,
				"bytes":        2048576,
				"duration_ms":  5234,
				"first_seen":   time.Now().Add(-5 * time.Second).Format(time.RFC3339),
				"last_seen":    time.Now().Format(time.RFC3339),
				"tcp_flags":    18, // SYN+ACK
				"pod_name":     "frontend-7d4b-x2j5",
				"service_name": "backend-api",
				"process_name": "nginx",
			},
			{
				"src_ip":       "10.244.2.10",
				"dst_ip":       "8.8.8.8",
				"src_port":     52341,
				"dst_port":     53,
				"protocol":     "udp",
				"direction":    "egress",
				"packets":      12,
				"bytes":        840,
				"duration_ms":  45,
				"first_seen":   time.Now().Add(-1 * time.Minute).Format(time.RFC3339),
				"last_seen":    time.Now().Add(-30 * time.Second).Format(time.RFC3339),
				"tcp_flags":    0,
				"pod_name":     "backend-api-8f5d-k9p2",
				"service_name": "",
				"process_name": "coredns",
			},
			{
				"src_ip":       "10.244.0.1",
				"dst_ip":       "34.107.234.89",
				"src_port":     35621,
				"dst_port":     443,
				"protocol":     "tcp",
				"direction":    "egress",
				"packets":      8934,
				"bytes":        10485760,
				"duration_ms":  120000,
				"first_seen":   time.Now().Add(-2 * time.Minute).Format(time.RFC3339),
				"last_seen":    time.Now().Format(time.RFC3339),
				"tcp_flags":    24, // PSH+ACK
				"pod_name":     "ingress-nginx-7f6d-m3n4",
				"service_name": "",
				"process_name": "nginx",
			},
		},
		"performance": map[string]interface{}{
			"cpu_overhead_percent": 1.2,
			"memory_usage_mb":      45.6,
			"flows_per_second":     1250,
			"packets_per_second":   85000,
			"bytes_per_second":     120000000, // 120 MB/s
			"ebpf_map_size":        15234,
			"drop_rate":            0.0001,
		},
		"aggregated_stats": map[string]interface{}{
			"top_protocols": map[string]uint64{
				"tcp":  8523461,
				"udp":  2341562,
				"icmp": 12453,
			},
			"top_services": map[string]uint64{
				"kubernetes-api": 5234123,
				"backend-api":    3452341,
				"frontend":       2341234,
				"database":       1234567,
			},
			"traffic_by_direction": map[string]uint64{
				"ingress": 45234567,
				"egress":  52341234,
			},
		},
	}
}

// Simulation mode for macOS testing
func runSimulation(metricsPort, apiPort int) {
	// Start mock API server
	mux := http.NewServeMux()
	mux.HandleFunc("/api/flows", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"timestamp": time.Now().Format(time.RFC3339),
			"count":     3,
			"flows":     generateExampleData()["sample_flows"],
		})
	})
	
	mux.HandleFunc("/api/example", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(generateExampleData())
	})

	go func() {
		addr := fmt.Sprintf(":%d", apiPort)
		log.Printf("Starting API server (simulation) on %s", addr)
		http.ListenAndServe(addr, mux)
	}()

	// Start metrics server
	http.Handle("/metrics", promhttp.Handler())
	addr := fmt.Sprintf(":%d", metricsPort)
	log.Printf("Starting metrics server (simulation) on %s", addr)
	http.ListenAndServe(addr, nil)
}