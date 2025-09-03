package exporter

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	
	"github.com/netmon/pkg/ebpf"
)

func TestPrometheusExporter(t *testing.T) {
	// Create exporter with custom registry
	reg := prometheus.NewRegistry()
	exporter := NewPrometheusExporterWithRegistry(0, reg) // Use random port

	// Start the server
	if err := exporter.Start(); err != nil {
		t.Fatalf("Failed to start exporter: %v", err)
	}
	defer exporter.Stop()

	// Test metrics update
	labels := map[string]string{
		"protocol":      "tcp",
		"network_type":  "internal",
		"src_namespace": "default",
		"dst_namespace": "kube-system",
		"dst_service":   "kube-dns",
	}

	stats := &ebpf.FlowStats{
		PacketsSent: 100,
		PacketsRecv: 200,
		BytesSent:   10000,
		BytesRecv:   20000,
		FirstSeen:   uint64(time.Now().Add(-10 * time.Second).UnixNano()),
		LastSeen:    uint64(time.Now().UnixNano()),
	}

	// Update metrics
	exporter.UpdateConnectionMetrics(labels, stats)

	// Verify metrics
	expected := `
		# HELP netmon_connections_total Total number of network connections
		# TYPE netmon_connections_total counter
		netmon_connections_total{dst_namespace="kube-system",dst_service="kube-dns",network_type="internal",protocol="tcp",src_namespace="default"} 1
	`
	if err := testutil.CollectAndCompare(exporter.connectionsTotal, strings.NewReader(expected)); err != nil {
		t.Errorf("Unexpected connections total: %v", err)
	}

	// Test bytes transferred
	metric := testutil.ToFloat64(exporter.bytesTransferred.WithLabelValues(
		"tcp", "internal", "egress", "default", "kube-system", "kube-dns",
	))
	if metric != 10000 {
		t.Errorf("Expected bytes sent to be 10000, got %f", metric)
	}
}

func TestConnectionLifecycle(t *testing.T) {
	reg := prometheus.NewRegistry()
	exporter := NewPrometheusExporterWithRegistry(0, reg)

	labels := map[string]string{
		"protocol":      "tcp",
		"network_type":  "external",
		"src_namespace": "default",
		"dst_namespace": "unknown",
		"dst_service":   "google-dns",
	}

	stats := &ebpf.FlowStats{
		PacketsSent: 10,
		BytesSent:   1000,
		FirstSeen:   uint64(time.Now().Add(-5 * time.Second).UnixNano()),
		LastSeen:    uint64(time.Now().UnixNano()),
	}

	// New connection
	exporter.UpdateConnectionMetrics(labels, stats)

	// Verify active connections
	if len(exporter.activeFlows) != 1 {
		t.Errorf("Expected 1 active flow, got %d", len(exporter.activeFlows))
	}

	// Close connection
	duration := uint64(5 * time.Second)
	exporter.RecordConnectionClosed(labels, duration)

	// Verify connection removed
	if len(exporter.activeFlows) != 0 {
		t.Errorf("Expected 0 active flows, got %d", len(exporter.activeFlows))
	}

	// Check duration metric was recorded
	count, _ := exporter.connectionDuration.GetMetricWithLabelValues(
		"tcp", "external", "default", "unknown",
	)
	if count == nil {
		t.Error("Expected connection duration metric to be recorded")
	}
}

func TestGenerateFlowKey(t *testing.T) {
	tests := []struct {
		labels   map[string]string
		expected string
	}{
		{
			labels: map[string]string{
				"src_pod": "pod1",
				"dst_pod": "pod2",
				"protocol": "tcp",
			},
			expected: "pod1:pod2:tcp",
		},
		{
			labels: map[string]string{
				"src_ip": "10.1.1.1",
				"dst_ip": "8.8.8.8",
				"protocol": "udp",
			},
			expected: "10.1.1.1:8.8.8.8:udp",
		},
	}

	for _, tt := range tests {
		result := generateFlowKey(tt.labels)
		if result != tt.expected {
			t.Errorf("generateFlowKey(%v) = %s, expected %s", tt.labels, result, tt.expected)
		}
	}
}

func TestGetLabel(t *testing.T) {
	labels := map[string]string{
		"key1": "value1",
		"key2": "",
	}

	tests := []struct {
		key          string
		defaultValue string
		expected     string
	}{
		{"key1", "default", "value1"},
		{"key2", "default", "default"},
		{"key3", "default", "default"},
	}

	for _, tt := range tests {
		result := getLabel(labels, tt.key, tt.defaultValue)
		if result != tt.expected {
			t.Errorf("getLabel(%s, %s) = %s, expected %s", 
				tt.key, tt.defaultValue, result, tt.expected)
		}
	}
}

func TestMetricsServer(t *testing.T) {
	reg := prometheus.NewRegistry()
	exporter := NewPrometheusExporterWithRegistry(0, reg)
	if err := exporter.Start(); err != nil {
		t.Fatalf("Failed to start exporter: %v", err)
	}
	defer exporter.Stop()

	// Wait for server to start
	time.Sleep(100 * time.Millisecond)

	// Get the actual address
	addr := exporter.server.Addr
	
	// Test metrics endpoint
	resp, err := http.Get(fmt.Sprintf("http://%s/metrics", addr))
	if err != nil {
		t.Fatalf("Failed to get metrics: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}

	// Test health endpoint
	resp, err = http.Get(fmt.Sprintf("http://%s/health", addr))
	if err != nil {
		t.Fatalf("Failed to get health: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}
}

func TestExportBatch(t *testing.T) {
	reg := prometheus.NewRegistry()
	exporter := NewPrometheusExporterWithRegistry(0, reg)

	records := []FlowRecord{
		{
			Key: ebpf.FlowKey{
				Protocol: 6, // TCP
			},
			Stats: ebpf.FlowStats{
				PacketsSent: 50,
				BytesSent:   5000,
				State:       3, // FIN
				FirstSeen:   uint64(time.Now().Add(-30 * time.Second).UnixNano()),
				LastSeen:    uint64(time.Now().UnixNano()),
			},
			NetworkType: "internal",
		},
		{
			Key: ebpf.FlowKey{
				Protocol: 17, // UDP
			},
			Stats: ebpf.FlowStats{
				PacketsRecv: 100,
				BytesRecv:   10000,
			},
			NetworkType: "external",
			ServiceName: "dns-server",
			ServiceType: "dns",
		},
	}

	exporter.ExportBatch(records)

	// Verify metrics were recorded
	if len(exporter.activeFlows) != 1 { // First one should be closed
		t.Errorf("Expected 1 active flow, got %d", len(exporter.activeFlows))
	}
}

// Benchmark tests

func BenchmarkUpdateConnectionMetrics(b *testing.B) {
	exporter := NewPrometheusExporter(0)

	labels := map[string]string{
		"protocol":      "tcp",
		"network_type":  "internal",
		"src_namespace": "default",
		"dst_namespace": "default",
		"dst_service":   "web",
	}

	stats := &ebpf.FlowStats{
		PacketsSent: 1000,
		BytesSent:   100000,
		PacketsRecv: 2000,
		BytesRecv:   200000,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Create unique flow key
		labels["src_pod"] = fmt.Sprintf("pod-%d", i)
		exporter.UpdateConnectionMetrics(labels, stats)
	}
}

func BenchmarkGenerateFlowKey(b *testing.B) {
	labels := map[string]string{
		"src_pod":  "frontend-abc123",
		"dst_pod":  "backend-xyz789",
		"protocol": "tcp",
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = generateFlowKey(labels)
	}
}

// TCP state constant for tests
const TCP_STATE_FIN = 3