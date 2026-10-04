# Troubleshooting Guide

Common issues and solutions for Dockerman.

---

## Daemon Connection Issues

### "Cannot connect to Docker daemon"

**Symptoms:**
- App starts but shows "Disconnected" or empty lists
- Error: `dial unix /var/run/docker.sock: connect: permission denied`
- Error: `dial unix /var/run/docker.sock: connect: no such file or directory`

**Solutions:**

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

### "Cannot connect to Podman daemon"

**Symptoms:**
- Error: `dial unix /run/user/1000/podman/podman.sock: connect: no such file or directory`
- "Disconnected" status with Podman

**Solutions:**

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

---

## Permission Issues

### "Permission denied" on docker.sock

```bash
# Quick fix (temporary)
sudo chmod 666 /var/run/docker.sock

# Permanent fix
sudo usermod -aG docker $USER
newgrp docker
```

### "Permission denied" when saving files (exports, logs)

```bash
# Check config directory permissions
ls -la ~/.config/dockerman/
# Should be owned by your user

# Fix if needed
sudo chown -R $USER:$USER ~/.config/dockerman
chmod 700 ~/.config/dockerman
chmod 600 ~/.config/dockerman/prefs.json
```

---

## Terminal Rendering Issues

### Garbled text, wrong colors, missing borders

**Causes:**
- Terminal doesn't support 256 colors
- TERM variable not set correctly
- Terminal emulator limitations

**Solutions:**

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

### Mouse not working

**Symptoms:**
- Clicks don't select items
- Mouse wheel doesn't scroll
- Tab bar clicks ignored

**Solutions:**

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

### Keyboard shortcuts not working

**Common conflicts:**
- `Ctrl+K` — shell history search (bash/zsh) or tmux prefix
- `Alt+1..8` — terminal tab switching
- `Tab` — shell completion

**Solutions:**
- Use `Ctrl+K` in Dockerman (not in shell)
- Configure terminal to pass Alt keys: "Option as Meta" (macOS), "Alt sends Escape" (Windows Terminal)
- In tmux: `setw -g xterm-keys on`

---

## Compose Issues

### "docker compose: command not found" / "podman compose: command not found"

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

### Compose stacks not showing

**Check labels:**
```bash
# Stacks must have these labels
docker inspect <container> | grep -E "com.docker.compose|io.podman.compose"
```

**Required labels:**
- `com.docker.compose.project` — stack name
- `com.docker.compose.service` — service name
- `com.docker.compose.project.config_files` — path to compose file

---

## Buildx Cache Prune Errors (Podman)

**Error:** `buildx cache prune: not supported` or similar

**Cause:** Buildx cache prune is a Docker-only feature.

**Solution:** This is expected behavior. The UI shows a clear error message. Use Docker for buildx cache management, or manually clean Podman build cache:
```bash
podman builder prune -a
```

---

## Performance / Lag

### High CPU / memory usage

**Symptoms:**
- Terminal feels sluggish
- High CPU in `top`/`htop`
- Slow list rendering

**Solutions:**

1. **Reduce refresh rate** (in code, not configurable yet)
   - Background polls every 2s for container stats
   - Event stream is push-based (low overhead)

2. **Limit visible sections**
   - Stay on one section at a time
   - Close unused tabs (Logs, Top, Files)

3. **Disable resource history** (not currently configurable)
   - History keeps 60 samples per container
   - Only active when container tab is visible

### Large number of containers/images

**Symptoms:**
- Slow startup
- Slow list rendering

**Solutions:**
- Use filters (`/` key) to reduce visible items
- Sort by status to group stopped containers
- Prune unused resources regularly

---

## Configuration Issues

### Config not loading / settings reset

**Check:**
```bash
# Validate JSON
jq . ~/.config/dockerman/prefs.json

# Check permissions
ls -la ~/.config/dockerman/prefs.json
# Should be 600, owned by you
```

**Fix:**
```bash
# Reset to defaults (backup first)
mv ~/.config/dockerman/prefs.json ~/.config/dockerman/prefs.json.bak
# Restart dockerman to regenerate
```

### Thresholds not triggering alerts

**Verify:**
1. Docker daemon stats endpoint accessible
2. Container/resource stats being collected (check System section)
3. Thresholds set correctly in Diagnostics → Alerts tab

---

## Build Issues

### "go: cannot find main module"

```bash
# Run from project root
cd /path/to/dockerman
go build -o dockerman ./cmd/dockerman
```

### "go.mod file not found" in Docker build

```bash
# Ensure you're in the right directory
docker build -t dockerman .
# Dockerfile expects to be run from project root
```

### Race detector build fails

```bash
# Requires gcc (CGO)
# Alpine: apk add build-base
# Ubuntu: apt-get install build-essential
CGO_ENABLED=1 go build -race -o dockerman ./cmd/dockerman
```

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
