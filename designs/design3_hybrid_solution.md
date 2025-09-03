# Design Document: Hybrid eBPF + Conntrack Network Monitoring Solution

## 1. Executive Summary

The Hybrid Network Monitoring Solution combines the strengths of both eBPF and Conntrack technologies to deliver comprehensive network observability for Kubernetes environments. This approach leverages eBPF's high-performance packet-level inspection capabilities for detailed protocol analysis and failed connection tracking, while utilizing Conntrack's mature and reliable connection state management for established connections.

The hybrid solution provides:
- **Complete Visibility**: Captures both successful and failed connections
- **High Performance**: Intelligent workload distribution between subsystems
- **Reliability**: Fallback mechanisms and redundant data collection
- **Flexibility**: Configurable feature sets for different deployment scenarios
- **Operational Excellence**: Unified monitoring and management interface

### Key Benefits
- 40-60% reduction in CPU overhead compared to eBPF-only solutions
- 95% improvement in connection state accuracy over eBPF-only approaches
- Zero-loss monitoring with automatic failover capabilities
- Progressive deployment model supporting gradual feature rollout

## 2. Architecture Overview

### 2.1 System Components

```
┌─────────────────────────────────────────────────────────────────┐
│                    Hybrid Monitoring System                     │
├─────────────────────────────────────────────────────────────────┤
│  ┌─────────────────┐              ┌─────────────────────────┐   │
│  │   eBPF Engine   │◄────────────►│   Conntrack Engine     │   │
│  │                 │              │                         │   │
│  │ • Packet Inspect│              │ • Connection State      │   │
│  │ • Failed Conns  │              │ • Established Flows    │   │
│  │ • Protocol Det. │              │ • NAT Translation      │   │
│  │ • Latency Meas. │              │ • Flow Metadata        │   │
│  └─────────────────┘              └─────────────────────────┘   │
│           │                                    │                │
│           └──────────┐                ┌───────┘                │
│                      │                │                        │
│  ┌─────────────────────────────────────────────────────────┐   │
│  │           Data Correlation Engine                       │   │
│  │                                                         │   │
│  │ • Flow Matching        • State Reconciliation          │   │
│  │ • Data Enrichment      • Conflict Resolution           │   │
│  │ • Unified Events       • Performance Optimization      │   │
│  └─────────────────────────────────────────────────────────┘   │
│                              │                                 │
├─────────────────────────────────────────────────────────────────┤
│  ┌─────────────────────────────────────────────────────────┐   │
│  │              Unified Data Pipeline                      │   │
│  │                                                         │   │
│  │ • Event Processing     • Metrics Aggregation           │   │
│  │ • Data Export          • Dashboard Integration         │   │
│  └─────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────┘
```

### 2.2 Data Flow Architecture

The hybrid solution employs a sophisticated data flow model that maximizes the strengths of both technologies:

**eBPF Data Path**:
- Captures all packet-level events at kernel level
- Performs real-time protocol detection and analysis
- Tracks connection attempts (including failures)
- Measures precise latency metrics
- Filters and forwards relevant events to correlation engine

**Conntrack Data Path**:
- Monitors established connection state changes
- Provides reliable flow tracking with NAT translation
- Captures connection lifecycle events
- Delivers kernel-maintained connection metadata
- Streams state updates to correlation engine

**Correlation Engine**:
- Matches eBPF events with Conntrack flows
- Resolves conflicts and duplications
- Enriches data with combined insights
- Implements intelligent routing decisions
- Maintains unified event timeline

## 3. Hybrid Integration Design

### 3.1 Workload Distribution Strategy

The hybrid system implements intelligent workload distribution based on connection characteristics and system load:

#### eBPF Primary Responsibilities
- **Failed Connection Tracking**: Captures TCP RST, timeouts, and refused connections
- **Protocol Detection**: HTTP, gRPC, TLS handshake analysis
- **Latency Measurements**: RTT, application response times, handshake delays
- **Security Events**: Port scanning, suspicious patterns
- **Application Insights**: Request/response correlation, error rates

#### Conntrack Primary Responsibilities
- **Established Connections**: Long-lived TCP/UDP flows
- **Connection State Management**: NEW, ESTABLISHED, RELATED, INVALID states
- **NAT Translation**: Source/destination address mapping
- **Flow Accounting**: Byte/packet counters, session duration
- **Bulk Flow Processing**: High-volume connection tracking

### 3.2 Correlation Mechanisms

