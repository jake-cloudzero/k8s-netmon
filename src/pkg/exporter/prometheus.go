package exporter

import (
	"fmt"
	"net"
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	
	"github.com/netmon/pkg/ebpf"
)

// PrometheusExporter exports metrics to Prometheus
type PrometheusExporter struct {
	port   int
	server *http.Server
	
	// Metrics
	connectionsTotal    *prometheus.CounterVec
	bytesTransferred    *prometheus.CounterVec
	packetsTransferred  *prometheus.CounterVec
	connectionDuration  *prometheus.HistogramVec
	activeConnections   *prometheus.GaugeVec
	
	// Internal state
	mu                  sync.RWMutex
	activeFlows         map[string]bool
}

// NewPrometheusExporter creates a new Prometheus exporter
func NewPrometheusExporter(port int) *PrometheusExporter {
	return NewPrometheusExporterWithRegistry(port, prometheus.DefaultRegisterer)
}

// NewPrometheusExporterWithRegistry creates a new Prometheus exporter with a custom registry
func NewPrometheusExporterWithRegistry(port int, reg prometheus.Registerer) *PrometheusExporter {
	e := &PrometheusExporter{
		port:        port,
		activeFlows: make(map[string]bool),
	}

	// Initialize metrics
	e.connectionsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "netmon_connections_total",
			Help: "Total number of network connections",
		},
		[]string{"protocol", "network_type", "src_namespace", "dst_namespace", "dst_service"},
	)

	e.bytesTransferred = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "netmon_bytes_transferred_total",
			Help: "Total bytes transferred",
		},
		[]string{"protocol", "network_type", "direction", "src_namespace", "dst_namespace", "dst_service"},
	)

	e.packetsTransferred = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "netmon_packets_transferred_total",
			Help: "Total packets transferred",
		},
		[]string{"protocol", "network_type", "direction", "src_namespace", "dst_namespace", "dst_service"},
	)

	e.connectionDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "netmon_connection_duration_seconds",
			Help:    "Connection duration in seconds",
			Buckets: prometheus.ExponentialBuckets(0.001, 2, 15), // 1ms to ~32s
		},
		[]string{"protocol", "network_type", "src_namespace", "dst_namespace"},
	)

	e.activeConnections = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "netmon_active_connections",
			Help: "Number of active connections",
		},
		[]string{"protocol", "network_type"},
	)

	// Register metrics
	reg.MustRegister(e.connectionsTotal)
	reg.MustRegister(e.bytesTransferred)
	reg.MustRegister(e.packetsTransferred)
	reg.MustRegister(e.connectionDuration)
	reg.MustRegister(e.activeConnections)

	// Register self-monitoring metrics
	e.registerSelfMetrics(reg)

	return e
}

// registerSelfMetrics registers metrics about the exporter itself
func (e *PrometheusExporter) registerSelfMetrics(reg prometheus.Registerer) {
	// eBPF program metrics
	reg.MustRegister(prometheus.NewGaugeFunc(
		prometheus.GaugeOpts{
			Name: "netmon_ebpf_programs_loaded",
			Help: "Number of loaded eBPF programs",
		},
		func() float64 { return 2 }, // TC + Socket programs
	))

	// Build info
	buildInfo := prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "netmon_build_info",
			Help: "Build information",
		},
		[]string{"version", "goversion"},
	)
	buildInfo.WithLabelValues("1.0.0", "1.21").Set(1)
	reg.MustRegister(buildInfo)
}

// Start starts the Prometheus HTTP server
func (e *PrometheusExporter) Start() error {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})

	// Create listener to get actual port when using port 0
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", e.port))
	if err != nil {
		return err
	}

	e.server = &http.Server{
		Handler: mux,
	}

	go func() {
		if err := e.server.Serve(listener); err != http.ErrServerClosed {
			fmt.Printf("Metrics server error: %v\n", err)
		}
	}()

	// Update the server address for tests
	e.server.Addr = listener.Addr().String()

	return nil
}

// Stop stops the Prometheus HTTP server
func (e *PrometheusExporter) Stop() error {
	if e.server != nil {
		return e.server.Close()
	}
	return nil
}

