# Testing eBPF Network Monitor

This guide covers different testing approaches for the eBPF network monitor.

## Prerequisites

- Docker
- KIND (Kubernetes IN Docker): `brew install kind`
- kubectl: `brew install kubectl`
- Go 1.21+

## Quick Start

### 1. Docker Compose (Simplest)

Test without Kubernetes using Docker Compose:

```bash
# Build and run
docker-compose up --build

# View metrics
curl http://localhost:9090/metrics | grep netmon_

# Access Prometheus UI
open http://localhost:9091
```

### 2. KIND Testing (Recommended)

Full Kubernetes testing with KIND:

```bash
# Run automated test
./scripts/test-kind.sh

# Or manually:
./scripts/quick-test.sh           # Build image
./scripts/setup-kind.sh           # Create cluster
kubectl apply -f deployments/kubernetes/
kubectl apply -f test/workloads/
```

### 3. Manual Docker Build

```bash
# Simple build (no eBPF compilation)
docker build -f Dockerfile.simple -t netmon:latest .

# Full build (requires Ubuntu host)
docker build -f Dockerfile.build -t netmon:latest .
```

## Verification Steps

### 1. Check Pod Status

```bash
kubectl get pods -n netmon-system
kubectl logs -n netmon-system -l app=netmon-agent
```

### 2. View Metrics

```bash
# Port forward
kubectl port-forward -n netmon-system svc/netmon-metrics 9090:9090

# Check metrics
curl http://localhost:9090/metrics | grep netmon_
```

Expected metrics:
- `netmon_connections_total`: Total connections by type
- `netmon_bytes_transferred_total`: Bytes transferred
- `netmon_packets_transferred_total`: Packets transferred
- `netmon_active_connections`: Currently active connections

### 3. Generate Test Traffic

```bash
# Deploy test workloads
kubectl apply -f test/workloads/client-server.yaml

# Run load test
kubectl create job load-test --image=williamyeh/wrk:4.0.2 -- \
  wrk -t4 -c100 -d60s http://echo-server.netmon-test.svc.cluster.local
```

## Troubleshooting

### eBPF Issues

1. **Permission Denied**: Ensure containers run with `privileged: true`
2. **BPF filesystem**: Check `/sys/fs/bpf` is mounted
3. **Kernel version**: Requires Linux kernel 4.18+

### KIND Issues

1. **Cluster creation fails**: Check Docker daemon is running
2. **Image load fails**: Ensure image tag matches exactly
3. **Pod crashes**: Check kernel headers availability

### Viewing Logs

```bash
# Netmon logs
kubectl logs -n netmon-system -l app=netmon-agent -f

# Events
kubectl get events -n netmon-system --sort-by='.lastTimestamp'

# Describe pod
kubectl describe pod -n netmon-system -l app=netmon-agent
```

## Cleanup

```bash
# Delete KIND cluster
kind delete cluster --name netmon-test

# Docker compose
docker-compose down -v

# Remove images
docker rmi localhost/netmon:latest
```

## Performance Testing

Monitor resource usage during tests:

```bash
# CPU and memory
kubectl top pods -n netmon-system

# eBPF map usage
kubectl exec -n netmon-system -it <pod-name> -- cat /sys/fs/bpf/netmon/stats
```

## Development Workflow

1. Make code changes
2. Run unit tests: `go test ./...`
3. Build image: `./scripts/quick-test.sh`
4. Test in KIND: `./scripts/test-kind.sh`
5. Verify metrics and logs
6. Clean up resources