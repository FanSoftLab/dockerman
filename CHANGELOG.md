# Changelog

All notable, user-visible changes to dockerman are documented here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/); internal
refactors live in commit history.

## [Unreleased]

### Added
- Tabbed workspaces for Images (Details/History/Containers), Volumes
  (Details/Files) and Compose (Details/Configuration/Logs/Services/
  Containers/Images/Volumes), switchable with `Alt+1..7` or by clicking the
  tab bar.
- Compose Details tab shows aggregate and per-service CPU/MEM/NET usage.
- Long operations (system prune, buildx cache cleanup, image updates) run
  behind an inline footer progress bar; no modal opens and the raw command
  output is suppressed, the status line carries the summary.
- Mouse support in every workspace: tab-bar clicks, list selection that stays
  on the same entity across background re-sorts, full-width rows.

### Removed
- The standalone volume-browse modal: the Files workspace tab is the single
  browser now. [b] on a volume (and [b] in the orphan-volumes modal) opens the
  Files tab; viewing/editing from it returns to the tab instead of re-opening
  a modal, and Esc leaves the tab back to Details.

### Fixed
- Images tab shortcuts ([h]/[c]/[D], Alt+2/3) respond instantly even while
  the image list is still loading; previously the keys were silently ignored
  until the image fetch completed (~2s), so pressing them right after entering
  the section did nothing.
- The containers-using-image inspect modal is gone entirely: [c] and Alt+3
  only ever open the Containers workspace tab now.
- The image history tab reads like a changelog: layer number, size, date and
  the actual command (shell wrappers `/bin/sh -c` and `#(nop)` markers are
  stripped) instead of a raw truncated "created by" column.
- The volume Files tab scrolls with the mouse wheel as well as the keyboard.
- Switching to the Images History/Containers or Volumes Files tab no longer
  snaps back to Details after a few seconds: periodic refreshes kept resetting
  the active tab; tabs now reset only when entering a section.
- The Images "Containers" shortcut ([c], and [h]/[D] for History/Details)
  switches to the corresponding workspace tab instead of opening a one-off
  inspect modal.
- The Volumes Files tab is fully keyboard-navigable now (arrows/j/k,
  PgUp/PgDn/Home/End, Enter/right opens, Backspace/left goes up,
  v/e/c/d actions); moving the cursor is local and no longer re-lists the
  directory on every keystroke.
- The container table no longer corrupts rows whose state is colorized:
  padding counted ANSI escapes as width, truncating "exited"/"running" into
  stray fragments and shifting the remaining columns.

### Changed
- List scrolling keeps the selected row with a comfortable context margin
  (≈⅓ of the viewport above) instead of always pinning it to the bottom edge;
  long tables feel more natural when navigating with arrows or the mouse.
- Scrollbar rendering is more robust: exact line count, clamped thumb, and
  no layout jump when content fits the viewport.
- Visual polish: deeper selected-row background, bold active tabs/headers/
  selected rows, slightly refined muted palette, rounded borders on modals
  and toasts for clearer hierarchy.
- Images and Volumes tabs are full workspaces now: History/Containers
  (Images) and Files (Volumes) replace the whole pane instead of rendering
  under the entity list; the list stays on Details only.
- Diagnostics is tabbed: Alerts | History | Storage analyzer | Actions hub
  (`Alt+1..4` or clicking the tab bar). The actions hub keeps working from
  any tab via its shortcut letters.
- System is a pure host overview (load, disk usage, daemon info): the alerts,
  resource history, storage analyzer and actions hub blocks moved to the
  Diagnostics tabs instead of being duplicated in both sections.
- The redundant "Analyze resources" hub entry was removed; the analysis lives
  in the Diagnostics tabs.
- Sidebar sections follow a task-based order now: the five Docker object
  sections (Containers, Images, Volumes, Networks, Compose), then Events
  (live activity), then System and Diagnostics (host maintenance and deep
  analysis). Number keys, sidebar arrows and sidebar clicks all follow this
  display order.
- The System view reads top-down as attention -> state -> trend -> details ->
  actions: resource alerts first, then host/container load, resource history,
  disk usage and daemon info, with the Actions hub last.
- The Actions hub groups intents by risk progression: safe reads first
  (Analyze resources, Diagnose Docker, Test connectivity), then maintenance
  (Update images, Backup data), then the risky cleanup entries last.
- "Analyze resources" no longer merely re-enters the section it is already
  in: it refreshes the resource samples and jumps to the history & alerts
  blocks at the top of the System view.
- Initial log load paints once after a short debounce instead of scrolling
  per chunk; a live tail still follows visibly.
- Table rows span the full width of the right block; the selection highlight
  covers it entirely.
- Container resource history shows live CPU/MEM/NET immediately (single-sample
  fallback) and sampling is O(1) per point.
- Docker SDK client upgraded v25 → v28.5.2; Go toolchain bumped to 1.26.6+.
- Volume restore validates archives before extraction: absolute paths, `..`
  components and links escaping the volume root are rejected (tar-slip).

### Fixed
- Long lists no longer overflow the terminal, which used to scroll every
  frame and shift all mouse clicks onto neighboring rows — most visibly when
  an alert banner appeared.
- The header line truncates its dynamic fields (host, engine, active
  container) instead of wrapping; a wrapped header shifted every mouse
  hit-test by the overflow amount.
- Mouse-wheel scrolling now works in the plain list sections (Containers
  details, Images, Networks, Volumes, Compose), so rows below the fold stay
  reachable by mouse when an alert banner squeezes the workspace.
- Container logs work again for TTY containers: their raw byte stream was
  being demultiplexed as frame headers, which silently swallowed every line.
- Container logs actually paint: the initial-load debounce tick
  (`logRenderTickMsg`) was never routed by `Update`, so the buffer stayed
  blank after the first burst.
- Mouse clicks in the Images, Volumes and Compose lists select the row under
  the cursor; the tabbed sections start their data two rows lower than the
  previously assumed offset, which shifted every click by two.
- In the System section up/down (and j/k) now move the Actions-hub selection
  instead of scrolling the page, so an action can be chosen; PgUp/PgDn/Home/End
  and the wheel still scroll.
- Disk-cleanup commands no longer leak their raw CLI output onto the screen:
  the buildx-prune summary (a build-cache table with a Total line) was
  appended to the status message and rendered as extra styled footer rows.
  The status line now carries only the one-line summary; detailed output is
  kept in error messages for diagnostics.
- Files saved from the editor, container log exports and container filesystem
  snapshots are created mode 0600 (they routinely contain secrets).
- Connectivity probes validate their target host before interpolating into a
  shell inside the probed container.
- Starting dockerman with an unreachable daemon no longer crashes: the app
  degrades to an inert view where q/Ctrl+C/Esc still quit.
- Resource history renders CPU/MEM/NET even when only a single sample exists.
