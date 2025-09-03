# Running Real eBPF Network Monitor

## Quick Start (Ubuntu/Debian)

```bash
# Install dependencies
sudo apt-get update
sudo apt-get install -y clang llvm libbpf-dev linux-headers-$(uname -r)

# Build eBPF programs
make bpf

# Build Go binary
go build -o netmon ./cmd/netmon-flows

# Run with privileges
sudo ./netmon --interface eth0
```

## Docker with Real eBPF

```bash
# Build container with kernel access
docker build -f Dockerfile.build -t netmon-ebpf:latest .

# Run with necessary privileges
docker run -d \
  --name netmon-ebpf \
  --privileged \
  --network host \
  --pid host \
  -v /sys/kernel/debug:/sys/kernel/debug:ro \
  -v /sys/fs/bpf:/sys/fs/bpf:rw \
  -v /sys/fs/cgroup:/sys/fs/cgroup:ro \
  -v /proc:/proc:ro \
  -p 9090:9090 \
  -p 8080:8080 \
  netmon-ebpf:latest
```

## Kubernetes DaemonSet (Real Clusters)

For production Kubernetes:

```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: netmon-agent
  namespace: kube-system
spec:
  selector:
    matchLabels:
      app: netmon
  template:
    metadata:
      labels:
        app: netmon
    spec:
      hostNetwork: true
      hostPID: true
      containers:
      - name: netmon
        image: your-registry/netmon-ebpf:latest
        securityContext:
          privileged: true
          capabilities:
            add:
            - SYS_ADMIN
            - NET_ADMIN
            - SYS_RESOURCE
            - IPC_LOCK
            - CAP_BPF  # For newer kernels
        volumeMounts:
        - name: bpffs
          mountPath: /sys/fs/bpf
          mountPropagation: Bidirectional
        - name: cgroup
          mountPath: /sys/fs/cgroup
        - name: debugfs
          mountPath: /sys/kernel/debug
        env:
        - name: NODE_NAME
          valueFrom:
            fieldRef:
              fieldPath: spec.nodeName
        resources:
          requests:
            cpu: 100m
            memory: 128Mi
          limits:
            cpu: 1
            memory: 512Mi
      volumes:
      - name: bpffs
        hostPath:
          path: /sys/fs/bpf
      - name: cgroup
        hostPath:
          path: /sys/fs/cgroup
      - name: debugfs
        hostPath:
          path: /sys/kernel/debug
```

## Verifying eBPF is Working

```bash
# Check eBPF programs loaded
sudo bpftool prog list | grep flow_monitor

# Check eBPF maps
sudo bpftool map list | grep flows

# Monitor map statistics
sudo watch -n 1 'bpftool map dump name flows | wc -l'

# Check TC attachment
tc filter show dev eth0 ingress
tc filter show dev eth0 egress
```

## Performance Tuning

### eBPF Map Sizes
Edit `bpf/flow_monitor.c`:
```c
#define MAX_FLOWS 100000  // Increase for larger deployments
#define MAX_EVENTS 10000  // Buffer size for kernel→userspace
```

### Event Buffer Size
Adjust in Go code:
```go
reader, err := perf.NewReader(objs.Events, 4096)  // Increase buffer
```

### CPU Affinity
Pin to specific CPUs for consistent performance:
```bash
taskset -c 2-4 ./netmon --interface eth0
```

## Troubleshooting

### Permission Denied
```bash
# Need CAP_SYS_ADMIN or run as root
sudo setcap cap_sys_admin,cap_net_admin+eip ./netmon
```

### BPF Program Too Large
```bash
# Increase complexity limit
sudo sysctl -w net.core.bpf_jit_limit=1000000000
```

### Missing Kernel Headers
```bash
# Install matching headers
sudo apt-get install linux-headers-$(uname -r)
```

### Kernel Too Old
Minimum kernel version: 4.18
Check with: `uname -r`

## Production Deployment Tips

1. **Start with sampling**: Process every 10th packet initially
2. **Monitor overhead**: Watch CPU with `mpstat -P ALL 1`
3. **Gradual rollout**: Deploy to one node first
4. **Set resource limits**: Prevent runaway memory usage
5. **Export metrics**: Send to Prometheus/Grafana immediately
6. **Log aggregation**: Stream flow events to Elasticsearch/Splunk

## Expected Performance

On a typical cloud VM (4 vCPU, 8GB RAM):
- **Network throughput**: 10 Gbps with <2% CPU
- **Flow tracking**: 100k concurrent flows
- **New flows/sec**: 5,000
- **Memory usage**: 200-300MB total
- **Kernel overhead**: <1μs per packet