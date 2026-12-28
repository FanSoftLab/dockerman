# Changelog

All notable, user-visible changes to dockerman are documented here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/); internal
refactors live in commit history.

## [Unreleased]

## [1.4.0] - 2026-12-28

### Added
- **Task queue**: Tasks that conflict now run one after another. For example, a volume cleanup waits until the build cache cleanup ends. Before, the daemon could reject the second cleanup. The footer shows the current task and the number of other tasks.
- **Stop a task**: `Ctrl+X` shows all tasks, and `x` stops the selected one. Tasks that could lose data, such as a volume restore, cannot stop midway.
- **Quit**: Dockerman asks before it quits while tasks run or wait. It then stops the running commands.

### Changed
- **File editor**: Tabs show as `⇥` and stay tabs in the saved file. The `Tab` key types one. The editor refuses a file that it cannot keep exact: larger than 1 MiB, binary, too many lines, or mixed line endings.
- **Disk Cleanup**: The volumes scope now also deletes named volumes that no container uses. Before, Docker 23 and later deleted only anonymous volumes. The scope is off by default.
- **Disk Cleanup**: Dockerman asks before a cleanup that deletes volumes, also with Compose down.
- **Remove Stopped**: Paused and restarting containers stay. Before, this action deleted them.
- **Compose watch**: It runs until you press `W` again. Before, it stopped after 20 seconds. `Ctrl+X` shows its output.
- **Backup and export**: A failed or stopped backup, export or volume file copy keeps the earlier file and leaves no partial file.
- **Contexts**: You can switch the Docker context only when no task runs.
- **Time limits**: Pull, prune, build, backup and copy can take up to 30 minutes.
- **Go**: Builds use Go 1.27.5, which contains security fixes.

### Fixed
- Toast notifications now close automatically. Before, a toast stayed on the screen until you clicked it.
- The progress indicator stays on until every task ends. Before, the first result turned it off, and results of other tasks counted as cleanup steps.
- Disk Cleanup, cleanup policies, and copy or delete of many files run step by step. The last message shows how many steps failed.
- Disk Cleanup applies the label and age filters to containers, networks and volumes where Docker supports them.
- One slow reply from the daemon no longer replaces the screen with an error that only a restart removes.
- Recreate keeps the old container until the new one starts, and restores it after a failure. It also keeps anonymous volumes.
- Update All Images, image update, Restart All and orphan volume cleanup report failures. Before, some failures showed as success.
- Rename, delete and kill inside a container report failures.
- The editor no longer cuts a file at 1 MiB on save, writes an empty file after a read error, or changes line endings. A save goes to the container where you opened the file, and keeps its owner and permissions.
- File lists show exact names, also with double spaces or ` -> ` in them.
- The editor closes with a message when a container file cannot be read, and never shows the content of a file that you opened before.
- The environment editor saves under the name of the container where you opened it, also if the selection moves.
- When you quit, CPU and memory limits are reset on the Docker context where you set them.
- Compose watch reports an error if it cannot start.
- A volume that you cannot read shows the size `n/a`, not `0 B`.
- Compose logs show an error if the command fails without output.
- The Dockerfile view no longer opens with the result of another task.
- The save dialog writes to the directory that you enter. Before, a relative file name gave a wrong path. Dockerfile and Compose views now save their own text, not container logs.
- After a context switch, `docker` commands, Events and container logs use the new context.
- CPU and memory limits that are too large, or not a number, now give an error on every platform.

### Security
- A download from a container cannot write outside the destination directory through symbolic links or `../` paths.
- Text from containers cannot send control sequences to your terminal, for example to change the clipboard. Colors still work.
- Updated `go.opentelemetry.io/otel` to 1.47.0.

### Removed
- The Windows option in `build.sh` and the Windows instructions. Dockerman supports Linux and macOS; the Windows build did not compile.

## [1.3.0] - 2026-12-23

### Added
- **Sort with the mouse**: Click a column header to sort by it. Click it again to reverse the direction. The selected item stays selected.
- **Networks**: `d` removes the selected network after confirmation. Before this, the key did nothing.
- **Refresh**: `Ctrl+R` refreshes every section. Before this, it worked only on the Files tabs.
- **Third-party licenses**: `THIRD_PARTY_LICENSES` contains the license texts of all components in the binary. `build.sh` copies it and `LICENSE` to `dist/`.

