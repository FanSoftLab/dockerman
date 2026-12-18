# Keyboard Shortcuts Reference

## Global

| Key | Action |
|-----|--------|
| `Tab` / `Shift+Tab` | Next / previous tab in the workspace. In the sidebar, or in a section without tabs: toggle focus |
| `1`..`8` | Jump to section in sidebar order: 1 Containers, 2 Images, 3 Volumes, 4 Networks, 5 Compose, 6 Events, 7 System, 8 Diagnostics |
| `[` / `]` | Previous / next tab within the current section (wraps). On a Ukrainian or Russian layout, `х` / `ї` (`ъ`) also work |
| `←` / `→` | Previous / next tab (in file browsers they open and leave directories) |
| `Esc` | Move focus from the workspace to the sidebar (`Tab` or `→` returns) |
| `↑/↓` / `j/k` | Navigate lists |
| `Enter` | Select / Run action |
| `?` | Context-sensitive help cheatsheet (section/tab) |
| `Ctrl+K` | Command palette (fuzzy search of all actions + key hints) |
| `.` | Expand / collapse workspace action bar (compact by default on terminals shorter than 32 rows) |
| `/` | Quick-find / filter on list sections |
| `z` | Toggle master-detail split |
| `q` | Quit |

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
| `Tab` | Container Files: local pane → container pane → next tab |
| `Shift+Tab` | Container Files: container pane → local pane → previous tab |
| `Enter` | Open directory / select file |
| `↑/↓` | Navigate |
| `Esc` / `q` | Go back / close |
| Double-click | Open directory |

## Logs Tab (Containers & Compose)

The highlighted line is the cursor. The pane follows new lines while the
status line shows `● following`.

| Key | Action |
|-----|--------|
| `↑/↓`, `k/j` | Move the cursor 1 line (stops following) |
| `PgUp` / `b`, `PgDn` / `Space` | Move 1 page |
| `Ctrl+U` / `Ctrl+D` | Move half a page |
| `Home` | Go to the first line |
| `End` / `G` | Go to the last line and follow new lines |
| Mouse wheel | Scroll; scroll to the bottom to follow again |
| `f` | Follow on / off |
| `p` | Pause / resume the stream (lines that arrive meanwhile are kept) |
| `g` | Go to line number |
| `/` | Search; `n` / `N` next / previous match |
| `F` | Filter (level, regex, since/until, tail) |
| `T` | Timestamps on / off |
| `J` | Pretty-print JSON lines |
| `D` | Dim lines that do not match the filter |
| `A` | Logs of all containers |
| `C` | Clear the buffer |
| `d` | Save to a file |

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