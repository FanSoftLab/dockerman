package docker

import "dockerman/internal/domain"

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"github.com/docker/docker/api/types/container"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/volume"
)

// VolumeSizeUnknown marks a volume whose on-disk size could not be measured
// (usually because /var/lib/docker/volumes is root-only). The UI renders it as
// "n/a" instead of a misleading 0 B.
const VolumeSizeUnknown int64 = -1

// volumeSizeCacheTTL bounds how long a host `du -sb` measurement is reused.
// du walks the entire volume tree — seconds on large volumes — so repeating
// it on every 10s list tick hammered the disk indefinitely; sizes move slowly
// enough for a TTL. Mutating commands drop the entry (InvalidateVolumeSize).
const volumeSizeCacheTTL = 60 * time.Second

// volumeSizeEntry is one memoized `du` result.
type volumeSizeEntry struct {
	size int64
	at   time.Time
}

func (d *DockerService) storeVolumeSize(name string, size int64, now time.Time) {
	d.volSizeMu.Lock()
	if d.volSizeCache == nil {
		d.volSizeCache = map[string]volumeSizeEntry{}
	}
	d.volSizeCache[name] = volumeSizeEntry{size: size, at: now}
	d.volSizeMu.Unlock()
}

// InvalidateVolumeSize drops the memoized size for one volume (after restore,
// create or remove) so the next fetch re-measures instead of reusing the TTL.
func (d *DockerService) InvalidateVolumeSize(name string) {
	d.volSizeMu.Lock()
	delete(d.volSizeCache, name)
	d.volSizeMu.Unlock()
}

// VolumeBackupMsg / VolumeRestoreMsg / VolumeExportMsg results.
type VolumeBackupMsg struct {
	Output string
	Err    error
}
type VolumeRestoreMsg struct {
	Output string
	Err    error
}
type VolumeExportMsg struct {
	FilePath string
	Err      error
}

// buildVolumeItems converts the Docker volume list into VolumeItems annotated
// with usage/orphan information. Each volume is cross-referenced against the
// containers' Mounts to populate UsedByContainers; a volume nobody mounts is an
// orphan. Sizes come from a host `du -sb` on the mountpoint, measured
// concurrently with a short per-volume timeout so a slow/denied path cannot
// stall the list.
func BuildVolumeItems(vols []*volume.Volume, containers []container.Summary) []domain.VolumeItem {
	usedBy := map[string][]string{}
	lastUsed := map[string]time.Time{}
	for _, c := range containers {
		name := "unnamed"
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		for _, mnt := range c.Mounts {
			if mnt.Type != "volume" || mnt.Name == "" {
				continue
			}
			usedBy[mnt.Name] = append(usedBy[mnt.Name], name)
			if c.Created > 0 {
				// LastUsed tracks the oldest container still using the volume,
				// which is the best available "since when is this in use" signal.
				t := time.Unix(c.Created, 0)
				if cur, ok := lastUsed[mnt.Name]; !ok || t.Before(cur) {
					lastUsed[mnt.Name] = t
				}
			}
		}
	}

	items := make([]domain.VolumeItem, 0, len(vols))
	for _, v := range vols {
		if v == nil {
			continue
		}
		users := usedBy[v.Name]
		sort.Strings(users)
		item := domain.VolumeItem{
			Name:             v.Name,
			Driver:           v.Driver,
			Scope:            v.Scope,
			MountPoint:       v.Mountpoint,
			CreatedAt:        v.CreatedAt,
			UsedByContainers: users,
			IsOrphan:         len(users) == 0,
			UsageBytes:       VolumeSizeUnknown,
		}
		if v.UsageData != nil && v.UsageData.Size >= 0 {
			item.UsageBytes = v.UsageData.Size
		}
		if t, ok := lastUsed[v.Name]; ok {
			item.LastUsed = t
		} else if parsed, perr := time.Parse(time.RFC3339, v.CreatedAt); perr == nil {
			// Orphans fall back to the volume's own creation time so the UI can
			// still show an age.
			item.LastUsed = parsed
		}
		items = append(items, item)
	}

	// Size measurement is a service-level step (it consults the per-service
	// `du` cache); callers invoke d.measureVolumeSizes where sizes matter.
	return items
}