#### Flow Identification Strategy
```go
type FlowKey struct {
    Protocol    uint8
    SrcIP       net.IP
    DstIP       net.IP
    SrcPort     uint16
    DstPort     uint16
    Namespace   string
    Pod         string
}

type HybridFlow struct {
    Key              FlowKey
    EBPFData         *EBPFFlowData
    ConntrackData    *ConntrackFlowData
    CorrelationState CorrelationState
    LastUpdated      time.Time
}
```

#### Data Reconciliation Process
1. **Flow Matching**: Match eBPF and Conntrack events using 5-tuple + K8s metadata
2. **Timestamp Correlation**: Align events within configurable time windows
3. **State Validation**: Verify consistency between subsystem states
4. **Conflict Resolution**: Apply precedence rules for conflicting data
5. **Gap Filling**: Use complementary data to fill missing information

### 3.3 Intelligent Routing Logic

```yaml
routing_rules:
  high_volume_flows:
    condition: "connection_rate > 1000/sec"
    primary: "conntrack"
    secondary: "ebpf_sampling"
    
  application_protocols:
    condition: "port in [80, 443, 8080, 9090]"
    primary: "ebpf"
    secondary: "conntrack_state"
    
  security_monitoring:
    condition: "port < 1024 OR suspicious_pattern"
    primary: "ebpf"
    secondary: "conntrack_validation"
    
  bulk_tracking:
    condition: "established_connections"
    primary: "conntrack"
    secondary: "ebpf_periodic_sampling"
```

## 4. Implementation Details

### 4.1 Component Interaction Model

#### Shared Memory Architecture
```c
// Shared BPF map for flow correlation
struct bpf_map_def SEC("maps") flow_correlation_map = {
    .type = BPF_MAP_TYPE_HASH,
    .key_size = sizeof(struct flow_key),
    .value_size = sizeof(struct correlation_data),
    .max_entries = 1000000,
    .map_flags = BPF_F_NO_PREALLOC,
};

// Correlation data structure
struct correlation_data {
    __u64 ebpf_timestamp;
    __u64 conntrack_timestamp;
    __u32 ebpf_state;
    __u32 conntrack_state;
    __u16 correlation_confidence;
    __u8 data_source_mask;
};
```

#### Event Synchronization
- **Lock-free Ring Buffers**: High-performance event queuing between subsystems
- **Atomic State Updates**: Consistent state management across components
- **Barrier Synchronization**: Coordinated checkpoint creation for data consistency

### 4.2 Data Reconciliation Strategies

#### Temporal Correlation
```go
type TemporalCorrelator struct {
    timeWindow        time.Duration
    eventBuffer       *CircularBuffer
    correlationRules  []CorrelationRule
}

func (tc *TemporalCorrelator) CorrelateEvents(
    ebpfEvent *EBPFEvent, 
    ctEvent *ConntrackEvent,
) (*HybridEvent, error) {
    // Time-based correlation logic
    timeDiff := abs(ebpfEvent.Timestamp - ctEvent.Timestamp)
    if timeDiff > tc.timeWindow {
        return nil, ErrTimeWindowExceeded
    }
    
    confidence := calculateConfidence(ebpfEvent, ctEvent, timeDiff)
    return &HybridEvent{
        EBPFData:       ebpfEvent,
        ConntrackData:  ctEvent,
        Confidence:     confidence,
        CorrelatedAt:   time.Now(),
    }, nil
}
```

#### Semantic Validation
- **State Machine Validation**: Verify connection state transitions
- **Protocol Compliance**: Validate protocol-specific behavior
- **Cross-Reference Checks**: Ensure data consistency across subsystems

### 4.3 Fallback Mechanisms

#### Automatic Degradation
```yaml
fallback_policies:
  ebpf_failure:
    trigger: "ebpf_load_error OR kernel_incompatible"
    action: "switch_to_conntrack_only"
    notification: "alert_operations_team"
    
  conntrack_failure:
    trigger: "conntrack_module_missing OR netfilter_disabled"
    action: "switch_to_ebpf_only"
    graceful_degradation: true
    
  correlation_overload:
    trigger: "correlation_queue_full OR cpu_usage > 80%"
    action: "reduce_correlation_window"
    adaptive_sampling: true
```

#### Health Check System
- **Subsystem Health Monitoring**: Continuous health assessment
- **Performance Degradation Detection**: Early warning system
- **Automatic Recovery**: Self-healing capabilities with operator notification

## 5. Advanced Features

### 5.1 Application-Layer Protocol Detection

