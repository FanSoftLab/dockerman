// messages_files.go — handlers for the local/container file browsers and the
// volume browse modal, moved verbatim from Update's type switch.

package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// handleFileBrowserMessages applies a file-browser message and returns
// follow-up commands.
func (m *Model) handleFileBrowserMessages(msg tea.Msg) []tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case docker.LocalFilesLoadedMsg:
		if msg.Err == nil {
			m.localPath = msg.Path
			m.localFiles = msg.Files
		} else {
			m.statusNotification = "Cannot list directory: " + msg.Err.Error()
		}

	case docker.VolumeBrowseMsg:
		// The browser stays open on failure and explains why, instead of
		// disappearing without a trace.
		if msg.Err != nil {
			m.volumeBrowseFiles = nil
			m.volumeBrowseNote = msg.Err.Error()
			m.notifyError("Cannot browse volume: " + msg.Err.Error() + ". Check volume exists and daemon access.")
		} else {
			m.volumeBrowseName = msg.VolumeName
			m.volumeBrowseMount = msg.MountPoint
			m.volumeBrowseSub = msg.Sub
			m.volumeBrowsePath = msg.DisplayPath
			m.volumeBrowseFiles = msg.Files
			m.volumeBrowseHelper = msg.ViaHelper
			m.volumeBrowseNote = msg.Note
			if m.volumeBrowseSel >= len(msg.Files) {
				m.volumeBrowseSel = 0
			}
			if msg.ViaHelper {
				m.statusNotification = "Volume " + msg.VolumeName + ": read-only listing via helper container"
			}
		}

	case docker.ContainerFilesLoadedMsg:
		if msg.Err == nil {
			m.containerPath = msg.Path
			m.containerFiles = msg.Files
			if msg.ContainerID != "" {
				m.containerFileCache[containerFileCacheKey(msg.ContainerID, msg.Path)] = msg.Files
			}
		}

	case docker.FileContentLoadedMsg:
		if msg.Err != nil {
			m.notifyError("Cannot read file: " + msg.Err.Error() + ". Check file exists and permissions.")
			m.volumeBrowseReturn = false
		} else if isBinaryContent(msg.Content) {
			// Safety net: extension looked text-like but content is binary.
			m.statusNotification = "File looks binary, cannot open as text: " + msg.FilePath
			m.volumeBrowseReturn = false
			if m.activeModal == domain.ModalEditFile || m.activeModal == domain.ModalViewFile {
				m.activeModal = domain.ModalNone
			}
		} else {
			if m.activeModal == domain.ModalEditFile {
				m.editFileForm.Content = msg.Content
				if m.lastModalInit == domain.ModalEditFile {
					m.modalTextArea.SetValue(msg.Content)
				}
			} else {
				m.viewFileModal = domain.ViewFileModal{
					FilePath: msg.FilePath,
					Content:  msg.Content,
				}
				m.inspectViewport.SetContent(msg.Content)
				m.inspectViewport.GotoTop()
				m.activeModal = domain.ModalViewFile
			}
		}
	}
	return cmds
}
