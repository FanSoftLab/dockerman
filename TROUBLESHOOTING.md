# Troubleshooting Guide

Common issues and solutions for Dockerman.

## Audience

This guide is for **operators** who encounter issues while using dockerman. You should be familiar with:
- Basic terminal usage
- Docker or Podman CLI basics
- Reading error messages

No development experience required.

## Scope

This guide covers:
- Daemon connection issues (Docker and Podman)
- Permission issues
- Terminal rendering issues
- Compose issues
- Buildx cache prune errors (Podman)
- Performance and lag
- Configuration issues
- Build issues
- Debug information collection for issue reports

Each topic follows the structure: **Symptoms → Verified Cause → Diagnostic Checks → Resolution → Verification**.

For terminology, see [GLOSSARY.md](./GLOSSARY.md).

---

## Daemon Connection Issues

### "Cannot connect to Docker daemon"

**Symptoms:**
- App starts but shows "Disconnected" or empty lists
- Error: `dial unix /var/run/docker.sock: connect: permission denied`
- Error: `dial unix /var/run/docker.sock: connect: no such file or directory`

**Verified Causes:**
1. Docker daemon not running
2. User not in `docker` group (permission denied)
3. Docker socket at non-standard path
4. Docker Desktop not running (macOS/Windows)

**Diagnostic Checks:**
1. Run `docker ps` — if it works, daemon is reachable
2. Run `docker context ls` — shows active socket path
3. Check `ls -la /var/run/docker.sock` — verify socket exists and permissions
4. Run `systemctl status docker` — verify daemon status

**Resolution:**

1. **Docker not running**
   ```bash
   sudo systemctl start docker
   # or
   sudo service docker start
   ```

2. **Permission denied on socket**
   ```bash
   # Add user to docker group
   sudo usermod -aG docker $USER
   # Log out and back in, or:
   newgrp docker
   
   # Verify
   docker ps
   ```

3. **Wrong socket path**
   ```bash
   # Check Docker daemon socket
   docker context ls
   
   # Override with DOCKER_HOST
   export DOCKER_HOST=unix:///var/run/docker.sock
   ./dockerman
   ```

4. **Docker Desktop (macOS/Windows)**
   - Ensure Docker Desktop is running
   - Check `docker context use default`
   - Socket at `/var/run/docker.sock` (via VM)

**Verification:**
- Run `docker ps` — should list containers without error
- Start dockerman — should show "Connected" in header
- Sidebar counts should populate

### "Cannot connect to Podman daemon"

**Symptoms:**
- Error: `dial unix /run/user/1000/podman/podman.sock: connect: no such file or directory`
- "Disconnected" status with Podman

**Verified Causes:**
1. Podman socket not enabled (rootless or rootful)
2. Wrong socket path for rootless vs rootful
3. `DOCKERMAN_ENGINE` not set when auto-detection fails

**Diagnostic Checks:**
1. Run `podman ps` — if it works, daemon is reachable
2. Check `systemctl --user status podman.socket` — rootless socket status
3. Check `systemctl status podman.socket` — rootful socket status
4. Run `ls -la $XDG_RUNTIME_DIR/podman/podman.sock` — verify rootless socket
5. Run `ls -la /run/podman/podman.sock` — verify rootful socket

**Resolution:**

1. **Enable Podman socket (rootless)**
   ```bash
   systemctl --user enable --now podman.socket
   
   # Verify
   podman ps
   export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock
   ./dockerman
   ```

2. **Rootful Podman**
   ```bash
   sudo systemctl enable --now podman.socket
   export DOCKER_HOST=unix:///run/podman/podman.sock
   ./dockerman
   ```

3. **Force Podman engine**
   ```bash
   export DOCKERMAN_ENGINE=podman
   export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock
   ./dockerman
   ```

**Verification:**
- Run `podman ps` — should list containers without error
- Start dockerman — should show "Connected" in header with "Podman" engine indicator
- Sidebar counts should populate

## Permission Issues

### "Permission denied" on docker.sock

**Verified Cause:** User not in `docker` group; socket permissions restrict access.

**Diagnostic Checks:**
1. Run `id | grep docker` — verify user is in docker group
2. Run `ls -la /var/run/docker.sock` — check socket permissions (should be `srw-rw----` owned by root:docker)
3. Run `docker ps` — should fail with permission denied if not in group

**Resolution:**

```bash
# Quick fix (temporary, survives until reboot)
sudo chmod 666 /var/run/docker.sock

# Permanent fix
sudo usermod -aG docker $USER
newgrp docker
```

**Verification:**
- Run `docker ps` — should list containers without error
- Start dockerman — should connect successfully

### "Cannot connect to rootless Docker daemon"