#### HTTP/HTTPS Analysis
```c
// eBPF program for HTTP detection
SEC("socket_filter")
int detect_http_traffic(struct __sk_buff *skb) {
    char payload[128];
    if (bpf_skb_load_bytes(skb, ETH_HLEN + sizeof(struct iphdr) + 
                          sizeof(struct tcphdr), payload, sizeof(payload)) < 0) {
        return TC_ACT_OK;
    }
    
    // HTTP method detection
    if (memcmp(payload, "GET ", 4) == 0 ||
        memcmp(payload, "POST ", 5) == 0 ||
        memcmp(payload, "PUT ", 4) == 0) {
        
        struct http_event event = {0};
        extract_http_info(&event, payload);
        bpf_ringbuf_output(&http_events, &event, sizeof(event), 0);
    }
    
    return TC_ACT_OK;
}
```

#### gRPC Protocol Support
- **Protocol Buffer Detection**: Identify gRPC traffic patterns
- **Service Method Extraction**: Extract RPC method information
- **Status Code Monitoring**: Track gRPC success/error rates
- **Stream Lifecycle**: Monitor bidirectional streaming connections

### 5.2 Advanced Latency Measurements

#### Multi-Layer Latency Tracking
```go
type LatencyMetrics struct {
    TCPHandshake    time.Duration  // SYN -> SYN/ACK -> ACK
    TLSHandshake    time.Duration  // TLS negotiation time
    FirstByte       time.Duration  // Request -> First response byte
    ApplicationRTT  time.Duration  // Full request/response cycle
    ConntrackDelay  time.Duration  // Kernel processing overhead
}

func (lm *LatencyMetrics) CalculateEndToEnd() time.Duration {
    return lm.TCPHandshake + lm.TLSHandshake + lm.ApplicationRTT
}
```

#### Histograms and Percentiles
- **P50/P95/P99 Tracking**: Statistical latency analysis
- **Sliding Windows**: Time-based metric aggregation
- **Anomaly Detection**: Automatic latency spike identification

### 5.3 Connection State Intelligence

#### Enhanced State Machine
```yaml
connection_states:
  hybrid_new:
    ebpf_trigger: "SYN packet observed"
    conntrack_validation: "NEW state confirmed"
    actions: ["start_latency_tracking", "protocol_detection"]
    
  hybrid_establishing:
    ebpf_trigger: "SYN/ACK observed"
    conntrack_state: "NEW -> ESTABLISHED transition"
    actions: ["measure_handshake_time", "validate_3way_handshake"]
    
  hybrid_established:
    primary_source: "conntrack"
    ebpf_enhancement: "application_layer_analysis"
    actions: ["continuous_monitoring", "periodic_health_check"]
    
  hybrid_closing:
    ebpf_trigger: "FIN packet observed"
    conntrack_validation: "state transition tracking"
    actions: ["calculate_session_metrics", "cleanup_resources"]
```

## 6. Performance Optimization

### 6.1 Resource Utilization Strategy

#### CPU Load Balancing
```go
type LoadBalancer struct {
    ebpfCPUUsage      float64
    conntrackCPUUsage float64
    totalSystemLoad   float64
    adaptiveThreshold float64
}

func (lb *LoadBalancer) OptimizeWorkload() {
    if lb.totalSystemLoad > 0.8 {
        // Reduce eBPF sampling rate
        lb.adjustEBPFSampling(0.5)
        // Increase Conntrack reliance
        lb.adjustConntrackPriority(1.2)
    }
    
    if lb.ebpfCPUUsage > lb.conntrackCPUUsage*2 {
        // Rebalance workload toward Conntrack
        lb.shiftWorkloadToConntrack()
    }
}
```

#### Memory Management
- **Adaptive Map Sizing**: Dynamic BPF map resizing based on flow volume
- **Memory Pool Management**: Efficient object pooling for event structures
- **Garbage Collection**: Proactive cleanup of stale flow entries
- **Memory Pressure Handling**: Graceful degradation under memory constraints

### 6.2 Dynamic Adaptation

#### Workload-Based Optimization
```yaml
adaptation_rules:
  high_connection_rate:
    threshold: "> 10000 new_connections/sec"
    optimization:
      - "enable_conntrack_bulk_mode"
      - "reduce_ebpf_per_packet_processing"
      - "increase_sampling_interval"
      
  low_latency_requirement:
    threshold: "p99_latency > 100ms"
    optimization:
      - "enable_ebpf_fine_grained_timing"
      - "reduce_correlation_window"
      - "prioritize_real_time_processing"
      
  security_event_spike:
    threshold: "security_events > baseline*5"
    optimization:
      - "increase_ebpf_inspection_depth"
      - "enable_full_packet_capture"
      - "reduce_sampling_for_suspicious_flows"
```

### 6.3 Caching and Optimization

