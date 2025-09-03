#!/bin/bash
set -e

echo "Setting up Linux environment for eBPF testing..."

# Create a privileged container with kernel headers
cat > Dockerfile.linux-test << 'EOF'
FROM ubuntu:22.04

# Install dependencies
RUN apt-get update && apt-get install -y \
    build-essential \
    clang \
    llvm \
    libbpf-dev \
    linux-headers-generic \
    golang-1.21 \
    git \
    curl \
    iproute2 \
    iputils-ping \
    tcpdump \
    netcat \
    wget \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Set up Go
ENV PATH="/usr/lib/go-1.21/bin:${PATH}"
ENV GOPATH="/go"
ENV PATH="${GOPATH}/bin:${PATH}"

# Install bpf2go
RUN go install github.com/cilium/ebpf/cmd/bpf2go@latest

WORKDIR /netmon

# Copy source
COPY . .

# Generate eBPF Go files
RUN cd pkg/ebpf && go generate

# Build
RUN go mod download
RUN go build -o /usr/local/bin/netmon ./cmd/netmon-flows

# Create test config
RUN mkdir -p /etc/netmon
COPY configs/default-config.yaml /etc/netmon/config.yaml

# Entrypoint
CMD ["/usr/local/bin/netmon", "--interface", "eth0", "--log-level", "debug"]
EOF

echo "Building Linux test container..."
docker build -f Dockerfile.linux-test -t netmon-linux-test:latest .

echo "Running netmon in privileged container..."
docker run -d \
    --name netmon-linux-test \
    --privileged \
    --cap-add=ALL \
    -v /sys/kernel/debug:/sys/kernel/debug:ro \
    -v /sys/fs/bpf:/sys/fs/bpf:rw \
    -v /sys/fs/cgroup:/sys/fs/cgroup:ro \
    -p 9090:9090 \
    -p 8080:8080 \
    netmon-linux-test:latest

echo "Waiting for container to start..."
sleep 5

echo "Generating test traffic..."
# Run traffic generator
docker run -d --name traffic-gen --rm curlimages/curl:8.1.2 \
    sh -c 'while true; do 
        curl -s http://netmon-linux-test:8080/api/stats > /dev/null
        curl -s https://google.com > /dev/null
        curl -s https://github.com > /dev/null
        sleep 1
    done'

echo "Container started. Access points:"
echo "  - Metrics: http://localhost:9090/metrics"
echo "  - API: http://localhost:8080/api/flows"
echo "  - Example: http://localhost:8080/api/example"
echo ""
echo "View logs:"
echo "  docker logs -f netmon-linux-test"
echo ""
echo "Stop and cleanup:"
echo "  docker stop netmon-linux-test traffic-gen"
echo "  docker rm netmon-linux-test"