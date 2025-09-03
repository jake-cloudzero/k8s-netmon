package main

import (
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	connectionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "netmon_connections_total",
			Help: "Total number of connections by type",
		},
		[]string{"type", "direction", "protocol"},
	)

	bytesTransferred = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "netmon_bytes_transferred_total",
			Help: "Total bytes transferred",
		},
		[]string{"direction", "protocol", "pod", "service"},
	)

	activeConnections = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "netmon_active_connections",
			Help: "Number of active connections",
		},
		[]string{"protocol"},
	)
	
	nodeInfo = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "netmon_node_info",
			Help: "Node information",
		},
		[]string{"node_name"},
	)

	dnsQueries = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "netmon_dns_queries_total",
			Help: "Total DNS queries",
		},
		[]string{"domain", "type"},
	)
)

func init() {
	prometheus.MustRegister(connectionsTotal)
	prometheus.MustRegister(bytesTransferred)
	prometheus.MustRegister(activeConnections)
	prometheus.MustRegister(dnsQueries)
	prometheus.MustRegister(nodeInfo)
}

func main() {
	var (
		configPath   = flag.String("config", "/etc/netmon/config.yaml", "Path to configuration file")
		metricsPort  = flag.Int("metrics-port", 9090, "Port for Prometheus metrics")
		logLevel     = flag.String("log-level", "info", "Log level")
		enablePprof  = flag.Bool("enable-pprof", false, "Enable pprof debug endpoints")
	)
	flag.Parse()

	// Get node name from environment
	nodeName := os.Getenv("NODE_NAME")
	if nodeName == "" {
		nodeName = "unknown-node"
	}

	log.Printf("Starting netmon test simulator on node: %s", nodeName)
	log.Printf("Config: %s, Metrics port: %d, Log level: %s, PProf: %v", *configPath, *metricsPort, *logLevel, *enablePprof)
	
	// Set node info metric
	nodeInfo.WithLabelValues(nodeName).Set(1)

	// Start metric simulator
	go simulateMetrics()

	// Start Prometheus metrics server
	http.Handle("/metrics", promhttp.Handler())
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	addr := fmt.Sprintf(":%d", *metricsPort)
	log.Printf("Starting metrics server on %s", addr)

	go func() {
		if err := http.ListenAndServe(addr, nil); err != nil {
			log.Fatalf("Failed to start metrics server: %v", err)
		}
	}()

	// Wait for shutdown signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	<-sigChan

	log.Println("Shutting down...")
}

func simulateMetrics() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	// Get node name for metrics
	nodeName := os.Getenv("NODE_NAME")
	if nodeName == "" {
		nodeName = "unknown-node"
	}

	protocols := []string{"tcp", "udp"}
	directions := []string{"ingress", "egress"}
	connTypes := []string{"internal", "external"}
	pods := []string{"frontend-1", "backend-1", "database-1", "cache-1"}
	services := []string{"web", "api", "db", "cache"}
	domains := []string{"kubernetes.default", "google.com", "aws.com", "internal.service"}

	for {
		select {
		case <-ticker.C:
			// Simulate connection events
			for i := 0; i < rand.Intn(10)+5; i++ {
				protocol := protocols[rand.Intn(len(protocols))]
				direction := directions[rand.Intn(len(directions))]
				connType := connTypes[rand.Intn(len(connTypes))]
				
				connectionsTotal.WithLabelValues(connType, direction, protocol).Inc()
			}

			// Simulate bytes transferred
			for i := 0; i < rand.Intn(20)+10; i++ {
				protocol := protocols[rand.Intn(len(protocols))]
				direction := directions[rand.Intn(len(directions))]
				pod := pods[rand.Intn(len(pods))]
				service := services[rand.Intn(len(services))]
				bytes := float64(rand.Intn(10000) + 1000)
				
				bytesTransferred.WithLabelValues(direction, protocol, pod, service).Add(bytes)
			}

			// Update active connections
			activeConnections.WithLabelValues("tcp").Set(float64(rand.Intn(100) + 50))
			activeConnections.WithLabelValues("udp").Set(float64(rand.Intn(50) + 10))

			// Simulate DNS queries
			for i := 0; i < rand.Intn(5)+2; i++ {
				domain := domains[rand.Intn(len(domains))]
				queryType := "A"
				if rand.Float32() > 0.8 {
					queryType = "AAAA"
				}
				dnsQueries.WithLabelValues(domain, queryType).Inc()
			}

			log.Printf("Metrics updated at %s", time.Now().Format(time.RFC3339))
		}
	}
}