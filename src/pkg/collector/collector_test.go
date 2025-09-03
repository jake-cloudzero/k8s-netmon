package collector

import (
	"net"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	
	"github.com/netmon/pkg/config"
	"github.com/netmon/pkg/ebpf"
	"github.com/netmon/pkg/exporter"
	"github.com/netmon/pkg/k8s"
)

// Mock implementations for testing

type mockEBPFLoader struct {
	events chan ebpf.FlowEvent
	flows  map[ebpf.FlowKey]*ebpf.FlowStats
}

func newMockEBPFLoader() *mockEBPFLoader {
	return &mockEBPFLoader{
		events: make(chan ebpf.FlowEvent, 100),
		flows:  make(map[ebpf.FlowKey]*ebpf.FlowStats),
	}
}

func (m *mockEBPFLoader) Load() error { return nil }
func (m *mockEBPFLoader) AttachTC(ifname string) error { return nil }
func (m *mockEBPFLoader) AttachKprobes() error { return nil }
func (m *mockEBPFLoader) Close() error { return nil }

func (m *mockEBPFLoader) ReadEvents() (<-chan ebpf.FlowEvent, <-chan error) {
	errs := make(chan error)
	return m.events, errs
}

// k8sInterface defines the methods we need from k8s.Client
type k8sInterface interface {
	GetPodByIP(ip string) *k8s.PodInfo
	GetServiceByIP(ip string) *k8s.ServiceInfo
	Stop()
}

type mockK8sClient struct {
	pods     map[string]*k8s.PodInfo
	services map[string]*k8s.ServiceInfo
}

func newMockK8sClient() k8sInterface {
	return &mockK8sClient{
		pods:     make(map[string]*k8s.PodInfo),
		services: make(map[string]*k8s.ServiceInfo),
	}
}

func (m *mockK8sClient) GetPodByIP(ip string) *k8s.PodInfo {
	return m.pods[ip]
}

func (m *mockK8sClient) GetServiceByIP(ip string) *k8s.ServiceInfo {
	return m.services[ip]
}

func (m *mockK8sClient) Stop() {}

// Tests

func TestProcessEvents(t *testing.T) {
	cfg := &config.Config{
		Spec: config.NetworkClassification{
			InternalNetworks: []config.NetworkDefinition{
				{
					Name:  "test",
					CIDRs: []string{"10.0.0.0/8"},
				},
			},
			Collection: config.CollectionConfig{
				EventBufferSize: 100,
				BatchSize:       10,
				FlushInterval:   1,
			},
		},
	}

	// Load config properly
	if err := CompileTestConfig(cfg); err != nil {
		t.Fatalf("Failed to compile config: %v", err)
	}

	k8sClient := newMockK8sClient()
	reg := prometheus.NewRegistry()
	exp := exporter.NewPrometheusExporterWithRegistry(9090, reg)

	collector := &Collector{
		config:    cfg,
		k8sClient: k8sClient,
		exporter:  exp,
		flows:     make(map[ebpf.FlowKey]*FlowRecord),
		eventCh:   make(chan ebpf.FlowEvent, 100),
		stopCh:    make(chan struct{}),
	}

	// Test new flow event
	event := ebpf.FlowEvent{
		Key: ebpf.FlowKey{
			SrcIP:    ipToInt(net.ParseIP("10.1.1.1")),
			DstIP:    ipToInt(net.ParseIP("8.8.8.8")),
			SrcPort:  12345,
			DstPort:  443,
			Protocol: 6, // TCP
		},
		Stats: ebpf.FlowStats{
			PacketsSent: 10,
			BytesSent:   1000,
			FirstSeen:   uint64(time.Now().UnixNano()),
			LastSeen:    uint64(time.Now().UnixNano()),
		},
		EventType: ebpf.EventTypeNew,
		Timestamp: uint64(time.Now().UnixNano()),
	}

	collector.eventCh <- event

	// Process the event
	batch := []ebpf.FlowEvent{event}
	collector.processBatch(batch)

	// Verify flow was created
	if len(collector.flows) != 1 {
		t.Errorf("Expected 1 flow, got %d", len(collector.flows))
	}

	// Verify flow details
	record, exists := collector.flows[event.Key]
	if !exists {
		t.Fatal("Flow not found")
	}

	if record.NetworkType != "external" {
		t.Errorf("Expected network type 'external', got '%s'", record.NetworkType)
	}
}