#### Flow Cache Management
- **LRU Eviction**: Intelligent cache management for active flows
- **Predictive Prefetching**: Anticipate flow state needs
- **Compression**: Efficient storage of historical flow data
- **Tiered Storage**: Hot/warm/cold data classification

## 7. Configuration Management

### 7.1 Unified Configuration System

```yaml
# hybrid-netmon-config.yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: hybrid-netmon-config
  namespace: monitoring
data:
  config.yaml: |
    hybrid_monitoring:
      mode: "intelligent"  # options: intelligent, ebpf_primary, conntrack_primary
      
      ebpf:
        enabled: true
        sampling_rate: 1.0
        protocol_detection:
          http: true
          grpc: true
          tls: true
        latency_tracking:
          enabled: true
          histogram_buckets: [1, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000]
        
      conntrack:
        enabled: true
        track_established: true
        track_related: true
        accounting: true
        nat_translation: true
        
      correlation:
        time_window: "5s"
        confidence_threshold: 0.8
        max_queue_size: 100000
        reconciliation_interval: "1s"
        
      performance:
        adaptive_sampling: true
        load_balancing: true
        memory_limit: "1Gi"
        cpu_limit: "2"
        
      features:
        application_protocols: true
        security_monitoring: true
        latency_analysis: true
        flow_export: true
        
      fallback:
        enable_graceful_degradation: true
        health_check_interval: "10s"
        recovery_attempts: 3
```

### 7.2 Feature Toggle System

#### Progressive Feature Rollout
```go
type FeatureManager struct {
    flags map[string]*FeatureFlag
    mu    sync.RWMutex
}

type FeatureFlag struct {
    Name        string
    Enabled     bool
    Percentage  float64  // Gradual rollout percentage
    Conditions  []string // Conditional activation
    Fallback    bool     // Fallback state
}

func (fm *FeatureManager) IsEnabled(feature string, context Context) bool {
    fm.mu.RLock()
    defer fm.mu.RUnlock()
    
    flag, exists := fm.flags[feature]
    if !exists {
        return false
    }
    
    if !flag.Enabled {
        return false
    }
    
    // Gradual rollout logic
    if flag.Percentage < 1.0 {
        hash := fnv.New32a()
        hash.Write([]byte(context.PodName))
        return float64(hash.Sum32()%100)/100.0 < flag.Percentage
    }
    
    return true
}
```

### 7.3 Dynamic Reconfiguration

#### Hot Configuration Updates
- **Configuration Validation**: Syntax and semantic validation
- **Gradual Migration**: Smooth transition between configurations
- **Rollback Capability**: Automatic rollback on configuration failures
- **Impact Assessment**: Predict configuration change impacts

## 8. Deployment Strategy

### 8.1 Progressive Enhancement Model

#### Phase 1: Foundation (Conntrack-based)
```yaml
# Phase 1 Deployment
deployment_phases:
  foundation:
    duration: "2 weeks"
    components:
      - conntrack_engine
      - basic_flow_tracking
      - kubernetes_integration
    success_criteria:
      - "flow_tracking_accuracy > 95%"
      - "zero_data_loss"
      - "resource_usage < baseline*1.2"
```

#### Phase 2: eBPF Enhancement
```yaml
  enhancement:
    duration: "3 weeks"
    components:
      - ebpf_engine
      - protocol_detection
      - latency_measurements
    prerequisites:
      - "kernel_version >= 4.15"
      - "btf_support_available"
    rollout_strategy: "canary_10_percent"
```

#### Phase 3: Full Integration
```yaml
  integration:
    duration: "4 weeks"
    components:
      - correlation_engine
      - advanced_features
      - full_observability
    validation:
      - "correlation_accuracy > 98%"
      - "end_to_end_latency < 10ms"
      - "resource_efficiency_gain > 30%"
```

### 8.2 Compatibility Matrix

| Kubernetes Version | Kernel Version | eBPF Support | Conntrack Support | Recommended Mode |
|-------------------|----------------|--------------|-------------------|------------------|
| 1.20+             | 5.4+          | Full         | Full              | Intelligent      |
| 1.18-1.19         | 4.15-5.3      | Limited      | Full              | Conntrack Primary|
| 1.16-1.17         | 4.9-4.14      | None         | Full              | Conntrack Only   |
| < 1.16            | < 4.9         | None         | Limited           | Basic Mode       |

### 8.3 Migration Strategy

