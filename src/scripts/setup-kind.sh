#!/bin/bash
set -e

CLUSTER_NAME="netmon-test"

echo "Setting up KIND cluster for netmon testing..."

# Check if cluster exists
if kind get clusters | grep -q "^${CLUSTER_NAME}$"; then
    echo "Cluster ${CLUSTER_NAME} already exists. Deleting..."
    kind delete cluster --name ${CLUSTER_NAME}
fi

# Create cluster
echo "Creating KIND cluster..."
kind create cluster --config kind-config.yaml

# Wait for cluster to be ready
echo "Waiting for cluster to be ready..."
kubectl wait --for=condition=Ready nodes --all --timeout=120s

# Load image into KIND
echo "Loading netmon image into KIND..."
kind load docker-image localhost/netmon:latest --name ${CLUSTER_NAME}

# Create namespace
echo "Creating netmon namespace..."
kubectl create namespace netmon-system || true

echo "KIND cluster setup complete!"
kubectl get nodes