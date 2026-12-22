# Dockerman Glossary

Preferred terms, definitions, and disallowed variants for consistent documentation and UI messages.

## Terms

### Core Concepts

| Preferred Term | Definition | Disallowed Variants | Context |
|----------------|------------|---------------------|---------|
| **section** | A top-level navigation item in the sidebar (Containers, Images, Volumes, Networks, Compose, Events, System, Diagnostics) | workspace, view, pane, tab (when referring to sidebar item) | UI docs, help |
| **workspace** | The main content area to the right of the sidebar, showing the active section's content | view, pane, panel, screen | UI docs, help |
| **tab** | A sub-view within a tabbed section (e.g., Details, Logs, Top in Containers) | view, pane, mode | UI docs, help |
| **action** | A user-triggered operation (Start, Stop, Inspect, Remove, etc.) | command, operation, function | UI messages, palette |
| **command** | A CLI command (docker, podman, dockerman) | action, operation | Technical docs |
| **daemon** | The Docker or Podman API server | engine, server, Docker daemon (when generic) | All docs |
| **Docker daemon** | The Docker Engine API server (specific) | daemon (when Podman also possible) | Troubleshooting |
| **Podman socket** | The Podman API socket (rootless or rootful) | daemon, Podman daemon | Troubleshooting |
| **container engine** | Generic term for Docker or Podman | Docker, engine | Configuration |
| **compose stack** | A Docker Compose project with one or more services | stack, project, compose project | Compose section |
| **service** | A single service within a compose stack | container (when referring to compose) | Compose section |

### Configuration

| Preferred Term | Definition | Disallowed Variants | Context |
|----------------|------------|---------------------|---------|
| **configuration** | The persisted settings file (`prefs.json`) | config, preferences, settings (when referring to file) | CONFIGURATION.md |
| **preferences** | User-facing term for configurable options in the UI | config, settings, options | UI, help |
| **threshold** | An alert limit (host disk, host memory, Docker storage, build cache) | alert limit, trigger, alarm | Diagnostics |
| **cleanup policy** | A persisted rule for automated pruning | prune policy, cleanup rule, scheduled cleanup | Diagnostics |
| **keybinding** | A physical key mapped to a logical action | shortcut, hotkey, keybind | Keyboard help |

### Operations

| Preferred Term | Definition | Disallowed Variants | Context |
|----------------|------------|---------------------|---------|
| **prune** | Remove unused Docker resources (images, containers, volumes, networks, build cache) | cleanup, remove, delete | Diagnostics, actions |
| **backup** | Create a tar archive of a volume's contents | export, save, archive | Volumes |
| **restore** | Extract a tar archive into a volume | import, load | Volumes |
| **export** | Save container/volume/filesystem to a file | save, backup | Files, volumes |
| **inspect** | View detailed JSON/configuration of a resource | details, view, show | All sections |
| **shell** | Open an interactive shell in a container (exec) | exec, terminal, bash | Containers |
| **scale** | Change the number of replicas for a compose service | resize, replicate | Compose |

### UI Elements

| Preferred Term | Definition | Disallowed Variants | Context |
|----------------|------------|---------------------|---------|
| **sidebar** | Left navigation column with sections | navigation, menu, panel | UI docs |
| **action bar** | Footer row showing primary keys for current tab | hint bar, key hints, footer keys | UI docs |
| **command palette** | Fuzzy-search overlay for all actions (`Ctrl+K`) | palette, search, fuzzy find | UI docs |
| **help cheatsheet** | Context-sensitive shortcut reference (`?`) | help, cheatsheet, shortcuts | UI docs |
| **modal** | Overlay dialog for confirmations, forms, inspection | dialog, popup, window | UI docs |
| **toast** | Transient top-right notification | notification, alert, banner | UI docs |
| **status line** | Footer line showing current operation/result | status, message, footer | UI docs |
| **split view** | Master-detail layout (list + detail panes) | split, dual pane, master-detail | UI docs |

### Technical

| Preferred Term | Definition | Disallowed Variants | Context |
|----------------|------------|---------------------|---------|
| **resource history** | Time-series samples of CPU, memory, network for containers/host | metrics, stats, telemetry | System, Diagnostics |
| **sparkline** | Inline mini-chart in the detail pane | graph, chart, mini-chart | UI docs |
| **ring buffer** | Fixed-size circular buffer for resource samples | circular buffer, history buffer | Technical docs |
| **tar-slip** | Path traversal vulnerability in tar archives | archive traversal, tar exploit | Security docs |

## Message Patterns

### Error Messages
**Pattern**: `Cannot <action>: <cause>. <Recovery>.`

| Action | Example |
|--------|---------|
| load containers | Cannot load containers: permission denied. Check daemon connection. |
| prune images | Cannot prune images: daemon unavailable. Check daemon connection. |
| browse volume | Cannot browse volume: not found. Check volume exists and daemon access. |
| read file | Cannot read file: permission denied. Check file exists and permissions. |
| push image | Cannot push image: authentication failed. Verify registry credentials and network. |

### Warning Messages
**Pattern**: `<Condition> may cause <effect>. <Action>.`

| Condition | Example |
|-----------|---------|
| workspace too narrow | Workspace too narrow for split: need 90 columns. Resize terminal and press z again. |
| no search matches | No matches for "term" in visible log buffer. Try a different search term. |

### Info Messages
**Pattern**: `<Action> completed. <Result>.` or `<State changed>: <detail>.`

| Action | Example |
|--------|---------|
| split enabled | Split view enabled |
| split disabled | Split view disabled |
| action bar expanded | Action bar expanded: full keys shown |
| action bar compact | Action bar compact: primary keys only |

### Success Messages
**Pattern**: `<Action> succeeded. <Detail>.`

| Action | Example |
|--------|---------|
| image tagged | Image tagged successfully. Refreshed image list. |
| push complete | Push succeeded. Image available at registry. |

## Abbreviations

| Abbreviation | Expansion | First Use |
|--------------|-----------|-----------|
| TUI | Terminal User Interface | README |
| CLI | Command Line Interface | README |
| API | Application Programming Interface | CONFIGURATION |
| JSON | JavaScript Object Notation | CONFIGURATION |
| CPU | Central Processing Unit | All docs |
| RAM | Random Access Memory | All docs |
| DNS | Domain Name System | Troubleshooting |
| SSH | Secure Shell | Troubleshooting |
| TLS | Transport Layer Security | Security |
| tar | Tape Archive | Volumes |

## Capitalization Rules

- **Docker** — always capitalized (proper noun)
- **Podman** — always capitalized (proper noun)
- **Bubble Tea** — framework name, two words
- **Go** — language name, capitalized
- **JSON** — all caps
- **YAML** — all caps
- **CLI**, **TUI**, **API** — all caps
- **daemon** — lowercase (generic)
- **container engine** — lowercase (generic)
- **compose stack** — lowercase (generic)
- **keybinding** — one word, lowercase

## Version References

- Use **v1.2.0** format for versions
- Use **1.2.0** in changelog headers
- Mark version-specific features: "Added in v1.2.0"

---

*This glossary is the authoritative terminology source for dockerman documentation and UI strings. Update it when new terms are introduced or existing terms change meaning.*