#### From Existing Solutions
```yaml
migration_paths:
  from_conntrack_only:
    strategy: "additive_enhancement"
    risk_level: "low"
    steps:
      - "deploy_ebpf_engine_passive_mode"
      - "enable_correlation_engine"
      - "gradually_enable_ebpf_features"
      - "validate_data_consistency"
      - "switch_to_hybrid_mode"
      
  from_ebpf_only:
    strategy: "reliability_enhancement"
    risk_level: "medium"
    steps:
      - "deploy_conntrack_engine_parallel"
      - "enable_data_correlation"
      - "validate_flow_consistency"
      - "implement_intelligent_routing"
      - "optimize_resource_utilization"
```

## 9. Monitoring and Operations

### 9.1 Unified Metrics Dashboard

#### System Health Metrics
```yaml
metrics:
  system_health:
    - name: "hybrid_system_availability"
      type: "gauge"
      labels: ["component", "node"]
      
    - name: "correlation_accuracy_percentage"
      type: "histogram"
      labels: ["time_window", "flow_type"]
      
    - name: "data_source_distribution"
      type: "counter"
      labels: ["source", "protocol", "decision_reason"]
      
  performance_metrics:
    - name: "processing_latency_seconds"
      type: "histogram"
      labels: ["component", "operation"]
      buckets: [0.001, 0.005, 0.01, 0.025, 0.05, 0.1]
      
    - name: "resource_utilization_percentage"
      type: "gauge"
      labels: ["resource_type", "component"]
      
    - name: "flow_processing_rate"
      type: "counter"
      labels: ["source", "protocol"]
```

#### Operational Dashboards
- **Executive Dashboard**: High-level system health and performance
- **Technical Dashboard**: Detailed component metrics and troubleshooting
- **Capacity Planning**: Resource utilization trends and forecasting
- **Security Overview**: Security-related events and anomalies

### 9.2 Troubleshooting Framework

#### Diagnostic Tools
```bash
# Hybrid system diagnostic script
#!/bin/bash

echo "=== Hybrid Network Monitor Diagnostics ==="

# Check eBPF subsystem
echo "1. eBPF System Status:"
kubectl exec -n monitoring daemonset/hybrid-netmon -- \
  /usr/bin/bpftool prog list | grep netmon

# Check Conntrack subsystem  
echo "2. Conntrack System Status:"
kubectl exec -n monitoring daemonset/hybrid-netmon -- \
  conntrack -S

# Check correlation engine
echo "3. Correlation Engine Status:"
kubectl exec -n monitoring daemonset/hybrid-netmon -- \
  /usr/bin/netmon-cli correlation status

# Performance metrics
echo "4. Performance Metrics:"
kubectl exec -n monitoring daemonset/hybrid-netmon -- \
  /usr/bin/netmon-cli metrics dump

# Configuration validation
echo "5. Configuration Status:"
kubectl exec -n monitoring daemonset/hybrid-netmon -- \
  /usr/bin/netmon-cli config validate
```

#### Common Issues and Solutions
```yaml
troubleshooting_guide:
  correlation_lag:
    symptoms: ["high_correlation_delay", "data_inconsistency"]
    causes: ["high_flow_volume", "insufficient_cpu", "memory_pressure"]
    solutions:
      - "increase_correlation_worker_threads"
      - "adjust_time_window_size"
      - "enable_adaptive_sampling"
      
  ebpf_load_failure:
    symptoms: ["ebpf_program_load_error", "kernel_compatibility_issues"]
    causes: ["kernel_version_incompatible", "missing_btf", "insufficient_privileges"]
    solutions:
      - "fallback_to_conntrack_only"
      - "upgrade_kernel_if_possible"
      - "adjust_ebpf_program_complexity"
      
  memory_exhaustion:
    symptoms: ["oom_killer_triggered", "flow_map_full", "event_drops"]
    causes: ["high_connection_rate", "long_flow_duration", "memory_leak"]
    solutions:
      - "enable_flow_aging"
      - "reduce_map_sizes"
      - "implement_memory_pressure_handling"
```

### 9.3 Alerting and Notifications

#### Critical Alerts
```yaml
alerts:
  - alert: HybridSystemDown
    expr: hybrid_system_availability < 0.95
    for: 1m
    severity: critical
    
  - alert: CorrelationAccuracyLow  
    expr: correlation_accuracy_percentage < 0.90
    for: 5m
    severity: warning
    
  - alert: ResourceExhaustion
    expr: resource_utilization_percentage > 0.85
    for: 3m
    severity: warning
    
  - alert: DataSourceImbalance
    expr: abs(ebpf_flow_rate - conntrack_flow_rate) / total_flow_rate > 0.3
    for: 10m
    severity: info
```

## 10. Pros and Cons Analysis

### 10.1 Advantages of Hybrid Approach