**Symptoms:**
- App starts but shows "Disconnected" or empty lists
- Error: `dial unix /run/user/1000/docker.sock: connect: no such file or directory`
- Using rootless Docker (`dockerd-rootless.sh`) but dockerman cannot find the socket

**Verified Causes:**
1. Rootless Docker daemon not running
2. Rootless Docker socket at non-standard path
3. `XDG_RUNTIME_DIR` not set correctly

**Diagnostic Checks:**
1. Run `docker ps` — if it works, rootless daemon is reachable
2. Check `systemctl --user status docker` — verify rootless daemon status
3. Check `ls -la $XDG_RUNTIME_DIR/docker.sock` — verify rootless socket exists
4. Check `ls -la ~/.docker/run/docker.sock` — verify legacy rootless socket
5. Run `echo $XDG_RUNTIME_DIR` — verify it's set (typically `/run/user/1000`)

**Resolution:**

1. **Start rootless Docker daemon**
   ```bash
   # Enable and start rootless Docker
   systemctl --user enable --now docker
   
   # Or start manually
   dockerd-rootless.sh &
   
   # Verify
   docker ps
   ./dockerman
   ```

2. **Override socket path if non-standard**
   ```bash
   # If rootless Docker uses a custom socket location
   export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/docker.sock
   ./dockerman
   
   # Or for legacy location
   export DOCKER_HOST=unix://$HOME/.docker/run/docker.sock
   ./dockerman
   ```

3. **Set XDG_RUNTIME_DIR if missing**
   ```bash
   export XDG_RUNTIME_DIR=/run/user/$(id -u)
   ./dockerman
   ```

**Verification:**
- Run `docker ps` — should list containers without error
- Start dockerman — should show "Connected" in header with "docker" engine indicator
- Sidebar counts should populate
- `Engine Status` in System section should show the rootless socket path

### "Permission denied" when saving files (exports, logs)

**Verified Cause:** Config directory or file owned by root or wrong permissions.

**Diagnostic Checks:**
1. Run `ls -la ~/.config/dockerman/` — verify ownership and permissions
2. Directory should be `drwx------` owned by your user
3. `prefs.json` should be `-rw-------` owned by your user

**Resolution:**

```bash
# Check config directory permissions
ls -la ~/.config/dockerman/
# Should be owned by your user

# Fix if needed
sudo chown -R $USER:$USER ~/.config/dockerman
chmod 700 ~/.config/dockerman
chmod 600 ~/.config/dockerman/prefs.json
```

**Verification:**
- Start dockerman — should load config without error
- Modify a threshold in Diagnostics → Alerts — should save without error
- Restart dockerman — settings should persist

---

## Terminal Rendering Issues

### Garbled text, wrong colors, missing borders

**Verified Causes:**
1. `TERM` variable not set to a 256-color capable value
2. Terminal emulator lacks 256-color or truecolor support
3. `COLORTERM` not set for truecolor

**Diagnostic Checks:**
1. Run `echo $TERM` — should be `xterm-256color`, `tmux-256color`, or `screen-256color`
2. Run `echo $COLORTERM` — should be `truecolor` or `24bit` for truecolor
3. Run `tput colors` — should output `256` or higher
4. Test with `msgcat --color=test` (from ncurses) — should show colors correctly

**Resolution:**

1. **Set proper TERM**
   ```bash
   export TERM=xterm-256color
   # or for tmux
   export TERM=tmux-256color
   # or for screen
   export TERM=screen-256color
   ```

2. **Use compatible terminal**
   - **Good**: Alacritty, Kitty, WezTerm, foot, konsole, gnome-terminal, Windows Terminal, iTerm2
   - **Limited**: Default macOS Terminal (pre-2022), basic xterm, Windows cmd.exe

3. **Force color support**
   ```bash
   export COLORTERM=truecolor
   ```

**Verification:**
- Start dockerman — header, sidebar, and workspace should render with correct colors and borders
- Run `tput colors` — should output `256`

### Mouse not working

**Verified Causes:**
1. Terminal mouse reporting not enabled
2. tmux/screen not configured to pass mouse events
3. SSH not forwarding terminal capabilities

**Diagnostic Checks:**
1. Run `infocmp -1 | grep -i mouse` — should show mouse capabilities (e.g., `xterm+mouse`, `smcup`, `rmcup`)
2. In tmux: check `set -g mouse on` in `.tmux.conf`
3. In screen: check `defmouse on` in `.screenrc`

**Resolution:**

1. **Enable mouse in terminal**
   - Most modern terminals: works by default
   - tmux: `set -g mouse on` in `.tmux.conf`
   - screen: `defmouse on` in `.screenrc`

2. **Check terminal capabilities**
   ```bash
   # Should show mouse support
   infocmp -1 | grep -i mouse
   ```

3. **SSH forwarding**
   ```bash
   # Use -X or -Y for X11, but mouse works over plain SSH too
   ssh -t user@host dockerman
   ```

