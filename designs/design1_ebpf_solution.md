# eBPF-Based Network Monitoring Solution for Kubernetes

## 1. Executive Summary

This document presents a comprehensive design for an eBPF-based network monitoring solution specifically tailored for Kubernetes environments. The solution leverages the power of eBPF (Extended Berkeley Packet Filter) to provide real-time, low-overhead network observability at both the packet and flow levels.

### Key Benefits
- **Ultra-low overhead**: <2% CPU impact under normal loads
- **Real-time monitoring**: Sub-millisecond packet processing
- **Rich context**: Kubernetes-aware network classification
- **Scalable architecture**: Handles 100K+ pods per cluster
- **Zero configuration**: Auto-discovery of network topology
- **Security-first**: Minimal attack surface with restricted privileges

### Target Use Cases
1. Network policy enforcement monitoring
2. Service mesh observability
3. Security threat detection
4. Performance bottleneck identification
5. Compliance auditing and reporting

## 2. Architecture Overview

### 2.1 High-Level Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                    Kubernetes Cluster                       │
├─────────────────────────────────────────────────────────────┤
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐      │
│  │    Node 1    │  │    Node 2    │  │    Node N    │      │
│  │              │  │              │  │              │      │
│  │ ┌──────────┐ │  │ ┌──────────┐ │  │ ┌──────────┐ │      │
│  │ │ netmon   │ │  │ │ netmon   │ │  │ │ netmon   │ │      │
│  │ │ DaemonSet│ │  │ │ DaemonSet│ │  │ │ DaemonSet│ │      │
│  │ └──────────┘ │  │ └──────────┘ │  │ └──────────┘ │      │
│  └──────────────┘  └──────────────┘  └──────────────┘      │
└─────────────────────────────────────────────────────────────┘
           │                 │                 │
           └─────────────────┼─────────────────┘
                             │
                    ┌─────────────────┐
                    │  Metrics Store  │
                    │  (Prometheus)   │
                    └─────────────────┘
```

### 2.2 Component Architecture

#### 2.2.1 Core Components

**eBPF Programs**
- **tc-ingress**: Traffic control ingress hook
- **tc-egress**: Traffic control egress hook
- **xdp**: eXpress Data Path for high-speed packet processing
- **socket**: Socket-level monitoring
- **tracepoint**: Kernel event tracking

**Userspace Agent**
- **Controller**: Main orchestration logic
- **Enrichment Engine**: Kubernetes context addition
- **Aggregator**: Metrics collection and processing
- **Exporter**: Prometheus metrics exposure

**Configuration System**
- **Config Manager**: YAML-based configuration
- **Policy Engine**: Network classification rules
- **Dynamic Reloader**: Hot configuration updates

### 2.3 Detailed Component Descriptions

#### 2.3.1 eBPF Runtime Environment

**Loading and Management**
- Programs loaded via libbpf or cilium/ebpf Go library
- Automatic program reload on configuration changes
- Graceful degradation on program load failures
- CO-RE (Compile Once, Run Everywhere) compatibility

**Resource Management**
- Memory-mapped BPF maps for zero-copy data sharing
- Per-CPU arrays for lockless statistics collection
- Ring buffer for efficient event streaming
- Map-in-map structures for dynamic configuration

#### 2.3.2 Kubernetes Integration Layer

**API Server Integration**
- Watch API for Pod, Service, NetworkPolicy changes
- Maintain local cache of Kubernetes objects
- Reconcile eBPF configuration with cluster state
- Handle API server connectivity issues gracefully

**CNI Integration**
- Support for major CNI plugins (Calico, Cilium, Flannel)
- Automatic network interface discovery
- VLAN and overlay network awareness
- Container network namespace handling

## 3. eBPF Program Design

### 3.1 Program Types and Attachment Points

#### 3.1.1 TC (Traffic Control) Programs

**TC Ingress Program** (`tc_ingress.c`)
```c
// Attachment: TC_INGRESS on veth interfaces
// Purpose: Monitor incoming traffic to pods
// Hooks: All packets entering pod network namespace

struct bpf_elf_map SEC("maps") flow_map = {
    .type = BPF_MAP_TYPE_HASH,
    .size_key = sizeof(struct flow_key),
    .size_value = sizeof(struct flow_stats),
    .max_entries = 65536,
};

SEC("tc_ingress")
int monitor_ingress(struct __sk_buff *skb) {
    // Extract flow tuple
    // Lookup/update flow statistics
    // Apply classification rules
    // Generate events for new flows
    return TC_ACT_OK;
}
```

**TC Egress Program** (`tc_egress.c`)
```c
// Attachment: TC_EGRESS on veth interfaces
// Purpose: Monitor outgoing traffic from pods
// Features: Service mesh detection, policy enforcement validation

SEC("tc_egress")
int monitor_egress(struct __sk_buff *skb) {
    // Classify egress traffic
    // Track connection establishment
    // Monitor bandwidth utilization
    return TC_ACT_OK;
}
```

#### 3.1.2 XDP Programs

**XDP Monitor** (`xdp_monitor.c`)
```c
// Attachment: XDP on physical interfaces
// Purpose: High-speed packet sampling and DDoS detection
// Performance: ~20M PPS processing capability

SEC("xdp")
int xdp_monitor(struct xdp_md *ctx) {
    // Parse L2/L3/L4 headers
    // Implement sampling algorithm
    // Detect anomalous traffic patterns
    // Fast-path for normal traffic
    return XDP_PASS;
}
```

#### 3.1.3 Socket Programs

**Socket Filter** (`socket_monitor.c`)
```c
// Attachment: cgroup/sock_addr
// Purpose: Connection tracking and service discovery

SEC("cgroup/connect4")
int monitor_connect4(struct bpf_sock_addr *ctx) {
    // Track connection attempts
    // Resolve service endpoints
    // Monitor connection failures
    return 1; // Allow connection
}
```

#### 3.1.4 Tracepoint Programs

**Network Tracepoints** (`trace_net.c`)
```c
// Attachment: tracepoint/net/net_dev_*
// Purpose: Low-level network event monitoring

SEC("tracepoint/net/net_dev_queue")
int trace_net_dev_queue(struct trace_event_raw_net_dev_template *ctx) {
    // Monitor queue depths
    // Track packet drops
    // Measure latencies
    return 0;
}
```

### 3.2 Data Structures and Maps

#### 3.2.1 Core Data Structures

```c
// Flow identification key
struct flow_key {
    __u32 src_ip;
    __u32 dst_ip;
    __u16 src_port;
    __u16 dst_port;
    __u8 protocol;
    __u8 pad[3];
};

// Flow statistics and metadata
struct flow_stats {
    __u64 packets;
    __u64 bytes;
    __u64 first_seen;
    __u64 last_seen;
    __u32 src_pod_id;
    __u32 dst_pod_id;
    __u16 classification;
    __u8 flags;
    __u8 pad;
};

// Pod metadata for enrichment
struct pod_info {
    char namespace[64];
    char name[64];
    char labels[256];
    __u32 node_id;
    __u32 uid;
};

// Configuration entry
struct config_entry {
    __u32 match_mask;
    __u32 match_value;
    __u16 action;
    __u16 priority;
};
```

#### 3.2.2 BPF Maps Design

```c
// Flow tracking map - main data store
struct bpf_elf_map SEC("maps") flow_map = {
    .type = BPF_MAP_TYPE_LRU_HASH,
    .size_key = sizeof(struct flow_key),
    .size_value = sizeof(struct flow_stats),
    .max_entries = 1048576, // 1M flows
};

// Pod information cache
struct bpf_elf_map SEC("maps") pod_cache = {
    .type = BPF_MAP_TYPE_HASH,
    .size_key = sizeof(__u32), // Pod ID
    .size_value = sizeof(struct pod_info),
    .max_entries = 100000, // 100K pods
};

// Per-CPU statistics
struct bpf_elf_map SEC("maps") stats_map = {
    .type = BPF_MAP_TYPE_PERCPU_ARRAY,
    .size_key = sizeof(__u32),
    .size_value = sizeof(struct global_stats),
    .max_entries = 1,
};

// Configuration map
struct bpf_elf_map SEC("maps") config_map = {
    .type = BPF_MAP_TYPE_ARRAY_OF_MAPS,
    .size_key = sizeof(__u32),
    .size_value = sizeof(__u32), // Map file descriptor
    .max_entries = 256, // Support 256 different configs
};

// Event ring buffer
struct bpf_elf_map SEC("maps") event_ring = {
    .type = BPF_MAP_TYPE_RINGBUF,
    .max_entries = 256 * 1024, // 256KB ring buffer
};
```

### 3.3 Performance Optimizations

#### 3.3.1 Memory Access Patterns

```c
// Optimize for CPU cache efficiency
#define CACHE_LINE_SIZE 64

// Align structures to cache line boundaries
struct flow_stats {
    // Hot fields first (frequently accessed)
    __u64 packets;
    __u64 bytes;
    __u64 last_seen;
    
    // Cold fields last (rarely accessed)
    __u64 first_seen;
    __u32 src_pod_id;
    __u32 dst_pod_id;
    __u16 classification;
    __u8 flags;
    __u8 pad;
} __attribute__((aligned(CACHE_LINE_SIZE)));
```

#### 3.3.2 Fast Path Optimizations

```c
// Branch prediction optimization
#define likely(x)   __builtin_expect(!!(x), 1)
#define unlikely(x) __builtin_expect(!!(x), 0)