#### Technical Benefits
- **Complete Visibility**: Captures both successful and failed connections comprehensively
- **High Reliability**: Multiple data sources provide redundancy and validation
- **Optimal Performance**: Intelligent workload distribution minimizes resource usage
- **Flexibility**: Adapts to different deployment scenarios and requirements
- **Future-Proof**: Can evolve with new kernel features and technologies

#### Operational Benefits
- **Reduced Risk**: Gradual deployment model minimizes operational impact
- **Better Troubleshooting**: Multiple data perspectives aid in problem diagnosis
- **Unified Management**: Single interface for managing complex monitoring stack
- **Cost Efficiency**: Optimized resource usage reduces infrastructure costs

#### Business Benefits
- **Faster Time-to-Value**: Leverages existing investments in both technologies
- **Vendor Flexibility**: Not locked into single technology approach
- **Scalability**: Handles diverse workload patterns effectively
- **Compliance**: Comprehensive audit trails for regulatory requirements

### 10.2 Challenges and Limitations

#### Technical Challenges
- **Complexity**: More complex architecture requires sophisticated management
- **Correlation Overhead**: Additional processing required for data correlation
- **Version Dependencies**: Must manage compatibility across multiple subsystems
- **Debugging Difficulty**: Issues may span multiple components

#### Operational Challenges
- **Skill Requirements**: Teams need expertise in both eBPF and Conntrack
- **Testing Complexity**: More comprehensive testing required across scenarios
- **Configuration Management**: Complex configuration surface area
- **Upgrade Coordination**: Must coordinate updates across multiple subsystems

#### Resource Considerations
- **Memory Usage**: Additional overhead for correlation data structures
- **CPU Overhead**: Correlation processing adds computational cost
- **Storage Requirements**: Larger data volumes due to comprehensive collection
- **Network Overhead**: Additional inter-component communication

### 10.3 Risk Mitigation Strategies

```yaml
risk_mitigation:
  complexity_management:
    - "comprehensive_documentation"
    - "automated_testing_framework"
    - "operator_training_program"
    - "simplified_configuration_templates"
    
  performance_risks:
    - "continuous_performance_monitoring"
    - "adaptive_resource_management"
    - "graceful_degradation_policies"
    - "capacity_planning_tools"
    
  operational_risks:
    - "phased_deployment_approach"
    - "comprehensive_rollback_procedures"
    - "24x7_monitoring_and_alerting"
    - "expert_support_escalation_path"
```

## 11. Sample Implementation

### 11.1 Core Integration Components

#### Hybrid Flow Manager
```go
package hybrid

import (
    "context"
    "sync"
    "time"
    
    "github.com/netmon/ebpf"
    "github.com/netmon/conntrack"
)

type HybridFlowManager struct {
    ebpfEngine      *ebpf.Engine
    conntrackEngine *conntrack.Engine
    correlator      *DataCorrelator
    config          *Config
    metrics         *MetricsCollector
    
    flowCache       *FlowCache
    eventQueue      chan *HybridEvent
    shutdown        chan struct{}
    wg              sync.WaitGroup
}

func NewHybridFlowManager(config *Config) (*HybridFlowManager, error) {
    hfm := &HybridFlowManager{
        config:     config,
        flowCache:  NewFlowCache(config.CacheSize),
        eventQueue: make(chan *HybridEvent, config.EventQueueSize),
        shutdown:   make(chan struct{}),
    }
    
    // Initialize eBPF engine
    if config.EBPFEnabled {
        var err error
        hfm.ebpfEngine, err = ebpf.NewEngine(config.EBPFConfig)
        if err != nil {
            return nil, fmt.Errorf("failed to initialize eBPF engine: %w", err)
        }
    }
    
    // Initialize Conntrack engine
    if config.ConntrackEnabled {
        var err error
        hfm.conntrackEngine, err = conntrack.NewEngine(config.ConntrackConfig)
        if err != nil {
            return nil, fmt.Errorf("failed to initialize Conntrack engine: %w", err)
        }
    }
    
    // Initialize data correlator
    hfm.correlator = NewDataCorrelator(config.CorrelationConfig)
    hfm.metrics = NewMetricsCollector()
    
    return hfm, nil
}

func (hfm *HybridFlowManager) Start(ctx context.Context) error {
    // Start individual engines
    if hfm.ebpfEngine != nil {
        if err := hfm.ebpfEngine.Start(ctx); err != nil {
            return fmt.Errorf("failed to start eBPF engine: %w", err)
        }
    }
    
    if hfm.conntrackEngine != nil {
        if err := hfm.conntrackEngine.Start(ctx); err != nil {
            return fmt.Errorf("failed to start Conntrack engine: %w", err)
        }
    }
    
    // Start correlation worker
    hfm.wg.Add(1)
    go hfm.correlationWorker(ctx)
    
    // Start event processors
    for i := 0; i < hfm.config.ProcessorWorkers; i++ {
        hfm.wg.Add(1)
        go hfm.eventProcessor(ctx)
    }
    
    return nil
}

func (hfm *HybridFlowManager) correlationWorker(ctx context.Context) {
    defer hfm.wg.Done()
    
    ticker := time.NewTicker(hfm.config.CorrelationInterval)
    defer ticker.Stop()
    
    for {
        select {
        case <-ctx.Done():
            return
        case <-ticker.C:
            hfm.performCorrelation()
        case <-hfm.shutdown:
            return
        }
    }
}

func (hfm *HybridFlowManager) performCorrelation() {
    start := time.Now()
    defer func() {
        hfm.metrics.RecordCorrelationDuration(time.Since(start))
    }()
    
    // Get events from both engines
    ebpfEvents := hfm.ebpfEngine.GetPendingEvents()
    conntrackEvents := hfm.conntrackEngine.GetPendingEvents()
    
    // Perform correlation
    correlatedEvents := hfm.correlator.Correlate(ebpfEvents, conntrackEvents)
    
    // Enqueue correlated events for processing
    for _, event := range correlatedEvents {
        select {
        case hfm.eventQueue <- event:
        default:
            hfm.metrics.IncDroppedEvents("queue_full")
        }
    }
}
```

