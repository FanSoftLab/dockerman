# Changelog

All notable, user-visible changes to dockerman are documented here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/); internal
refactors live in commit history.

## [1.2.0] - 2026-10-29

### Added
- **User-configurable keybindings**: Rebind global actions (quit, help, palette, refresh, split, sort, filter, action bar) via `~/.config/dockerman/prefs.json` or the Diagnostics → Alerts UI. Rebound keys work alongside built-ins and never interfere with text input.
- **Podman support**: Auto-detects Docker or Podman daemon. Force engine with `DOCKERMAN_ENGINE=podman|docker` or `DOCKER_HOST`. CLI operations call the matching binary (`docker` or `podman`).
- **Command palette** (`Ctrl+K`): Fuzzy search over all actions with key hints. Press `?` for context-sensitive help cheatsheet per section/tab.
- **Context-sensitive help** (`?`): Shows relevant shortcuts for the current section and tab.
- **Table sorting and filtering**: Press `S` to cycle sort columns, `r` to toggle direction, `/` for quick-find filter on any list section.
- **Compose stack management**: Up, Down, Restart, Pull, Build, Watch, Scale individual services. Tabs for Details (aggregate + per-service CPU/MEM/NET), Configuration, Logs, Services, Containers, Images, Volumes.
- **Volume backup and restore**: Browse volume files, create tar archives, restore with tar-slip protection.
- **Diagnostics hub**: Disk usage breakdown (images, containers, volumes, build cache), cleanup actions (prune system, images, volumes, networks, build cache), connectivity tests (DNS, registry, daemon), diagnostic reports.
- **Real-time resource monitoring**: CPU, Memory, Network, Disk I/O sparklines for containers and host. Resource history ring buffer (60 samples).
- **Container file browser**: Read-only dual-pane explorer (local ↔ container) with directory navigation.
- **Image history and layer view**: Layer-by-layer breakdown with size and commands. List containers using each image.
- **Network inspection**: Subnet, gateway, driver, scope, connected containers.
- **Event stream** (Section 8): Real-time Docker events with filtering by container, image, network, volume, type.
- **Mouse support**: Click sidebar items, tab bars, list items, double-click directories in file browsers, scroll with wheel.
- **Master-detail split view** (`z`): Toggle 45/55 split for list + detail panes (opt-in via prefs, requires ≥90 column workspace).
- **Toast notifications**: Transient colored toasts for info, warning, error, success. Click to dismiss.
- **Operation progress indicator**: Footer spinner and step bar for long-running actions (cleanup, copy, prune).
- **Container limits and restart policy**: Set CPU, memory, PIDs limits and restart policy in one modal.
- **Container rename, commit, recreate, export** actions.
- **Image tag, push, search** actions.
- **Cleanup policies**: Persisted, configurable policies for automated pruning (system, images, volumes, networks, build cache) with age filters and keep-last counts.
- **Alert thresholds**: Configurable CPU, memory, disk, Docker storage, build cache thresholds with colored badges in System and Diagnostics.
- **Log filtering**: Timestamps, tail, since/until, level (error/warn/info/debug), regex, pause, JSON mode, dim non-matches, rate limit.
- **Events filtering**: Filter by container, image, network, volume, service, type.
- **Docker context switching**: Switch between Docker contexts from the UI.
- **Swarm status view**: Inspect swarm status when available.
- **Diagnostic report generation**: Snapshot of daemon, disk, counts, events, alerts — save to file.
- **Environment variable manager**: Edit container env, import/export `.env` files, compare against baseline, secret masking.

### Changed
- **Go version**: Updated from 1.26 to 1.27.
- **Docker client**: Updated from v25.0.13 to v28.5.2 (with v28 type compatibility aliases).
- **Preferences wire format**: JSON field names pinned by struct tags and locked by `TestPrefsWireKeysAreStable` — upgrades cannot orphan existing `prefs.json`.
- **Section navigation order**: Resources (Containers, Images, Volumes, Networks, Compose) first, then observation (Events, System, Diagnostics). Numeric shortcuts 1–8 match sidebar order.
- **Tab navigation**: `Alt+1..8` for sections, `Alt+1..7` for tabs within section. Tab bar clickable.
- **Selection persistence**: Selection follows entity identity across background re-sorts and refreshes (containers, images, volumes, networks, compose stacks).
- **Log streaming**: Push-based, follows by default, configurable filter, pause/resume.
- **Compose logs**: Aggregate + per-service, with filtering and search.
- **Resource history**: O(1) ring buffer, windowed averages, per-container and host/Docker aggregate series.
- **Modal safety**: Risk-based confirm dialogs (Safe/Moderate/Aggressive badges). Destructive actions default to Cancel. Backdrop click cancels, never confirms.
- **Progress feedback**: Long operations run behind progress modal that closes on completion; summary lands in status line.
- **Buildx cache prune**: Docker-only feature; Podman shows clear error message.
- **File permissions**: Hardened file perms, probe targets before operations.
- **UI rendering**: Memoized footer, header, sidebar, detail, sparklines — reduces frame cost significantly.
- **Table rendering**: `strings.Builder`-based rows, column width budgeting, horizontal clipping instead of wrap.
- **Architecture**: Model-View-Update with embedded state structs (NavigationState, ContainerState, ImageState, VolumeState, ComposeState, NetworkState, SystemState, ModalState, LogState, FileMgrState, PrefsState, ToastState, DiagnosticsState, EventsState, NetConnState, EnvState). DockerService exposes six role interfaces (System, Container, Image, Network, Volume, Events) for testability.