SEC("tc_ingress")
int monitor_ingress(struct __sk_buff *skb) {
    // Fast path for common protocols
    if (likely(skb->protocol == bpf_htons(ETH_P_IP))) {
        return handle_ipv4(skb);
    }
    
    // Slow path for other protocols
    if (unlikely(skb->protocol == bpf_htons(ETH_P_IPV6))) {
        return handle_ipv6(skb);
    }
    
    return TC_ACT_OK;
}
```

#### 3.3.3 Map Access Optimization

```c
// Use map-in-map for dynamic configuration
static __always_inline struct config_entry *
lookup_config(void *config_map_fd, __u32 key) {
    void *inner_map = bpf_map_lookup_elem(&config_maps, &config_map_fd);
    if (!inner_map)
        return NULL;
    
    return bpf_map_lookup_elem(inner_map, &key);
}

// Batch operations where possible
#define BATCH_SIZE 64
static __always_inline int
batch_update_flows(struct flow_key *keys, struct flow_stats *values, int count) {
    // Use bpf_map_update_batch when available
    return bpf_map_update_batch(&flow_map, keys, values, &count, 0);
}
```

## 4. Implementation Details

### 4.1 Language and Technology Stack

#### 4.1.1 eBPF Programs
- **Language**: C (with clang/LLVM)
- **Build System**: GNU Make with CO-RE support
- **Libraries**: 
  - `linux/bpf.h` - Core eBPF definitions
  - `bpf/bpf_helpers.h` - Helper functions
  - `bpf/bpf_endian.h` - Endianness conversion

#### 4.1.2 Userspace Agent
- **Primary Language**: Go (1.21+)
- **Key Libraries**:
  - `github.com/cilium/ebpf` - eBPF program management
  - `k8s.io/client-go` - Kubernetes API client
  - `github.com/prometheus/client_golang` - Metrics exposition
  - `github.com/spf13/cobra` - CLI framework
  - `gopkg.in/yaml.v3` - Configuration parsing

#### 4.1.3 Alternative: Rust Implementation
- **Language**: Rust (1.70+)
- **Libraries**:
  - `aya` - eBPF library for Rust
  - `kube-rs` - Kubernetes client
  - `tokio` - Async runtime
  - `prometheus` - Metrics library

### 4.2 Build and Deployment Process

#### 4.2.1 Build System

**Makefile Structure**
```makefile
# Build eBPF programs
.PHONY: ebpf
ebpf:
	clang -O2 -g -target bpf -c src/ebpf/tc_ingress.c -o build/tc_ingress.o
	clang -O2 -g -target bpf -c src/ebpf/tc_egress.c -o build/tc_egress.o
	clang -O2 -g -target bpf -c src/ebpf/xdp_monitor.c -o build/xdp_monitor.o

# Generate Go bindings
.PHONY: generate
generate:
	go run github.com/cilium/ebpf/cmd/bpf2go -target amd64,arm64 \
		TCIngress src/ebpf/tc_ingress.c -- -I./headers

# Build userspace agent
.PHONY: build
build: ebpf generate
	CGO_ENABLED=0 go build -o build/netmon ./cmd/netmon

# Docker build
.PHONY: docker
docker:
	docker build -t netmon:latest .
```

#### 4.2.2 Dockerfile

```dockerfile
# Multi-stage build
FROM ubuntu:22.04 AS builder

# Install build dependencies
RUN apt-get update && apt-get install -y \
    clang \
    llvm \
    libc6-dev \
    linux-headers-generic \
    golang-1.21 \
    make \
    git

# Set up Go environment
ENV PATH="/usr/lib/go-1.21/bin:${PATH}"

# Copy source code
WORKDIR /src
COPY . .

# Build application
RUN make build

# Final image
FROM ubuntu:22.04

# Install runtime dependencies
RUN apt-get update && apt-get install -y \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Copy binary
COPY --from=builder /src/build/netmon /usr/local/bin/netmon

# Set up user
RUN groupadd -r netmon && useradd -r -g netmon netmon
USER netmon

ENTRYPOINT ["/usr/local/bin/netmon"]
```

### 4.3 Library Integration

#### 4.3.1 cilium/ebpf Integration

```go
package main

import (
    "github.com/cilium/ebpf"
    "github.com/cilium/ebpf/link"
    "github.com/cilium/ebpf/rlimit"
)

type eBPFManager struct {
    programs map[string]*ebpf.Program
    links    []link.Link
    maps     map[string]*ebpf.Map
}

func (m *eBPFManager) LoadPrograms(ctx context.Context) error {
    // Remove memory limit for eBPF
    if err := rlimit.RemoveMemlock(); err != nil {
        return fmt.Errorf("failed to remove memlock: %w", err)
    }

    // Load programs
    spec, err := ebpf.LoadCollectionSpec("tc_ingress.o")
    if err != nil {
        return fmt.Errorf("failed to load spec: %w", err)
    }

    coll, err := ebpf.NewCollection(spec)
    if err != nil {
        return fmt.Errorf("failed to create collection: %w", err)
    }

    m.programs["tc_ingress"] = coll.Programs["monitor_ingress"]
    m.maps["flow_map"] = coll.Maps["flow_map"]

    return nil
}

func (m *eBPFManager) AttachPrograms() error {
    // Attach TC program
    ifaceIndex, err := net.InterfaceByName("eth0")
    if err != nil {
        return err
    }

    l, err := link.AttachTCX(link.TCXOptions{
        Interface: ifaceIndex.Index,
        Program:   m.programs["tc_ingress"],
        Attach:    ebpf.AttachTCXIngress,
    })
    if err != nil {
        return err
    }

    m.links = append(m.links, l)
    return nil
}
```

#### 4.3.2 Kubernetes Client Integration

```go
package k8s

import (
    "context"
    "k8s.io/client-go/kubernetes"
    "k8s.io/client-go/rest"
    metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type Client struct {
    clientset kubernetes.Interface
    podCache  map[string]*PodInfo
}

func NewClient() (*Client, error) {
    config, err := rest.InClusterConfig()
    if err != nil {
        return nil, err
    }

    clientset, err := kubernetes.NewForConfig(config)
    if err != nil {
        return nil, err
    }

    return &Client{
        clientset: clientset,
        podCache:  make(map[string]*PodInfo),
    }, nil
}

func (c *Client) WatchPods(ctx context.Context) error {
    watcher, err := c.clientset.CoreV1().Pods("").Watch(ctx, metav1.ListOptions{})
    if err != nil {
        return err
    }

    go func() {
        defer watcher.Stop()
        for event := range watcher.ResultChan() {
            c.handlePodEvent(event)
        }
    }()

    return nil
}
```

## 5. Data Flow

### 5.1 Packet Capture to Metrics Pipeline

```
Packet → eBPF Program → BPF Maps → Userspace Agent → Metrics Store
   ↓         ↓            ↓             ↓              ↓
Network   Parse +      Flow Stats   Enrichment   Prometheus
Traffic   Classify     Storage      + Aggregation   Metrics
```

#### 5.1.1 Detailed Flow Stages

**Stage 1: Packet Processing (eBPF)**
1. Packet arrives at network interface
2. XDP program performs initial filtering and sampling
3. TC program extracts flow tuple and metadata
4. Flow statistics updated in BPF maps
5. Events generated for new flows or anomalies

**Stage 2: Data Collection (Userspace)**
1. Periodic polling of BPF maps (configurable interval)
2. Flow record extraction and parsing
3. Stale flow cleanup and memory management
4. Event processing from ring buffer

**Stage 3: Enrichment**
1. Pod information lookup from Kubernetes API
2. Service endpoint resolution
3. Network policy mapping
4. Custom label application

**Stage 4: Aggregation**
1. Flow-level metrics aggregation
2. Time-series data point generation
3. Statistical calculations (percentiles, rates)
4. Alerting rule evaluation

**Stage 5: Export**
1. Prometheus metrics formatting
2. HTTP endpoint exposure
3. Optional push gateway integration
4. Backup storage mechanisms

### 5.2 Enrichment Pipeline

#### 5.2.1 Pod Context Enrichment

```go
type EnrichmentEngine struct {
    k8sClient    *k8s.Client
    podCache     *cache.LRUCache
    serviceCache *cache.LRUCache
}

func (e *EnrichmentEngine) EnrichFlow(flow *FlowRecord) error {
    // Enrich source pod information
    if srcPod := e.lookupPodByIP(flow.SrcIP); srcPod != nil {
        flow.SrcNamespace = srcPod.Namespace
        flow.SrcPodName = srcPod.Name
        flow.SrcLabels = srcPod.Labels
        flow.SrcOwnerType = srcPod.OwnerType
        flow.SrcOwnerName = srcPod.OwnerName
    }

    // Enrich destination information
    if dstPod := e.lookupPodByIP(flow.DstIP); dstPod != nil {
        flow.DstNamespace = dstPod.Namespace
        flow.DstPodName = dstPod.Name
        flow.DstLabels = dstPod.Labels
    } else if service := e.lookupServiceByIP(flow.DstIP); service != nil {
        flow.DstServiceName = service.Name
        flow.DstServiceNamespace = service.Namespace
    }

    // Apply network policy context
    flow.PolicyVerdict = e.evaluateNetworkPolicy(flow)
    
    return nil
}
```

#### 5.2.2 Service Mesh Integration

```go
func (e *EnrichmentEngine) detectServiceMesh(flow *FlowRecord) {
    // Detect Istio sidecar traffic
    if flow.SrcPort == 15001 || flow.DstPort == 15001 {
        flow.ServiceMesh = "istio"
        flow.ComponentType = "envoy-proxy"
    }

    // Detect Linkerd proxy
    if flow.SrcPort >= 4143 && flow.SrcPort <= 4191 {
        flow.ServiceMesh = "linkerd"
        flow.ComponentType = "linkerd-proxy"
    }

    // Extract mTLS information
    if flow.Protocol == "TCP" && e.detectTLS(flow) {
        flow.Encrypted = true
        flow.TLSVersion = e.extractTLSVersion(flow)
    }
}
```

### 5.3 Export Mechanisms

#### 5.3.1 Prometheus Metrics

```go
var (
    networkBytesTotal = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "netmon_network_bytes_total",
            Help: "Total bytes transferred by network flow",
        },
        []string{
            "src_namespace", "src_pod", "src_owner_type", "src_owner_name",
            "dst_namespace", "dst_pod", "dst_service", "protocol", "direction",
        },
    )

    networkPacketsTotal = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "netmon_network_packets_total",
            Help: "Total packets transferred by network flow",
        },
        []string{
            "src_namespace", "src_pod", "src_owner_type", "src_owner_name",
            "dst_namespace", "dst_pod", "dst_service", "protocol", "direction",
        },
    )

    activeFlowsGauge = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Name: "netmon_active_flows",
            Help: "Number of active network flows",
        },
        []string{"protocol", "classification"},
    )

    flowDurationHistogram = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "netmon_flow_duration_seconds",
            Help: "Duration of network flows in seconds",
            Buckets: []float64{0.001, 0.01, 0.1, 1, 10, 60, 300, 3600},
        },
        []string{"protocol", "classification"},
    )
)

