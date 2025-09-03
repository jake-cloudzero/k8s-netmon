# Variables
BINARY_NAME := netmon
DOCKER_IMAGE := netmon/ebpf-netmon
VERSION := 1.0.0
BUILD_DATE := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")

# Go build variables
GO := go
GOFLAGS := -v
LDFLAGS := -ldflags "-X main.version=$(VERSION) -X main.buildDate=$(BUILD_DATE) -X main.gitCommit=$(GIT_COMMIT)"

# Directories
BPF_DIR := bpf
PKG_DIR := pkg
CMD_DIR := cmd
BUILD_DIR := build
DIST_DIR := dist

# BPF compilation
CLANG := clang
CLANG_FLAGS := -O2 -g -Wall -Werror -target bpf -D__TARGET_ARCH_x86
CLANG_INCLUDES := -I$(BPF_DIR) -I/usr/include/x86_64-linux-gnu

# Default target
.PHONY: all
all: build

# Generate eBPF Go bindings
.PHONY: generate
generate:
	@echo "Generating eBPF Go bindings..."
	cd $(PKG_DIR)/ebpf && go generate

# Build eBPF programs
.PHONY: bpf
bpf:
	@echo "Building eBPF programs..."
	@mkdir -p $(BUILD_DIR)/bpf
	$(CLANG) $(CLANG_FLAGS) $(CLANG_INCLUDES) -c $(BPF_DIR)/tc_monitor.c -o $(BUILD_DIR)/bpf/tc_monitor.o
	$(CLANG) $(CLANG_FLAGS) $(CLANG_INCLUDES) -c $(BPF_DIR)/socket_monitor.c -o $(BUILD_DIR)/bpf/socket_monitor.o

# Build Go binary
.PHONY: build
build: generate bpf
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_DIR)/netmon/main.go

# Build for multiple platforms
.PHONY: build-all
build-all: generate bpf
	@echo "Building for multiple platforms..."
	@mkdir -p $(DIST_DIR)
	# Linux AMD64
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build $(GOFLAGS) $(LDFLAGS) \
		-o $(DIST_DIR)/$(BINARY_NAME)-linux-amd64 $(CMD_DIR)/netmon/main.go
	# Linux ARM64
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build $(GOFLAGS) $(LDFLAGS) \
		-o $(DIST_DIR)/$(BINARY_NAME)-linux-arm64 $(CMD_DIR)/netmon/main.go

# Run tests
.PHONY: test
test:
	@echo "Running unit tests..."
	$(GO) test -v -race -coverprofile=coverage.out ./pkg/...

# Run integration tests
.PHONY: test-integration
test-integration:
	@echo "Running integration tests..."
	$(GO) test -v -tags=integration ./tests/integration/...

# Run all tests
.PHONY: test-all
test-all: test test-integration

# Run linters
.PHONY: lint
lint:
	@echo "Running linters..."
	@which golangci-lint > /dev/null || (echo "golangci-lint not found, installing..." && go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest)
	golangci-lint run ./...

# Format code
.PHONY: fmt
fmt:
	@echo "Formatting code..."
	$(GO) fmt ./...
	clang-format -i $(BPF_DIR)/*.c $(BPF_DIR)/*.h

# Build Docker image
.PHONY: docker-build
docker-build:
	@echo "Building Docker image..."
	docker build -t $(DOCKER_IMAGE):$(VERSION) -t $(DOCKER_IMAGE):latest .

# Push Docker image
.PHONY: docker-push
docker-push:
	@echo "Pushing Docker image..."
	docker push $(DOCKER_IMAGE):$(VERSION)
	docker push $(DOCKER_IMAGE):latest

# Install binary
.PHONY: install
install: build
	@echo "Installing $(BINARY_NAME)..."
	@mkdir -p /usr/local/bin
	@cp $(BUILD_DIR)/$(BINARY_NAME) /usr/local/bin/

# Uninstall binary
.PHONY: uninstall
uninstall:
	@echo "Uninstalling $(BINARY_NAME)..."
	@rm -f /usr/local/bin/$(BINARY_NAME)

# Clean build artifacts
.PHONY: clean
clean:
	@echo "Cleaning build artifacts..."
	@rm -rf $(BUILD_DIR) $(DIST_DIR)
	@rm -f coverage.out
	@rm -f $(PKG_DIR)/ebpf/*_bpfel.go $(PKG_DIR)/ebpf/*_bpfeb.go

# Create sample configuration
.PHONY: config-sample
config-sample:
	@echo "Creating sample configuration..."
	@mkdir -p $(BUILD_DIR)/config
	@cp deployments/kubernetes/config-sample.yaml $(BUILD_DIR)/config/

# Run local development
.PHONY: run
run: build config-sample
	@echo "Running $(BINARY_NAME) locally..."
	sudo $(BUILD_DIR)/$(BINARY_NAME) --config=$(BUILD_DIR)/config/config-sample.yaml

# Development setup
.PHONY: dev-setup
dev-setup:
	@echo "Setting up development environment..."
	@echo "Installing dependencies..."
	$(GO) mod download
	@echo "Installing tools..."
	$(GO) install github.com/cilium/ebpf/cmd/bpf2go@latest
	@echo "Installing BPF development packages..."
	@echo "Please ensure you have installed:"
	@echo "  - clang (>= 10)"
	@echo "  - llvm (>= 10)"
	@echo "  - libbpf-dev"
	@echo "  - linux-headers"

# Generate test coverage report
.PHONY: coverage
coverage: test
	@echo "Generating coverage report..."
	$(GO) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report generated: coverage.html"

# Verify dependencies
.PHONY: verify
verify:
	@echo "Verifying dependencies..."
	$(GO) mod verify
	$(GO) mod tidy

# CI/CD targets
.PHONY: ci
ci: verify lint test build

.PHONY: cd
cd: ci docker-build docker-push

# Help
.PHONY: help
help:
	@echo "Available targets:"
	@echo "  all              - Build everything (default)"
	@echo "  generate         - Generate eBPF Go bindings"
	@echo "  bpf              - Build eBPF programs"
	@echo "  build            - Build the Go binary"
	@echo "  build-all        - Build for multiple platforms"
	@echo "  test             - Run unit tests"
	@echo "  test-integration - Run integration tests"
	@echo "  test-all         - Run all tests"
	@echo "  lint             - Run linters"
	@echo "  fmt              - Format code"
	@echo "  docker-build     - Build Docker image"
	@echo "  docker-push      - Push Docker image"
	@echo "  install          - Install binary to /usr/local/bin"
	@echo "  uninstall        - Uninstall binary"
	@echo "  clean            - Clean build artifacts"
	@echo "  config-sample    - Create sample configuration"
	@echo "  run              - Run locally with sample config"
	@echo "  dev-setup        - Setup development environment"
	@echo "  coverage         - Generate test coverage report"
	@echo "  verify           - Verify dependencies"
	@echo "  ci               - Run CI pipeline"
	@echo "  cd               - Run CD pipeline"
	@echo "  help             - Show this help message"