func TestEnrichment(t *testing.T) {
	cfg := &config.Config{
		Spec: config.NetworkClassification{
			InternalNetworks: []config.NetworkDefinition{
				{
					Name:  "test",
					CIDRs: []string{"10.0.0.0/8"},
				},
			},
		},
	}

	// Load config properly
	if err := CompileTestConfig(cfg); err != nil {
		t.Fatalf("Failed to compile config: %v", err)
	}

	k8sClient := newMockK8sClient().(*mockK8sClient)
	
	// Add test pod
	k8sClient.pods["10.1.1.1"] = &k8s.PodInfo{
		Name:      "test-pod",
		Namespace: "default",
		Node:      "node1",
		IP:        "10.1.1.1",
	}

	// Add test service
	k8sClient.services["10.2.2.2"] = &k8s.ServiceInfo{
		Name:      "test-service",
		Namespace: "default",
		Type:      "ClusterIP",
		ClusterIP: "10.2.2.2",
	}

	reg := prometheus.NewRegistry()
	exp := exporter.NewPrometheusExporterWithRegistry(9090, reg)

	collector := &Collector{
		config:    cfg,
		k8sClient: k8sClient,
		exporter:  exp,
		flows:     make(map[ebpf.FlowKey]*FlowRecord),
	}

	// Create a flow to enrich
	key := ebpf.FlowKey{
		SrcIP:    ipToInt(net.ParseIP("10.1.1.1")),
		DstIP:    ipToInt(net.ParseIP("10.2.2.2")),
		SrcPort:  12345,
		DstPort:  80,
		Protocol: 6,
	}

	collector.flows[key] = &FlowRecord{
		Key:         key,
		NetworkType: "internal",
	}

	// Run enrichment
	collector.enrichBatch()

	// Verify enrichment
	record := collector.flows[key]
	
	// Debug: Check if IPs are considered internal
	srcIP := intToIP(key.SrcIP)
	dstIP := intToIP(key.DstIP)
	t.Logf("Source IP %s is internal: %v", srcIP, cfg.IsInternal(srcIP))
	t.Logf("Dest IP %s is internal: %v", dstIP, cfg.IsInternal(dstIP))
	
	if record.SrcPod == nil {
		t.Error("Expected source pod to be enriched")
	} else if record.SrcPod.Name != "test-pod" {
		t.Errorf("Expected pod name 'test-pod', got '%s'", record.SrcPod.Name)
	}

	if record.DstService == nil {
		t.Error("Expected destination service to be enriched")
	} else if record.DstService.Name != "test-service" {
		t.Errorf("Expected service name 'test-service', got '%s'", record.DstService.Name)
	}
}

func TestBuildLabels(t *testing.T) {
	collector := &Collector{
		flows: make(map[ebpf.FlowKey]*FlowRecord),
	}

	record := &FlowRecord{
		Key: ebpf.FlowKey{
			SrcIP:    ipToInt(net.ParseIP("10.1.1.1")),
			DstIP:    ipToInt(net.ParseIP("8.8.8.8")),
			Protocol: 6,
		},
		NetworkType: "external",
		ServiceName: "google-dns",
		ServiceType: "dns",
		SrcPod: &k8s.PodInfo{
			Name:      "test-pod",
			Namespace: "default",
			Node:      "node1",
		},
	}

	labels := collector.buildLabels(record)

	// Verify labels
	expectedLabels := map[string]string{
		"protocol":        "tcp",
		"network_type":    "external",
		"src_pod":         "test-pod",
		"src_namespace":   "default",
		"src_node":        "node1",
		"dst_service":     "google-dns",
		"dst_service_type": "dns",
	}

	for key, expected := range expectedLabels {
		if labels[key] != expected {
			t.Errorf("Label %s: expected '%s', got '%s'", key, expected, labels[key])
		}
	}
}

func TestProtocolName(t *testing.T) {
	tests := []struct {
		proto    uint8
		expected string
	}{
		{6, "tcp"},
		{17, "udp"},
		{1, "icmp"},
		{99, "proto_99"},
	}

	for _, tt := range tests {
		result := protocolName(tt.proto)
		if result != tt.expected {
			t.Errorf("protocolName(%d) = %s, expected %s", tt.proto, result, tt.expected)
		}
	}
}

func TestIPConversion(t *testing.T) {
	tests := []string{
		"10.1.2.3",
		"192.168.1.1",
		"8.8.8.8",
		"172.16.0.1",
	}

	for _, ipStr := range tests {
		ip := net.ParseIP(ipStr)
		if ip == nil {
			t.Errorf("Failed to parse IP: %s", ipStr)
			continue
		}

		// Convert to int and back
		intIP := ipToInt(ip.To4())
		resultIP := intToIP(intIP)

		if !ip.To4().Equal(resultIP) {
			t.Errorf("IP conversion failed: %s != %s", ip, resultIP)
		}
	}
}

// Helper function for tests
func ipToInt(ip net.IP) uint32 {
	ip = ip.To4()
	if ip == nil {
		return 0
	}
	return uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])
}

// Benchmark tests

func BenchmarkProcessBatch(b *testing.B) {
	cfg := &config.Config{
		Spec: config.NetworkClassification{
			InternalNetworks: []config.NetworkDefinition{
				{
					Name:  "test",
					CIDRs: []string{"10.0.0.0/8"},
				},
			},
		},
	}
	// Load config properly
	if err := CompileTestConfig(cfg); err != nil {
		b.Fatalf("Failed to compile config: %v", err)
	}

	collector := &Collector{
		config: cfg,
		flows:  make(map[ebpf.FlowKey]*FlowRecord),
	}

	// Create batch of events
	batch := make([]ebpf.FlowEvent, 100)
	for i := range batch {
		batch[i] = ebpf.FlowEvent{
			Key: ebpf.FlowKey{
				SrcIP:    ipToInt(net.ParseIP("10.1.1.1")),
				DstIP:    ipToInt(net.ParseIP("8.8.8.8")),
				SrcPort:  uint16(10000 + i),
				DstPort:  443,
				Protocol: 6,
			},
			EventType: ebpf.EventTypeNew,
		}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		collector.processBatch(batch)
	}
}