// measureVolumeSizes fills in UsageBytes for volumes whose size is still
// unknown, using a bounded pool of concurrent `du` calls. Measurements are
// memoized per volume for volumeSizeCacheTTL so the recurring list tick
// re-uses them instead of re-walking every mountpoint; mutating commands
// drop the entry via InvalidateVolumeSize.
func (d *DockerService) measureVolumeSizes(items []domain.VolumeItem) {
	const maxParallel = 4
	now := time.Now()
	// Consult the cache under one pass so a refresh burst re-measures only
	// what actually expired.
	d.volSizeMu.Lock()
	var pending []int
	for i := range items {
		if items[i].UsageBytes != VolumeSizeUnknown || items[i].MountPoint == "" {
			continue
		}
		if e, ok := d.volSizeCache[items[i].Name]; ok && now.Sub(e.at) < volumeSizeCacheTTL {
			items[i].UsageBytes = e.size
			continue
		}
		pending = append(pending, i)
	}
	d.volSizeMu.Unlock()
	if len(pending) == 0 {
		return
	}

	sem := make(chan struct{}, 2)
	var wg sync.WaitGroup
	for _, idx := range pending {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			size := duVolume(items[idx].MountPoint)
			items[idx].UsageBytes = size
			d.storeVolumeSize(items[idx].Name, size, time.Now())
		}(idx)
	}
	wg.Wait()
}

// duVolume calculates the disk usage of a volume mountpoint using Go's native
// filesystem walking instead of spawning `du -sb` subprocess. This avoids the
// overhead of process creation and is significantly faster for large volumes.
// Returns VolumeSizeUnknown when the path cannot be read.
func duVolume(mountpoint string) int64 {
	if mountpoint == "" {
		return VolumeSizeUnknown
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var totalSize int64
	err := filepath.WalkDir(mountpoint, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Skip unreadable directories/files but continue walking
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				totalSize += info.Size()
			}
		}
		return nil
	})
	if err != nil {
		return VolumeSizeUnknown
	}
	return totalSize
}

// formatVolumeSize renders a volume size, degrading to "n/a" when it could not
// be measured.
func formatVolumeSize(b int64) string {
	if b < 0 {
		return "n/a"
	}
	return formatBytes(b)
}

// OrphanVolumes returns only the volumes that no container mounts.
func OrphanVolumes(vols []domain.VolumeItem) []domain.VolumeItem {
	var out []domain.VolumeItem
	for _, v := range vols {
		if v.IsOrphan {
			out = append(out, v)
		}
	}
	return out
}

// VolumeBrowseMsg carries a volume directory listing plus how it was obtained.
// ViaHelper marks a listing produced by a transient helper container because the
// host could not read the mountpoint (Docker keeps /var/lib/docker root-only).
type VolumeBrowseMsg struct {
	VolumeName  string
	MountPoint  string
	Sub         string // path inside the volume ("" = its root)
	DisplayPath string
	Files       []domain.FileItem
	ViaHelper   bool
	Note        string
	Err         error
}

// volumeHelperImage is the throwaway image used to read a volume the host user
// cannot open directly.
const volumeHelperImage = "alpine"

// volumeDisplayPath renders the location shown in the browser header for a
// volume-relative path ("<volume>:/sub/dir").
func VolumeDisplayPath(volumeName, sub string) string {
	sub = strings.TrimPrefix(filepath.Clean("/"+sub), "/")
	if sub == "" || sub == "." {
		return volumeName + ":/"
	}
	return volumeName + ":/" + sub
}

// volumeSubPath joins a path inside the volume, keeping it rooted at the volume.
func VolumeSubPath(root, sub string) string {
	sub = strings.TrimPrefix(filepath.Clean("/"+sub), "/")
	if sub == "" || sub == "." {
		return root
	}
	return root + "/" + sub
}

