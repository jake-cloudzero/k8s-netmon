package config

import (
	"fmt"
	"net"
	"os"

	"gopkg.in/yaml.v3"
)

// Config represents the main configuration structure
type Config struct {
	APIVersion string                 `yaml:"apiVersion"`
	Kind       string                 `yaml:"kind"`
	Metadata   Metadata               `yaml:"metadata"`
	Spec       NetworkClassification  `yaml:"spec"`
}

// Metadata contains configuration metadata
type Metadata struct {
	Name string `yaml:"name"`
}

// NetworkClassification defines network classification rules
type NetworkClassification struct {
	InternalNetworks []NetworkDefinition   `yaml:"internalNetworks"`
	ExternalServices []ServiceDefinition   `yaml:"externalServices"`
	TrafficPolicies  []TrafficPolicy       `yaml:"trafficPolicies"`
	Collection       CollectionConfig      `yaml:"collection"`
}

// NetworkDefinition defines an internal network
type NetworkDefinition struct {
	Name  string   `yaml:"name"`
	CIDRs []string `yaml:"cidrs"`
	cidrs []*net.IPNet
}

// ServiceDefinition defines an external service
type ServiceDefinition struct {
	Name  string   `yaml:"name"`
	IPs   []string `yaml:"ips"`
	CIDRs []string `yaml:"cidrs"`
	Type  string   `yaml:"type"`
	ips   []net.IP
	cidrs []*net.IPNet
}

// TrafficPolicy defines monitoring policies
type TrafficPolicy struct {
	Name         string   `yaml:"name"`
	Direction    string   `yaml:"direction"`
	Action       string   `yaml:"action"`
	Destinations []string `yaml:"destinations"`
	Protocols    []string `yaml:"protocols"`
}

// CollectionConfig defines collection parameters
type CollectionConfig struct {
	// Buffer size for events
	EventBufferSize int `yaml:"eventBufferSize"`
	// Batch size for processing
	BatchSize int `yaml:"batchSize"`
	// Flush interval in seconds
	FlushInterval int `yaml:"flushInterval"`
}

// LoadConfig loads configuration from file
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse config: %w", err)
	}

	// Validate and compile network definitions
	if err := cfg.compile(); err != nil {
		return nil, fmt.Errorf("failed to compile config: %w", err)
	}

	// Set defaults
	if cfg.Spec.Collection.EventBufferSize == 0 {
		cfg.Spec.Collection.EventBufferSize = 10000
	}
	if cfg.Spec.Collection.BatchSize == 0 {
		cfg.Spec.Collection.BatchSize = 100
	}
	if cfg.Spec.Collection.FlushInterval == 0 {
		cfg.Spec.Collection.FlushInterval = 1
	}

	return &cfg, nil
}

// compile validates and compiles network definitions
func (c *Config) compile() error {
	// Compile internal networks
	for i := range c.Spec.InternalNetworks {
		network := &c.Spec.InternalNetworks[i]
		for _, cidr := range network.CIDRs {
			_, ipnet, err := net.ParseCIDR(cidr)
			if err != nil {
				return fmt.Errorf("invalid CIDR %s in network %s: %w", cidr, network.Name, err)
			}
			network.cidrs = append(network.cidrs, ipnet)
		}
	}

	// Compile external services
	for i := range c.Spec.ExternalServices {
		svc := &c.Spec.ExternalServices[i]
		
		// Parse IPs
		for _, ipStr := range svc.IPs {
			ip := net.ParseIP(ipStr)
			if ip == nil {
				return fmt.Errorf("invalid IP %s in service %s", ipStr, svc.Name)
			}
			svc.ips = append(svc.ips, ip)
		}
		
		// Parse CIDRs
		for _, cidr := range svc.CIDRs {
			_, ipnet, err := net.ParseCIDR(cidr)
			if err != nil {
				return fmt.Errorf("invalid CIDR %s in service %s: %w", cidr, svc.Name, err)
			}
			svc.cidrs = append(svc.cidrs, ipnet)
		}
	}

	return nil
}

// IsInternal checks if an IP is internal
func (c *Config) IsInternal(ip net.IP) bool {
	for _, network := range c.Spec.InternalNetworks {
		for _, cidr := range network.cidrs {
			if cidr.Contains(ip) {
				return true
			}
		}
	}
	return false
}

// GetServiceForIP returns the service name for an external IP
func (c *Config) GetServiceForIP(ip net.IP) (string, string) {
	for _, svc := range c.Spec.ExternalServices {
		// Check direct IPs
		for _, svcIP := range svc.ips {
			if svcIP.Equal(ip) {
				return svc.Name, svc.Type
			}
		}
		
		// Check CIDRs
		for _, cidr := range svc.cidrs {
			if cidr.Contains(ip) {
				return svc.Name, svc.Type
			}
		}
	}
	return "unknown", "external"
}

// GetNetworkForIP returns the network name for an internal IP
func (c *Config) GetNetworkForIP(ip net.IP) string {
	for _, network := range c.Spec.InternalNetworks {
		for _, cidr := range network.cidrs {
			if cidr.Contains(ip) {
				return network.Name
			}
		}
	}
	return ""
}