func (e *Exporter) ExportFlow(flow *FlowRecord) {
    labels := prometheus.Labels{
        "src_namespace":  flow.SrcNamespace,
        "src_pod":        flow.SrcPodName,
        "src_owner_type": flow.SrcOwnerType,
        "src_owner_name": flow.SrcOwnerName,
        "dst_namespace":  flow.DstNamespace,
        "dst_pod":        flow.DstPodName,
        "dst_service":    flow.DstServiceName,
        "protocol":       flow.Protocol,
        "direction":      "egress",
    }

    networkBytesTotal.With(labels).Add(float64(flow.Bytes))
    networkPacketsTotal.With(labels).Add(float64(flow.Packets))
    
    if flow.Closed {
        duration := float64(flow.LastSeen-flow.FirstSeen) / 1e9
        flowDurationHistogram.With(prometheus.Labels{
            "protocol":       flow.Protocol,
            "classification": flow.Classification,
        }).Observe(duration)
    }
}
```

## 6. Configuration Management

### 6.1 YAML Schema for Network Classification

#### 6.1.1 Main Configuration Schema

```yaml
# netmon-config.yaml
apiVersion: netmon.io/v1
kind: NetworkMonitorConfig
metadata:
  name: default-config
  namespace: netmon-system
spec:
  # Global settings
  global:
    samplingRate: 1.0          # 1.0 = 100% sampling
    flowTimeout: 300s          # Flow idle timeout
    exportInterval: 30s        # Metrics export interval
    bufferSize: 1048576       # Ring buffer size
    
  # eBPF program settings
  ebpf:
    programs:
      tc:
        enabled: true
        interfaces: ["eth0", "veth*"]
        attachMode: "ingress-egress"
      xdp:
        enabled: true
        interfaces: ["eth0"]
        mode: "native"  # native, generic, or offload
      socket:
        enabled: true
        cgroupPath: "/sys/fs/cgroup"
      tracepoint:
        enabled: false
        events: ["net_dev_queue", "net_dev_xmit"]
    
    maps:
      flowMap:
        maxEntries: 1048576
        type: "lru_hash"
      podCache:
        maxEntries: 100000
        type: "hash"
  
  # Classification rules
  classification:
    rules:
      - name: "cluster-internal"
        priority: 100
        match:
          srcNamespace: "*"
          dstNamespace: "*"
          protocol: "*"
        action:
          classify: "internal"
          sample: true
          
      - name: "ingress-traffic"
        priority: 200
        match:
          direction: "ingress"
          dstPorts: [80, 443, 8080, 8443]
        action:
          classify: "ingress"
          sample: true
          
      - name: "egress-external"
        priority: 300
        match:
          direction: "egress"
          dstCIDR: "!10.0.0.0/8,!172.16.0.0/12,!192.168.0.0/16"
        action:
          classify: "egress-external"
          sample: true
          
      - name: "database-traffic"
        priority: 400
        match:
          dstPorts: [3306, 5432, 27017, 6379]
          protocol: "TCP"
        action:
          classify: "database"
          sample: true
          alert: true
          
      - name: "service-mesh"
        priority: 500
        match:
          srcPorts: [15001, 15006]  # Istio ports
          protocol: "TCP"
        action:
          classify: "service-mesh"
          sample: false  # Reduce noise
  
  # Alerting configuration
  alerting:
    rules:
      - name: "high-error-rate"
        condition: "tcp_reset_rate > 0.1"
        severity: "warning"
        duration: "5m"
        
      - name: "suspicious-external-connections"
        condition: "external_connection_rate > 100"
        severity: "critical"
        duration: "1m"
  
  # Export configuration
  export:
    prometheus:
      enabled: true
      port: 8080
      path: "/metrics"
      labels:
        cluster: "production"
        region: "us-west-2"
    
    # Optional: Additional exporters
    exporters:
      - type: "influxdb"
        enabled: false
        config:
          url: "http://influxdb:8086"
          database: "netmon"
      
      - type: "elasticsearch"
        enabled: false
        config:
          urls: ["http://elasticsearch:9200"]
          index: "netmon-flows"
```

#### 6.1.2 Advanced Classification Rules

```yaml
# Advanced rule examples
classification:
  rules:
    # Kubernetes system traffic
    - name: "kube-system"
      priority: 50
      match:
        srcNamespace: ["kube-system", "kube-public", "kube-node-lease"]
      action:
        classify: "system"
        sample: false  # Reduce system noise
        
    # Application-specific rules
    - name: "microservice-communication"
      priority: 150
      match:
        srcLabels:
          app.kubernetes.io/part-of: "ecommerce"
        dstLabels:
          app.kubernetes.io/part-of: "ecommerce"
      action:
        classify: "microservice-internal"
        enrich: true
        
    # Security-focused rules
    - name: "crypto-mining-detection"
      priority: 1000
      match:
        dstPorts: [4444, 8333, 8332]  # Common mining ports
        protocol: "TCP"
      action:
        classify: "suspicious-crypto"
        alert: true
        block: false  # Monitoring only
        
    # Performance monitoring
    - name: "high-bandwidth-flows"
      priority: 800
      match:
        bytesPerSecond: "> 100MB"
      action:
        classify: "high-bandwidth"
        sample: true
        metrics:
          - "bandwidth_utilization"
          - "connection_duration"
```

### 6.2 Dynamic Reload Capabilities

#### 6.2.1 Configuration Watcher

```go
type ConfigManager struct {
    configPath     string
    currentConfig  *Config
    reloadChan     chan *Config
    watchers       []ConfigWatcher
    mutex          sync.RWMutex
}

func (cm *ConfigManager) WatchConfig(ctx context.Context) error {
    watcher, err := fsnotify.NewWatcher()
    if err != nil {
        return err
    }
    defer watcher.Close()

    if err := watcher.Add(cm.configPath); err != nil {
        return err
    }

    for {
        select {
        case event := <-watcher.Events:
            if event.Op&fsnotify.Write == fsnotify.Write {
                log.Info("Config file modified, reloading...")
                if err := cm.reloadConfig(); err != nil {
                    log.Error("Failed to reload config", "error", err)
                } else {
                    log.Info("Config reloaded successfully")
                }
            }
        case err := <-watcher.Errors:
            log.Error("Config watcher error", "error", err)
        case <-ctx.Done():
            return ctx.Err()
        }
    }
}