### Changed
- **Cleanup policies**: A scheduled policy now runs only if it is also enabled. If you use a scheduled policy, check that it is enabled.
- **Tab navigation**: `Tab` / `Shift+Tab` and `←` / `→` now switch workspace tabs, as `[` / `]` do. `х` / `ї` work on a Ukrainian or Russian layout. `Esc` moves focus to the sidebar; `Tab` or `→` moves it back. On the container Files tab, `Tab` moves from the local pane to the container pane, then to the next tab.
- **Compose**: `↓` past the last stack enters the lower list, and `↑` above its first row returns to the stack table. Before this, `Tab` switched between the two lists.
- **Action bar**: Lines break only between actions, never inside one. Group labels (`Actions:`, `Sort:`, `Tabs:`) line up in one column. On terminals shorter than 32 rows the bar starts compact; press `.` to expand it.
- **Container details**: One title row with name, ID, state and status. Image, ports, creation time and ID show in two columns. Live CPU, memory, network and disk figures show only for running containers.
- **Sidebar**: Counts are right-aligned. Containers show running/total (for example `3/7`).
- **Footer**: The status message comes first. On a narrow terminal, the key hints get shorter before the status does.
- **Tables**: Column widths follow the content. The full 12-character container ID shows. Spare width goes to IMAGE and PORTS, image TAG and volume NAME. Compose Services, Containers, Images and Volumes, image History and image Containers also fill the panel width.
- **Logs**: The cursor line and the visible page now move together, so the cursor never leaves the screen. `End` / `G` goes to the last line and follows new lines; scrolling the mouse wheel to the bottom does the same. `Space` / `b` move one page. Line numbers count from the start of the stream and stay the same when old lines are dropped. Long lines wrap at word boundaries.
- **Compose → Logs**: The log pane uses the full panel height; the stack table is replaced by a one-line stack summary.

### Removed
- The GoReleaser configuration and `make release`. To build a binary, use `make build` or `build.sh`.

### Documentation
- The keyboard, feature and configuration references now match the code. Several documented keys were wrong, for example the keys for image tag, volume backup and volume restore.
- `CONFIGURATION.md` now describes scheduled cleanup policies, `DOCKERMAN_COMPOSE_PATHS` and `splitDetail`.
- `INSTALLATION.md` no longer has a `docker run` command, because the `Dockerfile` does not create a runnable image.
- `SECURITY.md` now lists the real file permissions and archive checks.

### Security
- `.env` exports and diagnostic reports are now readable only by you (0600), also when they replace an existing file.

### Fixed
- Cleanup policies ignored `imagesOlderThan`, `keepLastImages` and `buildCacheMaxAge`. For example, "Keep last 5 images" removed all unused images.
- After `S` or `r`, the new sort order could appear only at the next refresh.
- `Tab` could not leave the container Files tab: it only switched between the two panes.
- Logs were slow on busy containers: each 8 KB read redrew the whole screen. Lines now arrive in batches at most every 50 ms, and only the visible rows are drawn. A frame with a new batch takes about 2.5 ms instead of 36 ms, with 10 times less memory.
- Log lines split across two reads showed as two lines.
- In logs, scrolling could jump, the cursor could leave the screen, and with long wrapped lines some lines could not be reached.
- A log stream that ended after a container switch could stop the new stream.
- Tab keys could not leave some tabs: on Compose → Logs, `]` stopped working, and `Tab` in Compose did not move to the next tab. Tab switching now runs before every tab's own keys.
- The workspace frame was 2 columns wider than the terminal and lost its right and bottom borders. It now fits the terminal exactly, and the list area gets the 2 rows that were lost.
- Notifications and the command palette were added to the right of the screen instead of on top of it. The palette divider and selected row wrapped onto a second line.
- The list scrollbar was 1 row above the table rows.
- The `[` / `]` tab hint showed as `/ switch`.
- The Images and Volumes tabs had a blank row above the table.

## [1.2.0] - 2026-10-29

### Added
- **User-configurable keybindings**: Rebind global actions (quit, help, palette, refresh, split, sort, filter, action bar) via `~/.config/dockerman/prefs.json`. Rebound keys work alongside built-ins and never interfere with text input.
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

### From 1.3.x to 1.4.0
- The volumes scope in Disk Cleanup also deletes named volumes that no container uses. Dockerman asks before it does so.
- To build or lint, use Go 1.27.5 and golangci-lint v2.

### From 1.2.x to 1.3.0
- A scheduled cleanup policy runs only if it is also enabled. Check your scheduled policies.
- `make release` is removed. Use `make build` or `build.sh`.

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
- [GitHub Releases](https://github.com/FanSoftLab/dockerman/releases)
