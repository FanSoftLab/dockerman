# Dockerman

[![Go Version](https://img.shields.io/github/go-mod/go-version/nikolya/dockerman)](https://go.dev/)
[![License](https://img.shields.io/github/license/nikolya/dockerman)](./LICENSE)
[![Build Status](https://img.shields.io/github/actions/workflow/status/nikolya/dockerman/test.yml?branch=main)](https://github.com/nikolya/dockerman/actions)
[![Go Report Card](https://goreportcard.com/badge/github.com/nikolya/dockerman)](https://goreportcard.com/report/github.com/nikolya/dockerman)
[![Go Reference](https://pkg.go.dev/badge/github.com/nikolya/dockerman.svg)](https://pkg.go.dev/github.com/nikolya/dockerman)

A terminal-based Docker management application (TUI) built with Bubble Tea. Manage containers, images, volumes, networks, and compose stacks from a single terminal interface with real-time resource monitoring.

## Audience

This documentation is for **operators** — DevOps engineers, SREs, and developers who manage Docker or Podman containers. You should be familiar with:
- Basic container concepts (images, containers, volumes, networks)
- Docker or Podman CLI basics
- Terminal navigation

No prior TUI experience is required.

## Quick Links

| Topic | Document |
|-------|----------|
| Installation & first run | [INSTALLATION.md](./INSTALLATION.md) |
| Features by section | [FEATURES.md](./FEATURES.md) |
| Keyboard shortcuts | [KEYBOARD.md](./KEYBOARD.md) |
| Configuration reference | [CONFIGURATION.md](./CONFIGURATION.md) |
| Podman support | [PODMAN.md](./PODMAN.md) |
| Troubleshooting | [TROUBLESHOOTING.md](./TROUBLESHOOTING.md) |
| Development setup | [CONTRIBUTING.md](./CONTRIBUTING.md) |
| Release history | [CHANGELOG.md](./CHANGELOG.md) |
| Terminology | [GLOSSARY.md](./GLOSSARY.md) |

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
│ Events           ││                                                                 │
│                  ││                                                                 │
│   [7]            ││                                                                 │
│ System           ││                                                                 │
│                  ││                                                                 │
│   [8]            ││                                                                 │
│ Diagnostics      ││                                                                 │
└──────────────────┴─────────────────────────────────────────────────────────────┘
 [s] Start  [t] Stop  [e] Shell  [d] Remove  ·  [?] Help  [Ctrl+K] Palette  [q] Quit  ·  Status: Ready
```

## Quick Start

1. **Install**: See [INSTALLATION.md](./INSTALLATION.md)
2. **Run**: `./dockerman` (connects to local Docker daemon)
3. **Navigate**: `1-8` (sections), `[` / `]` or `Tab` (tabs), `Esc` (back to the sidebar), `↑/↓` (lists), `Enter` (select)
4. **Help**: Press `?` for context-sensitive cheatsheet, `Ctrl+K` for command palette
5. **Quit**: Press `q`

## Key Features

- **8 sections**: Containers, Images, Volumes, Networks, Compose, Events, System, Diagnostics
- **Tabbed workspaces** with context-specific actions
- **Real-time resource monitoring** with sparklines
- **Mouse support** for clicks, scrolling, double-click navigation
- **Command palette** (`Ctrl+K`) for fuzzy action search
- **Podman support** with auto-detection
- **Persistent configuration** in `~/.config/dockerman/prefs.json`

## License

MIT License - see [LICENSE](./LICENSE) for details.