func (cm *ConfigManager) reloadConfig() error {
    cm.mutex.Lock()
    defer cm.mutex.Unlock()

    newConfig, err := cm.loadConfig()
    if err != nil {
        return err
    }

    // Validate new configuration
    if err := cm.validateConfig(newConfig); err != nil {
        return fmt.Errorf("invalid configuration: %w", err)
    }

    // Apply configuration changes
    changes := cm.diffConfig(cm.currentConfig, newConfig)
    for _, watcher := range cm.watchers {
        if err := watcher.OnConfigChange(changes); err != nil {
            log.Error("Watcher failed to apply changes", "error", err)
        }
    }

    cm.currentConfig = newConfig
    select {
    case cm.reloadChan <- newConfig:
    default:
    }

    return nil
}
```

#### 6.2.2 eBPF Map Updates

```go
func (em *eBPFManager) UpdateClassificationRules(rules []ClassificationRule) error {
    configMap := em.maps["config_map"]
    
    // Create new inner map for rules
    innerMap, err := ebpf.NewMap(&ebpf.MapSpec{
        Type:        ebpf.Array,
        KeySize:     4,
        ValueSize:   uint32(unsafe.Sizeof(ConfigEntry{})),
        MaxEntries:  uint32(len(rules)),
    })
    if err != nil {
        return err
    }

    // Populate new map with rules
    for i, rule := range rules {
        entry := ConfigEntry{
            MatchMask:  rule.MatchMask,
            MatchValue: rule.MatchValue,
            Action:     rule.Action,
            Priority:   rule.Priority,
        }
        if err := innerMap.Put(uint32(i), entry); err != nil {
            return err
        }
    }

    // Atomically replace the old map
    configIndex := uint32(0)
    if err := configMap.Put(configIndex, innerMap); err != nil {
        return err
    }

    log.Info("Classification rules updated", "count", len(rules))
    return nil
}
```

## 7. Performance Analysis

### 7.1 Expected Overhead

#### 7.1.1 CPU Overhead Analysis

**eBPF Program Overhead**
- TC programs: ~50-100 CPU cycles per packet
- XDP programs: ~20-30 CPU cycles per packet
- Socket programs: ~10-20 CPU cycles per socket operation
- Tracepoint programs: ~5-10 CPU cycles per trace event

**Total Expected CPU Impact**
- Light traffic (< 1K PPS): < 0.5% CPU overhead
- Moderate traffic (1K-10K PPS): 0.5-1.5% CPU overhead
- Heavy traffic (10K-100K PPS): 1.5-3% CPU overhead
- Extreme traffic (> 100K PPS): 3-5% CPU overhead

#### 7.1.2 Memory Overhead

**BPF Maps Memory Usage**
```
Flow Map (1M entries):     ~128 MB
Pod Cache (100K entries):  ~25 MB
Statistics (per-CPU):      ~1 MB per CPU
Ring Buffer:               ~1 MB
Configuration Maps:        ~10 MB
Total Estimated:           ~165 MB + (CPU_count * 1 MB)
```

**Userspace Agent Memory**
- Base agent: ~50 MB
- Kubernetes client cache: ~20 MB
- Flow processing buffers: ~30 MB
- Prometheus metrics: ~10 MB
- Total: ~110 MB

#### 7.1.3 Network Overhead

The solution introduces zero network overhead as all monitoring is passive:
- No additional network packets generated
- No modification of existing packets
- No impact on application network performance

### 7.2 Scalability Limits

#### 7.2.1 Flow Tracking Limits

**Maximum Concurrent Flows**
- Current design: 1M concurrent flows
- Memory required: ~128 MB
- Lookup performance: O(1) average, O(n) worst case
- Recommended maximum: 500K flows for consistent performance

**Flow Rate Limits**
- New flow creation: ~100K flows/second
- Flow updates: ~1M updates/second
- Flow expiration: ~50K flows/second

#### 7.2.2 Pod Scale Limits

**Kubernetes Object Limits**
- Maximum pods: 100K (cache size)
- Maximum nodes: 1K
- Maximum services: 10K
- Cache refresh rate: 30 seconds

#### 7.2.3 Node Resource Requirements

**Minimum Requirements**
- CPU: 100m (0.1 core)
- Memory: 256 MB
- Storage: 100 MB

**Recommended Requirements**
- CPU: 500m (0.5 core)
- Memory: 512 MB
- Storage: 1 GB

**High-Scale Requirements (>10K pods/node)**
- CPU: 1000m (1 core)
- Memory: 1 GB
- Storage: 2 GB

### 7.3 Benchmark Methodology

#### 7.3.1 Performance Testing Framework

```go
package benchmark

import (
    "testing"
    "time"
    "context"
)

func BenchmarkFlowProcessing(b *testing.B) {
    agent := setupTestAgent()
    ctx := context.Background()
    
    // Generate test flows
    flows := generateTestFlows(b.N)
    
    b.ResetTimer()
    start := time.Now()
    
    for i := 0; i < b.N; i++ {
        agent.ProcessFlow(ctx, flows[i])
    }
    
    elapsed := time.Since(start)
    b.Logf("Processed %d flows in %v (%.2f flows/sec)", 
           b.N, elapsed, float64(b.N)/elapsed.Seconds())
}

func BenchmarkBPFMapOperations(b *testing.B) {
    // Test BPF map lookup/update performance
    flowMap := loadFlowMap()
    keys := generateFlowKeys(b.N)
    values := generateFlowStats(b.N)
    
    b.Run("Lookup", func(b *testing.B) {
        for i := 0; i < b.N; i++ {
            flowMap.Lookup(keys[i%len(keys)])
        }
    })
    
    b.Run("Update", func(b *testing.B) {
        for i := 0; i < b.N; i++ {
            flowMap.Update(keys[i%len(keys)], values[i%len(values)])
        }
    })
}
```

#### 7.3.2 Load Testing Scenarios

**Scenario 1: Normal Web Application Load**
- 1K pods, 10K active connections
- 50K packets/second
- 80% HTTP/HTTPS, 20% database connections
- Expected overhead: < 1% CPU

**Scenario 2: Microservices Architecture**
- 5K pods, 50K active connections
- 200K packets/second
- High inter-service communication
- Expected overhead: < 2% CPU

**Scenario 3: Big Data Processing**
- 10K pods, 100K active connections
- 1M packets/second
- Large data transfers, long-lived connections
- Expected overhead: < 3% CPU

**Scenario 4: Gaming/Real-time Applications**
- 2K pods, 1M short-lived connections
- 2M packets/second
- High connection churn rate
- Expected overhead: < 4% CPU

## 8. Security Considerations

### 8.1 Required Privileges

#### 8.1.1 Linux Capabilities

The solution requires the following Linux capabilities:

**Mandatory Capabilities**
- `CAP_BPF`: Load and manage eBPF programs
- `CAP_NET_ADMIN`: Attach to network interfaces
- `CAP_SYS_ADMIN`: Access to certain kernel features (can be reduced with kernel 5.8+)

**Optional Capabilities (for enhanced features)**
- `CAP_PERFMON`: Access to performance monitoring features
- `CAP_SYS_PTRACE`: Process tracing for deep inspection

#### 8.1.2 Kubernetes RBAC

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: netmon
  namespace: netmon-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: netmon
rules:
- apiGroups: [""]
  resources: ["pods", "services", "nodes"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["apps"]
  resources: ["deployments", "replicasets", "daemonsets"]
  verbs: ["get", "list", "watch"]
- apiGroups: ["networking.k8s.io"]
  resources: ["networkpolicies"]
  verbs: ["get", "list", "watch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: netmon
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: netmon
subjects:
- kind: ServiceAccount
  name: netmon
  namespace: netmon-system
```

#### 8.1.3 Security Context

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: netmon
spec:
  template:
    spec:
      hostNetwork: true  # Required for network monitoring
      hostPID: false     # Not required
      hostIPC: false     # Not required
      containers:
      - name: netmon
        securityContext:
          privileged: false
          allowPrivilegeEscalation: true  # Required for eBPF
          readOnlyRootFilesystem: true
          runAsNonRoot: false  # eBPF requires root initially
          runAsUser: 0
          capabilities:
            add:
              - BPF
              - NET_ADMIN
              - SYS_ADMIN  # Can be removed with newer kernels
            drop:
              - ALL
        volumeMounts:
        - name: bpf-maps
          mountPath: /sys/fs/bpf
          mountPropagation: Bidirectional
        - name: proc
          mountPath: /host/proc
          readOnly: true
        - name: sys
          mountPath: /host/sys
          readOnly: true
```

### 8.2 Attack Surface Analysis

#### 8.2.1 Potential Attack Vectors

**1. eBPF Program Vulnerabilities**
- Risk: Malicious eBPF programs loaded by attacker
- Mitigation: 
  - eBPF verifier validation
  - Signature verification of programs
  - Restricted program loading

**2. BPF Map Data Corruption**
- Risk: Userspace corruption of kernel data
- Mitigation:
  - Read-only maps where possible
  - Input validation in userspace
  - Map access auditing

**3. Privilege Escalation**
- Risk: Container breakout via excessive privileges
- Mitigation:
  - Minimal required capabilities
  - SELinux/AppArmor profiles
  - Regular security audits

**4. Information Disclosure**
- Risk: Sensitive network data exposure
- Mitigation:
  - Data anonymization options
  - Access control on metrics
  - Encryption of stored data

#### 8.2.2 Defensive Measures

```go
// Input validation example
func validateFlowRecord(record *FlowRecord) error {
    // Validate IP addresses
    if record.SrcIP == 0 || record.DstIP == 0 {
        return errors.New("invalid IP addresses")
    }
    
    // Validate port ranges
    if record.SrcPort > 65535 || record.DstPort > 65535 {
        return errors.New("invalid port numbers")
    }
    
    // Validate protocol
    if record.Protocol != "TCP" && record.Protocol != "UDP" && record.Protocol != "ICMP" {
        return errors.New("unsupported protocol")
    }
    
    // Validate counters
    if record.Packets == 0 && record.Bytes > 0 {
        return errors.New("inconsistent packet/byte counters")
    }
    
    return nil
}

// Rate limiting for API endpoints
type RateLimiter struct {
    requests map[string]*rate.Limiter
    mutex    sync.RWMutex
}

func (rl *RateLimiter) Allow(clientID string) bool {
    rl.mutex.RLock()
    limiter, exists := rl.requests[clientID]
    if !exists {
        rl.mutex.RUnlock()
        rl.mutex.Lock()
        limiter = rate.NewLimiter(rate.Limit(10), 100) // 10 RPS, burst 100
        rl.requests[clientID] = limiter
        rl.mutex.Unlock()
        return limiter.Allow()
    }
    rl.mutex.RUnlock()
    return limiter.Allow()
}
```

### 8.3 Compliance and Auditing

#### 8.3.1 Audit Logging

```go
type AuditLogger struct {
    logger *logrus.Logger
    buffer *bytes.Buffer
}

