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
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		if msg.Err != nil {
			m.statusNotification = "Backup failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Output
		}
	case docker.VolumeRestoreMsg:
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		if msg.Err != nil {
			m.statusNotification = "Restore failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Output
		}
	case docker.VolumeExportMsg:
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		if msg.Err != nil {
			m.statusNotification = "Export failed: " + msg.Err.Error()
		} else {
			m.statusNotification = "Exported to " + msg.FilePath
		}
	}
	return cmds
}
