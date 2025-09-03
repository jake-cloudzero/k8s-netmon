# NetMon Architecture

## Overview

NetMon uses eBPF programs attached to the kernel's networking stack to monitor network connections with minimal overhead. The architecture follows a modular design with clear separation between kernel-space collection and user-space processing.

## Components

### 1. eBPF Programs (Kernel Space)

#### TC (Traffic Control) Program
- **Attachment Point**: TC ingress/egress on network interfaces
- **Purpose**: Inspect all packets entering/leaving the node
- **Data Collected**: 5-tuple (src/dst IP:port, protocol), packet size, timestamps
- **Performance**: ~50-200ns per packet

```c
SEC("tc")
int tc_monitor(struct __sk_buff *skb) {
    // Parse packet headers
    // Update flow statistics
    // Send events for new/updated flows
}
```

#### Socket Programs (Kprobes)
- **Attachment Points**: 
  - `tcp_v4_connect`: New TCP connections
  - `tcp_close`: TCP connection close
  - `udp_sendmsg`: UDP traffic
- **Purpose**: Track connection lifecycle and failed connections
- **Data Collected**: Connection state, socket metadata

### 2. Userspace Agent

#### eBPF Loader
- Loads and attaches eBPF programs
- Manages BPF maps (flow table, events)
- Reads events from perf buffer

#### Event Processor
- Receives raw events from eBPF programs
- Batches events for efficient processing
- Manages flow lifecycle (new, update, destroy)

#### Kubernetes Enricher
- Watches K8s API for pods, services, endpoints
- Maintains IP-to-metadata cache
- Enriches flows with namespace, pod, service info

#### Network Classifier
- Applies user-defined CIDR rules
- Classifies traffic as internal/external
- Maps external IPs to service definitions

#### Metrics Exporter
- Aggregates flow data into Prometheus metrics
- Exposes HTTP endpoint for scraping
- Manages metric lifecycle and cardinality

## Data Flow

```
[Packet] → [TC eBPF] → [Flow Map Update] → [Perf Event]
                ↓                               ↓
         [Socket eBPF]                    [User Agent]
                ↓                               ↓
          [Perf Event] ←───────────────→ [Event Buffer]
                                               ↓
                                        [Event Processor]
                                               ↓
                                    ┌──────────┴──────────┐
                                    ↓                     ↓
                            [K8s Enricher]        [Classifier]
                                    ↓                     ↓
                                    └──────────┬──────────┘
                                               ↓
                                        [Flow Record]
                                               ↓
                                    [Prometheus Exporter]
```

## Key Design Decisions

### 1. Dual eBPF Approach
- **TC for data plane**: Captures all packets with minimal overhead
- **Kprobes for control plane**: Tracks connection state and failures
- **Benefit**: Complete visibility with state tracking

### 2. Per-CPU Buffers
- Events use per-CPU perf buffers
- Eliminates lock contention
- Scales linearly with CPU cores

### 3. Userspace Aggregation
- Kernel only collects raw data
- Complex processing in userspace
- Keeps eBPF programs simple and verifiable

### 4. Push vs Pull Model
- Push model for new/destroyed connections
- Pull model for long-lived connection updates
- Balances timeliness with efficiency

## Memory Management

### eBPF Maps
```
flow_map: HashMap<FlowKey, FlowStats>
- Max entries: 100,000 (configurable)
- Entry size: ~100 bytes
- Total: ~10MB kernel memory

events: PerfEventArray
- Ring buffer per CPU
- Buffer size: 4KB per CPU
- Total: ~1MB for 256 CPUs
```

### Userspace Memory
- Flow cache: ~200 bytes per active flow
- K8s cache: ~500 bytes per pod/service
- Event buffers: Configurable, default 10MB

## Performance Characteristics

### Latency
- Packet processing: 50-200ns
- Event delivery: <1ms
- Metric update: <5ms

### Throughput
- 1M+ packets/second per CPU
- 100K+ new connections/second
- 10K+ metrics updates/second

### CPU Usage
- eBPF programs: <1% per CPU
- Userspace agent: 1-3% total
- Scales with connection rate

## High Availability

### Node Failure
- Each node monitors independently
- No cross-node state
- Prometheus handles aggregation

### Component Failure
- eBPF programs remain loaded
- Agent restart preserves programs
- Automatic recovery on restart

## Security Model

### Kernel Security
- eBPF verifier ensures safety
- No kernel crashes possible
- Limited instruction count

### Data Security
- No packet payload access
- Only connection metadata
- Aggregated metrics only

### RBAC
- Read-only Kubernetes access
- No secrets or sensitive data
- Minimal permissions required

## Scalability

### Horizontal Scaling
- DaemonSet deployment model
- Independent per-node operation
- No coordination required

### Vertical Scaling
- Adjust map sizes for more flows
- Increase buffer sizes for bursts
- Tune batch sizes for throughput

## Integration Points

### Kubernetes
- API server for metadata
- CNI-agnostic design
- Works with any network plugin

### Prometheus
- Standard exposition format
- Service discovery compatible
- Multi-dimensional metrics

### Service Mesh
- Complements L7 visibility
- Lower overhead than sidecars
- Kernel-level accuracy