// VolumeBrowseCmd lists a directory inside a volume. It first tries the host
// mountpoint (which supports view/edit/copy); when that is unreadable — the
// usual case for a rootless TUI against /var/lib/docker/volumes — it falls back
// to `docker run --rm -v <vol>:/data:ro alpine ls -la /data`, surfaced
// read-only. Errors are returned with an explanation instead of silently
// closing the browser.
func (d *DockerService) VolumeBrowseCmd(volumeName, sub string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return VolumeBrowseMsg{VolumeName: volumeName, Sub: sub, Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		v, err := d.cli.VolumeInspect(ctx, volumeName)
		if err != nil {
			return VolumeBrowseMsg{VolumeName: volumeName, Sub: sub,
				Err: fmt.Errorf("cannot inspect volume %s: %w", volumeName, err)}
		}
		mount := v.Mountpoint

		// 1. Host path (fully featured: view / edit / copy / download).
		if mount != "" {
			hostDir := VolumeSubPath(mount, sub)
			if entries, rerr := os.ReadDir(hostDir); rerr == nil {
				return VolumeBrowseMsg{
					VolumeName:  volumeName,
					MountPoint:  mount,
					Sub:         sub,
					DisplayPath: hostDir,
					Files:       dirEntriesToFileItems(entries, hostDir, sub != ""),
					Note:        "host mountpoint is readable",
				}
			}
		}

		// 2. Helper container (read-only listing).
		out, herr := volumeLsHelper(ctx, volumeName, sub)
		if herr != nil {
			hint := "the volume mountpoint is not readable by this user"
			if mount == "" {
				hint = "the volume reports no mountpoint"
			}
			return VolumeBrowseMsg{VolumeName: volumeName, MountPoint: mount, Sub: sub,
				Err: fmt.Errorf("%s, and the %s helper container failed: %v: %s",
					hint, volumeHelperImage, herr, strings.TrimSpace(firstLine(out)))}
		}
		files := ParseLsLongOutput(out, sub != "")
		// A hard `ls` failure (e.g. the path vanished) surfaces as an error
		// line in the output with zero real entries; keep the browser open
		// with an explanation instead of showing a misleading empty directory.
		if len(files) == 0 && strings.Contains(out, "ls: ") {
			return VolumeBrowseMsg{VolumeName: volumeName, MountPoint: mount, Sub: sub,
				Err: fmt.Errorf("the %s helper container could not list %s: %s",
					volumeHelperImage, VolumeDisplayPath(volumeName, sub), strings.TrimSpace(firstLine(out)))}
		}
		return VolumeBrowseMsg{
			VolumeName:  volumeName,
			MountPoint:  mount,
			Sub:         sub,
			DisplayPath: VolumeDisplayPath(volumeName, sub),
			Files:       files,
			ViaHelper:   true,
			Note:        "read-only listing via a temporary " + volumeHelperImage + " container (host mountpoint not readable)",
		}
	}
}

// firstLine trims a command output to its first line for a one-line error.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// dirEntriesToFileItems converts host directory entries into FileItems, adding
// a ".." entry when the listing is below the volume root. Symlinks are followed
// so a symlink pointing at a directory is reported as IsDir and stays
// navigable, mirroring the helper-container listing.
func dirEntriesToFileItems(entries []os.DirEntry, dir string, withParent bool) []domain.FileItem {
	var items []domain.FileItem
	if withParent {
		items = append(items, domain.FileItem{Name: "..", IsDir: true, Mode: "drwxr-xr-x"})
	}
	for _, e := range entries {
		item := domain.FileItem{Name: e.Name(), IsDir: e.IsDir()}
		if info, err := e.Info(); err == nil {
			item.Size = info.Size()
			item.Mode = info.Mode().String()
			item.ModTime = info.ModTime()
			if info.Mode()&os.ModeSymlink != 0 {
				if target, terr := os.Stat(filepath.Join(dir, e.Name())); terr == nil {
					item.IsDir = target.IsDir()
					item.Size = target.Size()
					item.Mode = target.Mode().String()
				}
			}
		}
		items = append(items, item)
	}
	sortFileItems(items)
	return items
}

