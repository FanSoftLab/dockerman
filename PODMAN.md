# Podman and Rootless Docker

Dockerman detects Docker and Podman automatically.

## Engine Detection

Dockerman looks for Docker sockets before Podman sockets. If both engines run, set `DOCKERMAN_ENGINE=podman` to use Podman.
See [Engine Detection](./CONFIGURATION.md#engine-detection) for the full order.

CLI operations such as compose, exec and prune use the `docker` or `podman` binary that matches the engine.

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

# Select Podman (necessary only if a Docker socket also exists)
export DOCKERMAN_ENGINE=podman

# Optional: set DOCKER_HOST if automatic detection does not find the socket
export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock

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

Dockerman reads the `com.docker.compose.*` and `io.podman.compose.*` container labels. It also finds compose files on disk.
Stack actions run `podman compose`, so install a compose provider such as `podman-compose`.

## Limitations

These features need Docker:

- Build cache cleanup. With Podman, run `podman builder prune -a` in a shell
- Swarm status
- Docker contexts

## Troubleshooting

See [TROUBLESHOOTING.md](./TROUBLESHOOTING.md#cannot-connect-to-podman-daemon) for connection issues.
