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
│   [3]            ││ Actions: [i] Inspect | [l] Logs | [s] Shell | [r] Restart  │
│ Volumes (5)      ││          [d] Remove  | [p] Pause  | [u] Unpause           │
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
 [Tab] Focus | [1-8] Section | [Alt+1..6] Tabs | [q] Quit | Status: Ready
```

## Getting Started

### Prerequisites

- Go 1.23+ (for building from source)
- Docker daemon running and accessible via `/var/run/docker.sock`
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

1. Run `dockerman` - it will connect to the local Docker daemon
2. Use `Tab` to switch focus between sidebar and workspace
2. Use `1-8` or `Alt+1..8` to jump to sections
3. Use `↑/↓` to navigate lists, `Enter` to select
3. Press `q` to quit, `?` for context-sensitive help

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
| `Alt+1..7` | Switch tabs (Containers/Images/Volumes use 1–6; Compose has 7) |
| `Tab` | Switch tabs (in workspace) |
| `↑/↓` | Navigate lists |
| `Enter` | Select / Run action |
| `q` / `Esc` | Quit / Close modal / Go back |
| `?` | Context-sensitive help |

### Container Tabs (Alt+1..6)

| Key | Tab |
|-----|-----|
| `Alt+1` | Details |
| `Alt+2` | Logs |
| `Alt+3` | Top (processes) |
| `Alt+4` | Env |
| `Alt+5` | Files |
| `Alt+6` | Diagnostics |

### Common Actions

| Key | Action |
|-----|--------|
| `Enter` | Run / Select / Inspect |
| `i` | Inspect (modal) |
| `l` | Logs |
| `s` | Shell / Start |
| `r` / `R` | Restart |
| `p` / `P` | Pause / Unpause |
| `d` / `d` | Remove / Stop |
| `u` | Up (compose) |
| `d` | Down (compose) |
| `R` | Restart (compose) |
| `l` | Logs (compose) |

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

## License

MIT License - see [LICENSE](./LICENSE) for details.