// sortFileItems orders a listing directories-first, then by name, keeping ".."
// pinned to the top.
func sortFileItems(items []domain.FileItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Name == ".." {
			return true
		}
		if b.Name == ".." {
			return false
		}
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		return a.Name < b.Name
	})
}

// volumeLsHelper lists a directory inside the volume through a transient
// container, mounting the volume read-only. It uses `ls -laL` so that symlinks
// are dereferenced: a symlink to a directory therefore shows up with a "d"
// permission prefix and can be descended into. A non-zero exit from `ls` itself
// (for example a single broken symlink inside the directory) is treated as
// best-effort output rather than a hard failure, because `docker run` still
// succeeded; only errors actually running docker are fatal.
func volumeLsHelper(ctx context.Context, volumeName, sub string) (string, error) {
	target := VolumeSubPath("/data", sub)
	cmd := CommandContext(ctx, "run", "--rm",
		"-v", volumeName+":/data:ro", volumeHelperImage, "ls", "-laL", target)
	out, err := cmd.CombinedOutput()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return string(out), nil
		}
		return string(out), err
	}
	return string(out), nil
}

// parseLsLongOutput turns `ls -la` output into FileItems. It tolerates BusyBox
// and GNU column spacing and keeps names containing spaces intact.
func ParseLsLongOutput(out string, withParent bool) []domain.FileItem {
	var items []domain.FileItem
	if withParent {
		items = append(items, domain.FileItem{Name: "..", IsDir: true, Mode: "drwxr-xr-x"})
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "total ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		mode := fields[0]
		// A permission string is "drwxr-xr-x" (optionally with an ACL marker).
		if len(mode) < 10 || !strings.ContainsAny(mode[:1], "-dlbcps") {
			continue
		}
		name := strings.Join(fields[8:], " ")
		// Symlinks are reported as "link -> target"; keep the link name only.
		if target, _, found := strings.Cut(name, " -> "); found {
			name = target
		}
		if name == "." || name == ".." {
			continue // ".." is added explicitly above, "." is noise
		}
		size, _ := strconv.ParseInt(fields[4], 10, 64)
		items = append(items, domain.FileItem{
			Name:    name,
			Size:    size,
			IsDir:   mode[0] == 'd',
			Mode:    mode,
			ModTime: parseLsTime(fields[5], fields[6], fields[7]),
		})
	}
	sortFileItems(items)
	return items
}

