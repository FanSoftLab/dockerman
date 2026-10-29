# Keyboard Shortcuts Reference

## Global

| Key | Action |
|-----|--------|
| `Tab` | Toggle focus (Sidebar ↔ Workspace) |
| `1-8` | Jump to section |
| `Alt+1..8` | Jump to section (Alt+1 = Containers) |
| `Alt+1..7` | Switch tabs within a section (Containers 1–6, Images 1–3, Volumes 1–2, Compose 1–7) |
| `↑/↓` / `j/k` | Navigate lists |
| `Enter` | Select / Run action |
| `?` | Context-sensitive help cheatsheet (section/tab) |
| `Ctrl+K` | Command palette (fuzzy search of all actions + key hints) |
| `.` | Expand / collapse workspace action bar |
| `/` | Quick-find / filter on list sections |
| `z` | Toggle master-detail split |
| `q` / `Esc` | Quit / Close modal / Go back |

## Container Tabs (Alt+1..6)

| Key | Tab |
|-----|-----|
| `Alt+1` | Details |
| `Alt+2` | Logs |
| `Alt+3` | Top (processes) |
| `Alt+4` | Env |
| `Alt+5` | Files |
| `Alt+6` | Diagnostics |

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

## Image Tabs (Alt+1..3)

| Key | Tab |
|-----|-----|
| `Alt+1` | Details |
| `Alt+2` | History |
| `Alt+3` | Containers |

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

## Volume Tabs (Alt+1..2)

| Key | Tab |
|-----|-----|
| `Alt+1` | Details |
| `Alt+2` | Files |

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

## Compose Tabs (Alt+1..7)

| Key | Tab |
|-----|-----|
| `Alt+1` | Details |
| `Alt+2` | Configuration |
| `Alt+3` | Logs |
| `Alt+4` | Services |
| `Alt+5` | Containers |
| `Alt+6` | Images |
| `Alt+7` | Volumes |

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

## Diagnostics Tabs (Alt+1..4)

| Key | Tab |
|-----|-----|
| `Alt+1` | Alerts |
| `Alt+2` | History |
| `Alt+3` | Storage analyzer |
| `Alt+4` | Actions hub |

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