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

### Changed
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
