# Architecture Overview

## Core Concepts

- **Model-View-Update (MVU)** pattern using Bubble Tea
- **Embedded State** — Model embeds multiple state structs via Go embedding
- **Embedded Functions** — Methods promoted from embedded structs
- **Commands** — Async operations via `tea.Cmd`
- **Messages** — Async responses via message types

## Key Types

- **Model** — Main application state (embeds all state structs)
- **DockerService** — Docker operations as `tea.Cmd` factories
- **Domain Types** — Pure data types in `internal/domain/`
- **Commands/Messages** — Async operations via tea.Cmd/tea.Msg

## State Management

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

## Message Flow

1. User input → `Update()` receives `tea.Msg`
2. `Update()` dispatches to per-domain handlers (`messages_*.go`)
3. Handlers return follow-up `tea.Cmd` for async work
4. Async work completes → DockerService sends result message
5. Handler processes result → updates state
6. `View()` renders new frame

## Task Queue

`internal/ui/ops.go` owns every user-visible task. Start one with `m.startOp(kind, label, steps...)`; do not return a long-running service command directly.

- **Kind** decides what can overlap: `opPlain`, `opLifecycle`, `opCacheCleanup`, `opCleanup`, `opExclusive`. See `conflictsWith`
- A task that conflicts with an earlier one waits in `m.ops`
- **Steps** run one after another. A failed step does not stop the next ones
- Each result returns as `opResultMsg` with the task ID, so one task cannot end another. The inner message then goes through `Update()`
- To let the user stop a task, use `m.startTask` (or `m.newTask` for many steps) and pass its context to each step that is safe to interrupt. Use `m.startOp` if a stop midway can lose data
- Engine commands from `CommandContext` get SIGINT when the context ends, and a kill after `InterruptGrace`
- Write host files with `writeWhole`, so an interrupted task leaves no partial file
- Compose Watch is a task without an end. It has its own footer mark, and a cleanup is refused while it runs
- `StopTasks()` interrupts the tasks on quit and waits for them
- `opRunning`, `opLabel`, `opTotal` and `opDone` are derived for the footer. Do not set them in message handlers

## Docker Service

`DockerService` calls the daemon through `DockerClient` (`internal/docker/client.go`). `DockerClient` combines six role interfaces, so tests can use a mock:

- `SystemClient`: engine information and disk usage
- `ContainerClient`: container lifecycle, logs, stats, exec and files
- `ImageClient`: list, pull, tag, history, search and prune
- `NetworkClient`: list, create, inspect, remove and prune
- `VolumeClient`: list, create, inspect, remove and prune
- `EventsClient`: event stream

Some operations run the `docker` or `podman` CLI instead: compose, shell, system prune, and volume backup and restore.
`runtime.go` detects the engine and builds these commands.

Get the client with `d.api()`, not from the `cli` field: a context switch can replace it at any time.
`switchClient` changes the client and the CLI host together.

## Adding New Features

1. **Define domain types** in `internal/domain/types.go`
2. **Add Docker commands** in `internal/docker/` (e.g., `*_ext.go`)
3. **Add UI state** in `internal/ui/model_state.go` (embedded struct)
4. **Add UI logic** in `internal/ui/` (e.g., `images.go`, `volumes.go`)
5. **Wire up in `model.go`** — Update `Init`, `Update`, `View`
6. **Add tests** in corresponding `*_test.go` files

## Concurrency

- `errgroup` for parallel fetches
- Proper context propagation through call chains
- Channels for streaming (logs, events, pull progress)
- Log streams are batched: `pumpLogStream` (`internal/docker/service.go`)
  joins lines split across reads and sends them at most every 50 ms
  (`logBatchInterval`). The UI does not redraw on each read

## Rendering

- `logPane` (`internal/ui/logpane.go`) is a virtualized log viewer. Each frame
  wraps and styles only the visible lines, so frame cost does not grow with
  the buffer size
- `handleTabNavKeys` (`internal/ui/tab_nav.go`) runs before the per-tab key
  handlers. No tab can capture `[` / `]`, `Tab` or `←` / `→`
- `View()` passes each frame through `stripUnsafeEscapes` (`internal/ui/sanitize.go`), so
  text from containers cannot control the terminal
- The workspace frame fits the terminal exactly; `frame_fit_test.go` checks it

## Error Handling

- Always handle errors, use `fmt.Errorf("context: %w", err)` for wrapping
- No panics in production code
- Structured error types in `internal/docker/`

## Resource Cleanup

- `defer` for response bodies, connections
- `tea.Cmd` cleanup on modal close
- Graceful shutdown on SIGTERM/SIGINT

## Testing

- Unit tests: `*_test.go` — pure logic, fast
- Integration tests: require Docker daemon, tagged `integration`
- UI tests: test Bubble Tea model behavior
- Benchmarks: `BenchmarkView` for frame rendering

## Related

- [Development Setup](./DEVELOPMENT_SETUP.md) — Getting started
- [Code Style](./CODE_STYLE.md) — Formatting and linting
- [PR Guidelines](./PR_GUIDELINES.md) — Contribution workflow
