# Dockerman

[![License](https://img.shields.io/github/license/FanSoftLab/dockerman)](./LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/FanSoftLab/dockerman)](https://go.dev/)

Dockerman is a terminal UI for Docker and Podman.
It shows containers, images, volumes, networks and compose stacks in one screen, with live logs and resource usage.

```text
 DOCKERMAN 1.4.0 | Host: devbox | Engine: 28.5.2 | ● Connected | Selected: api
╭────────────────────────╮╭────────────────────────────────────────────────────────────────────────────────────╮
│ > [1] Containers   2/3 ││  Details   Logs   Top   Env   Files   Diagnostics                                  │
│                        ││                                                                                    │
│   [2] Images        12 ││  CONTAINER ID  NAME ↑  IMAGE             STATE         PORTS           IP ADDRE…   │
│                        ││ ────────────────────────────────────────────────────────────────────────────────   │
│   [3] Volumes        5 ││ ▌3f9a1c7be204  api     api:2.4           ● running     8080->8080/tcp  172.20.0…   │
│                        ││  8b20de51fa77  db      postgres:17       ● running     5432/tcp        172.20.0…   │
│   [4] Networks       4 ││  c41e6690ad3b  worker  worker:2.4        ○ exited                                  │
│                        ││                                                                                    │
│   [5] Compose        1 ││                                                                                    │
│                        ││ api  3f9a1c7be204  ● running  Up 3 hours                                           │
│   [6] Events         0 ││   Image:   shop/api:2.4                 Created: 2026-12-18 09:12                  │
│                        ││   Ports:   8080->8080/tcp               ID:      3f9a1c7be204                      │
│   [7] System           ││ ────────────────────────────────────────────────────────────────────────────       │
│                        ││ LIVE                                                                               │
│   [8] Diagnostics      ││ ────                                                                               │
│                        ││   CPU 3.4%   ·   MEM 188.0 MB / 1.0 GB (18%)                                       │
│                        ││   NET ↓ 42.0 MB  ↑ 17.0 MB   ·   DISK R 9.0 MB  W 3.0 MB                           │
│                        ││                                                                                    │
│                        ││ RESOURCE HISTORY:                                                                  │
│                        ││ ───────────────── collecting samples…                                              │
│                        ││                                                                                    │
│                        ││ Actions:  s  Start   t  Stop   e  Shell   d  Remove   S  Sort   .  more            │
╰────────────────────────╯╰────────────────────────────────────────────────────────────────────────────────────╯
  Ready   Sort:Name ↑                                        1-8  Section   ?  Help   Ctrl+K  Palette   q  Quit
```

*Example data. The interface uses color in a real terminal.*

## Features

- **Containers**: start, stop, limit, clone and export containers, open a shell, and read live logs with search and filters
- **Files**: copy, edit and compare files between your computer and a container
- **Images**: pull, push, tag, view layers, search Docker Hub, and scan with Trivy or Grype
- **Volumes**: browse files, find orphan volumes, back up and restore
- **Compose**: control whole stacks or one service, including stopped stacks found on disk
- **Diagnostics**: alerts, resource history, disk usage analysis and cleanup with a risk label on each action
- **Podman**: detected automatically, rootless or rootful

You can use the keyboard, the mouse, or the command palette (`Ctrl+K`).
See [FEATURES.md](./FEATURES.md) for the full list.

## Quick Start

You need Go 1.27 or later (the build uses Go 1.27.5, which `go` downloads if necessary), and a running Docker or Podman daemon.

```bash
git clone https://github.com/FanSoftLab/dockerman
cd dockerman
go build -o dockerman ./cmd/dockerman
./dockerman
```

Dockerman finds the local daemon socket. To use a different daemon, set `DOCKER_HOST`.
See [INSTALLATION.md](./INSTALLATION.md) for other build options.

## Essential Keys

| Key | Action |
|-----|--------|
| `1`..`8` | Open a section |
| `[` / `]` | Previous / next tab |
| `↑` / `↓` | Move in a list |
| `/` | Filter the list |
| `.` | Show all actions for the current tab |
| `Esc` | Close a modal, or go to the sidebar |
| `?` | Help for the current section and tab |
| `Ctrl+K` | Command palette |
| `q` | Quit |

See [KEYBOARD.md](./KEYBOARD.md) for all keys.

## Before You Use It

- Start, stop, restart and compose **Up** run immediately. Removal and prune actions ask for confirmation, except [cleanup policies](./CONFIGURATION.md#cleanup-policies) that you enable and schedule. The Disk Cleanup form runs when you press `Enter`; it asks again only if it deletes volumes.
- CPU and memory limits that you set in Dockerman are temporary. When you quit, Dockerman removes them from the containers that you changed.
- Access to the Docker socket gives full control of the daemon. See [SECURITY.md](./SECURITY.md).

## Documentation

| Topic | Document |
|-------|----------|
| Installation and first run | [INSTALLATION.md](./INSTALLATION.md) |
| Features by section | [FEATURES.md](./FEATURES.md) |
| Keyboard shortcuts | [KEYBOARD.md](./KEYBOARD.md) |
| Configuration and environment variables | [CONFIGURATION.md](./CONFIGURATION.md) |
| Podman and rootless Docker | [PODMAN.md](./PODMAN.md) |
| Troubleshooting | [TROUBLESHOOTING.md](./TROUBLESHOOTING.md) |
| Security | [SECURITY.md](./SECURITY.md) |
| Architecture | [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) |
| Terminology | [GLOSSARY.md](./GLOSSARY.md) |
| Release history | [CHANGELOG.md](./CHANGELOG.md) |

## Contributing

See [CONTRIBUTING.md](./CONTRIBUTING.md) for the development setup and the pull request checklist.

## License

MIT License. See [LICENSE](./LICENSE).

The binaries contain third-party software. See [THIRD_PARTY_LICENSES](./THIRD_PARTY_LICENSES).