**Verification:**
- Click sidebar items — should navigate sections
- Click tab bar — should switch tabs
- Mouse wheel — should scroll logs and inspect views

### Keyboard shortcuts not working

**Verified Causes:**
1. Terminal or shell intercepting keys before dockerman receives them
2. tmux prefix key conflicting with dockerman keys
3. Terminal not configured to pass Alt keys as Meta/Escape

**Diagnostic Checks:**
1. Test keys in a plain terminal (no tmux/screen) — if they work, the issue is tmux/screen config
2. Check tmux prefix — default `Ctrl+b` conflicts with dockerman `Ctrl+K` if rebound
3. Check terminal Alt key behavior — should send Escape prefix

**Resolution:**
- Use `Ctrl+K` in Dockerman (not in shell)
- Configure terminal to pass Alt keys: "Option as Meta" (macOS), "Alt sends Escape" (Windows Terminal)
- In tmux: `setw -g xterm-keys on`

**Verification:**
- Press `Ctrl+K` — should open command palette
- Press `1` — should jump to Containers section
- Press `]` — should switch to the next tab
- Press `Esc` — should move focus to the sidebar

---

## Compose Issues

### "docker compose: command not found" / "podman compose: command not found"

**Verified Cause:** Compose plugin not installed or not in PATH.

**Diagnostic Checks:**
1. Run `docker compose version` — should show version if installed
2. Run `podman compose version` — should show version if installed
3. Check `which docker-compose` or `which podman-compose` — legacy standalone

**Resolution:**

**Docker:**
```bash
# Docker Compose v2 (plugin)
docker compose version
# If missing: update Docker Desktop or install plugin
sudo apt-get install docker-compose-plugin  # Debian/Ubuntu
```

**Podman:**
```bash
# Install compose plugin
sudo dnf install podman-compose  # Fedora
sudo apt-get install podman-compose  # Debian/Ubuntu
# Or use podman-compose from pip
pip install podman-compose
```

**Verification:**
- Run `docker compose version` — should output version
- Run `podman compose version` — should output version
- Start dockerman — Compose section should be accessible

### Compose stacks not showing

**Verified Cause:** Containers missing required Compose labels.

**Diagnostic Checks:**
1. Run `docker inspect <container> | grep -E "com.docker.compose|io.podman.compose"` — should show labels
2. Check for required labels on all containers in the stack

**Required labels:**
- `com.docker.compose.project` — stack name
- `com.docker.compose.service` — service name
- `com.docker.compose.project.config_files` — path to compose file

**Resolution:**
- Recreate stack with `docker compose up -d` or `podman compose up -d`
- Ensure compose file uses standard project/service naming

**Verification:**
- Start dockerman — Compose section should list the stack
- Click stack — should show services, containers, logs tabs

---

## Buildx Cache Prune Errors (Podman)

**Error:** `buildx cache prune: not supported` or similar

**Verified Cause:** Buildx cache prune is a Docker-only feature; Podman does not implement it.

**Diagnostic Checks:**
1. Run `podman buildx prune --help` — shows "not supported" or similar
2. Run `docker buildx prune --help` — shows available options

**Resolution:**
This is expected behavior. The UI shows a clear error message. Use Docker for buildx cache management, or manually clean Podman build cache:
```bash
podman builder prune -a
```

**Verification:**
- In dockerman Diagnostics → Actions hub — Buildx prune shows error for Podman
- Run `podman builder prune -a` — should clean build cache without error

---

## Performance / Lag

### High CPU / memory usage

**Verified Causes:**
1. High container stats refresh rate (2s default)
2. Multiple resource-intensive tabs open (Logs, Top, Files)
3. Resource history accumulating samples (60 per container)

**Diagnostic Checks:**
1. Run `top` or `htop` — identify dockerman process CPU/memory
2. Check current section and open tabs in dockerman
3. Monitor with `go tool pprof` if built with `-race` or profiling enabled

**Resolution:**

1. **Reduce visible sections**
   - Stay on one section at a time
   - Close unused tabs (Logs, Top, Files) — press `?` to see tab keys

2. **Limit container count**
   - Use filters (`/` key) to reduce visible items
   - Sort by status to group stopped containers
   - Prune unused resources regularly via Diagnostics → Actions hub

3. **Resource history** (not currently configurable)
   - History keeps 60 samples per container
   - Only active when container tab is visible
   - Switching away from Containers tab pauses history collection

**Verification:**
- CPU usage in `top` should decrease
- List rendering should feel responsive
- Switching sections should be instant

### Large number of containers/images

**Verified Cause:** Large dataset slows initial load and list rendering.

**Diagnostic Checks:**
1. Run `docker ps -a | wc -l` — count containers
2. Run `docker images | wc -l` — count images
3. Start dockerman with `time dockerman` — measure startup

