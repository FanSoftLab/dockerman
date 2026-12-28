# Code Style

## Formatting

```bash
# Format all Go files
go fmt ./...

# Or use gofumpt for stricter formatting
gofumpt -w .
```

## Linting

```bash
# Install golangci-lint v2
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest

# Run linter
golangci-lint run
```

`.golangci.yml` enables only linters that find bugs. To ignore a finding, add `//nolint:<linter> // <reason>`.

## Key Style Guidelines

1. **Package comments** — Every package must have a package comment (`// Package foo ...`)
2. **Function comments** — All exported functions must have doc comments starting with the function name
3. **Error handling** — Always handle errors, use `fmt.Errorf("context: %w", err)` for wrapping
4. **No panics** — Handle errors gracefully, no panics in production code
5. **Context propagation** — Pass `context.Context` through call chains
6. **Resource cleanup** — Use `defer` for resource cleanup, close responses
7. **Concurrency** — Use `sync.WaitGroup`, channels, or `errgroup` for concurrency

## Naming Conventions

- Follow Go standard naming (Effective Go, Go Code Review Comments)
- Use `snake_case` for file names
- Use `PascalCase` for exported types and functions
- Use `camelCase` for unexported fields and variables
- Boolean names read as conditions: `isEnabled`, `hasError`, `canRetry`
- Avoid generic names: `data`, `info`, `manager`, `handler` — be specific

## Comments

- Do not repeat what the code already makes obvious
- Explain *why* a non-obvious choice exists, which invariant must hold, or which limitation must be preserved
- Document non-obvious side effects, concurrency assumptions, workarounds, and compatibility constraints
- Keep comments synchronized with implementation
- Remove or correct comments that are stale or contradicted by the code
- Follow the language's required documentation-comment conventions for exported or public symbols

## Error Messages

Follow ASD-STE100 patterns:

- Error: `Cannot <action>: <cause>. <Recovery>.`
- Warning: `<Condition> may cause <effect>. <Action>.`
- Info: `<Action> completed. <Result>.`

## Commit Messages

Follow conventional commits:

```
feat: add resource history sparklines for containers
fix: fix mouse selection in tabbed sections
docs: update README with new keyboard shortcuts
```

- Start with imperative verb: Add, Fix, Remove, Update, Rename, Refactor
- One logical change per commit when practical
- Keep first line ≤ 72 characters
- Add body only when reason or impact needs explanation

## UI Messages

All user-facing strings (toasts, status line, help) must follow ASD-STE100:
- Imperative mood for actions
- Concrete, specific wording
- One main idea per message
- No vague terms ("some issue", "appropriate handling")

## Related

- [Development Setup](./DEVELOPMENT_SETUP.md) — Getting started
- [Architecture](./ARCHITECTURE.md) — System design
- [PR Guidelines](./PR_GUIDELINES.md) — Contribution workflow
