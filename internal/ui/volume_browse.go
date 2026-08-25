// volume_browse.go — the read-only volume browser.
//
// A volume's data lives under the daemon's root (usually /var/lib/docker/
// volumes/<name>/_data), which is not readable by a normal user. The browser
// therefore has two modes: host mode, where the mountpoint can be opened
// directly and files can be viewed, edited, copied and downloaded, and helper
// mode, where a transient `alpine` container mounts the volume read-only and
// the contents are listed and read through it.

package ui

import "dockerman/internal/domain"

import "dockerman/internal/docker"

import (
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// returnToVolumeBrowse runs after a viewer/editor that was launched from the
// volume browser closes. The browser itself is the Files workspace tab now, so
// there is nothing to re-open: the user is already back on the tab.
func (m *Model) returnToVolumeBrowse(closed domain.ModalType) {
	if closed == domain.ModalViewFile || closed == domain.ModalEditFile {
		m.volumeBrowseReturn = false
	}
}

// volumeFilesActive reports whether the Volumes workspace currently shows the
// full-screen Files tab (which owns the keyboard for file navigation).
func (m *Model) volumeFilesActive() bool {
	return m.currentSection == domain.SectionVolumes && m.volumeTab == domain.VolumeTabFiles
}

// handleVolumeFilesKeys drives file navigation while the Files TAB is active
// (the modal browser keeps its own handler). Navigation is local: moving the
// cursor never refetches, only descending into a directory hits the daemon.
func (m *Model) handleVolumeFilesKeys(key string) tea.Cmd {
	page := 10
	move := func(delta int) {
		if len(m.volumeBrowseFiles) == 0 {
			return
		}
		m.volumeBrowseSel += delta
		if m.volumeBrowseSel < 0 {
			m.volumeBrowseSel = 0
		}
		if m.volumeBrowseSel > len(m.volumeBrowseFiles)-1 {
			m.volumeBrowseSel = len(m.volumeBrowseFiles) - 1
		}
	}

	switch key {
	case "esc":
		// Esc means "go back" everywhere in the app: leave the Files tab.
		m.volumeTab = domain.VolumeTabDetails
		return nil
	case "up", "k":
		move(-1)
	case "down", "j":
		move(1)
	case "pgup":
		move(-page)
	case "pgdown":
		move(page)
	case "home":
		m.volumeBrowseSel = 0
	case "end":
		move(len(m.volumeBrowseFiles))
	case "enter", "right":
		f, ok := m.volumeBrowseSelected()
		if !ok {
			return nil
		}
		sub, descend := volumeBrowseNextSub(m.volumeBrowseSub, f.Name, f.IsDir)
		if !descend {
			return m.volumeBrowseView()
		}
		m.volumeBrowseSel = 0
		return m.dockerService.VolumeBrowseCmd(m.volumeBrowseName, sub)
	case "backspace", "left":
		// Step up to the volume root; at the root there is nowhere to go.
		if sub := parentSub(m.volumeBrowseSub); sub != m.volumeBrowseSub {
			m.volumeBrowseSel = 0
			return m.dockerService.VolumeBrowseCmd(m.volumeBrowseName, sub)
		}
	case "v":
		return m.volumeBrowseView()
	case "e":
		return m.volumeBrowseEdit()
	case "c":
		return m.volumeBrowseCopy(m.localPath)
	case "d":
		return m.volumeBrowseCopy(userHomeDir())
	case "ctrl+r":
		return m.dockerService.VolumeBrowseCmd(m.volumeBrowseName, m.volumeBrowseSub)
	}
	return nil
}

// joinSub appends a component to a volume-relative path.
func joinSub(sub, name string) string {
	if sub == "" {
		return name
	}
	return sub + "/" + name
}

// parentSub steps one level up inside the volume ("" is its root).
func parentSub(sub string) string {
	if sub == "" {
		return ""
	}
	parent := filepath.Dir(sub)
	if parent == "." || parent == "/" {
		return ""
	}
	return parent
}

// volumeBrowseNextSub computes the volume-relative path to open when the user
// activates entry name while listing currentSub. It returns ("", false) for a
// non-directory (the caller should view/edit/copy the file instead), or the new
// sub-path and true when the caller should re-list that directory — descending
// into it, or going up through "..". Centralizing this keeps the host and
// helper-container modes consistent.
func volumeBrowseNextSub(currentSub, name string, isDir bool) (string, bool) {
	if !isDir {
		return "", false
	}
	if name == ".." {
		return parentSub(currentSub), true
	}
	return joinSub(currentSub, name), true
}

// volumeBrowseView opens the highlighted file in the read-only viewer.
func (m *Model) volumeBrowseView() tea.Cmd {
	f, ok := m.volumeBrowseSelected()
	if !ok {
		return nil
	}
	if f.IsDir {
		m.statusNotification = "Select a file to view (press [Enter] to open a directory)"
		return nil
	}
	m.volumeBrowseReturn = true
	m.statusNotification = "Reading " + f.Name + "…"
	return m.dockerService.VolumeReadFileCmd(
		m.volumeBrowseName, m.volumeBrowseMount, joinSub(m.volumeBrowseSub, f.Name), m.volumeBrowseHelper)
}

// volumeBrowseEdit opens the highlighted file in the editor. Editing needs a
// writable host path, so helper-mode volumes stay read-only and say so.
func (m *Model) volumeBrowseEdit() tea.Cmd {
	f, ok := m.volumeBrowseSelected()
	if !ok {
		return nil
	}
	if f.IsDir {
		m.statusNotification = "Select a file to edit"
		return nil
	}
	if m.volumeBrowseHelper || m.volumeBrowseMount == "" {
		m.statusNotification = "This volume is read-only here (host mountpoint not readable) - use [c] to copy the file out and edit the copy"
		return nil
	}
	path := docker.VolumeSubPath(m.volumeBrowseMount, joinSub(m.volumeBrowseSub, f.Name))
	if !isTextFile(f.Name) {
		m.statusNotification = "Editing is not supported for binary file: " + f.Name
		return nil
	}
	m.editFileForm = domain.EditFileForm{FilePath: path, IsContainer: false}
	m.volumeBrowseReturn = true
	m.activeModal = domain.ModalEditFile
	return m.dockerService.ReadFileContentCmd(path, false, "")
}

// volumeBrowseCopy copies the highlighted file out of the volume ([c] into the
// file manager's local directory, [d] into the home directory).
func (m *Model) volumeBrowseCopy(destDir string) tea.Cmd {
	f, ok := m.volumeBrowseSelected()
	if !ok {
		return nil
	}
	if f.IsDir {
		m.statusNotification = "Only files can be copied out of a volume"
		return nil
	}
	if destDir == "" {
		destDir = userHomeDir()
	}
	return tea.Batch(
		m.startOp("Copying "+f.Name+" to "+destDir),
		m.dockerService.VolumeCopyFileCmd(
			m.volumeBrowseName, m.volumeBrowseMount, joinSub(m.volumeBrowseSub, f.Name), destDir, m.volumeBrowseHelper),
	)
}

// volumeBrowseModeLabel describes the current access mode for the modal header.
func (m *Model) volumeBrowseModeLabel() string {
	if m.volumeBrowseHelper {
		return "read-only via helper container"
	}
	if m.volumeBrowseMount == "" {
		return "read-only"
	}
	return "host mountpoint"
}

// volumeBrowseHint returns the key hints, adapted to the access mode.
func (m *Model) volumeBrowseHint() string {
	base := []string{"[ up/down PgUp/PgDn Home/End ] Navigate", "[ Enter ] Open", "[ v ] View"}
	if !m.volumeBrowseHelper && m.volumeBrowseMount != "" {
		base = append(base, "[ e ] Edit")
	}
	base = append(base, "[ c ] Copy here", "[ d ] Download to ~", "[ ctrl+r ] Reload", "[ Esc ] Close")
	return strings.Join(base, "  |  ")
}
