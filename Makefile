# Dockerman Makefile
# Common development tasks

.PHONY: help build test test-race test-cover lint fmt vet clean install release check

# Default target
help:
	@echo "Dockerman - Terminal-based Docker management TUI"
	@echo ""
	@echo "Available targets:"
	@echo "  build       - Build the binary"
	@echo "  test        - Run all tests"
	@echo "  test-race   - Run tests with race detector"
	@echo "  test-cover  - Run tests with coverage"
	@echo "  lint        - Run golangci-lint"
	@echo "  fmt         - Format code with go fmt"
	@echo "  vet         - Run go vet"
	@echo "  clean       - Clean build artifacts"
	@echo "  install     - Install binary to GOPATH/bin"
	@echo "  release     - Build release with GoReleaser (snapshot)"
	@echo "  check       - Run all checks (fmt, vet, lint, test)"
	@echo "  deps        - Download and verify dependencies"
	@echo "  bench       - Run benchmarks"

# Build the binary
build:
	go build -o dockerman ./cmd/dockerman

# Build with race detector
build-race:
	go build -race -o dockerman ./cmd/dockerman

# Run all tests
test:
	go test -count=1 ./...

# Run tests with race detector
test-race:
	go test -race ./...

# Run tests with coverage
test-cover:
	go test -cover ./...

# Run specific package tests
test-ui:
	go test -count=1 ./internal/ui/...

test-docker:
	go test -count=1 ./internal/docker/...

test-domain:
	go test -count=1 ./internal/domain/...

# Run integration tests (requires Docker daemon)
test-integration:
	go test -count=1 -tags=integration ./...

# Run benchmarks
bench:
	go test -run '^$$' -bench BenchmarkView -benchmem -count=6 ./internal/ui/ | tee /tmp/bench-new.txt
	@if [ -f /tmp/bench-old.txt ]; then benchstat /tmp/bench-old.txt /tmp/bench-new.txt; fi

# Format code
fmt:
	go fmt ./...

# Format with gofumpt (stricter)
fmt-strict:
	gofumpt -w .

# Run go vet
vet:
	go vet ./...

# Run golangci-lint
lint:
	golangci-lint run

# Clean build artifacts
clean:
	rm -f dockerman
	rm -f coverage.out
	rm -f test_results.log
	go clean -modcache

# Install binary to GOPATH/bin
install: build
	go install ./cmd/dockerman

# Download and verify dependencies
deps:
	go mod download
	go mod verify
	go mod tidy

# Run all checks
check: fmt vet lint test

# Build release with GoReleaser (snapshot)
release:
	goreleaser release --snapshot --clean

# Run vulnerability scan
vuln:
	govulncheck ./...

# Generate shell completions (requires built binary)
completions: build
	./dockerman completion bash > /tmp/dockerman.bash
	./dockerman completion zsh > /tmp/dockerman.zsh
	./dockerman completion fish > /tmp/dockerman.fish
	@echo "Completions generated in /tmp/"
	@echo "  bash: source /tmp/dockerman.bash"
	@echo "  zsh:  source /tmp/dockerman.zsh"
	@echo "  fish: source /tmp/dockerman.fish"

# Development run
run: build
	./dockerman

# Run with race detector
run-race: build-race
	./dockerman
