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
  behind a progress modal that closes itself on completion; the summary lands
  in the status line.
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
- Files saved from the editor, container log exports and container filesystem
  snapshots are created mode 0600 (they routinely contain secrets).
- Connectivity probes validate their target host before interpolating into a
  shell inside the probed container.
- Starting dockerman with an unreachable daemon no longer crashes: the app
  degrades to an inert view where q/Ctrl+C/Esc still quit.
- Resource history renders CPU/MEM/NET even when only a single sample exists.
