# NetMon Source Code

This directory contains the source code for NetMon, a high-performance eBPF-based network monitoring solution for Kubernetes.

For complete documentation, build instructions, and usage information, please see the [main README](../README.md) in the root directory.

## Source Structure

```
src/
├── bpf/                    # eBPF C programs
│   ├── flow_monitor.c      # Main flow tracking program
│   ├── socket_monitor.c    # Socket-based monitoring
│   └── tc_monitor.c        # TC-based packet capture
├── cmd/                    # Command-line applications
│   ├── netmon/            # Main monitoring agent
│   ├── netmon-kind/       # KIND testing tool
│   └── netmon-flows/      # Flow analysis tool
├── pkg/                    # Go packages
│   ├── collector/         # Event collection logic
│   ├── config/           # Configuration management
│   ├── ebpf/            # eBPF loader and manager
│   ├── exporter/        # Prometheus exporter
│   └── k8s/            # Kubernetes integration
├── deployments/           # Kubernetes manifests
├── configs/              # Configuration examples
├── test/                 # Test workloads
└── tests/               # Test suites
```

## Quick Start

```bash
# Build
make build

# Test
make test

# Run locally (requires root)
sudo ./build/netmon

# Deploy to Kubernetes
kubectl apply -f deployments/kubernetes/
```

See the [main documentation](../README.md) for detailed instructions.