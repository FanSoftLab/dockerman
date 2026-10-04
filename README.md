# Dockerman

[![Go Version](https://img.shields.io/github/go-mod/go-version/nikolya/dockerman)](https://go.dev/)
[![License](https://img.shields.io/github/license/nikolya/dockerman)](./LICENSE)
[![Build Status](https://img.shields.io/github/actions/workflow/status/nikolya/dockerman/test.yml?branch=main)](https://github.com/nikolya/dockerman/actions)
[![Go Report Card](https://goreportcard.com/badge/github.com/nikolya/dockerman)](https://goreportcard.com/report/github.com/nikolya/dockerman)
[![Go Reference](https://pkg.go.dev/badge/github.com/nikolya/dockerman.svg)](https://pkg.go.dev/github.com/nikolya/dockerman)

A terminal-based Docker management application (TUI) built with Bubble Tea. Manage containers, images, volumes, networks, and compose stacks from a single terminal interface with real-time resource monitoring.

## Demo

```
┌─────────────────────────────────────────────────────────────────────────────┐
│ DOCKERMAN 1.2  |  Host: my-host  |  Engine: 25.0.6  |  ● Connected          │
├──────────────────┬──────────────────────────────────────────────────────────┤
│ > [1]            ││  Details  Logs  Top  Env  Files  Diagnostics            │
│ Containers (3)   ││  ████████░░░░░░░░░░░░░░░░░░░░ 45.2%  avg: 23.1%          │
│                  ││  ████████░░░░░░░░░░░░░░░░░░░░ 67.8%  avg: 54.3%          │
│   [2]            ││  ████████████████████ 2.3 MB/s  avg: 1.1 MB/s            │
│ Images (12)      ││                                                                 │
│                  ││                                                                 │
│   [3]            ││ Actions: [i] Inspect | [e] Shell | [s] Start | [t] Stop   │
│ Volumes (5)      ││          [R] Restart | [p] Pause | [u] Unpause | [d] Remove│
│                  ││                                                                 │
│   [4]            ││                                                                 │
│ Networks (3)     ││                                                                 │
│                  ││                                                                 │
│   [5]            ││                                                                 │
│ Compose (2)      ││                                                                 │
│                  ││                                                                 │
│   [6]            ││                                                                 │
│ System           ││                                                                 │
│                  ││                                                                 │
│   [7]            ││                                                                 │
│ Diagnostics      ││                                                                 │
│                  ││                                                                 │
│   [8]            ││                                                                 │
│ Events           ││                                                                 │
└──────────────────┴─────────────────────────────────────────────────────────────┘
 [s] Start  [t] Stop  [e] Shell  [d] Remove  ·  [?] Help  [Ctrl+K] Palette  [q] Quit  ·  Status: Ready
```

## Getting Started

### Prerequisites

- Go 1.26.6+ (for building from source)
- Docker **or Podman** daemon accessible via API socket
  - Docker: `/var/run/docker.sock` (default)
  - Podman: user socket `$XDG_RUNTIME_DIR/podman/podman.sock` or set `DOCKER_HOST`
  - Optional: `DOCKERMAN_ENGINE=podman` or `docker` to force the engine
  - CLI on `PATH`: `docker` and/or `podman` (compose / prune / exec use the matching binary)
- Terminal with 256-color support (recommended)

### Installation

**From Source**
```bash
git clone https://github.com/nikolya/dockerman
cd dockerman
go build -o dockerman ./cmd/dockerman
./dockerman
```

**Docker**
```bash
docker run -it --rm \
  -v /var/run/docker.sock:/var/run/docker.sock \
  nikolya/dockerman:latest
```

### First Run

1. Run `dockerman` — it will connect to the local Docker daemon
2. Use `Tab` to switch focus between sidebar and workspace
3. Use `1-8` (or `Alt+1..8`) to jump to sections
4. Use `↑/↓` to navigate lists, `Enter` to select
5. Press `?` for a context-sensitive help cheatsheet (current section/tab)
6. Press `Ctrl+K` for the command palette (fuzzy search of all actions)
7. Press `.` to expand/collapse the action bar; the footer shows primary keys for the current tab
8. Press `q` to quit

## Features

### Section Navigation (1-8 / Alt+1..8)

| Key | Section | Description |
|-----|---------|-------------|
| `1` | **Containers** | List, inspect, manage containers |
| `2` | **Images** | List, pull, inspect, remove images |
| `3` | **Volumes** | Browse, create, remove, backup volumes |
| `4` | **Networks** | List, inspect, create, remove networks |
| `5` | **Compose** | Manage Docker Compose stacks |
| `6` | **System** | Host resources, Docker info, events |
| `7` | **Diagnostics** | Disk usage, cleanup, connectivity tests |
| `8` | **Events** | Real-time Docker event stream |

### Container Management (Section 1)

- **Tabs**: Details, Logs, Top, Env, Files, Diagnostics
- **Actions**: Start, Stop, Restart, Pause, Remove, Shell, Logs, Inspect
- **File Browser**: Browse container filesystem (read-only)
- **Resource History**: Real-time CPU, Memory, Network sparklines
- **Process List**: `docker top` equivalent with CPU/Memory

### Image Management (Section 2)

- **Tabs** (`Alt+1..3`): Details, History, Containers using image
- **Actions**: Pull, Tag, Push, Save, Remove, Prune
- **Image History**: Layer-by-layer with size and commands
- **Containers Using**: Lists all containers using the image

### Volume Management (Section 3)

- **Tabs** (`Alt+1..2`): Details, Files
- **Actions**: Create, Remove, Backup, Restore, Browse
- **File Browser**: Read-only volume filesystem explorer
- **Orphan Detection**: Identify unused volumes

### Compose Management (Section 5)

- **Tabs** (`Alt+1..7`): Details (aggregate + per-service CPU/MEM/NET), Configuration, Logs, Services, Containers, Images, Volumes
- **Stack Actions**: Up, Down, Restart, Pull, Build, Watch
- **Service Management**: Scale, Logs, Restart individual services
- **Configuration**: View parsed `docker-compose.yml`
- **Resource Usage**: Aggregate + per-service CPU/Memory/Network

### System & Diagnostics (Sections 6-7)

- **System Overview**: Host CPU, Memory, Disk, Docker Engine info
- **Resource Monitoring**: Real-time CPU, Memory, Network, Disk I/O
- **Disk Usage**: Reclaimable space breakdown (images, containers, volumes, build cache)
- **Cleanup Actions**: Prune system, images, volumes, networks, build cache — long operations run behind a progress modal that closes itself on completion (summary lands in the status line)
- **Connectivity Tests**: DNS, registry, daemon connectivity checks
- **Diagnostic Reports**: Generate and save system reports

### Event Stream (Section 8)

- Real-time Docker event stream with filtering
- Filter by container, image, network, volume, type

## Keyboard Shortcuts

### Global

| Key | Action |
|-----|--------|
| `Tab` | Toggle focus (Sidebar ↔ Workspace) |
| `1-8` | Jump to section |
| `Alt+1..8` | Jump to section (Alt+1 = Containers) |
| `Alt+1..7` | Switch tabs within a section (Containers 1–6, Images 1–3, Volumes 1–2, Compose 1–7) |
| `↑/↓` / `j/k` | Navigate lists |
| `Enter` | Select / Run action |
| `?` | Context-sensitive help cheatsheet (section/tab) |
| `Ctrl+K` | Command palette (fuzzy search of all actions + key hints) |
| `.` | Expand / collapse workspace action bar |
| `/` | Quick-find / filter on list sections |
| `z` | Toggle master-detail split |
| `q` / `Esc` | Quit / Close modal / Go back |

### Container Tabs (Alt+1..6)

| Key | Tab |
|-----|-----|
| `Alt+1` | Details |
| `Alt+2` | Logs |
| `Alt+3` | Top (processes) |
| `Alt+4` | Env |
| `Alt+5` | Files |
| `Alt+6` | Diagnostics |

### Common Container Actions (Details tab)

| Key | Action |
|-----|--------|
| `Enter` / `i` | Inspect |
| `s` | Start |
| `t` | Stop |
| `R` | Restart |
| `p` / `u` | Pause / Unpause |
| `e` | Shell (exec) |
| `d` | Remove |
| `c` | Run new container |
| `m` | Rename |
| `C` | Commit |
| `w` | Recreate |
| `l` | Limits / restart policy |

Context-specific keys are shown in a compact action bar (primary keys + `[.] more`);
press `.` to expand the full list. The footer also surfaces 2–4 primary keys for
the current tab. Everything remains searchable in the command palette (`Ctrl+K`).
Press `?` for a full section/tab cheatsheet.

## Configuration

Configuration persists to `~/.config/dockerman/prefs.json`. The wire keys
are pinned by struct tags and locked by a test (`TestPrefsWireKeysAreStable`),
so upgrades cannot orphan an existing file:

```json
{
  "sort": {
    "Containers": { "Column": 1, "Asc": true },
    "Images":     { "Column": 1, "Asc": true },
    "Networks":   { "Column": 1, "Asc": true },
    "Volumes":    { "Column": 1, "Asc": true },
    "Compose":    { "Column": 1, "Asc": true },
    "Processes":  { "Column": 1, "Asc": true }
  },
  "sectionName": "Containers",
  "thresholds": {
    "DiskUsagePct": 80,
    "MemUsagePct": 85,
    "DockerStoragePct": 90,
    "BuildCacheBytes": 2147483648
  },
  "cleanupPolicies": [
    {
      "id": "system-prune",
      "name": "System prune (stopped containers, unused networks/images)",
      "enabled": false,
      "scopes": ["system"],
      "imagesOlderThan": "168h",
      "keepLastImages": 0,
      "buildCacheMaxAge": "168h",
      "scheduled": false
    }
  ]
}
```

The active tab per workspace (Details/Logs/…, image History, volume Files,
compose Details…) is intentionally session state — only the last section is
restored on startup.

### Thresholds

Configure alert thresholds in the Diagnostics section or via preferences:

- `cpuPercent`: CPU usage alert threshold (default 80%)
- `memoryPercent`: Memory usage alert threshold (default 85%)
- `diskPercent`: Disk usage alert threshold (default 90%)

## Mouse Support

- **Click** on sidebar items to navigate sections
- **Click** on tab bar to switch tabs
- **Click** on the tab bar (row under the header) to switch tabs in any tabbed section
- **Click** on list items to select — selection follows the entity across background re-sorts, so a refresh can never land you on a different item
- **Mouse wheel** to scroll logs, inspect views, diff views
- **Double-click** directories in file browsers to navigate

## Building from Source

```bash
git clone https://github.com/nikolya/dockerman
cd dockerman
go build -o dockerman ./cmd/dockerman
```

### Build with GoReleaser (for releases)

```bash
goreleaser release --snapshot --clean
```

## Contributing

See [CONTRIBUTING.md](./CONTRIBUTING.md) for development setup, testing, and contribution guidelines.



## Podman support

dockerman auto-detects Docker or Podman:

1. `DOCKERMAN_ENGINE=podman|docker` — force engine
2. `DOCKER_HOST` — use the given API socket (works with both)
3. Otherwise probes `/var/run/docker.sock`, then Podman sockets:
   - `$XDG_RUNTIME_DIR/podman/podman.sock`
   - `/run/user/$UID/podman/podman.sock`
   - `/run/podman/podman.sock`

CLI operations (`compose`, `system df`, `prune`, `exec`, `run`, …) call the matching binary (`docker` or `podman`).

**Podman tips**

```bash
# rootless
systemctl --user enable --now podman.socket
export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock
# optional
export DOCKERMAN_ENGINE=podman
./dockerman
```

- Compose stacks use both `com.docker.compose.*` and `io.podman.compose.*` labels.
- Buildx cache prune is Docker-only (Podman shows a clear error).
- Install a compose provider for Podman (`podman compose` plugin or compatible) for stack actions.

## License

MIT License - see [LICENSE](./LICENSE) for details.