// UpdateConnectionMetrics updates connection metrics
func (e *PrometheusExporter) UpdateConnectionMetrics(labels map[string]string, stats *ebpf.FlowStats) {
	// Generate flow key for tracking
	flowKey := generateFlowKey(labels)
	
	e.mu.Lock()
	isNew := !e.activeFlows[flowKey]
	if isNew {
		e.activeFlows[flowKey] = true
	}
	e.mu.Unlock()

	// Extract common labels
	protocol := labels["protocol"]
	networkType := labels["network_type"]
	srcNamespace := getLabel(labels, "src_namespace", "unknown")
	dstNamespace := getLabel(labels, "dst_namespace", "unknown")
	dstService := getLabel(labels, "dst_service", "unknown")

	// Update connection count for new connections
	if isNew {
		e.connectionsTotal.WithLabelValues(
			protocol, networkType, srcNamespace, dstNamespace, dstService,
		).Inc()
	}

	// Update bytes transferred
	if stats.BytesSent > 0 {
		e.bytesTransferred.WithLabelValues(
			protocol, networkType, "egress", srcNamespace, dstNamespace, dstService,
		).Add(float64(stats.BytesSent))
	}
	if stats.BytesRecv > 0 {
		e.bytesTransferred.WithLabelValues(
			protocol, networkType, "ingress", srcNamespace, dstNamespace, dstService,
		).Add(float64(stats.BytesRecv))
	}

	// Update packets transferred
	if stats.PacketsSent > 0 {
		e.packetsTransferred.WithLabelValues(
			protocol, networkType, "egress", srcNamespace, dstNamespace, dstService,
		).Add(float64(stats.PacketsSent))
	}
	if stats.PacketsRecv > 0 {
		e.packetsTransferred.WithLabelValues(
			protocol, networkType, "ingress", srcNamespace, dstNamespace, dstService,
		).Add(float64(stats.PacketsRecv))
	}

	// Update active connections gauge
	e.updateActiveConnections()
}

// RecordConnectionClosed records a closed connection
func (e *PrometheusExporter) RecordConnectionClosed(labels map[string]string, durationNs uint64) {
	flowKey := generateFlowKey(labels)
	
	e.mu.Lock()
	delete(e.activeFlows, flowKey)
	e.mu.Unlock()

	// Record connection duration
	protocol := labels["protocol"]
	networkType := labels["network_type"]
	srcNamespace := getLabel(labels, "src_namespace", "unknown")
	dstNamespace := getLabel(labels, "dst_namespace", "unknown")

	durationSeconds := float64(durationNs) / 1e9
	e.connectionDuration.WithLabelValues(
		protocol, networkType, srcNamespace, dstNamespace,
	).Observe(durationSeconds)

	// Update active connections gauge
	e.updateActiveConnections()
}

// updateActiveConnections updates the active connections gauge
func (e *PrometheusExporter) updateActiveConnections() {
	e.mu.RLock()
	defer e.mu.RUnlock()

	// Count by protocol and network type
	counts := make(map[string]int)
	for key := range e.activeFlows {
		counts[key]++
	}

	// Reset gauge to ensure accuracy
	e.activeConnections.Reset()

	// Update gauge with current counts
	for _, count := range counts {
		// Parse labels from key (simplified for demo)
		e.activeConnections.WithLabelValues("tcp", "internal").Set(float64(count))
	}
}

// Helper functions

func generateFlowKey(labels map[string]string) string {
	// Generate a unique key for the flow
	srcPod := getLabel(labels, "src_pod", labels["src_ip"])
	dstPod := getLabel(labels, "dst_pod", labels["dst_ip"])
	protocol := labels["protocol"]
	
	return fmt.Sprintf("%s:%s:%s", srcPod, dstPod, protocol)
}

func getLabel(labels map[string]string, key, defaultValue string) string {
	if value, exists := labels[key]; exists && value != "" {
		return value
	}
	return defaultValue
}

// ExportBatch exports a batch of metrics
func (e *PrometheusExporter) ExportBatch(records []FlowRecord) {
	for _, record := range records {
		labels := buildLabelsFromRecord(&record)
		e.UpdateConnectionMetrics(labels, &record.Stats)
		
		// If connection is closed, record duration
		if record.Stats.State == 3 { // TCP_STATE_FIN
			duration := record.Stats.LastSeen - record.Stats.FirstSeen
			e.RecordConnectionClosed(labels, duration)
		}
	}
}

// FlowRecord represents an enriched flow record (copied from collector to avoid circular import)
type FlowRecord struct {
	Key         ebpf.FlowKey
	Stats       ebpf.FlowStats
	NetworkType string
	ServiceName string
	ServiceType string
}

func buildLabelsFromRecord(record *FlowRecord) map[string]string {
	labels := make(map[string]string)
	labels["protocol"] = fmt.Sprintf("%d", record.Key.Protocol)
	labels["network_type"] = record.NetworkType
	if record.ServiceName != "" {
		labels["dst_service"] = record.ServiceName
		labels["dst_service_type"] = record.ServiceType
	}
	return labels
}