func (al *AuditLogger) LogeBPFAction(action string, program string, result string) {
    al.logger.WithFields(logrus.Fields{
        "timestamp": time.Now().UTC(),
        "action":    action,
        "program":   program,
        "result":    result,
        "component": "ebpf-manager",
    }).Info("eBPF action performed")
}

func (al *AuditLogger) LogDataAccess(user string, resource string, action string) {
    al.logger.WithFields(logrus.Fields{
        "timestamp": time.Now().UTC(),
        "user":      user,
        "resource":  resource,
        "action":    action,
        "component": "api-server",
    }).Info("Data access performed")
}
```

#### 8.3.2 Compliance Features

**GDPR Compliance**
- Data anonymization options
- Data retention policies
- Right to erasure implementation
- Data processing transparency

**SOC2 Compliance**
- Access logging and monitoring
- Data encryption at rest and in transit
- Incident response procedures
- Regular security assessments

## 9. Deployment Strategy

### 9.1 DaemonSet Configuration

#### 9.1.1 Complete DaemonSet Specification

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: netmon
  namespace: netmon-system
  labels:
    app: netmon
    version: v1.0.0
spec:
  selector:
    matchLabels:
      app: netmon
  template:
    metadata:
      labels:
        app: netmon
        version: v1.0.0
      annotations:
        prometheus.io/scrape: "true"
        prometheus.io/port: "8080"
        prometheus.io/path: "/metrics"
    spec:
      serviceAccountName: netmon
      hostNetwork: true
      dnsPolicy: ClusterFirstWithHostNet
      tolerations:
      - key: node-role.kubernetes.io/master
        effect: NoSchedule
      - key: node-role.kubernetes.io/control-plane
        effect: NoSchedule
      - operator: Exists
        effect: NoExecute
      - operator: Exists
        effect: NoSchedule
      priorityClassName: system-node-critical
      containers:
      - name: netmon
        image: netmon:v1.0.0
        imagePullPolicy: IfNotPresent
        args:
        - --config=/etc/netmon/config.yaml
        - --log-level=info
        - --metrics-port=8080
        ports:
        - containerPort: 8080
          name: metrics
          protocol: TCP
        env:
        - name: NODE_NAME
          valueFrom:
            fieldRef:
              fieldPath: spec.nodeName
        - name: POD_NAME
          valueFrom:
            fieldRef:
              fieldPath: metadata.name
        - name: POD_NAMESPACE
          valueFrom:
            fieldRef:
              fieldPath: metadata.namespace
        securityContext:
          privileged: false
          allowPrivilegeEscalation: true
          readOnlyRootFilesystem: true
          runAsUser: 0
          capabilities:
            add:
            - BPF
            - NET_ADMIN
            - SYS_ADMIN
            drop:
            - ALL
        resources:
          requests:
            cpu: 100m
            memory: 256Mi
          limits:
            cpu: 500m
            memory: 512Mi
        livenessProbe:
          httpGet:
            path: /healthz
            port: 8080
          initialDelaySeconds: 30
          periodSeconds: 10
        readinessProbe:
          httpGet:
            path: /readyz
            port: 8080
          initialDelaySeconds: 5
          periodSeconds: 5
        volumeMounts:
        - name: config
          mountPath: /etc/netmon
          readOnly: true
        - name: bpf-maps
          mountPath: /sys/fs/bpf
          mountPropagation: Bidirectional
        - name: proc
          mountPath: /host/proc
          readOnly: true
        - name: sys
          mountPath: /host/sys
          readOnly: true
        - name: tmp
          mountPath: /tmp
      volumes:
      - name: config
        configMap:
          name: netmon-config
      - name: bpf-maps
        hostPath:
          path: /sys/fs/bpf
          type: Directory
      - name: proc
        hostPath:
          path: /proc
          type: Directory
      - name: sys
        hostPath:
          path: /sys
          type: Directory
      - name: tmp
        emptyDir: {}
  updateStrategy:
    type: RollingUpdate
    rollingUpdate:
      maxUnavailable: 10%
```

### 9.2 Resource Requirements

#### 9.2.1 Node Resource Calculation

```go
// Resource calculator based on cluster characteristics
type ResourceCalculator struct {
    podsPerNode     int
    trafficRate     int // packets per second
    enabledFeatures []string
}

func (rc *ResourceCalculator) CalculateResources() ResourceRequirements {
    baseCPU := 100 // 100m base
    baseMemory := 256 // 256MB base
    
    // Scale CPU based on traffic
    cpuScaling := rc.trafficRate / 1000 * 50 // 50m per 1K PPS
    
    // Scale memory based on pods
    memoryScaling := rc.podsPerNode / 100 * 64 // 64MB per 100 pods
    
    // Feature-based adjustments
    for _, feature := range rc.enabledFeatures {
        switch feature {
        case "xdp":
            cpuScaling += 100
        case "tracepoint":
            cpuScaling += 50
            memoryScaling += 32
        case "detailed-metrics":
            memoryScaling += 128
        }
    }
    
    return ResourceRequirements{
        CPURequest:    baseCPU,
        CPULimit:      baseCPU + cpuScaling,
        MemoryRequest: baseMemory,
        MemoryLimit:   baseMemory + memoryScaling,
    }
}
```

#### 9.2.2 Storage Requirements

**Persistent Storage Needs**
- Configuration files: ~10 MB
- eBPF programs: ~5 MB
- Log files (optional): ~100 MB/day
- Temporary files: ~50 MB

**BPF Filesystem**
- Mount point: `/sys/fs/bpf`
- Required space: ~200 MB
- Persistence: Host-mounted for program sharing

### 9.3 Upgrade Procedures

#### 9.3.1 Rolling Update Strategy

```yaml
# Upgrade configuration
updateStrategy:
  type: RollingUpdate
  rollingUpdate:
    maxUnavailable: 1  # One node at a time
    maxSurge: 0        # No surge for DaemonSet
```

#### 9.3.2 Blue-Green Deployment for eBPF Programs

```go
type ProgramManager struct {
    activePrograms map[string]*ebpf.Program
    stagePrograms  map[string]*ebpf.Program
    links          []link.Link
}

func (pm *ProgramManager) UpgradePrograms(newPrograms map[string][]byte) error {
    // Load new programs
    stagePrograms := make(map[string]*ebpf.Program)
    for name, bytecode := range newPrograms {
        prog, err := ebpf.NewProgramFromReader(bytes.NewReader(bytecode))
        if err != nil {
            return fmt.Errorf("failed to load program %s: %w", name, err)
        }
        stagePrograms[name] = prog
    }
    
    // Validate new programs
    for name, prog := range stagePrograms {
        if err := pm.validateProgram(prog); err != nil {
            pm.cleanupPrograms(stagePrograms)
            return fmt.Errorf("program %s validation failed: %w", name, err)
        }
    }
    
    // Atomically replace programs
    oldPrograms := pm.activePrograms
    pm.activePrograms = stagePrograms
    
    // Update attachments
    if err := pm.reattachPrograms(); err != nil {
        pm.activePrograms = oldPrograms
        pm.cleanupPrograms(stagePrograms)
        return err
    }
    
    // Cleanup old programs
    pm.cleanupPrograms(oldPrograms)
    
    log.Info("Programs upgraded successfully", "count", len(stagePrograms))
    return nil
}
```

#### 9.3.3 Configuration Migration

```go
type ConfigMigrator struct {
    migrations []MigrationFunc
}

type MigrationFunc func(*Config) error

func (cm *ConfigMigrator) Migrate(config *Config, fromVersion, toVersion string) error {
    log.Info("Migrating configuration", "from", fromVersion, "to", toVersion)
    
    for _, migration := range cm.migrations {
        if err := migration(config); err != nil {
            return fmt.Errorf("migration failed: %w", err)
        }
    }
    
    config.Version = toVersion
    return nil
}

// Example migration function
func migrateV1toV2(config *Config) error {
    // Add new fields with defaults
    if config.Global == nil {
        config.Global = &GlobalConfig{
            SamplingRate:   1.0,
            FlowTimeout:    300,
            ExportInterval: 30,
        }
    }
    
    // Rename old fields
    if config.LegacyBufferSize != 0 {
        config.EBPF.Maps.FlowMap.MaxEntries = config.LegacyBufferSize
        config.LegacyBufferSize = 0
    }
    
    return nil
}
```

## 10. Monitoring and Operations

### 10.1 Self-Diagnostics

#### 10.1.1 Health Check System