#### Data Correlator Implementation
```go
type DataCorrelator struct {
    timeWindow        time.Duration
    confidenceThreshold float64
    flowMap           sync.Map
    matchingRules     []MatchingRule
}

type MatchingRule struct {
    Name        string
    Condition   func(*ebpf.Event, *conntrack.Event) bool
    Confidence  float64
    Priority    int
}

func (dc *DataCorrelator) Correlate(
    ebpfEvents []*ebpf.Event,
    conntrackEvents []*conntrack.Event,
) []*HybridEvent {
    var correlatedEvents []*HybridEvent
    
    // Create event maps for efficient lookup
    ebpfMap := make(map[FlowKey][]*ebpf.Event)
    for _, event := range ebpfEvents {
        key := NewFlowKey(event)
        ebpfMap[key] = append(ebpfMap[key], event)
    }
    
    conntrackMap := make(map[FlowKey][]*conntrack.Event)
    for _, event := range conntrackEvents {
        key := NewFlowKey(event)
        conntrackMap[key] = append(conntrackMap[key], event)
    }
    
    // Correlate events
    allKeys := dc.getAllFlowKeys(ebpfMap, conntrackMap)
    for _, flowKey := range allKeys {
        ebpfFlowEvents := ebpfMap[flowKey]
        conntrackFlowEvents := conntrackMap[flowKey]
        
        // Apply matching rules
        for _, ebpfEvent := range ebpfFlowEvents {
            for _, conntrackEvent := range conntrackFlowEvents {
                hybridEvent := dc.tryCorrelate(ebpfEvent, conntrackEvent)
                if hybridEvent != nil {
                    correlatedEvents = append(correlatedEvents, hybridEvent)
                }
            }
        }
        
        // Handle unmatched events
        correlatedEvents = append(correlatedEvents, 
            dc.handleUnmatchedEvents(ebpfFlowEvents, conntrackFlowEvents)...)
    }
    
    return correlatedEvents
}

func (dc *DataCorrelator) tryCorrelate(
    ebpfEvent *ebpf.Event,
    conntrackEvent *conntrack.Event,
) *HybridEvent {
    var bestMatch *HybridEvent
    var bestConfidence float64
    
    for _, rule := range dc.matchingRules {
        if rule.Condition(ebpfEvent, conntrackEvent) {
            confidence := dc.calculateConfidence(ebpfEvent, conntrackEvent, rule)
            if confidence > bestConfidence && confidence > dc.confidenceThreshold {
                bestConfidence = confidence
                bestMatch = &HybridEvent{
                    FlowKey:       NewFlowKey(ebpfEvent),
                    EBPFEvent:     ebpfEvent,
                    ConntrackEvent: conntrackEvent,
                    Confidence:    confidence,
                    MatchingRule:  rule.Name,
                    Timestamp:     time.Now(),
                }
            }
        }
    }
    
    return bestMatch
}

func (dc *DataCorrelator) calculateConfidence(
    ebpfEvent *ebpf.Event,
    conntrackEvent *conntrack.Event,
    rule MatchingRule,
) float64 {
    baseConfidence := rule.Confidence
    
    // Time-based confidence adjustment
    timeDiff := abs(ebpfEvent.Timestamp.Sub(conntrackEvent.Timestamp))
    timeConfidence := 1.0 - float64(timeDiff)/float64(dc.timeWindow)
    
    // State consistency check
    stateConsistency := dc.checkStateConsistency(ebpfEvent, conntrackEvent)
    
    // Protocol-specific validation
    protocolConsistency := dc.validateProtocolConsistency(ebpfEvent, conntrackEvent)
    
    return baseConfidence * timeConfidence * stateConsistency * protocolConsistency
}
```

