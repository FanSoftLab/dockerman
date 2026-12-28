# Keyboard Shortcuts Reference

Keys are case-sensitive: `r` and `R` are different actions.
Press `?` in dockerman to see the keys for the current section and tab.

## Global

| Key | Action |
|-----|--------|
| `1`..`8` | Open a section: 1 Containers, 2 Images, 3 Volumes, 4 Networks, 5 Compose, 6 Events, 7 System, 8 Diagnostics |
| `[` / `]` | Previous / next tab (wraps). On a Ukrainian or Russian layout, `х` / `ї` (`ъ`) also work |
| `Tab` / `Shift+Tab` | Next / previous tab. In the sidebar, or in a section without tabs, `Tab` toggles focus |
| `←` / `→` | Previous / next tab. In the volume file browser: leave / open a directory |
| `Esc` | Close a modal, or move focus to the sidebar (`Tab` or `→` returns) |
| `↑` / `↓`, `k` / `j` | Move in a list or scroll |
| `PgUp` / `PgDn`, `Home` / `End` | Move one page, or go to the first / last row |
| `g` / `G` | Go to the first / last row |
| `Ctrl+R` | Refresh the current section |
| `?` | Help cheatsheet for the current section and tab |
| `Ctrl+K` | Command palette |
| `Ctrl+X` | Tasks: see progress and Watch output, stop a task with `x` |
| `.` | Expand / collapse the action bar (starts compact on terminals shorter than 32 rows) |
| `z` | Split view on / off (needs a wide terminal) |
| `q` / `Ctrl+C` | Quit. Dockerman asks first if tasks run |

Some tabs use `g` for a different action. For example, `g` in Logs goes to a line number.

## Lists

These keys work in Containers, Images, Volumes, Networks and Compose.

| Key | Action |
|-----|--------|
| `/` | Filter the list. `Enter` keeps the filter, `Esc` clears it |
| `S` | Sort by the next column |
| `r` | Reverse the sort direction |

You can also click a column header to sort by it. Click it again to reverse the direction.

## Containers

Tab order: Details → Logs → Top → Env → Files → Diagnostics

### Details tab

| Key | Action |
|-----|--------|
| `s` / `t` / `R` | Start / stop / restart |
| `p` / `u` | Pause / unpause |
| `e` | Open a shell (`/bin/sh`) |
| `i` | Inspect |
| `d` | Remove (forced) |
| `c` | Run a new container |
| `o` | Select a container from a list |
| `l` | Set CPU, memory and PID limits, and the restart policy |
| `m` | Rename |
| `C` | Commit to an image |
| `y` | Clone |
| `w` | Recreate |
| `E` | Export the filesystem to a tar file |
| `T` | Connectivity test |
| `D` | Show the Dockerfile |

### Logs tab

These keys also work on Compose → Logs, except `A` and `d`.
The highlighted line is the cursor. The log follows new lines while the status line shows `● following`.

| Key | Action |
|-----|--------|
| `↑` / `↓`, `k` / `j` | Move the cursor 1 line (stops following) |
| `PgUp` / `b`, `PgDn` / `Space` | Move 1 page |
| `Ctrl+U` / `Ctrl+D` | Move half a page |
| `Home` | Go to the first line |
| `End` / `G` | Go to the last line and follow new lines |
| Mouse wheel | Scroll. Scroll to the bottom to follow again |
| `f` | Follow on / off |
| `p` | Pause / resume. Lines that arrive during a pause are kept |
| `g` | Go to a line number |
| `/` | Search. `n` / `N` go to the next / previous match |
| `F` | Filter by level, regex, time range or line count |
| `T` | Timestamps on / off |
| `J` | Pretty-print JSON lines |
| `D` | Dim lines that do not match the filter |
| `C` | Clear the buffer |
| `A` | Logs of all running containers (Containers only) |
| `d` | Save to a file (Containers only) |

### Top tab

| Key | Action |
|-----|--------|
| `↑` / `↓` | Select a process |
| `x` | Kill the selected process |

### Env tab

| Key | Action |
|-----|--------|
| `e` | Open the environment manager |
| `h` | Show / hide secret values |
| `s` | Export to a `.env` file |

### Files tab

The left pane shows local files. The right pane shows container files.

| Key | Action |
|-----|--------|
| `Tab` | Local pane → container pane → next tab |
| `Shift+Tab` | Container pane → local pane → previous tab |
| `Enter` | Open a directory |
| `Space` | Select / deselect an item |
| `Shift+↑` / `Shift+↓` | Select a range |
| `c` | Copy the selected items to the other pane |
| `v` / `e` | View / edit a text file |
| `m` | Move or rename |
| `x` | Delete the selected items |
| `D` | Compare the local file with the container file |
| `Ctrl+R` | Reload both panes |

### File editor

These keys also work when you edit a file from the volume browser.

| Key | Action |
|-----|--------|
| `Ctrl+S` | Save |
| `Enter` | New line |
| `Tab` | Insert a tab. It shows as `⇥` |
| `Esc` | Close without saving |

### Diagnostics tab

