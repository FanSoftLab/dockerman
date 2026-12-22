# Contributing to Dockerman

Thank you for your interest in contributing to Dockerman! This guide will help you get started with development.

## Quick Links

| Topic | Document |
|-------|----------|
| Development setup | [docs/DEVELOPMENT_SETUP.md](./docs/DEVELOPMENT_SETUP.md) |
| Architecture overview | [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) |
| Code style | [docs/CODE_STYLE.md](./docs/CODE_STYLE.md) |
| PR guidelines | [docs/PR_GUIDELINES.md](./docs/PR_GUIDELINES.md) |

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

## Before Submitting a PR

1. **Tests pass**: `go test -count=1 ./...`
2. **Code builds**: `go build ./...`
3. **Vet passes**: `go vet ./...`
4. **Format**: `go fmt ./...`
5. **No lint errors**: `golangci-lint run`
6. **Tests updated**: Add/update tests for new functionality
7. **Documentation updated**: See relevant docs in `docs/`
8. **CHANGELOG.md updated**: Add entry under Unreleased
9. **Licenses updated**: If `go.mod` or the Go version changed, run `make licenses`

## Commit Messages

Follow conventional commits:

```
feat: add resource history sparklines for containers
fix: fix mouse selection in tabbed sections
docs: update README with new keyboard shortcuts
```

## Code of Conduct

This project follows the [Code of Conduct](./CODE_OF_CONDUCT.md). By participating, you agree to uphold this code.

## License

By contributing, you agree that your contributions will be licensed under the MIT License.