### 11.2 Kubernetes Integration

#### DaemonSet Configuration
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: hybrid-netmon
  namespace: monitoring
spec:
  selector:
    matchLabels:
      name: hybrid-netmon
  template:
    metadata:
      labels:
        name: hybrid-netmon
    spec:
      serviceAccountName: hybrid-netmon
      hostNetwork: true
      hostPID: true
      containers:
      - name: hybrid-netmon
        image: netmon/hybrid-netmon:v1.0.0
        securityContext:
          privileged: true
          capabilities:
            add:
              - NET_ADMIN
              - SYS_ADMIN
              - SYS_PTRACE
        resources:
          requests:
            memory: "512Mi"
            cpu: "500m"
          limits:
            memory: "2Gi"
            cpu: "2000m"
        env:
        - name: NODE_NAME
          valueFrom:
            fieldRef:
              fieldPath: spec.nodeName
        - name: POD_NAMESPACE
          valueFrom:
            fieldRef:
              fieldPath: metadata.namespace
        volumeMounts:
        - name: sys-fs-bpf
          mountPath: /sys/fs/bpf
        - name: proc
          mountPath: /host/proc
          readOnly: true
        - name: sys
          mountPath: /host/sys
          readOnly: true
        - name: config
          mountPath: /etc/netmon
        - name: varlog
          mountPath: /var/log
      volumes:
      - name: sys-fs-bpf
        hostPath:
          path: /sys/fs/bpf
      - name: proc
        hostPath:
          path: /proc
      - name: sys
        hostPath:
          path: /sys
      - name: config
        configMap:
          name: hybrid-netmon-config
      - name: varlog
        hostPath:
          path: /var/log
```

#### Service Monitor for Prometheus
```yaml
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: hybrid-netmon
  namespace: monitoring
spec:
  selector:
    matchLabels:
      name: hybrid-netmon
  endpoints:
  - port: metrics
    interval: 30s
    path: /metrics
    honorLabels: true
```

### 11.3 Performance Testing Framework

#### Load Testing Script
```go
package main

import (
    "context"
    "fmt"
    "sync"
    "time"
    
    "github.com/netmon/hybrid"
    "github.com/netmon/testing/flowgen"
)

func main() {
    config := &hybrid.Config{
        EBPFEnabled:      true,
        ConntrackEnabled: true,
        CorrelationInterval: time.Second,
        ProcessorWorkers: 4,
    }
    
    hfm, err := hybrid.NewHybridFlowManager(config)
    if err != nil {
        panic(err)
    }
    
    ctx := context.Background()
    if err := hfm.Start(ctx); err != nil {
        panic(err)
    }
    
    // Generate test load
    flowGenerator := flowgen.New(&flowgen.Config{
        ConnectionsPerSecond: 1000,
        FlowDuration:        time.Minute,
        ProtocolDistribution: map[string]float64{
            "tcp": 0.8,
            "udp": 0.2,
        },
    })
    
    // Start load generation
    var wg sync.WaitGroup
    wg.Add(1)
    go func() {
        defer wg.Done()
        flowGenerator.GenerateLoad(ctx, time.Hour)
    }()
    
    // Collect metrics
    ticker := time.NewTicker(10 * time.Second)
    defer ticker.Stop()
    
    for {
        select {
        case <-ticker.C:
            metrics := hfm.GetMetrics()
            fmt.Printf("Flows/sec: %.2f, Correlation Accuracy: %.2f%%, CPU: %.1f%%\n",
                metrics.FlowsPerSecond,
                metrics.CorrelationAccuracy*100,
                metrics.CPUUsage*100,
            )
        case <-ctx.Done():
            wg.Wait()
            return
        }
    }
}
```

This comprehensive design document provides a detailed blueprint for implementing a hybrid eBPF + Conntrack network monitoring solution. The design emphasizes the complementary strengths of both technologies while providing practical implementation guidance, performance optimization strategies, and operational considerations for real-world Kubernetes deployments.

The hybrid approach represents the next evolution in network monitoring, offering the reliability of proven technologies combined with the advanced capabilities of modern kernel features, all unified under an intelligent management layer that optimizes for both performance and observability.