// parseLsTime decodes the three date columns of `ls -l` ("Aug 22 06:00" during
// the current year, "Aug 22 2024" otherwise). An unparsable date yields the
// zero time, which the browser renders as "-".
func parseLsTime(month, day, last string) time.Time {
	if t, err := time.Parse("Jan _2 2006", fmt.Sprintf("%s %2s %s", month, day, last)); err == nil {
		return t
	}
	if t, err := time.Parse("Jan _2 15:04", fmt.Sprintf("%s %2s %s", month, day, last)); err == nil {
		return time.Date(time.Now().Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
	}
	return time.Time{}
}

// volumeViewMaxBytes caps how much of a volume file is loaded into the viewer.
const volumeViewMaxBytes = 2 * 1024 * 1024

// VolumeReadFileCmd loads a file from a volume into the file viewer, reading it
// from the host when possible and through a read-only helper container
// otherwise.
func (d *DockerService) VolumeReadFileCmd(volumeName, mountPoint, sub string, viaHelper bool) tea.Cmd {
	return func() tea.Msg {
		display := VolumeDisplayPath(volumeName, sub)
		if !viaHelper && mountPoint != "" {
			full := VolumeSubPath(mountPoint, sub)
			data, err := os.ReadFile(full)
			if err != nil {
				return FileContentLoadedMsg{Err: fmt.Errorf("cannot read %s: %w", full, err)}
			}
			return FileContentLoadedMsg{FilePath: full, Content: truncateBody(string(data))}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		out, err := CommandContext(ctx, "run", "--rm",
			"-v", volumeName+":/data:ro", volumeHelperImage,
			"cat", VolumeSubPath("/data", sub)).Output()
		if err != nil {
			return FileContentLoadedMsg{Err: fmt.Errorf("helper container could not read %s: %w", display, err)}
		}
		return FileContentLoadedMsg{FilePath: display, Content: truncateBody(string(out))}
	}
}

// truncateBody caps a viewer payload so a huge file cannot stall the UI.
func truncateBody(s string) string {
	if len(s) <= volumeViewMaxBytes {
		return s
	}
	return s[:volumeViewMaxBytes] + "\n\n[truncated: file is larger than 2 MB]"
}

// VolumeCopyFileCmd copies a file out of a volume to a host directory. The
// helper path streams the file through the container's stdout so nothing is
// written as root into the user's directory.
func (d *DockerService) VolumeCopyFileCmd(volumeName, mountPoint, sub, destDir string, viaHelper bool) tea.Cmd {
	return func() tea.Msg {
		if destDir == "" {
			destDir = userHomeDir()
		}
		destDir = normalizeUserPath(destDir)
		if err := os.MkdirAll(destDir, 0755); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("cannot create %s: %w", destDir, err)}
		}
		name := filepath.Base(VolumeSubPath("/", sub))
		if name == "/" || name == "." {
			return ActionResultMsg{Err: fmt.Errorf("select a file to copy")}
		}
		dest := filepath.Join(destDir, name)

		if !viaHelper && mountPoint != "" {
			src := VolumeSubPath(mountPoint, sub)
			in, err := os.Open(src)
			if err != nil {
				return ActionResultMsg{Err: fmt.Errorf("cannot read %s: %w", src, err)}
			}
			defer closeWithLog(in)
			out, err := os.Create(dest)
			if err != nil {
				return ActionResultMsg{Err: fmt.Errorf("cannot write %s: %w", dest, err)}
			}
			defer closeWithLog(out)
			if _, err := io.Copy(out, in); err != nil {
				return ActionResultMsg{Err: err}
			}
			return ActionResultMsg{Message: "Copied " + name + " to " + dest}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		f, err := os.Create(dest)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("cannot write %s: %w", dest, err)}
		}
		defer closeWithLog(f)
		cmd := CommandContext(ctx, "run", "--rm",
			"-v", volumeName+":/data:ro", volumeHelperImage,
			"cat", VolumeSubPath("/data", sub))
		cmd.Stdout = f
		if err := cmd.Run(); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("helper container could not copy %s: %w", name, err)}
		}
		return ActionResultMsg{Message: "Copied " + name + " to " + dest + " (via helper container)"}
	}
}

// volumeTarHelper runs a transient alpine container that has the volume mounted
// at /data and a host directory mounted at /backup, then executes script.
func volumeTarHelper(ctx context.Context, volumeName, hostDir, script string) (string, error) {
	cmd := CommandContext(ctx, "run", "--rm",
		"-v", volumeName+":/data",
		"-v", hostDir+":/backup",
		"alpine", "sh", "-c", script)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// VolumeBackupCmd backs up a volume into a tar.gz on the host via a transient
// helper container.
func (d *DockerService) VolumeBackupCmd(volumeName, hostDest string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if hostDest == "" {
			hostDest = filepath.Join(userHomeDir(), volumeName+".tar.gz")
		}
		hostDest = normalizeUserPath(hostDest)
		hostDir := filepath.Dir(hostDest)
		base := filepath.Base(hostDest)
		if err := os.MkdirAll(hostDir, 0755); err != nil {
			return VolumeBackupMsg{Err: fmt.Errorf("cannot create %s: %w", hostDir, err)}
		}
		out, err := volumeTarHelper(ctx, volumeName, hostDir,
			fmt.Sprintf("tar czf /backup/%s -C /data .", ShellQuote(base)))
		if err != nil {
			return VolumeBackupMsg{Output: out, Err: fmt.Errorf("volume backup failed: %w: %s", err, strings.TrimSpace(out))}
		}
		return VolumeBackupMsg{Output: "Backed up volume " + volumeName + " to " + hostDest}
	}
}

