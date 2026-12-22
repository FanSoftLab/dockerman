# Configuration Reference

Dockerman keeps its settings in one JSON file, `prefs.json`. Environment variables control the engine connection and the compose file search.

## File Location

| Platform | Path |
|----------|------|
| Linux | `~/.config/dockerman/prefs.json`, or `$XDG_CONFIG_HOME/dockerman/prefs.json` if that variable is set |
| macOS | `~/Library/Application Support/dockerman/prefs.json` |
| Windows | `%AppData%\dockerman\prefs.json` |

The examples below use the Linux path.

## Edit the File

Quit Dockerman before you edit the file. Dockerman writes the file when it quits, so it replaces changes that you make while it runs.

If the file contains invalid JSON, Dockerman starts with the default settings and replaces the file when it quits.

To change one value with `jq`:

```bash
cd ~/.config/dockerman
jq '.thresholds.DiskUsagePct = 85' prefs.json > prefs.new && mv prefs.new prefs.json
```

## Example

```json
{
  "sort": {
    "Containers": { "column": 1, "asc": true },
    "Images": { "column": 1, "asc": true },
    "Networks": { "column": 1, "asc": true },
    "Volumes": { "column": 0, "asc": true },
    "Compose": { "column": 0, "asc": true },
    "Processes": { "column": 0, "asc": true }
  },
  "sectionName": "Containers",
  "thresholds": {
    "DiskUsagePct": 80,
    "MemUsagePct": 85,
    "DockerStoragePct": 80,
    "BuildCacheBytes": 2147483648
  },
  "cleanupPolicies": [
    {
      "id": "system-prune",
      "name": "System prune (stopped containers, unused networks/images)",
      "enabled": false,
      "scopes": ["system"],
      "imagesOlderThan": "",
      "keepLastImages": 0,
      "buildCacheMaxAge": "",
      "scheduled": false
    }
  ],
  "splitDetail": false,
  "keybinds": {
    "quit": "x",
    "refresh": "ctrl+r"
  }
}
```

Keep the `sort` and `thresholds` objects complete. Dockerman does not add defaults for fields that are missing inside them.

## Fields

### Sort

`sort` contains one object for each list. `column` is the column index, and `asc` is `true` for ascending order.
In Dockerman, press `S` to change the column and `r` to reverse the order.

| List | Default column | Columns |
|------|----------------|---------|
| `Containers` | 1 | 0 ID, 1 Name, 2 Image, 3 State, 4 Ports, 5 IP |
| `Images` | 1 | 0 ID, 1 Tag, 2 Size, 3 Created |
| `Networks` | 1 | 0 ID, 1 Name, 2 Driver, 3 Scope, 4 Subnet, 5 Gateway |
| `Volumes` | 0 | 0 Name, 1 Driver, 2 Size, 3 Used By, 4 Mount |
| `Compose` | 0 | 0 Name, 1 Running |

The file also contains a `Processes` object.

### Section Name

`sectionName` stores the last open section. Dockerman saves it, but always starts in Containers.

### Split Detail

`splitDetail` stores the state of the split view (`z`). The default is `false`.

### Thresholds

Dockerman shows an alert when a value goes above its threshold.
To edit thresholds in Dockerman, press `7`, then `A`. See [How to Configure Alert Thresholds](./docs/how-to-configure-alerts.md).

| Field | Default | Description |
|-------|---------|-------------|
| `DiskUsagePct` | 80 | Host disk use, in percent |
| `MemUsagePct` | 85 | Host memory use, in percent |
| `DockerStoragePct` | 80 | Images, containers, volumes and build cache, as a percentage of the host disk |
| `BuildCacheBytes` | 2147483648 | Reclaimable build cache, in bytes (2 GiB) |

### Cleanup Policies

