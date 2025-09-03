# Top-level Makefile that delegates to src/Makefile

.PHONY: all
all:
	$(MAKE) -C src all

.PHONY: build
build:
	$(MAKE) -C src build

.PHONY: test
test:
	$(MAKE) -C src test

.PHONY: clean
clean:
	$(MAKE) -C src clean

.PHONY: docker-build
docker-build:
	$(MAKE) -C src docker-build

.PHONY: benchmark
benchmark:
	$(MAKE) -C src benchmark

.PHONY: help
help:
	@echo "NetMon - High-Performance eBPF Network Monitor"
	@echo ""
	@echo "Available targets:"
	@echo "  build        - Build the NetMon binary"
	@echo "  test         - Run tests"
	@echo "  benchmark    - Run benchmarks"
	@echo "  docker-build - Build Docker image"
	@echo "  clean        - Clean build artifacts"
	@echo ""
	@echo "For more targets, run: make -C src help"

# Pass through any other targets
%:
	$(MAKE) -C src $@