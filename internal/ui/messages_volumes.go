// messages_volumes.go — handlers for volume backup/restore/export results,
// moved verbatim from Update's type switch.

package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
)

// handleVolumeTransferMessages applies a volume data-transfer result and
// returns follow-up commands.
func (m *Model) handleVolumeTransferMessages(msg tea.Msg) []tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case docker.VolumeBackupMsg:
		if msg.Err != nil {
			m.statusNotification = "Backup failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Output
		}
	case docker.VolumeRestoreMsg:
		if msg.Err != nil {
			m.statusNotification = "Restore failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Output
		}
	case docker.VolumeExportMsg:
		if msg.Err != nil {
			m.statusNotification = "Export failed: " + msg.Err.Error()
		} else {
			m.statusNotification = "Exported to " + msg.FilePath
		}
	}
	return cmds
}
