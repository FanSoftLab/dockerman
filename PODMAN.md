# Podman Support

dockerman auto-detects Docker or Podman.

## Engine Detection Priority

1. `DOCKERMAN_ENGINE=podman|docker` — explicit override
2. `DOCKER_HOST` — use given API socket (works with both)
3. Probe Docker sockets in order (rootful first, then rootless):
   - `/var/run/docker.sock` (rootful Docker)
   - `/run/docker.sock` (rootful Docker, alternate)
   - `$XDG_RUNTIME_DIR/docker.sock` (rootless Docker)
   - `/run/user/$UID/docker.sock` (rootless Docker)
   - `~/.docker/run/docker.sock` (legacy rootless Docker)
4. Probe Podman sockets in order:
   - `$XDG_RUNTIME_DIR/podman/podman.sock`
   - `/run/user/$UID/podman/podman.sock`
   - `/run/podman/podman.sock`
   - `/var/run/podman/podman.sock`

CLI operations (`compose`, `system df`, `prune`, `exec`, `run`, …) call the matching binary (`docker` or `podman`) based on the detected engine.

## Quick Start (Rootless Docker)

```bash
# Enable and start rootless Docker
systemctl --user enable --now docker

# Or start manually
dockerd-rootless.sh &

# Verify
docker ps

# Optional: set DOCKER_HOST if auto-detection doesn't work
export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/docker.sock

# Run
./dockerman
```

## Quick Start (Rootless Podman)

```bash
# Enable Podman socket
systemctl --user enable --now podman.socket

# Verify
podman ps

# Set DOCKER_HOST for dockerman
export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock

# Optional: force Podman engine
export DOCKERMAN_ENGINE=podman

# Run
./dockerman
```

## Quick Start (Rootful Podman)

```bash
sudo systemctl enable --now podman.socket
export DOCKER_HOST=unix:///run/podman/podman.sock
./dockerman
```

## Compose Stacks

Compose stacks use both `com.docker.compose.*` and `io.podman.compose.*` labels. Ensure your compose files create containers with these labels.

## Known Limitations

- **Buildx cache prune**: Docker-only feature. Podman shows a clear error message. Use `podman builder prune -a` manually.
- **Compose provider**: Install a compose provider for Podman (`podman compose` plugin or compatible) for stack actions.
- **Some Docker-specific features** may not be available with Podman.

## Troubleshooting

See [TROUBLESHOOTING.md](./TROUBLESHOOTING.md#cannot-connect-to-podman-daemon) for connection issues.