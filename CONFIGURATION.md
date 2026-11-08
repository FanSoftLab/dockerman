# Dockerman Configuration Reference

Configuration persists to `~/.config/dockerman/prefs.json`. The wire keys are pinned by struct tags and locked by a test (`TestPrefsWireKeysAreStable`), so upgrades cannot orphan an existing file.

## Audience

This reference is for **operators** who need to:
- Understand all configuration options
- Edit `prefs.json` directly (advanced)
- Automate configuration via scripts
- Troubleshoot configuration issues

You should be familiar with JSON syntax and basic terminal usage.

## Scope

This document covers:
- Configuration file location and schema
- All fields with types, defaults, and valid values
- Environment variable overrides
- Engine detection priority
- Persistence behavior
- Editing methods (UI, file editor, CLI)
- Troubleshooting common issues

For UI-based configuration tasks, see the in-app help (`?` in Diagnostics → Alerts tab).
For terminology, see [GLOSSARY.md](./GLOSSARY.md).

## Configuration File Location

| Platform | Path |
|----------|------|
| Linux/macOS | `~/.config/dockerman/prefs.json` |
| Windows | `%APPDATA%\dockerman\prefs.json` |

## Complete Schema

```json
{
  "sort": {
    "Containers": { "Column": 1, "Asc": true },
    "Images":     { "Column": 1, "Asc": true },
    "Networks":   { "Column": 1, "Asc": true },
    "Volumes":    { "Column": 1, "Asc": true },
    "Compose":    { "Column": 1, "Asc": true },
    "Processes":  { "Column": 1, "Asc": true }
  },
  "sectionName": "Containers",
  "thresholds": {
    "DiskUsagePct": 80,
    "MemUsagePct": 85,
    "DockerStoragePct": 90,
    "BuildCacheBytes": 2147483648
  },
  "cleanupPolicies": [
    {
      "id": "system-prune",
      "name": "System prune (stopped containers, unused networks/images)",
      "enabled": false,
      "scopes": ["system"],
      "imagesOlderThan": "168h",
      "keepLastImages": 0,
      "buildCacheMaxAge": "168h",
      "scheduled": false
    }
  ],
  "keybinds": {
    "quit": "x",
    "help": "h"
  }
}
```

## Field Reference

### Custom Keybindings

Optional `keybinds` section maps logical action names to a physical key.
Rebound keys work **alongside** the built-in bindings (nothing is lost), and
never rewrite what you type into modals, the palette or search prompts.

Supported logical actions and their built-in keys:

| Action   | Default key | Meaning |
|----------|-------------|---------|
| `quit`   | `q`         | Quit dockerman |
| `help`   | `?`         | Open the help cheatsheet |
| `palette`| `ctrl+k`    | Command palette |
| `refresh`| `ctrl+r`    | Refresh the current section |
| `split`  | `z`         | Toggle master-detail split |
| `sort`   | `S`         | Cycle list sort column |
| `sortdir`| `r`         | Toggle sort direction |
| `filter` | `/`         | Quick-find filter |
| `actionbar` | `.`      | Expand/collapse action hints |

Values are single keys (`"x"`, `/`) or `ctrl+<letter>` (`ctrl+k`). Example:

```json
"keybinds": { "quit": "x", "refresh": "ctrl+r" }
```

A rebound key acts exactly like the built-in one everywhere except inside
text-entry prompts (modals, palette, log search), where raw typing wins.

### Sort Configuration

Controls default sort order for each section's list view.

| Section | Default Column | Default Order | Available Columns |
|---------|---------------|---------------|-------------------|
| Containers | 1 (Name) | Ascending | 0=Status, 1=Name, 2=Image, 3=CPU%, 4=MEM%, 5=NET, 6=Created |
| Images | 1 (Repository) | Ascending | 0=Tag, 1=Repository, 2=Size, 3=Created |
| Networks | 1 (Name) | Ascending | 0=ID, 1=Name, 2=Driver, 3=Scope, 4=Created |
| Volumes | 1 (Name) | Ascending | 0=Driver, 1=Name, 2=Size, 3=Created |
| Compose | 1 (Name) | Ascending | 0=Status, 1=Name, 2=Services, 3=Created |
| Processes | 1 (PID) | Ascending | 0=PID, 1=User, 2=CPU%, 3=MEM%, 4=Command |

