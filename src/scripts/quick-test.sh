#!/bin/bash
set -e

echo "Quick test build for eBPF netmon..."

# Build simple image
echo "Building Docker image..."
docker build -f Dockerfile.simple -t localhost/netmon:latest .

# Check if KIND is installed
if ! command -v kind &> /dev/null; then
    echo "KIND not found. Please install KIND first:"
    echo "  brew install kind"
    exit 1
fi

# Check if kubectl is installed
if ! command -v kubectl &> /dev/null; then
    echo "kubectl not found. Please install kubectl first:"
    echo "  brew install kubectl"
    exit 1
fi

echo "Docker image built successfully as localhost/netmon:latest"
echo ""
echo "To run the full test suite:"
echo "  ./scripts/test-kind.sh"
echo ""
echo "To manually test:"
echo "  1. Create KIND cluster: kind create cluster --config kind-config.yaml"
echo "  2. Load image: kind load docker-image localhost/netmon:latest"
echo "  3. Deploy: kubectl apply -f deployments/kubernetes/"