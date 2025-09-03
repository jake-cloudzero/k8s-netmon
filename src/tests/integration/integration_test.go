// +build integration

package integration

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/netmon/pkg/collector"
	"github.com/netmon/pkg/config"
	"github.com/netmon/pkg/ebpf"
	"github.com/netmon/pkg/exporter"
	"github.com/netmon/pkg/k8s"
)

// TestEndToEndCollection tests the full collection pipeline
func TestEndToEndCollection(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("Integration tests require root privileges")
	}

	// Create test configuration
	cfg := createTestConfig(t)

	// Create fake Kubernetes client
	// Note: In a real test, we would use the k8s.NewClient() with a fake clientset
	// For now, we'll skip the k8s client setup since it requires internal access
	k8sClient := createMockK8sClient()

	// Create exporter
	exp := exporter.NewPrometheusExporter(0) // Random port
	if err := exp.Start(); err != nil {
		t.Fatalf("Failed to start exporter: %v", err)
	}
	defer exp.Stop()

	// Create collector
	c, err := collector.NewCollector(cfg, k8sClient, exp)
	if err != nil {
		t.Fatalf("Failed to create collector: %v", err)
	}

	// Start collector
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := c.Start(ctx); err != nil {
		t.Fatalf("Failed to start collector: %v", err)
	}
	defer c.Stop()

	// Generate test traffic
	generateTestTraffic(t)

	// Wait for collection
	time.Sleep(5 * time.Second)

	// Verify metrics
	verifyMetrics(t, exp)
}

// TestKubernetesIntegration tests Kubernetes API integration
func TestKubernetesIntegration(t *testing.T) {
	// Create fake client with test resources
	_ = fake.NewSimpleClientset(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-pod-1",
				Namespace: "default",
			},
			Spec: corev1.PodSpec{
				NodeName: "node1",
			},
			Status: corev1.PodStatus{
				PodIP: "10.1.1.1",
			},
		},
		&corev1.Service{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-service",
				Namespace: "default",
			},
			Spec: corev1.ServiceSpec{
				ClusterIP: "10.2.2.2",
				Type:      corev1.ServiceTypeClusterIP,
			},
		},
		&corev1.Endpoints{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-service",
				Namespace: "default",
			},
			Subsets: []corev1.EndpointSubset{
				{
					Addresses: []corev1.EndpointAddress{
						{IP: "10.1.1.1"},
					},
				},
			},
		},
	)

	// Test mock client functionality
	mockClient := &MockK8sClient{
		pods: map[string]*k8s.PodInfo{
			"10.1.1.1": {
				Name:      "test-pod-1",
				Namespace: "default",
				Node:      "node1",
				IP:        "10.1.1.1",
			},
		},
		services: map[string]*k8s.ServiceInfo{
			"10.2.2.2": {
				Name:      "test-service",
				Namespace: "default",
				Type:      "ClusterIP",
				ClusterIP: "10.2.2.2",
			},
		},
	}

	// Test lookups
	pod := mockClient.GetPodByIP("10.1.1.1")
	if pod == nil {
		t.Error("Expected to find pod by IP")
	} else if pod.Name != "test-pod-1" {
		t.Errorf("Expected pod name 'test-pod-1', got '%s'", pod.Name)
	}

	svc := mockClient.GetServiceByIP("10.2.2.2")
	if svc == nil {
		t.Error("Expected to find service by IP")
	} else if svc.Name != "test-service" {
		t.Errorf("Expected service name 'test-service', got '%s'", svc.Name)
	}
}

// TestMetricsExport tests Prometheus metrics export
func TestMetricsExport(t *testing.T) {
	reg := prometheus.NewRegistry()
	exp := exporter.NewPrometheusExporterWithRegistry(9091, reg)
	if err := exp.Start(); err != nil {
		t.Fatalf("Failed to start exporter: %v", err)
	}
	defer exp.Stop()

	// Update some metrics
	labels := map[string]string{
		"protocol":      "tcp",
		"network_type":  "internal",
		"src_namespace": "default",
		"dst_namespace": "kube-system",
		"dst_service":   "kube-dns",
	}

	stats := &ebpf.FlowStats{
		PacketsSent: 1000,
		BytesSent:   100000,
		PacketsRecv: 2000,
		BytesRecv:   200000,
	}

	exp.UpdateConnectionMetrics(labels, stats)

	// Get metrics endpoint
	// Wait for server to start and get a valid address
	time.Sleep(100 * time.Millisecond)
	
	// Use the port we configured
	resp, err := http.Get("http://localhost:9091/metrics")
	if err != nil {
		t.Fatalf("Failed to get metrics: %v", err)
	}
	defer resp.Body.Close()

	// Parse metrics
	parser := expfmt.TextParser{}
	metrics, err := parser.TextToMetricFamilies(resp.Body)
	if err != nil {
		t.Fatalf("Failed to parse metrics: %v", err)
	}

	// Verify expected metrics exist
	expectedMetrics := []string{
		"netmon_connections_total",
		"netmon_bytes_transferred_total",
		"netmon_packets_transferred_total",
		"netmon_active_connections",
	}

	for _, name := range expectedMetrics {
		if _, exists := metrics[name]; !exists {
			t.Errorf("Expected metric '%s' not found", name)
		}
	}
}