```go
type HealthChecker struct {
    checks map[string]HealthCheckFunc
    mutex  sync.RWMutex
}

type HealthCheckFunc func(ctx context.Context) error

func (hc *HealthChecker) RegisterCheck(name string, check HealthCheckFunc) {
    hc.mutex.Lock()
    defer hc.mutex.Unlock()
    hc.checks[name] = check
}

func (hc *HealthChecker) RunChecks(ctx context.Context) map[string]error {
    hc.mutex.RLock()
    defer hc.mutex.RUnlock()
    
    results := make(map[string]error)
    for name, check := range hc.checks {
        results[name] = check(ctx)
    }
    return results
}

// Individual health checks
func (agent *Agent) checkeBPFPrograms(ctx context.Context) error {
    for name, program := range agent.ebpfManager.programs {
        if program == nil {
            return fmt.Errorf("program %s is not loaded", name)
        }
        
        // Check program statistics
        if stats, err := program.Info(); err != nil {
            return fmt.Errorf("failed to get stats for %s: %w", name, err)
        } else if stats == nil {
            return fmt.Errorf("no stats available for %s", name)
        }
    }
    return nil
}

func (agent *Agent) checkKubernetesAPI(ctx context.Context) error {
    // Test API connectivity
    _, err := agent.k8sClient.CoreV1().Nodes().List(ctx, metav1.ListOptions{Limit: 1})
    return err
}

func (agent *Agent) checkMapHealth(ctx context.Context) error {
    flowMap := agent.ebpfManager.maps["flow_map"]
    
    // Check map size
    iter := flowMap.Iterate()
    count := 0
    for iter.Next(nil, nil) {
        count++
        if count > 1000000 { // Prevent long iterations
            break
        }
    }
    
    if count > 900000 { // 90% of max capacity
        return fmt.Errorf("flow map near capacity: %d entries", count)
    }
    
    return nil
}
```

#### 10.1.2 Internal Metrics

```go
var (
    // eBPF program metrics
    programLoadTime = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "netmon_program_load_duration_seconds",
            Help: "Time spent loading eBPF programs",
        },
        []string{"program_name"},
    )
    
    programErrors = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "netmon_program_errors_total",
            Help: "Total eBPF program errors",
        },
        []string{"program_name", "error_type"},
    )
    
    // Map metrics
    mapSize = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Name: "netmon_map_entries",
            Help: "Current number of entries in BPF maps",
        },
        []string{"map_name"},
    )
    
    mapOperations = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "netmon_map_operations_total",
            Help: "Total BPF map operations",
        },
        []string{"map_name", "operation"},
    )
    
    // Processing metrics
    flowsProcessed = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "netmon_flows_processed_total",
            Help: "Total flows processed",
        },
        []string{"status"},
    )
    
    processingLatency = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Name: "netmon_processing_latency_seconds",
            Help: "Flow processing latency",
            Buckets: []float64{0.0001, 0.001, 0.01, 0.1, 1.0},
        },
        []string{"stage"},
    )
)
```

### 10.2 Troubleshooting Guide

#### 10.2.1 Common Issues and Solutions

**Issue: eBPF Program Load Failure**
```bash
# Check kernel version and features
uname -r
cat /proc/version

# Check eBPF support
ls /sys/fs/bpf
cat /proc/sys/net/core/bpf_jit_enable

# Check program verification logs
dmesg | grep -i bpf

# Troubleshooting commands
bpftool prog list
bpftool map list
```

**Issue: High Memory Usage**
```go
func (agent *Agent) diagnoseBPFMemory() {
    // Check map sizes
    for name, bpfMap := range agent.ebpfManager.maps {
        info, err := bpfMap.Info()
        if err != nil {
            log.Error("Failed to get map info", "map", name, "error", err)
            continue
        }
        
        log.Info("Map statistics",
            "name", name,
            "type", info.Type,
            "key_size", info.KeySize,
            "value_size", info.ValueSize,
            "max_entries", info.MaxEntries,
        )
    }
    
    // Memory usage calculation
    totalMemory := 0
    for _, info := range agent.getMapInfos() {
        entrySize := info.KeySize + info.ValueSize
        totalMemory += int(info.MaxEntries * entrySize)
    }
    
    log.Info("Total BPF map memory", "bytes", totalMemory, "mb", totalMemory/1024/1024)
}
```

**Issue: Missing Network Traffic**
```bash
# Check interface attachment
ip link show
tc filter show dev eth0 ingress
tc filter show dev eth0 egress

# Check XDP attachment
ip link show dev eth0
# Look for "xdpgeneric" or "xdpdrv" in output

# Check program statistics
bpftool prog show
bpftool prog dump xlated id <prog_id>
```

#### 10.2.2 Debug Mode Configuration

```yaml
# Debug configuration
debug:
  enabled: true
  logLevel: "debug"
  enableProfiling: true
  profilingPort: 6060
  dumpMaps: true
  dumpInterval: 300s
  verboseMetrics: true
```

```go
func (agent *Agent) enableDebugMode() {
    if agent.config.Debug.EnableProfiling {
        go func() {
            log.Info("Starting pprof server", "port", agent.config.Debug.ProfilingPort)
            http.ListenAndServe(fmt.Sprintf(":%d", agent.config.Debug.ProfilingPort), nil)
        }()
    }
    
    if agent.config.Debug.DumpMaps {
        go agent.mapDumper(time.Duration(agent.config.Debug.DumpInterval) * time.Second)
    }
}

func (agent *Agent) mapDumper(interval time.Duration) {
    ticker := time.NewTicker(interval)
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            agent.dumpMapContents()
        case <-agent.stopChan:
            return
        }
    }
}
```

#### 10.2.3 Log Analysis Tools

```bash
#!/bin/bash
# netmon-logs.sh - Log analysis script

# Extract eBPF related errors
kubectl logs -n netmon-system -l app=netmon | grep -i "ebpf\|bpf" | grep -i error

# Flow processing statistics
kubectl logs -n netmon-system -l app=netmon | grep "flows_processed" | tail -100

# Memory usage trends
kubectl logs -n netmon-system -l app=netmon | grep "memory_usage" | \
    awk '{print $1, $NF}' | sort

# Performance bottlenecks
kubectl logs -n netmon-system -l app=netmon | grep "processing_latency" | \
    awk '$NF > 0.1 {print}' # Find latencies > 100ms
```

## 11. Pros and Cons

### 11.1 Advantages

#### 11.1.1 Performance Benefits
- **Ultra-low overhead**: eBPF programs run in kernel space with minimal CPU impact
- **Zero packet copies**: Direct access to packet data without copying to userspace
- **Lockless data structures**: Per-CPU maps eliminate lock contention
- **Hardware acceleration**: XDP can leverage NIC offloading capabilities
- **Efficient aggregation**: In-kernel data processing reduces context switches

#### 11.1.2 Observability Benefits
- **Real-time monitoring**: Sub-millisecond packet processing and event generation
- **Rich context**: Integration with Kubernetes API provides comprehensive metadata
- **Flexible classification**: Programmable traffic categorization and filtering
- **Comprehensive coverage**: Monitor all network layers from L2 to L7
- **Historical analysis**: Long-term flow storage for trend analysis

#### 11.1.3 Operational Benefits
- **Auto-discovery**: Automatic detection of pods, services, and network topology
- **Dynamic configuration**: Hot-reload of monitoring rules without restart
- **Cloud-native integration**: Native Kubernetes deployment and management
- **Scalable architecture**: Horizontal scaling across cluster nodes
- **Vendor agnostic**: Works with any CNI plugin and Kubernetes distribution

### 11.2 Disadvantages

#### 11.2.1 Technical Limitations
- **Kernel dependency**: Requires Linux kernel 4.18+ for full feature support
- **Complexity**: eBPF programming requires specialized knowledge and skills
- **Debugging challenges**: Limited debugging tools for eBPF programs
- **Memory constraints**: BPF maps have size limitations that may affect large deployments
- **Verification overhead**: eBPF verifier may reject complex programs

#### 11.2.2 Operational Challenges
- **Privileged access**: Requires elevated privileges that may violate security policies
- **Kernel compatibility**: New kernel versions may break existing programs
- **Limited error handling**: eBPF programs cannot use standard error handling patterns
- **Resource competition**: May compete with other eBPF programs for resources
- **Learning curve**: Operations teams need eBPF expertise for troubleshooting

#### 11.2.3 Deployment Considerations
- **Security review**: Extended security assessment required for privileged containers
- **Compliance impact**: May require additional compliance validation
- **Node resource usage**: Additional CPU and memory overhead on worker nodes
- **Upgrade complexity**: eBPF program updates require careful coordination
- **Monitoring overhead**: Self-monitoring adds additional resource consumption

### 11.3 Risk Assessment

#### 11.3.1 Technical Risks
- **Kernel panic**: Poorly written eBPF programs could potentially crash nodes
- **Performance regression**: Inefficient programs may impact network performance
- **Memory leaks**: Map memory not properly managed could cause resource exhaustion
- **Data corruption**: Race conditions in map access could corrupt monitoring data
- **Program conflicts**: Multiple eBPF programs may interfere with each other

#### 11.3.2 Mitigation Strategies
- **Comprehensive testing**: Extensive testing in staging environments
- **Gradual rollout**: Phased deployment starting with non-critical workloads
- **Monitoring safeguards**: Automatic program unloading on resource exhaustion
- **Backup strategies**: Fallback to alternative monitoring when eBPF fails
- **Expert consultation**: Engage eBPF experts for code review and optimization

## 12. Sample Implementation Code Snippets

### 12.1 Core eBPF Program

