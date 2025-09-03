# Build stage
FROM golang:1.21-bullseye AS builder

# Install build dependencies
RUN apt-get update && apt-get install -y \
    clang \
    llvm \
    libbpf-dev \
    linux-headers-amd64 \
    make \
    && rm -rf /var/lib/apt/lists/*

# Set working directory
WORKDIR /build

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Generate eBPF bindings and build
RUN make build

# Runtime stage
FROM debian:bullseye-slim

# Install runtime dependencies
RUN apt-get update && apt-get install -y \
    ca-certificates \
    iproute2 \
    && rm -rf /var/lib/apt/lists/*

# Create non-root user (note: eBPF requires root for loading programs)
RUN useradd -r -u 1000 -s /bin/false netmon

# Copy binary from builder
COPY --from=builder /build/build/netmon /usr/local/bin/netmon

# Create config directory
RUN mkdir -p /etc/netmon && chown netmon:netmon /etc/netmon

# Copy default config
COPY deployments/kubernetes/config-sample.yaml /etc/netmon/config.yaml

# Health check
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD curl -f http://localhost:9090/health || exit 1

# Expose metrics port
EXPOSE 9090

# Note: We need to run as root for eBPF
USER root

# Default command
ENTRYPOINT ["/usr/local/bin/netmon"]
CMD ["--config", "/etc/netmon/config.yaml"]