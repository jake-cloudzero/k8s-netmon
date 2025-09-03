#!/bin/bash
set -e

echo "Starting eBPF netmon KIND test..."

# Build Docker image
echo "Step 1: Building Docker image..."
./scripts/build-docker.sh

# Setup KIND cluster
echo "Step 2: Setting up KIND cluster..."
./scripts/setup-kind.sh

# Deploy netmon
echo "Step 3: Deploying netmon..."
kubectl apply -f deployments/kubernetes/rbac.yaml
kubectl apply -f deployments/kubernetes/configmap.yaml
kubectl apply -f deployments/kubernetes/daemonset-kind.yaml
kubectl apply -f deployments/kubernetes/service.yaml

# Wait for netmon to be ready
echo "Step 4: Waiting for netmon pods..."
kubectl wait --for=condition=Ready pods -l app=netmon-agent -n netmon-system --timeout=120s

# Deploy test workloads
echo "Step 5: Deploying test workloads..."
kubectl apply -f test/workloads/client-server.yaml

# Wait for workloads to be ready
echo "Step 6: Waiting for test workloads..."
kubectl wait --for=condition=Ready pods -l app=echo-server -n netmon-test --timeout=60s
kubectl wait --for=condition=Ready pods -l app=client -n netmon-test --timeout=60s

# Check netmon logs
echo "Step 7: Checking netmon logs..."
sleep 10  # Give some time for traffic generation
kubectl logs -n netmon-system -l app=netmon-agent --tail=50

# Port forward to access metrics
echo "Step 8: Setting up port forwarding to Prometheus metrics..."
kubectl port-forward -n netmon-system svc/netmon-metrics 9090:9090 &
PF_PID=$!

sleep 5

# Check metrics
echo "Step 9: Checking metrics..."
curl -s http://localhost:9090/metrics | grep netmon_ | head -20

# Clean up port forward
kill $PF_PID 2>/dev/null || true

echo ""
echo "Test complete! You can access metrics with:"
echo "  kubectl port-forward -n netmon-system svc/netmon-metrics 9090:9090"
echo ""
echo "View logs with:"
echo "  kubectl logs -n netmon-system -l app=netmon-agent -f"
echo ""
echo "Cleanup with:"
echo "  kind delete cluster --name netmon-test"