```c
// tc_monitor.c - Main traffic control monitoring program
#include <linux/bpf.h>
#include <linux/if_ether.h>
#include <linux/ip.h>
#include <linux/tcp.h>
#include <linux/udp.h>
#include <linux/in.h>
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_endian.h>

// Map definitions
struct {
    __uint(type, BPF_MAP_TYPE_LRU_HASH);
    __uint(max_entries, 1048576);
    __type(key, struct flow_key);
    __type(value, struct flow_stats);
} flow_map SEC(".maps");

struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 100000);
    __type(key, __u32);
    __type(value, struct pod_info);
} pod_cache SEC(".maps");

struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 256 * 1024);
} events SEC(".maps");

// Helper function to parse IPv4 header
static __always_inline int parse_ipv4(void *data, void *data_end,
                                      struct flow_key *key) {
    struct iphdr *iph = data;
    
    if ((void *)(iph + 1) > data_end)
        return -1;
    
    key->src_ip = iph->saddr;
    key->dst_ip = iph->daddr;
    key->protocol = iph->protocol;
    
    void *next_header = (void *)(iph + 1);
    
    switch (iph->protocol) {
    case IPPROTO_TCP: {
        struct tcphdr *tcph = next_header;
        if ((void *)(tcph + 1) > data_end)
            return -1;
        key->src_port = bpf_ntohs(tcph->source);
        key->dst_port = bpf_ntohs(tcph->dest);
        break;
    }
    case IPPROTO_UDP: {
        struct udphdr *udph = next_header;
        if ((void *)(udph + 1) > data_end)
            return -1;
        key->src_port = bpf_ntohs(udph->source);
        key->dst_port = bpf_ntohs(udph->dest);
        break;
    }
    default:
        key->src_port = 0;
        key->dst_port = 0;
    }
    
    return 0;
}

SEC("tc")
int tc_monitor(struct __sk_buff *skb) {
    void *data = (void *)(long)skb->data;
    void *data_end = (void *)(long)skb->data_end;
    struct ethhdr *eth = data;
    
    // Parse Ethernet header
    if ((void *)(eth + 1) > data_end)
        return TC_ACT_OK;
    
    if (eth->h_proto != bpf_htons(ETH_P_IP))
        return TC_ACT_OK;
    
    // Parse flow key
    struct flow_key key = {};
    if (parse_ipv4((void *)(eth + 1), data_end, &key) < 0)
        return TC_ACT_OK;
    
    // Lookup existing flow
    struct flow_stats *stats = bpf_map_lookup_elem(&flow_map, &key);
    if (stats) {
        // Update existing flow
        __sync_fetch_and_add(&stats->packets, 1);
        __sync_fetch_and_add(&stats->bytes, skb->len);
        stats->last_seen = bpf_ktime_get_ns();
    } else {
        // Create new flow
        struct flow_stats new_stats = {
            .packets = 1,
            .bytes = skb->len,
            .first_seen = bpf_ktime_get_ns(),
            .last_seen = bpf_ktime_get_ns(),
            .src_pod_id = 0, // To be enriched in userspace
            .dst_pod_id = 0,
            .classification = 0,
            .flags = 0,
        };
        
        bpf_map_update_elem(&flow_map, &key, &new_stats, BPF_ANY);
        
        // Generate new flow event
        struct flow_event *event = bpf_ringbuf_reserve(&events, sizeof(*event), 0);
        if (event) {
            event->flow_key = key;
            event->timestamp = new_stats.first_seen;
            event->event_type = FLOW_NEW;
            bpf_ringbuf_submit(event, 0);
        }
    }
    
    return TC_ACT_OK;
}

char _license[] SEC("license") = "GPL";
```

### 12.2 Go Userspace Agent

```go
// pkg/agent/agent.go
package agent

import (
    "context"
    "fmt"
    "time"

    "github.com/cilium/ebpf"
    "github.com/cilium/ebpf/link"
    "github.com/prometheus/client_golang/prometheus"
    "k8s.io/client-go/kubernetes"
)

type Agent struct {
    config        *Config
    k8sClient     kubernetes.Interface
    ebpfManager   *EBPFManager
    enricher      *Enricher
    exporter      *PrometheusExporter
    stopChan      chan struct{}
}

func NewAgent(config *Config) (*Agent, error) {
    // Initialize Kubernetes client
    k8sClient, err := NewKubernetesClient(config.Kubernetes)
    if err != nil {
        return nil, fmt.Errorf("failed to create K8s client: %w", err)
    }

    // Initialize eBPF manager
    ebpfManager, err := NewEBPFManager(config.EBPF)
    if err != nil {
        return nil, fmt.Errorf("failed to create eBPF manager: %w", err)
    }

    // Initialize enrichment engine
    enricher := NewEnricher(k8sClient)

    // Initialize Prometheus exporter
    exporter := NewPrometheusExporter(config.Export.Prometheus)

    return &Agent{
        config:      config,
        k8sClient:   k8sClient,
        ebpfManager: ebpfManager,
        enricher:    enricher,
        exporter:    exporter,
        stopChan:    make(chan struct{}),
    }, nil
}

func (a *Agent) Start(ctx context.Context) error {
    log.Info("Starting netmon agent")

    // Load and attach eBPF programs
    if err := a.ebpfManager.LoadPrograms(ctx); err != nil {
        return fmt.Errorf("failed to load eBPF programs: %w", err)
    }

    if err := a.ebpfManager.AttachPrograms(); err != nil {
        return fmt.Errorf("failed to attach eBPF programs: %w", err)
    }

    // Start Kubernetes watcher
    go a.enricher.Start(ctx)

    // Start flow processing
    go a.processFlows(ctx)

    // Start event processing
    go a.processEvents(ctx)

    // Start metrics server
    go a.exporter.Start(ctx)

    log.Info("Agent started successfully")
    return nil
}

func (a *Agent) processFlows(ctx context.Context) {
    ticker := time.NewTicker(time.Duration(a.config.Global.ExportInterval) * time.Second)
    defer ticker.Stop()

    for {
        select {
        case <-ticker.C:
            if err := a.collectAndExportFlows(); err != nil {
                log.Error("Failed to collect flows", "error", err)
            }
        case <-ctx.Done():
            return
        }
    }
}

func (a *Agent) collectAndExportFlows() error {
    flowMap := a.ebpfManager.maps["flow_map"]
    var key FlowKey
    var stats FlowStats

    iter := flowMap.Iterate()
    count := 0

    for iter.Next(&key, &stats) {
        // Create flow record
        flow := &FlowRecord{
            FlowKey:   key,
            FlowStats: stats,
        }

        // Enrich with Kubernetes context
        if err := a.enricher.EnrichFlow(flow); err != nil {
            log.Debug("Failed to enrich flow", "error", err)
        }

        // Export to Prometheus
        a.exporter.ExportFlow(flow)

        count++
        
        // Check for stale flows
        if time.Since(time.Unix(0, int64(stats.LastSeen))) > 
           time.Duration(a.config.Global.FlowTimeout)*time.Second {
            flowMap.Delete(&key)
        }
    }

    if err := iter.Err(); err != nil {
        return fmt.Errorf("flow iteration error: %w", err)
    }

    log.Debug("Processed flows", "count", count)
    return nil
}

func (a *Agent) processEvents(ctx context.Context) {
    eventReader, err := a.ebpfManager.maps["events"].NewReader()
    if err != nil {
        log.Error("Failed to create event reader", "error", err)
        return
    }
    defer eventReader.Close()

    for {
        select {
        case <-ctx.Done():
            return
        default:
            record, err := eventReader.Read()
            if err != nil {
                if !errors.Is(err, syscall.ENODATA) {
                    log.Error("Failed to read event", "error", err)
                }
                time.Sleep(10 * time.Millisecond)
                continue
            }

            var event FlowEvent
            if err := binary.Read(bytes.NewReader(record.RawSample), 
                                binary.LittleEndian, &event); err != nil {
                log.Error("Failed to parse event", "error", err)
                continue
            }

            a.handleFlowEvent(&event)
        }
    }
}

func (a *Agent) handleFlowEvent(event *FlowEvent) {
    switch event.EventType {
    case FlowNew:
        log.Debug("New flow detected", 
            "src", fmt.Sprintf("%s:%d", intToIP(event.FlowKey.SrcIP), event.FlowKey.SrcPort),
            "dst", fmt.Sprintf("%s:%d", intToIP(event.FlowKey.DstIP), event.FlowKey.DstPort),
            "protocol", event.FlowKey.Protocol)
        
        // Increment new flow counter
        a.exporter.newFlowsTotal.With(prometheus.Labels{
            "protocol": protocolToString(event.FlowKey.Protocol),
        }).Inc()

    case FlowClosed:
        log.Debug("Flow closed", 
            "src", fmt.Sprintf("%s:%d", intToIP(event.FlowKey.SrcIP), event.FlowKey.SrcPort),
            "dst", fmt.Sprintf("%s:%d", intToIP(event.FlowKey.DstIP), event.FlowKey.DstPort))
    }
}

func (a *Agent) Stop() {
    log.Info("Stopping netmon agent")
    close(a.stopChan)

    // Cleanup eBPF programs
    if err := a.ebpfManager.Cleanup(); err != nil {
        log.Error("Failed to cleanup eBPF programs", "error", err)
    }

    log.Info("Agent stopped")
}
```

### 12.3 Kubernetes Integration

