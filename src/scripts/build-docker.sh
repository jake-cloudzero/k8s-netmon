#!/bin/bash
set -e

echo "Building eBPF netmon container..."

# Build the main image
docker build -f Dockerfile.build -t netmon-build:latest .

# Extract binary and BPF objects for KIND image
docker create --name netmon-extract netmon-build:latest
docker cp netmon-extract:/usr/local/bin/netmon ./netmon-binary
docker cp netmon-extract:/opt/netmon/bpf ./bpf-objects
docker rm netmon-extract

# Build KIND-compatible image
docker build -f Dockerfile.kind -t localhost/netmon:latest .

# Clean up
rm -rf ./netmon-binary ./bpf-objects

echo "Successfully built netmon:latest"