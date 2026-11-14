# Keyboard Shortcuts Reference

## Global

| Key | Action |
|-----|--------|
| `Tab` | Toggle focus (Sidebar ↔ Workspace) |
| `1`..`8` | Jump to section (1 = Containers … 8 = Events/Diagnostics order) |
| `[` / `]` | Previous / next tab within the current section (wraps) |
| `↑/↓` / `j/k` | Navigate lists |
| `Enter` | Select / Run action |
| `?` | Context-sensitive help cheatsheet (section/tab) |
| `Ctrl+K` | Command palette (fuzzy search of all actions + key hints) |
| `.` | Expand / collapse workspace action bar |
| `/` | Quick-find / filter on list sections |
| `z` | Toggle master-detail split |
| `q` / `Esc` | Quit / Close modal / Go back |

## Container Tabs

Use `[` (previous) and `]` (next) to cycle. Order:

Details → Logs → Top → Env → Files → Diagnostics → (wrap)

## Common Container Actions (Details tab)

| Key | Action |
|-----|--------|
| `Enter` / `i` | Inspect |
| `s` | Start |
| `t` | Stop |
| `R` | Restart |
| `p` / `u` | Pause / Unpause |
| `e` | Shell (exec) |
| `d` | Remove |
| `c` | Run new container |
| `m` | Rename |
| `C` | Commit |
| `w` | Recreate |
| `l` | Limits / restart policy |

## Image Tabs

`[` / `]` cycle: Details → History → Containers → (wrap)

## Image Actions (Details tab)

| Key | Action |
|-----|--------|
| `Enter` / `i` | Inspect |
| `p` | Pull |
| `T` | Tag |
| `P` | Push |
| `S` | Save |
| `d` | Remove |
| `x` | Prune |

## Volume Tabs

`[` / `]` cycle: Details → Files → (wrap)

## Volume Actions (Details tab)

| Key | Action |
|-----|--------|
| `Enter` / `i` | Inspect |
| `c` | Create |
| `d` | Remove |
| `b` | Backup |
| `r` | Restore |
| `B` | Browse |

## Network Actions

| Key | Action |
|-----|--------|
| `Enter` / `i` | Inspect |
| `c` | Create |
| `d` | Remove |

## Compose Tabs

`[` / `]` cycle: Details → Config → Logs → Services → Containers → Images → Volumes → (wrap)

## Compose Actions (Details tab)

| Key | Action |
|-----|--------|
| `Enter` / `i` | Inspect stack |
| `u` | Up |
| `d` | Down |
| `R` | Restart |
| `p` | Pull |
| `b` | Build |
| `w` | Watch |
| `s` | Scale service |
| `l` | Logs for service |
| `r` | Restart service |

## Diagnostics Tabs

`[` / `]` cycle: Alerts → History → Storage analyzer → Actions hub → (wrap)

## Diagnostics Actions (Alerts tab)

| Key | Action |
|-----|--------|
| `Enter` | Edit threshold |
| `Tab` | Navigate fields |

## System Section

| Key | Action |
|-----|--------|
| `Enter` / `i` | Inspect |
| `c` | Connectivity test |
| `r` | Generate report |

## Events Section

| Key | Action |
|-----|--------|
| `f` | Filter events |
| `c` | Clear filter |

## File Browser (Container Files tab, Volume Files tab)

| Key | Action |
|-----|--------|
| `Tab` | Toggle focus (Local ↔ Container pane) |
| `Enter` | Open directory / select file |
| `↑/↓` | Navigate |
| `Esc` / `q` | Go back / close |
| Double-click | Open directory |

## Logs Tab (Containers & Compose)

| Key | Action |
|-----|--------|
| `Space` | Pause / resume follow |
| `f` | Filter logs |
| `s` | Search logs |
| `t` | Toggle timestamps |
| `n` | Next search match |
| `p` | Previous search match |

## Command Palette (Ctrl+K)

- Type to fuzzy-search actions
- `↑/↓` to navigate results
- `Enter` to execute
- `Esc` to close

## Help Cheatsheet (?)

- Shows section/tab-specific shortcuts
- `Esc` / `q` to close

## Custom Keybindings

Configure in `~/.config/dockerman/prefs.json`:

```json
{
  "keybinds": {
    "quit": "x",
    "help": "h",
    "palette": "ctrl+k",
    "refresh": "ctrl+r",
    "split": "z",
    "sort": "S",
    "sortdir": "r",
    "filter": "/",
    "actionbar": "."
  }
}
```

Rebound keys work alongside built-ins and never interfere with text input.