| Key | Action |
|-----|--------|
| `↑` / `↓` | Move in the socket list |
| `/` | Search. `n` / `N` go to the next / previous match |
| `f` | Filter, for example `state:listen port:5432 addr:172.17` |
| `s` | Cycle the socket state filter |
| `Esc` | Clear the filter and search |

## Images

Tab order: Details → History → Containers

| Key | Action |
|-----|--------|
| `Enter` / `V` | Run a container from the image |
| `i` | Inspect |
| `l` | Show layers |
| `p` / `P` | Pull / push |
| `u` | Pull the image again to update it |
| `t` | Tag |
| `s` | Save to a tar file in the current directory |
| `d` | Remove (forced) |
| `X` | Remove dangling images |
| `Z` | Remove images that no container uses |
| `v` | Vulnerability scan (needs Trivy or Grype on `PATH`) |
| `F` | Search Docker Hub |
| `a` | Analyze a Dockerfile |
| `D` | Show the image Dockerfile. On the Containers tab: go to Details |
| `h` / `c` | Go to the History / Containers tab |

## Volumes

Tab order: Details → Files

### Details tab

| Key | Action |
|-----|--------|
| `c` | Create |
| `i` | Inspect |
| `d` | Remove (forced) |
| `b` | Browse files |
| `B` | Back up to `~/<volume>.tar.gz` |
| `Z` | Restore from `~/<volume>.tar.gz`. This deletes the current volume contents first |
| `X` | Export to `~/<volume>-export.tar.gz` |
| `o` | List orphan volumes |

### Files tab

| Key | Action |
|-----|--------|
| `Enter` / `→` | Open a directory or view a file |
| `Backspace` / `←` | Go up one directory |
| `v` | View |
| `e` | Edit (only when the host can read the volume mountpoint) |
| `c` | Copy the file to the local directory of the container Files tab |
| `d` | Copy the file to your home directory |
| `Ctrl+R` | Reload |

## Networks

| Key | Action |
|-----|--------|
| `c` | Create |
| `i` | Inspect |
| `t` | Connectivity test |
| `d` | Remove |

To remove all unused networks, press `l` in Diagnostics.

## Compose

Tab order: Details → Configuration → Logs → Services → Containers → Images → Volumes

`↓` past the last stack enters the lower list. `↑` above its first row returns to the stack table.

### Stack actions

These keys work on the Details and Configuration tabs. Other tabs change some of them, as shown below.

| Key | Action |
|-----|--------|
| `u` | Up |
| `d` | Down. Named volumes are kept |
| `R` | Restart |
| `w` | Recreate (down, then up) |
| `p` | Pull images |
| `b` | Build |
| `U` | Update (pull, then up) |
| `W` | Start / stop Watch |
| `s` | Scale a service |
| `l` | Load logs |
| `v` | Open the services window |
| `a` | Analyze the compose file |
| `Enter` / `i` / `C` | Show the compose file |

### Services and Containers tabs

| Key | Action |
|-----|--------|
| `u` | Start the selected service or container |
| `s` / `t` | Stop |
| `r` | Restart |
| `b` | Build the service |
| `B` / `R` | Rebuild the service |
| `d` | Services tab: down for the whole stack. Containers tab: remove the container |
| `l` | Containers tab: set limits |
| `Enter` | Containers tab: open the container in the Containers section |

### Images and Volumes tabs

| Key | Action |
|-----|--------|
| `Enter` | Open the item in its own section |
| `d` | Remove the item |
| `B` | Volumes tab: back up the volume |

## Events

| Key | Action |
|-----|--------|
| `Space` | Pause / resume the stream |
| `f` | Filter events |
| `c` | Clear the list |

## System

| Key | Action |
|-----|--------|
| `↑` / `↓` | Scroll |
| `A` | Edit alert thresholds |
| `P` | Cleanup policies |
| `c` | Disk cleanup form |
| `p` | Prune stopped containers, unused networks and unused images |
| `b` / `B` | Clean the build cache / all build cache (Docker only) |
| `C` | Switch the Docker context (Docker only). Not possible while a task runs |

## Diagnostics

Tab order: Alerts → History → Storage analyzer → Actions hub

These keys work on every Diagnostics tab. `Enter` also runs the selected action on every tab.

| Key | Action |
|-----|--------|
| `Enter` | Run the action selected in the Actions hub |
| `p` | Prune stopped containers, unused networks and unused images |
| `C` | Remove stopped containers. Paused and restarting containers stay |
| `v` | Remove orphan volumes, also named ones |
| `l` | Remove unused networks |
| `b` / `B` | Clean the build cache / all build cache (Docker only) |
| `P` | Update all images |
| `R` | Restart all running containers |
| `c` | Disk cleanup form |
| `r` / `g` | Generate a diagnostic report |
| `i` | Show the last report. In the report, `s` saves it to a path and `S` saves it to your home directory |
| `w` | Show the Swarm status (Docker only) |
| `Alt+<key>` / `Ctrl+O` | Open the cleanup form for an action before it runs |

## Command Palette

Press `Ctrl+K`, then type to search. `↑` / `↓` select a result, `Enter` runs it, `Esc` closes the palette.

## Custom Keybindings

You can add your own keys for global actions in `prefs.json`. The built-in keys continue to work.
See [Custom Keybindings](./CONFIGURATION.md#custom-keybindings).
