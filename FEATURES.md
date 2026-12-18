# Features

## Section Navigation (1-8)

| Key | Section | Description |
|-----|---------|-------------|
| `1` | **Containers** | List, inspect, manage containers |
| `2` | **Images** | List, pull, inspect, remove images |
| `3` | **Volumes** | Browse, create, remove, backup volumes |
| `4` | **Networks** | List, inspect, create, remove networks |
| `5` | **Compose** | Manage Docker Compose stacks |
| `6` | **Events** | Real-time Docker event stream |
| `7` | **System** | Host resources, Docker info |
| `8` | **Diagnostics** | Disk usage, cleanup, connectivity tests |

Use `[` / `]`, `Tab` / `Shift+Tab` or `←` / `→` to switch tabs in a section.
`Esc` moves focus to the sidebar. See [KEYBOARD.md](./KEYBOARD.md).

## Container Management (Section 1)

- **Tabs**: Details, Logs, Top, Env, Files, Diagnostics
- **Actions**: Start, Stop, Restart, Pause, Remove, Shell, Logs, Inspect
- **File Browser**: Browse container filesystem (read-only)
- **Resource History**: Real-time CPU, Memory, Network sparklines
- **Process List**: `docker top` equivalent with CPU/Memory
- **Logs**: Live stream that follows new lines. Lines arrive in batches, and only the visible rows are drawn, so busy containers stay responsive. Search, filter, timestamps, JSON mode, save to file

## Image Management (Section 2)

- **Tabs**: Details, History, Containers using image
- **Actions**: Pull, Tag, Push, Save, Remove, Prune
- **Image History**: Layer-by-layer with size and commands
- **Containers Using**: Lists all containers using the image

## Volume Management (Section 3)

- **Tabs**: Details, Files
- **Actions**: Create, Remove, Backup, Restore, Browse
- **File Browser**: Read-only volume filesystem explorer
- **Orphan Detection**: Identify unused volumes

## Network Management (Section 4)

- **Actions**: Create, Inspect, Remove
- **Details**: Subnet, gateway, driver, scope, connected containers

## Compose Management (Section 5)

- **Tabs**: Details (aggregate + per-service CPU/MEM/NET), Configuration, Logs, Services, Containers, Images, Volumes
- **Stack Actions**: Up, Down, Restart, Pull, Build, Watch
- **Service Management**: Scale, Logs, Restart individual services
- **Configuration**: View parsed `docker-compose.yml`
- **Resource Usage**: Aggregate + per-service CPU/Memory/Network

## System & Diagnostics (Sections 7-8)

- **System Overview**: Host CPU, Memory, Disk, Docker Engine info
- **Resource Monitoring**: Real-time CPU, Memory, Network, Disk I/O
- **Disk Usage**: Reclaimable space breakdown (images, containers, volumes, build cache)
- **Cleanup Actions**: Prune system, images, volumes, networks, build cache — long operations run behind a progress modal that closes on completion (summary lands in the status line)
- **Connectivity Tests**: DNS, registry, daemon connectivity checks
- **Diagnostic Reports**: Generate and save system reports

## Event Stream (Section 6)

- Real-time Docker event stream with filtering
- Filter by container, image, network, volume, type

## Mouse Support

- **Click** on sidebar items to navigate sections
- **Click** on tab bar to switch tabs
- **Click** on list items to select — selection follows the entity across background re-sorts
- **Mouse wheel** to scroll logs, inspect views, diff views
- **Double-click** directories in file browsers to navigate

## Keyboard Shortcuts Summary

See [KEYBOARD.md](./KEYBOARD.md) for complete reference.

## Configuration

See [CONFIGURATION.md](./CONFIGURATION.md) for complete reference.

## Podman Support

See [PODMAN.md](./PODMAN.md) for details.