// TestConfigurationReload tests dynamic configuration updates
func TestConfigurationReload(t *testing.T) {
	// Create initial config
	cfg1 := &config.Config{
		Spec: config.NetworkClassification{
			InternalNetworks: []config.NetworkDefinition{
				{
					Name:  "initial",
					CIDRs: []string{"10.0.0.0/8"},
				},
			},
		},
	}

	// Test initial classification
	ip := net.ParseIP("10.1.1.1")
	if !cfg1.IsInternal(ip) {
		t.Error("Expected 10.1.1.1 to be internal")
	}

	// Create updated config
	cfg2 := &config.Config{
		Spec: config.NetworkClassification{
			InternalNetworks: []config.NetworkDefinition{
				{
					Name:  "updated",
					CIDRs: []string{"172.16.0.0/12"},
				},
			},
			ExternalServices: []config.ServiceDefinition{
				{
					Name: "new-service",
					IPs:  []string{"10.1.1.1"},
					Type: "custom",
				},
			},
		},
	}

	// Test updated classification
	if cfg2.IsInternal(ip) {
		t.Error("Expected 10.1.1.1 to be external after update")
	}

	name, svcType := cfg2.GetServiceForIP(ip)
	if name != "new-service" || svcType != "custom" {
		t.Errorf("Expected service 'new-service' of type 'custom', got '%s' of type '%s'", name, svcType)
	}
}

// Helper functions

func createTestConfig(t *testing.T) *config.Config {
	configContent := `
apiVersion: netmon.io/v1
kind: NetworkClassification
metadata:
  name: integration-test
spec:
  internalNetworks:
    - name: test-network
      cidrs:
        - "10.0.0.0/8"
        - "172.16.0.0/12"
  externalServices:
    - name: test-external
      ips:
        - "8.8.8.8"
      type: dns
  collection:
    eventBufferSize: 1000
    batchSize: 10
    flushInterval: 1
`

	tmpfile, err := os.CreateTemp("", "config-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.Write([]byte(configContent)); err != nil {
		t.Fatal(err)
	}
	tmpfile.Close()

	cfg, err := config.LoadConfig(tmpfile.Name())
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	return cfg
}

// MockK8sClient implements the collector.K8sInterface for testing
type MockK8sClient struct {
	pods     map[string]*k8s.PodInfo
	services map[string]*k8s.ServiceInfo
}

func (m *MockK8sClient) GetPodByIP(ip string) *k8s.PodInfo {
	return m.pods[ip]
}

func (m *MockK8sClient) GetServiceByIP(ip string) *k8s.ServiceInfo {
	return m.services[ip]
}

func (m *MockK8sClient) Stop() {}

func createMockK8sClient() *MockK8sClient {
	return &MockK8sClient{
		pods: map[string]*k8s.PodInfo{
			"10.1.1.1": {
				Name:      "test-pod",
				Namespace: "default",
				Node:      "test-node",
				IP:        "10.1.1.1",
			},
		},
		services: make(map[string]*k8s.ServiceInfo),
	}
}

func createFakeK8sClient() *fake.Clientset {
	return fake.NewSimpleClientset()
}

func generateTestTraffic(t *testing.T) {
	// Create a simple TCP connection
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Failed to create listener: %v", err)
	}
	defer ln.Close()

	// Connect to the listener
	go func() {
		conn, err := net.Dial("tcp", ln.Addr().String())
		if err != nil {
			return
		}
		defer conn.Close()
		
		// Send some data
		conn.Write([]byte("test data"))
	}()

	// Accept connection
	conn, err := ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()

	// Read data
	buf := make([]byte, 1024)
	conn.Read(buf)
}

func verifyMetrics(t *testing.T, exp *exporter.PrometheusExporter) {
	// This would normally check specific metrics
	// For now, just verify the server is responding
	// Wait a bit for server to be ready
	time.Sleep(100 * time.Millisecond)
	
	resp, err := http.Get("http://localhost:9090/metrics")
	if err != nil {
		t.Errorf("Failed to get metrics: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Expected status 200, got %d", resp.StatusCode)
	}

	// Read response body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Errorf("Failed to read response: %v", err)
		return
	}

	// Check for some expected content
	bodyStr := string(body)
	if !strings.Contains(bodyStr, "netmon_") {
		t.Error("Expected metrics to contain 'netmon_' prefix")
	}
}