Values:
- `Column`: Integer column index (0-based)
- `Asc`: Boolean, `true` for ascending, `false` for descending

### Section Name

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `sectionName` | string | `"Containers"` | Last visited section, restored on startup |

Only the last section is persisted. The active tab per workspace (Details/Logs/…, Image History, Volume Files, Compose Details…) is intentionally session state and not persisted.

### Thresholds

Alert thresholds used in Diagnostics section and System overview.

| Field | Type | Default | Unit | Description |
|-------|------|---------|------|-------------|
| `DiskUsagePct` | int | 80 | % | Host disk usage alert threshold |
| `MemUsagePct` | int | 85 | % | Host memory usage alert threshold |
| `DockerStoragePct` | int | 90 | % | Docker storage (images/containers/volumes) alert threshold |
| `BuildCacheBytes` | int | 2147483648 | bytes | Build cache size alert threshold (2 GiB) |

Thresholds can be adjusted in the Diagnostics section (Section 7, Alerts tab) or by editing the config file directly.

### Cleanup Policies

Automated cleanup policies for Docker resources. Each policy defines what to clean and when.

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `id` | string | Yes | Unique identifier |
| `name` | string | Yes | Human-readable name |
| `enabled` | bool | Yes | Whether policy is active |
| `scopes` | []string | Yes | Resource types: `system`, `images`, `volumes`, `networks`, `buildcache` |
| `imagesOlderThan` | string | No | Duration (e.g., `168h`, `720h`) - only for image pruning |
| `keepLastImages` | int | No | Number of recent images to keep per repository (0 = all) |
| `buildCacheMaxAge` | string | No | Duration for build cache pruning |
| `scheduled` | bool | No | If true, runs automatically on a schedule (not yet implemented) |

**Example: Image cleanup policy**
```json
{
  "id": "image-prune",
  "name": "Remove dangling images older than 30 days",
  "enabled": true,
  "scopes": ["images"],
  "imagesOlderThan": "720h",
  "keepLastImages": 3
}
```

## Environment Variables

These environment variables override configuration and control engine detection:

| Variable | Values | Description |
|----------|--------|-------------|
| `DOCKERMAN_ENGINE` | `docker`, `podman` | Force specific container engine |
| `DOCKER_HOST` | Unix socket path or `tcp://host:port` | Override Docker API endpoint |
| `DOCKER_CONFIG` | Path | Alternative Docker config directory |
| `XDG_RUNTIME_DIR` | Path | Used for rootless Docker/Podman socket discovery |

### Engine Detection Priority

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

CLI operations (`compose`, `system df`, `prune`, `exec`, `run`, …) call the matching binary (`docker` or `podman`) based on the detected engine.

## Configuration Persistence

- Config is loaded on startup
- Changes made in the UI (Diagnostics → Alerts tab) are saved immediately
- The `TestPrefsWireKeysAreStable` test ensures JSON field names never change between versions
- No migration needed; unknown fields are ignored, missing fields get defaults

## Editing Configuration

For UI-based threshold configuration, see [How to Configure Alert Thresholds](./docs/how-to-configure-alerts.md).

### Via File Editor

```bash
# Edit with your preferred editor
$EDITOR ~/.config/dockerman/prefs.json
```

### Via Command Line (jq)

```bash
# Update disk threshold to 85%
jq '.thresholds.DiskUsagePct = 85' ~/.config/dockerman/prefs.json > /tmp/prefs.json && mv /tmp/prefs.json ~/.config/dockerman/prefs.json
```

## Troubleshooting Configuration Issues

| Issue | Solution |
|-------|----------|
| Config not loading | Check file permissions (`chmod 600 ~/.config/dockerman/prefs.json`) |
| Invalid JSON | Validate with `jq . ~/.config/dockerman/prefs.json` |
| Settings reset | Ensure `TestPrefsWireKeysAreStable` passes (run `go test ./internal/domain/...`) |
| Thresholds not alerting | Verify Docker daemon is reachable and stats are collecting |

## Related Files

- `internal/domain/types.go` — `Prefs` struct definition with JSON tags
- `internal/domain/cleanup_policy.go` — `CleanupPolicy` struct and validation
- `internal/ui/model.go` — Config load/save logic
- `internal/ui/diagnostics_view.go` — Threshold editing UI
