package config

import (
	"net"
	"os"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	// Create a temporary config file
	configContent := `
apiVersion: netmon.io/v1
kind: NetworkClassification
metadata:
  name: test-config
spec:
  internalNetworks:
    - name: pod-network
      cidrs:
        - "10.0.0.0/8"
    - name: service-network
      cidrs:
        - "172.16.0.0/12"
  externalServices:
    - name: google-dns
      ips:
        - "8.8.8.8"
        - "8.8.4.4"
      type: dns
    - name: aws-services
      cidrs:
        - "52.0.0.0/8"
      type: cloud-provider
  trafficPolicies:
    - name: monitor-egress
      direction: egress
      action: monitor
      destinations:
        - external
  collection:
    eventBufferSize: 5000
    batchSize: 50
    flushInterval: 2
`

	tmpfile, err := os.CreateTemp("", "config-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.Write([]byte(configContent)); err != nil {
		t.Fatal(err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatal(err)
	}

	// Test loading config
	cfg, err := LoadConfig(tmpfile.Name())
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	// Verify configuration
	if cfg.Metadata.Name != "test-config" {
		t.Errorf("Expected name 'test-config', got '%s'", cfg.Metadata.Name)
	}

	if len(cfg.Spec.InternalNetworks) != 2 {
		t.Errorf("Expected 2 internal networks, got %d", len(cfg.Spec.InternalNetworks))
	}

	if len(cfg.Spec.ExternalServices) != 2 {
		t.Errorf("Expected 2 external services, got %d", len(cfg.Spec.ExternalServices))
	}

	if cfg.Spec.Collection.EventBufferSize != 5000 {
		t.Errorf("Expected event buffer size 5000, got %d", cfg.Spec.Collection.EventBufferSize)
	}
}

func TestIsInternal(t *testing.T) {
	cfg := &Config{
		Spec: NetworkClassification{
			InternalNetworks: []NetworkDefinition{
				{
					Name:  "test-network",
					CIDRs: []string{"10.0.0.0/8", "172.16.0.0/12"},
				},
			},
		},
	}

	// Compile the config
	if err := cfg.compile(); err != nil {
		t.Fatalf("Failed to compile config: %v", err)
	}

	tests := []struct {
		ip       string
		expected bool
	}{
		{"10.1.2.3", true},
		{"172.16.0.1", true},
		{"8.8.8.8", false},
		{"192.168.1.1", false},
	}

	for _, tt := range tests {
		ip := net.ParseIP(tt.ip)
		if ip == nil {
			t.Errorf("Invalid test IP: %s", tt.ip)
			continue
		}

		result := cfg.IsInternal(ip)
		if result != tt.expected {
			t.Errorf("IsInternal(%s) = %v, expected %v", tt.ip, result, tt.expected)
		}
	}
}

func TestGetServiceForIP(t *testing.T) {
	cfg := &Config{
		Spec: NetworkClassification{
			ExternalServices: []ServiceDefinition{
				{
					Name: "google-dns",
					IPs:  []string{"8.8.8.8", "8.8.4.4"},
					Type: "dns",
				},
				{
					Name:  "aws-services",
					CIDRs: []string{"52.0.0.0/8"},
					Type:  "cloud-provider",
				},
			},
		},
	}

	// Compile the config
	if err := cfg.compile(); err != nil {
		t.Fatalf("Failed to compile config: %v", err)
	}

	tests := []struct {
		ip           string
		expectedName string
		expectedType string
	}{
		{"8.8.8.8", "google-dns", "dns"},
		{"8.8.4.4", "google-dns", "dns"},
		{"52.1.2.3", "aws-services", "cloud-provider"},
		{"1.1.1.1", "unknown", "external"},
	}

	for _, tt := range tests {
		ip := net.ParseIP(tt.ip)
		if ip == nil {
			t.Errorf("Invalid test IP: %s", tt.ip)
			continue
		}

		name, svcType := cfg.GetServiceForIP(ip)
		if name != tt.expectedName || svcType != tt.expectedType {
			t.Errorf("GetServiceForIP(%s) = (%s, %s), expected (%s, %s)",
				tt.ip, name, svcType, tt.expectedName, tt.expectedType)
		}
	}
}

func TestConfigValidation(t *testing.T) {
	tests := []struct {
		name        string
		config      string
		shouldError bool
	}{
		{
			name: "invalid CIDR",
			config: `
apiVersion: netmon.io/v1
kind: NetworkClassification
spec:
  internalNetworks:
    - name: invalid
      cidrs:
        - "invalid-cidr"
`,
			shouldError: true,
		},
		{
			name: "invalid IP",
			config: `
apiVersion: netmon.io/v1
kind: NetworkClassification
spec:
  externalServices:
    - name: invalid
      ips:
        - "999.999.999.999"
`,
			shouldError: true,
		},
		{
			name: "valid config",
			config: `
apiVersion: netmon.io/v1
kind: NetworkClassification
spec:
  internalNetworks:
    - name: valid
      cidrs:
        - "10.0.0.0/8"
`,
			shouldError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpfile, err := os.CreateTemp("", "config-*.yaml")
			if err != nil {
				t.Fatal(err)
			}
			defer os.Remove(tmpfile.Name())

			if _, err := tmpfile.Write([]byte(tt.config)); err != nil {
				t.Fatal(err)
			}
			if err := tmpfile.Close(); err != nil {
				t.Fatal(err)
			}

			_, err = LoadConfig(tmpfile.Name())
			if (err != nil) != tt.shouldError {
				t.Errorf("LoadConfig() error = %v, shouldError = %v", err, tt.shouldError)
			}
		})
	}
}

func TestConfigDefaults(t *testing.T) {
	configContent := `
apiVersion: netmon.io/v1
kind: NetworkClassification
spec:
  internalNetworks: []
`

	tmpfile, err := os.CreateTemp("", "config-*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmpfile.Name())

	if _, err := tmpfile.Write([]byte(configContent)); err != nil {
		t.Fatal(err)
	}
	if err := tmpfile.Close(); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(tmpfile.Name())
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	// Check defaults
	if cfg.Spec.Collection.EventBufferSize != 10000 {
		t.Errorf("Expected default event buffer size 10000, got %d", cfg.Spec.Collection.EventBufferSize)
	}
	if cfg.Spec.Collection.BatchSize != 100 {
		t.Errorf("Expected default batch size 100, got %d", cfg.Spec.Collection.BatchSize)
	}
	if cfg.Spec.Collection.FlushInterval != 1 {
		t.Errorf("Expected default flush interval 1, got %d", cfg.Spec.Collection.FlushInterval)
	}
}