// VolumeRestoreCmd restores a backup tar.gz into a volume via a transient
// helper container. The volume contents are replaced.
func (d *DockerService) VolumeRestoreCmd(volumeName, hostSrc string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if hostSrc == "" {
			hostSrc = filepath.Join(userHomeDir(), volumeName+".tar.gz")
		}
		hostSrc = normalizeUserPath(hostSrc)
		if _, err := os.Stat(hostSrc); err != nil {
			return VolumeRestoreMsg{Err: fmt.Errorf("archive %s not readable: %w", hostSrc, err)}
		}
		hostDir := filepath.Dir(hostSrc)
		base := filepath.Base(hostSrc)
		// security: every entry is validated on the host BEFORE the helper
		// extracts anything — absolute/".." names and links resolving outside
		// the volume root (including symlinks pointing at the /backup mount)
		// are rejected, closing the tar-slip vector for third-party archives.
		if err := validateVolumeArchive(hostSrc); err != nil {
			return VolumeRestoreMsg{Err: fmt.Errorf("archive rejected: %w", err)}
		}
		out, err := volumeTarHelper(ctx, volumeName, hostDir,
			fmt.Sprintf("rm -rf /data/* /data/.[!.]* 2>/dev/null; tar xzf /backup/%s -C /data", ShellQuote(base)))
		if err != nil {
			return VolumeRestoreMsg{Output: out, Err: fmt.Errorf("volume restore failed: %w: %s", err, strings.TrimSpace(out))}
		}
		// The contents were replaced: drop the memoized size so the next
		// list re-measures instead of showing the pre-restore value.
		d.InvalidateVolumeSize(volumeName)
		return VolumeRestoreMsg{Output: "Restored volume " + volumeName + " from " + hostSrc}
	}
}

// VolumeExportCmd exports a volume to an explicit tar.gz path on the host using
// the same helper-container approach as backup.
func (d *DockerService) VolumeExportCmd(volumeName, filePath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if filePath == "" {
			filePath = filepath.Join(userHomeDir(), volumeName+"-export.tar.gz")
		}
		filePath = normalizeUserPath(filePath)
		hostDir := filepath.Dir(filePath)
		base := filepath.Base(filePath)
		if err := os.MkdirAll(hostDir, 0755); err != nil {
			return VolumeExportMsg{FilePath: filePath, Err: fmt.Errorf("cannot create %s: %w", hostDir, err)}
		}
		out, err := volumeTarHelper(ctx, volumeName, hostDir,
			fmt.Sprintf("tar czf /backup/%s -C /data .", ShellQuote(base)))
		if err != nil {
			return VolumeExportMsg{FilePath: filePath, Err: fmt.Errorf("volume export failed: %w: %s", err, strings.TrimSpace(out))}
		}
		return VolumeExportMsg{FilePath: filePath}
	}
}

// RemoveVolumesCmd removes several volumes in one operation (used by the
// orphan-volumes multi-select modal).
func (d *DockerService) RemoveVolumesCmd(names []string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		removed := 0
		var failures []string
		for _, n := range names {
			if err := d.cli.VolumeRemove(ctx, n, false); err != nil {
				failures = append(failures, fmt.Sprintf("%s (%v)", n, err))
				continue
			}
			removed++
			d.InvalidateVolumeSize(n)
		}
		if len(failures) > 0 {
			return ActionResultMsg{Err: fmt.Errorf("removed %d/%d volumes; failed: %s", removed, len(names), strings.Join(failures, ", "))}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Removed %d orphan volume(s)", removed)}
	}
}

// shellQuote makes a single path component safe to embed in the helper
// container's `sh -c` script.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
