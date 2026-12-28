# Installation

Dockerman runs on Linux and macOS. It does not support Windows.

## Prerequisites

- A Docker or Podman daemon that you can reach through its API socket
- The `docker` or `podman` CLI on `PATH`. Compose, shell and some cleanup actions use it
- A terminal with 256-color support (recommended)
- To build from source: Go 1.27 or later. The build uses Go 1.27.5; an older 1.27 release downloads it automatically

## Build from Source

```bash
git clone https://github.com/FanSoftLab/dockerman
cd dockerman
go build -o dockerman ./cmd/dockerman
./dockerman
```

To install the binary in your Go `bin` directory, run `make install` in the project directory.

A plain `go build` shows the version as `dev`. To set the version, add a linker flag:

```bash
go build -ldflags "-X dockerman/internal/domain.AppVersion=$(cat VERSION)" -o dockerman ./cmd/dockerman
```

## Build without Go

`build.sh` compiles Dockerman in a Docker container and writes the binary to `dist/`. It needs Docker with BuildKit.

```bash
./build.sh                          # linux/amd64
./build.sh -os darwin -arch arm64   # macOS on Apple silicon
```

The file name contains the platform, for example `dist/dockerman-linux-amd64`.

The script also copies `LICENSE` and `THIRD_PARTY_LICENSES` to `dist/`. If you distribute the binary, include both files.

The `Dockerfile` only exports binaries. It does not make an image that you can start with `docker run`.

## Select a Daemon

Dockerman looks for local Docker sockets first, then for Podman sockets. To select a daemon yourself, set a variable:

```bash
DOCKER_HOST=tcp://127.0.0.1:2375 ./dockerman
DOCKERMAN_ENGINE=podman ./dockerman
```

See [Environment Variables](./CONFIGURATION.md#environment-variables) and [PODMAN.md](./PODMAN.md).

## First Run

1. Run `./dockerman`.
2. Check that the header shows `● Connected` and the engine version.
3. Press `1` to `8` to open a section.
4. Press `[` or `]` to change the tab.
5. Press `.` to show all actions for the tab.
6. Press `?` for help, or `Ctrl+K` to search all actions.
7. Press `q` to quit.

If the header shows `○ Disconnected`, see [Daemon Connection Issues](./TROUBLESHOOTING.md#daemon-connection-issues).