### Fixed
- **Nil-service startup guard**: App starts in degraded mode (renders, handles keys safely) when Docker daemon unreachable.
- **Degraded model**: `q` / `Ctrl+C` / `Esc` always quit, even without daemon.
- **Footer overflow**: Multi-line status messages no longer shift mouse hit-testing or shrink workspace.
- **Workspace height clamping**: Long lists cannot break mouse hit-testing.
- **Operation modal**: Closes on completion, no longer dumps raw command output to UI.
- **Log rendering**: Initial load paints once silently; tail stays visible during follow.
- **Mouse interaction**: Clicks select correctly across tabs and sections; wheel scrolls logs, inspect, file browsers.
- **Volume archive validation**: Tar-slip pre-flight check before restore (security).
- **Container selection sync**: Selected container ID tracks across sorts/refreshes; file browser multi-selection clears on container change.
- **Compose sub-list focus**: Click hit-testing matches rendered rows; keyboard navigation respects sub-list focus.
- **Diagnostics Actions hub**: Clickable action rows with risk badges; hub selection persists across volume refreshes.
- **Resource history reset**: Series resets when selected container changes.
- **Quick-find filter**: Per-section filter; leaving a section drops its filter.
- **Tab content reload**: Entering a tabbed workspace starts on first tab; compose payloads refetch on tab entry.
- **Split detail suppression**: Automatically disabled below 90-column workspace floor.
- **Alert banner**: Clamped to one terminal line; computeLayout measures real footer height.

### Security
- **Volume restore tar-slip protection**: Validates archive entries before extraction (path traversal prevention).
- **File permission hardening**: Probes targets, enforces safe permissions on config and exported files.
- **Moby AuthZ findings**: Two N/A findings documented and accepted (no AuthZ plugin in use).

### Removed
- Nothing removed in this release.

## [1.1.0] - 2026-08-15

### Added
- **Container tabs**: Details, Logs, Top (processes), Env, Files, Diagnostics.
- **Image tabs**: Details, History, Containers using image.
- **Volume tabs**: Details, Files (browse).
- **Diagnostics tabs**: Alerts, History, Storage analyzer, Actions hub.
- **Compose tabs**: Details, Configuration, Logs, Services, Containers, Images, Volumes.
- **System overview**: Host CPU, Memory, Disk, Docker Engine info.
- **Container actions**: Start, Stop, Restart, Pause, Remove, Shell (exec), Inspect, Logs.
- **Image actions**: Pull, Tag, Push, Save, Remove, Prune.
- **Volume actions**: Create, Remove, Browse, Orphan detection.
- **Network actions**: Create, Inspect, Remove.
- **Compose actions**: Up, Down, Restart, Pull, Build.
- **Keyboard shortcuts**: Global (Tab, 1-8, ?, Ctrl+K, ., /, z, q/Esc) and section-specific.
- **Configuration persistence**: `~/.config/dockerman/prefs.json` with sort prefs, last section, thresholds.
- **Environment variable overrides**: `DOCKERMAN_ENGINE`, `DOCKER_HOST`, `DOCKER_CONFIG`, `XDG_RUNTIME_DIR`.
- **Build automation**: `build.sh` with multi-stage Dockerfile, GoReleaser config.
- **CI/CD**: GitHub Actions workflow for test, lint, vet, race detection, govulncheck.

### Changed
- **Project structure**: `cmd/dockerman` entry point, `internal/domain` (pure types), `internal/docker` (engine API), `internal/ui` (Bubble Tea).
- **Docker service**: Composed from six role interfaces for testability.
- **Message handling**: Split into per-domain `messages_*.go` files.

### Fixed
- **Concurrency safety**: `errgroup` for parallel fetches, proper context propagation.
- **Resource cleanup**: `defer` for response bodies, connections.
- **Error handling**: Wrapped errors with context, no panics in production code.

## [1.0.0] - 2026-06-01

### Added
- Initial release of dockerman TUI.
- Container, Image, Volume, Network listing and basic management.
- Docker daemon connection with socket auto-detection.
- Basic keyboard navigation and help.
- Configuration file with sort preferences.
- MIT License.

---

## Upgrade Notes

### From 1.1.x to 1.2.0
- **No breaking changes** to configuration. `prefs.json` wire keys are stable.
- New optional fields in `prefs.json` (keybinds, cleanupPolicies, thresholds) get defaults on first run.
- Podman users: ensure `podman.socket` is enabled and `DOCKER_HOST` points to it, or set `DOCKERMAN_ENGINE=podman`.
- Compose stacks require `com.docker.compose.*` or `io.podman.compose.*` labels to appear in the Compose section.

### From 1.0.x to 1.1.0
- Configuration file location changed to `~/.config/dockerman/prefs.json` (was `~/.dockerman.json`).
- Run `dockerman` once to migrate or manually move the file.

---

## Links

- [Keep a Changelog](https://keepachangelog.com/en/1.0.0/)
- [Semantic Versioning](https://semver.org/)
- [GitHub Releases](https://github.com/nikolya/dockerman/releases)