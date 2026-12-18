# Installation

## Prerequisites

- Go 1.27+ (for building from source)
- Docker **or Podman** daemon accessible via API socket
  - Docker: `/var/run/docker.sock` (default)
  - Podman: user socket `$XDG_RUNTIME_DIR/podman/podman.sock` or set `DOCKER_HOST`
  - Optional: `DOCKERMAN_ENGINE=podman|docker` to force the engine
  - CLI on `PATH`: `docker` and/or `podman` (compose / prune / exec use the matching binary)
- Terminal with 256-color support (recommended)

## From Source

```bash
git clone https://github.com/nikolya/dockerman
cd dockerman
go build -o dockerman ./cmd/dockerman
./dockerman
```

## Docker

```bash
docker run -it --rm \
  -v /var/run/docker.sock:/var/run/docker.sock \
  nikolya/dockerman:latest
```

## First Run

1. Run `dockerman` — it will connect to the local Docker daemon
2. Use `1-8` to jump to sections
3. Use `[` / `]`, `Tab` / `Shift+Tab` or `←` / `→` to switch tabs. Press `Esc` to move focus to the sidebar
4. Use `↑/↓` to navigate lists, `Enter` to select
5. Press `?` for a context-sensitive help cheatsheet (current section/tab)
6. Press `Ctrl+K` for the command palette (fuzzy search of all actions)
7. Press `.` to expand/collapse the action bar; the footer shows primary keys for the current tab
8. Press `q` to quit

## Verify Installation

- Header shows `Connected` and engine version
- Sidebar shows section counts (Containers, Images, etc.)
- Press `?` — help cheatsheet opens
- Press `Ctrl+K` — command palette opens