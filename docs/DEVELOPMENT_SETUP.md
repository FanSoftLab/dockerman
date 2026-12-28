# Development Setup

## Prerequisites

- **Go 1.27+** — [Install Go](https://go.dev/doc/install). `go.mod` sets the toolchain to 1.27.5 for its security fixes
- **Docker** — Running Docker daemon for integration tests
- **Make** — For build automation

## Quick Start

```bash
# Clone the repository
git clone https://github.com/FanSoftLab/dockerman
cd dockerman

# Install dependencies
go mod download

# Run tests
go test -count=1 ./...

# Build binary
go build -o dockerman ./cmd/dockerman

# Run the application
./dockerman
```

## Development Commands

### Run All Tests

```bash
go test -count=1 ./...
```

### Run Specific Package Tests

```bash
go test -count=1 ./internal/...
go test -count=1 ./internal/ui/...
go test -count=1 ./internal/docker/...
go test -count=1 ./internal/domain/...
```

### Run with Verbose Output

```bash
go test -v ./internal/ui/...
```

### Run Specific Test

```bash
go test -v -run TestSanitizeImageRepo ./internal/ui/
```

### Build with Race Detector

```bash
go build -race -o dockerman ./cmd/dockerman
```

### Run with Race Detector

```bash
go test -race ./...
```

### Format Code

```bash
# Format all Go files
go fmt ./...

# Or use gofumpt for stricter formatting
gofumpt -w .
```

### Vet Code

```bash
go vet ./...
```

### Lint (requires golangci-lint)

```bash
# Install golangci-lint v2
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest

# Run linter
golangci-lint run
```

### Integration Tests

These tests need a running daemon. They create and remove containers.

```bash
make test-integration
```

### Performance & Security Gates

```bash
# Frame benchmarks (BenchmarkView is the whole-frame metric); compare with benchstat
go test -run '^$' -bench BenchmarkView -benchmem -count=6 ./internal/ui/ | tee /tmp/report-new.txt
benchstat /tmp/report-old.txt /tmp/report-new.txt

# Known-vulnerability scan (stdlib + modules), symbol-level reachability
govulncheck ./...
```

## Running the Application

```bash
# Build and run
go build -o dockerman ./cmd/dockerman
./dockerman

# Or run directly with Go
go run ./cmd/dockerman
```

## Project Structure

One file per concern; the name is the contract:

```
dockerman/
├── cmd/dockerman/            # entry point (tea.NewProgram, signal handling)
└── internal/
    ├── domain/               # pure stdlib-only types + pure functions (no cycles)
    │   ├── types.go          # Section/Tab enums, item structs, wire-tagged prefs types
    │   ├── resource_history.go  # O(1) ring buffer + windowed averages
    │   ├── alerts.go cleanup_policy.go netconn.go
    ├── docker/               # Engine API + docker/compose CLI wrappers
    │   ├── client.go         # DockerClient = 6 role interfaces (System/Container/Image/Network/Volume/Events)
    │   ├── service.go        # DockerService: every UI action as an async tea.Cmd
    │   ├── session.go        # current client, context switch, exec with exit code
    │   ├── extract.go        # safe archive extraction, `ls` line parser
    │   ├── *_ext.go          # per-resource command groups
    │   ├── volumes_archive_security.go  # tar-slip pre-flight for volume restore
    │   └── types_v28_compat.go          # aliases bridging the docker v28 type reshuffle
    └── ui/                   # Bubble Tea interface
        ├── model.go          # Model struct + section renderers
        ├── update.go         # the update loop (message switch)
        ├── messages_*.go     # per-domain message handlers
        ├── section_keys.go   # per-section key routing
        ├── ops.go            # task queue: conflicts, steps, progress, quit check
        ├── tasks.go          # task list, stop, compose watch
        ├── editor.go         # file editor: exact round trip of content
        ├── sanitize.go       # removes unsafe terminal sequences
        ├── modal_keys.go modal_dispatch.go modal_view*.go
        ├── images.go volumes.go compose.go   # tabbed workspaces
        ├── tab_nav.go action_bar.go logpane.go logs_view.go
        ├── table_view.go layout.go styles.go resource_format.go
        └── model_state.go    # embedded state structs
```

## Related

- [Architecture](./ARCHITECTURE.md) — System design
- [Code Style](./CODE_STYLE.md) — Formatting and linting rules
- [PR Guidelines](./PR_GUIDELINES.md) — Contribution workflow
