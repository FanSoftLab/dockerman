# Contributing to Dockerman

Thank you for your interest in contributing to Dockerman! This guide will help you get started with development.

## Development Setup

### Prerequisites

- **Go 1.26.7+** - [Install Go](https://go.dev/doc/install)
- **Docker** - Running Docker daemon for integration tests
- **Make** - For build automation

### Quick Start

```bash
# Clone the repository
git clone https://github.com/nikolya/dockerman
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

### Development Commands

```bash
# Run all tests
go test -count=1 ./...

# Run specific package tests
go test -count=1 ./internal/...
go test -count=1 ./internal/ui/...
go test -count=1 ./internal/docker/...
go test -count=1 ./internal/domain/...

# Run with verbose output
go test -v ./internal/ui/...

# Run specific test
go test -v -run TestSanitizeImageRepo ./internal/ui/

# Build with race detector
go build -race -o dockerman ./cmd/dockerman

# Run with race detector
go test -race ./...

# Format code
go fmt ./...

# Vet code
go vet ./...

# Lint (requires golangci-lint)
golangci-lint run
```

##### Performance & Security Gates

```bash
# Frame benchmarks (BenchmarkView is the whole-frame metric); compare with benchstat
go test -run '^$' -bench BenchmarkView -benchmem -count=6 ./internal/ui/ | tee /tmp/report-new.txt
benchstat /tmp/report-old.txt /tmp/report-new.txt

# Known-vulnerability scan (stdlib + modules), symbol-level reachability
govulncheck ./...
```

# Running the Application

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
    └── docker/               # Engine API + docker/compose CLI wrappers
    │   ├── client.go         # DockerClient = 6 role interfaces (System/Container/Image/Network/Volume/Events)
    │   ├── service.go        # DockerService: every UI action as an async tea.Cmd
    │   ├── *_ext.go          # per-resource command groups
    │   ├── volumes_archive_security.go  # tar-slip pre-flight for volume restore
    │   └── types_v28_compat.go          # aliases bridging the docker v28 type reshuffle
    └── ui/                   # Bubble Tea interface
        ├── model.go          # Model struct + section renderers
        ├── update.go         # the update loop (message switch)
        ├── messages_*.go     # per-domain message handlers
        ├── section_keys.go   # per-section key routing
        ├── modal_keys.go modal_dispatch.go modal_view*.go
        ├── images.go volumes.go compose.go   # tabbed workspaces
        ├── table_view.go layout.go styles.go resource_format.go
        └── model_state.go    # embedded state structs
```


## Running Tests

```bash
# All tests
go test -count=1 ./...

# Specific packages
go test -count=1 ./internal/ui/...
go test -count=1 ./internal/docker/...
go test -count=1 ./internal/domain/...

# With coverage
go test -cover ./...

# Race detector
go test -race ./...
```

### Test Categories

- **Unit Tests** (`*_test.go`): Pure logic tests, fast
- **Integration Tests** (`*_test.go` with Docker): Require Docker daemon
- **UI Tests**: Test Bubble Tea model behavior

Run integration tests only:
```bash
go test -count=1 -tags=integration ./...
```

## Code Style

### Formatting

```bash
# Format all Go files
go fmt ./...

# Or use gofumpt for stricter formatting
gofumpt -w .
```

### Linting

```bash
# Install golangci-lint
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest

# Run linter
golangci-lint run
```

### Key Style Guidelines

1. **Package comments** - Every package must have a package comment (`// Package foo ...`)
2. **Function comments** - All exported functions must have doc comments starting with the function name
3. **Error handling** - Always handle errors, use `fmt.Errorf("context: %w", err)` for wrapping
3. **No panics** - Handle errors gracefully, no panics in production code
3. **Context propagation** - Pass `context.Context` through call chains
4. **Resource cleanup** - Use `defer` for resource cleanup, close responses
5. **Concurrency** - Use `sync.WaitGroup`, channels, or `errgroup` for concurrency

## Code Review Guidelines

### Before Submitting a PR

1. **Tests pass**: `go test -count=1 ./...`
2. **Code builds**: `go build ./...`
3. **Vet passes**: `go vet ./...`
4. **Format**: `go fmt ./...`
5. **No lint errors**: `golangci-lint run`
6. **Tests updated**: Add/update tests for new functionality

### PR Checklist

- [ ] Tests pass locally
- [ ] Code formatted with `go fmt`
- [ ] `go vet` passes
- [ ] No lint errors
- [ ] Tests added for new functionality
- [ ] Documentation updated (README, comments, etc.)
- [ ] CHANGELOG.md updated

### Commit Messages

Follow conventional commits:

```
feat: add resource history sparklines for containers
fix: fix mouse selection in tabbed sections
docs: update README with new keyboard shortcuts
```

## Architecture Overview

### Core Concepts

- **Model-View-Update** (MVU) pattern using Bubble Tea
- **Embedded State** - Model embeds multiple state structs via Go embedding
- **Embedded Functions** - Methods promoted from embedded structs
- **Commands** - Async operations via `tea.Cmd`
- **Messages** - Async responses via message types

### Key Types

- **Model** - Main application state (embeds all state structs)
- **DockerService** - Docker API operations (interface for testing)
- **Domain Types** - Pure data types in `internal/domain/`
- **Commands/Messages** - Async operations via tea.Cmd/tea.Msg

### State Management

The model uses embedded structs for different concerns:

```go
type Model struct {
    NavigationState   // Section, tab, focus
    ContainerState    // Containers, selection, history
    ImageState        // Images, search, detail
    VolumeState       // Volumes, browse state
    ComposeState      // Compose stacks, services
    NetworkState      // Networks
    SystemState       // System stats, resource history
    ModalState        // Modal state, operation progress
    LogState          // Log streaming state
    // ... more
}
```

### Adding New Features

1. **Define domain types** in `internal/domain/types.go`
2. **Add Docker commands** in `internal/docker/` (e.g., `*_ext.go`)
3. **Add UI state** in `internal/ui/model_state.go` (embedded struct)
4. **Add UI logic** in `internal/ui/` (e.g., `images.go`, `volumes.go`)
5. **Wire up in `model.go`** - Update `Init`, `Update`, `View`
5. **Add tests** in corresponding `*_test.go` files

## Reporting Issues

### Bug Reports

Include:
- Go version (`go version`)
- Docker version (`docker version`)
- OS/Architecture
- Steps to reproduce
- Expected vs actual behavior
- Logs (run with `dockerman 2>&1 | tee log.txt`)

### Feature Requests

Describe:
- Problem being solved
- Proposed solution
- Alternatives considered
- UI/UX considerations

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](https://www.contributor-covenant.org/version/2/1/code_of_conduct/). By participating, you agree to uphold this code.

## License

By contributing, you agree that your contributions will be licensed under the MIT License.