```go
// pkg/enricher/enricher.go
package enricher

import (
    "context"
    "fmt"
    "net"
    "sync"
    "time"

    corev1 "k8s.io/api/core/v1"
    metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
    "k8s.io/client-go/informers"
    "k8s.io/client-go/kubernetes"
    "k8s.io/client-go/tools/cache"
)

type Enricher struct {
    k8sClient     kubernetes.Interface
    podCache      map[string]*PodInfo
    serviceCache  map[string]*ServiceInfo
    mutex         sync.RWMutex
    stopCh        chan struct{}
}

type PodInfo struct {
    Name        string
    Namespace   string
    Labels      map[string]string
    Annotations map[string]string
    NodeName    string
    OwnerType   string
    OwnerName   string
    IP          string
}

func NewEnricher(client kubernetes.Interface) *Enricher {
    return &Enricher{
        k8sClient:    client,
        podCache:     make(map[string]*PodInfo),
        serviceCache: make(map[string]*ServiceInfo),
        stopCh:       make(chan struct{}),
    }
}

func (e *Enricher) Start(ctx context.Context) error {
    factory := informers.NewSharedInformerFactory(e.k8sClient, 30*time.Second)
    
    // Pod informer
    podInformer := factory.Core().V1().Pods().Informer()
    podInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
        AddFunc:    e.onPodAdd,
        UpdateFunc: e.onPodUpdate,
        DeleteFunc: e.onPodDelete,
    })

    // Service informer
    serviceInformer := factory.Core().V1().Services().Informer()
    serviceInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
        AddFunc:    e.onServiceAdd,
        UpdateFunc: e.onServiceUpdate,
        DeleteFunc: e.onServiceDelete,
    })

    // Start informers
    factory.Start(ctx.Done())
    
    // Wait for caches to sync
    if !cache.WaitForCacheSync(ctx.Done(), podInformer.HasSynced, serviceInformer.HasSynced) {
        return fmt.Errorf("failed to sync caches")
    }

    log.Info("Kubernetes informers started and synced")
    return nil
}

func (e *Enricher) onPodAdd(obj interface{}) {
    pod := obj.(*corev1.Pod)
    e.updatePodCache(pod)
}

func (e *Enricher) onPodUpdate(oldObj, newObj interface{}) {
    pod := newObj.(*corev1.Pod)
    e.updatePodCache(pod)
}

func (e *Enricher) onPodDelete(obj interface{}) {
    pod := obj.(*corev1.Pod)
    e.mutex.Lock()
    defer e.mutex.Unlock()
    delete(e.podCache, pod.Status.PodIP)
}

func (e *Enricher) updatePodCache(pod *corev1.Pod) {
    if pod.Status.PodIP == "" {
        return
    }

    podInfo := &PodInfo{
        Name:        pod.Name,
        Namespace:   pod.Namespace,
        Labels:      pod.Labels,
        Annotations: pod.Annotations,
        NodeName:    pod.Spec.NodeName,
        IP:          pod.Status.PodIP,
    }

    // Extract owner information
    if len(pod.OwnerReferences) > 0 {
        owner := pod.OwnerReferences[0]
        podInfo.OwnerType = owner.Kind
        podInfo.OwnerName = owner.Name
    }

    e.mutex.Lock()
    e.podCache[pod.Status.PodIP] = podInfo
    e.mutex.Unlock()

    log.Debug("Pod cache updated", "pod", pod.Name, "ip", pod.Status.PodIP)
}

func (e *Enricher) EnrichFlow(flow *FlowRecord) error {
    e.mutex.RLock()
    defer e.mutex.RUnlock()

    // Enrich source
    if srcPod, exists := e.podCache[intToIP(flow.SrcIP).String()]; exists {
        flow.SrcNamespace = srcPod.Namespace
        flow.SrcPodName = srcPod.Name
        flow.SrcLabels = srcPod.Labels
        flow.SrcOwnerType = srcPod.OwnerType
        flow.SrcOwnerName = srcPod.OwnerName
        flow.SrcNodeName = srcPod.NodeName
    }

    // Enrich destination
    if dstPod, exists := e.podCache[intToIP(flow.DstIP).String()]; exists {
        flow.DstNamespace = dstPod.Namespace
        flow.DstPodName = dstPod.Name
        flow.DstLabels = dstPod.Labels
        flow.DstOwnerType = dstPod.OwnerType
        flow.DstOwnerName = dstPod.OwnerName
        flow.DstNodeName = dstPod.NodeName
    } else if service := e.lookupServiceByIP(intToIP(flow.DstIP)); service != nil {
        flow.DstServiceName = service.Name
        flow.DstServiceNamespace = service.Namespace
    }

    // Apply classification rules
    flow.Classification = e.classifyFlow(flow)

    return nil
}

func (e *Enricher) classifyFlow(flow *FlowRecord) string {
    // Internal traffic
    if flow.SrcNamespace != "" && flow.DstNamespace != "" {
        if flow.SrcNamespace == flow.DstNamespace {
            return "intra-namespace"
        }
        return "inter-namespace"
    }

    // Ingress traffic
    if flow.SrcNamespace == "" && flow.DstNamespace != "" {
        return "ingress"
    }

    // Egress traffic
    if flow.SrcNamespace != "" && flow.DstNamespace == "" {
        if e.isPrivateIP(intToIP(flow.DstIP)) {
            return "egress-internal"
        }
        return "egress-external"
    }

    return "unknown"
}

func (e *Enricher) isPrivateIP(ip net.IP) bool {
    private := []string{
        "10.0.0.0/8",
        "172.16.0.0/12", 
        "192.168.0.0/16",
    }

    for _, cidr := range private {
        _, subnet, _ := net.ParseCIDR(cidr)
        if subnet.Contains(ip) {
            return true
        }
    }
    return false
}
```

### 12.4 Configuration Management

```go
// pkg/config/config.go
package config

import (
    "fmt"
    "os"
    "time"

    "gopkg.in/yaml.v3"
)

type Config struct {
    APIVersion string        `yaml:"apiVersion"`
    Kind       string        `yaml:"kind"`
    Metadata   Metadata      `yaml:"metadata"`
    Spec       ConfigSpec    `yaml:"spec"`
    Version    string        `yaml:"-"`
}

type ConfigSpec struct {
    Global         GlobalConfig         `yaml:"global"`
    EBPF           EBPFConfig           `yaml:"ebpf"`
    Classification ClassificationConfig `yaml:"classification"`
    Alerting       AlertingConfig       `yaml:"alerting"`
    Export         ExportConfig         `yaml:"export"`
}

type GlobalConfig struct {
    SamplingRate   float64 `yaml:"samplingRate"`
    FlowTimeout    int     `yaml:"flowTimeout"`
    ExportInterval int     `yaml:"exportInterval"`
    BufferSize     int     `yaml:"bufferSize"`
}

type ClassificationRule struct {
    Name     string                 `yaml:"name"`
    Priority int                    `yaml:"priority"`
    Match    map[string]interface{} `yaml:"match"`
    Action   map[string]interface{} `yaml:"action"`
}

func LoadConfig(path string) (*Config, error) {
    data, err := os.ReadFile(path)
    if err != nil {
        return nil, fmt.Errorf("failed to read config file: %w", err)
    }

    var config Config
    if err := yaml.Unmarshal(data, &config); err != nil {
        return nil, fmt.Errorf("failed to parse config: %w", err)
    }

    // Set defaults
    if err := setDefaults(&config); err != nil {
        return nil, fmt.Errorf("failed to set defaults: %w", err)
    }

    // Validate configuration
    if err := validate(&config); err != nil {
        return nil, fmt.Errorf("invalid configuration: %w", err)
    }

    return &config, nil
}

func setDefaults(config *Config) error {
    if config.Spec.Global.SamplingRate == 0 {
        config.Spec.Global.SamplingRate = 1.0
    }
    
    if config.Spec.Global.FlowTimeout == 0 {
        config.Spec.Global.FlowTimeout = 300
    }
    
    if config.Spec.Global.ExportInterval == 0 {
        config.Spec.Global.ExportInterval = 30
    }
    
    if config.Spec.Global.BufferSize == 0 {
        config.Spec.Global.BufferSize = 1048576
    }

    return nil
}

func validate(config *Config) error {
    if config.Spec.Global.SamplingRate < 0 || config.Spec.Global.SamplingRate > 1 {
        return fmt.Errorf("samplingRate must be between 0 and 1")
    }
    
    if config.Spec.Global.FlowTimeout < 1 {
        return fmt.Errorf("flowTimeout must be positive")
    }
    
    if config.Spec.Global.ExportInterval < 1 {
        return fmt.Errorf("exportInterval must be positive")
    }

    return nil
}

// Hot reload functionality
type ConfigWatcher struct {
    configPath    string
    currentConfig *Config
    callbacks     []func(*Config) error
    stopCh        chan struct{}
}

func NewConfigWatcher(path string) *ConfigWatcher {
    return &ConfigWatcher{
        configPath: path,
        stopCh:     make(chan struct{}),
    }
}

func (cw *ConfigWatcher) AddCallback(callback func(*Config) error) {
    cw.callbacks = append(cw.callbacks, callback)
}

func (cw *ConfigWatcher) Start() error {
    // Initial load
    config, err := LoadConfig(cw.configPath)
    if err != nil {
        return err
    }
    cw.currentConfig = config

    // Start file watcher
    go cw.watchFile()
    
    return nil
}

func (cw *ConfigWatcher) watchFile() {
    // File watching implementation using fsnotify
    // This would monitor the config file for changes
    // and trigger reloads when modifications are detected
}
```

This comprehensive design document provides a detailed blueprint for implementing an eBPF-based network monitoring solution for Kubernetes. The solution balances performance, observability, and operational requirements while addressing security and scalability concerns. The modular architecture allows for incremental implementation and future enhancements based on specific deployment needs.