A cleanup policy selects the resources that one action removes. To open the policies, press `7`, then `P`.
In that window, `r` runs a policy after confirmation, `Space` changes `enabled`, and `s` changes `scheduled`.

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Unique identifier |
| `name` | string | Name in the list |
| `enabled` | bool | Allow scheduled runs |
| `scopes` | array | One or more of `system`, `images`, `volumes`, `buildx` |
| `imagesOlderThan` | string | Keep images created more recently than this age, for example `720h` |
| `keepLastImages` | int | Keep this number of the newest images in each repository. 0 means no limit |
| `buildCacheMaxAge` | string | Remove only build cache that is older than this age, for example `168h` |
| `scheduled` | bool | Run the policy automatically, if `enabled` is also `true` |

Write ages in hours (`h`) or minutes (`m`). If `imagesOlderThan` is not valid, Dockerman does not remove images.
An image must pass both image limits before Dockerman removes it. The limits apply to the `system` and `images` scopes.

| Scope | What it removes |
|-------|-----------------|
| `system` | Stopped containers, unused networks, and unused images that the limits do not protect |
| `images` | Unused images that the limits do not protect |
| `volumes` | All orphan volumes, including their data |
| `buildx` | Unused build cache. With `buildCacheMaxAge`, only dangling cache older than that age |

> **Warning**: A policy with both `enabled` and `scheduled` set to `true` runs without confirmation.
> It runs once in each session, at the first full hour after Dockerman starts.

### Custom Keybindings

`keybinds` adds a key to a global action. The built-in key continues to work. There is no editor for keybindings in Dockerman, so change them in the file.

| Name | Built-in key | Action |
|------|--------------|--------|
| `quit` | `q` | Quit |
| `help` | `?` | Open the help cheatsheet |
| `palette` | `ctrl+k` | Open the command palette |
| `refresh` | `ctrl+r` | Refresh the current section |
| `split` | `z` | Split view on / off |
| `sort` | `S` | Sort by the next column |
| `sortdir` | `r` | Reverse the sort direction |
| `filter` | `/` | Filter the list |
| `actionbar` | `.` | Expand / collapse the action bar |

- Use one character (`"x"`) or a control key (`"ctrl+r"`) as the value.
- The new key replaces any other action that uses the same key. For example, `"quit": "x"` also quits on the Top tab, where `x` kills a process.
- Custom keys do not work while you type in a modal, the command palette, or a search or filter prompt.

## Environment Variables

| Variable | Value | Description |
|----------|-------|-------------|
| `DOCKERMAN_ENGINE` | `docker` or `podman` | Select the engine |
| `DOCKER_HOST` | `unix:///path/to.sock` or `tcp://host:port` | Select the API endpoint |
| `DOCKERMAN_COMPOSE_PATHS` | List of directories | Set the directories for the compose file search |
| `XDG_RUNTIME_DIR` | Directory | Find rootless Docker and Podman sockets |

### Engine Detection

Dockerman uses the first rule that applies:

1. `DOCKERMAN_ENGINE` selects the engine. `DOCKER_HOST` still selects the endpoint, if set.
2. `DOCKER_HOST` selects the endpoint. Dockerman asks the daemon which engine it is.
3. The first Docker socket that exists:
   - `/var/run/docker.sock`
   - `/run/docker.sock`
   - `$XDG_RUNTIME_DIR/docker.sock` (rootless)
   - `/run/user/$UID/docker.sock` (rootless)
   - `~/.docker/run/docker.sock`
4. The first Podman socket that exists:
   - `$XDG_RUNTIME_DIR/podman/podman.sock` (rootless)
   - `/run/user/$UID/podman/podman.sock` (rootless)
   - `/run/podman/podman.sock`
   - `/var/run/podman/podman.sock`
5. The first CLI on `PATH`: `docker`, then `podman`.

### Compose File Search

Dockerman looks for `compose.yaml`, `compose.yml`, `docker-compose.yaml` and `docker-compose.yml`.
By default, it searches the current directory, `~/docker` and `/opt`, and the directories directly inside them.

To use other directories, separate them with `:` (`;` on Windows). Your list replaces the default list:

```bash
export DOCKERMAN_COMPOSE_PATHS="$HOME/projects:/srv/stacks"
```