**Resolution:**
- Use filters (`/` key) to reduce visible items
- Sort by status to group stopped containers
- Prune unused resources regularly via Diagnostics → Actions hub

**Verification:**
- Startup time should improve
- List scrolling should be smooth

---

## Configuration Issues

### Config not loading / settings reset

**Verified Causes:**
1. Invalid JSON in `prefs.json`
2. File permissions prevent read/write
3. JSON field names changed (should not happen due to `TestPrefsWireKeysAreStable`)

**Diagnostic Checks:**
1. Run `jq . ~/.config/dockerman/prefs.json` — should parse without error
2. Run `ls -la ~/.config/dockerman/prefs.json` — should be `-rw-------` owned by you
3. Run `go test ./internal/domain/... -run TestPrefsWireKeysAreStable` — should pass

**Resolution:**

```bash
# Validate JSON
jq . ~/.config/dockerman/prefs.json

# Check permissions
ls -la ~/.config/dockerman/prefs.json
# Should be 600, owned by you

# Fix permissions if needed
chmod 600 ~/.config/dockerman/prefs.json
chmod 700 ~/.config/dockerman

# Reset to defaults (backup first)
mv ~/.config/dockerman/prefs.json ~/.config/dockerman/prefs.json.bak
# Restart dockerman to regenerate
```

**Verification:**
- Start dockerman — should load without config error
- Modify a threshold in Diagnostics → Alerts — should save
- Restart dockerman — settings should persist

### Thresholds not triggering alerts

**Verified Causes:**
1. Docker daemon stats endpoint not accessible
2. Container/resource stats not being collected
3. Thresholds set too high or incorrectly

**Diagnostic Checks:**
1. Open System section — should show CPU, memory, disk stats
2. Open Diagnostics → Alerts tab — verify threshold values
3. Check `docker system df` — should return disk usage

**Resolution:**
1. Verify Docker daemon stats endpoint accessible
2. Verify container/resource stats being collected (check System section)
3. Verify thresholds set correctly in Diagnostics → Alerts tab

**Verification:**
- Exceed a threshold (e.g., create large container) — should show alert badge in System and Diagnostics
- Alert toast should appear
- Footer should show alert indicator

---

## Build Issues

### "go: cannot find main module"

**Verified Cause:** Running `go build` from wrong directory.

**Diagnostic Checks:**
1. Run `pwd` — should be project root (contains `go.mod`)
2. Run `ls go.mod` — should exist

**Resolution:**
```bash
# Run from project root
cd /path/to/dockerman
go build -o dockerman ./cmd/dockerman
```

**Verification:**
- Binary `dockerman` created in current directory
- Run `./dockerman` — should start application

### "go.mod file not found" in Docker build

**Verified Cause:** Docker build context not set to project root.

**Diagnostic Checks:**
1. Check `Dockerfile` — first `COPY` should be `go.mod` and `go.sum`
2. Build context should be project root directory

**Resolution:**
```bash
# Ensure you're in the right directory
docker build -t dockerman .
# Dockerfile expects to be run from project root
```

**Verification:**
- Docker image builds successfully
- Run `docker run --rm dockerman --version` — should show version

### Race detector build fails

**Verified Cause:** CGO not enabled or GCC not installed.

**Diagnostic Checks:**
1. Run `go env CGO_ENABLED` — should be `1`
2. Run `which gcc` — should find GCC
3. Run `gcc --version` — should show version

**Resolution:**
```bash
# Requires gcc (CGO)
# Alpine: apk add build-base
# Ubuntu: apt-get install build-essential
CGO_ENABLED=1 go build -race -o dockerman ./cmd/dockerman
```

**Verification:**
- Binary builds without race detector errors
- Run `./dockerman` — should start without data race warnings

---

## Getting Help

### Debug information to collect

When reporting issues, include:

```bash
# System info
go version
docker version
podman version  # if using Podman
uname -a
echo $TERM
echo $COLORTERM

# Dockerman logs
dockerman 2>&1 | tee dockerman.log

# Config
cat ~/.config/dockerman/prefs.json
```

### Where to report

- **Bugs**: GitHub Issues (include debug info above)
- **Security**: See [SECURITY.md](SECURITY.md)
- **Questions**: GitHub Discussions

---

## Quick Reference

| Problem | Quick Fix |
|---------|-----------|
| Disconnected | `docker ps` / `podman ps` works? |
| Permission denied | `sudo usermod -aG docker $USER && newgrp docker` |
| No colors | `export TERM=xterm-256color` |
| No mouse | `tmux: set -g mouse on` |
| Compose not found | `docker compose version` or install `podman-compose` |
| Build fails | `go mod download && go build ./cmd/dockerman` |
| Config reset | Check `jq . ~/.config/dockerman/prefs.json` |
| High CPU | Stay on one section, close Logs/Top tabs |
