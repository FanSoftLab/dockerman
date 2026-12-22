# Features

This page describes each section. See [KEYBOARD.md](./KEYBOARD.md) for the keys.

| Key | Section | Purpose |
|-----|---------|---------|
| `1` | [Containers](#containers) | Manage containers, logs, processes, files and environment |
| `2` | [Images](#images) | Pull, push, tag, scan and clean images |
| `3` | [Volumes](#volumes) | Browse, back up and restore volumes |
| `4` | [Networks](#networks) | Create, inspect, test and remove networks |
| `5` | [Compose](#compose) | Manage compose stacks and services |
| `6` | [Events](#events) | Watch the live event stream |
| `7` | [System](#system) | View host and engine information |
| `8` | [Diagnostics](#diagnostics) | View alerts, history and disk usage, and clean up |

## Containers

| Tab | Content |
|-----|---------|
| Details | Container list, state, ports, live CPU, memory, network and disk figures, and resource history |
| Logs | Live log stream with search, filters, timestamps, JSON formatting and save to file |
| Top | Processes in the container. You can kill a process |
| Env | Environment variables. Secret values are hidden until you show them |
| Files | Two panes: local files and container files. Copy, view, edit, move, delete and compare |
| Diagnostics | Health, limits, security settings, mounts and the TCP socket table |

Actions include start, stop, restart, pause, remove, rename, commit, clone, recreate, export and shell.

You can also set CPU, memory and PID limits and the restart policy.
When Dockerman quits, it sets CPU and memory limits back to unlimited on each container that you changed.
This also removes limits that the container had before you changed it.

**Logs on busy containers**: lines arrive in batches, and Dockerman draws only the visible rows.

## Images

| Tab | Content |
|-----|---------|
| Details | Image list and details |
| History | Image history with the size and command of each step |
| Containers | Containers that use the image |

- Pull, push, tag, save, update and remove images
- Run a container from an image
- Remove dangling images, or all images that no container uses
- Search Docker Hub
- Scan for vulnerabilities, if Trivy or Grype is on `PATH`
- Show the image Dockerfile, or analyze a Dockerfile on disk

## Volumes

| Tab | Content |
|-----|---------|
| Details | Volume list, size, mountpoint and containers that use the volume |
| Files | File browser |

- Create, inspect and remove volumes, and list orphan volumes
- Back up, restore and export a volume as a `.tar.gz` file in your home directory
- View files and copy them out of the volume
- Edit text files, if your user can read the volume mountpoint on the host. Otherwise, the browser is read-only

Backup, restore and export start a temporary `alpine` container.

> **Caution**: Restore deletes the current contents of the volume before it extracts the archive.

## Networks

Create, inspect and remove networks, and test connectivity between their containers.

You cannot remove the built-in networks (`bridge`, `host` and `none`) or a network that has connected containers.
To remove all unused networks, use the Actions hub in Diagnostics.

## Compose

| Tab | Content |
|-----|---------|
| Details | Stack totals, and CPU, memory and network use for each service |
| Configuration | The compose file |
| Logs | Logs of the stack |
| Services | Services in the stack |
| Containers, Images, Volumes | Resources that the stack uses |

- **Stack**: up, down, restart, recreate, pull, build, update, watch and scale
- **Service**: start, stop, restart, build and rebuild
- **Analysis**: check the compose file for problems

Dockerman finds stacks from container labels and from compose files on disk, so it also lists stopped stacks.
See [`DOCKERMAN_COMPOSE_PATHS`](./CONFIGURATION.md#compose-file-search) to change the search directories.

## Events

A live stream of daemon events. You can pause it, clear it, or filter it by container, image, network, volume, service or type.

## System

Host CPU, memory and disk use, and engine information. From this section you can edit alert thresholds, open cleanup policies and switch the Docker context.

## Diagnostics

| Tab | Content |
|-----|---------|
| Alerts | Current findings, with the figures behind each one |
| History | Resource history |
| Storage analyzer | Disk use and reclaimable space by category |
| Actions hub | Cleanup and maintenance actions, each with a risk label |

Risk labels are `[Safe]`, `[Moderate]` and `[Aggressive]`.
Before a cleanup action runs, Dockerman shows what it removes and what it keeps.

You can also generate a diagnostic report and save it to a file.

## Mouse

- Click a section, a tab or a list row
- Click a column header to sort by that column. Click it again to reverse the direction
- Double-click a directory in the container Files tab to open it
- Use the wheel to scroll logs and text windows

## Podman

Most features also work with Podman. Build cache cleanup, Swarm status and Docker contexts need Docker.
See [PODMAN.md](./PODMAN.md).
