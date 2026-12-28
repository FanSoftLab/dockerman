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
			m.notifyError("Cannot backup volume: " + msg.Err.Error() + ". Check permissions and disk space.")
		} else {
			m.notifyInfo(msg.Output)
		}
	case docker.VolumeRestoreMsg:
		if msg.Err != nil {
			m.notifyError("Cannot restore volume: " + msg.Err.Error() + ". Verify archive integrity and permissions.")
		} else {
			m.notifyInfo(msg.Output)
		}
	case docker.VolumeExportMsg:
		if msg.Err != nil {
			m.notifyError("Cannot export volume: " + msg.Err.Error() + ". Check permissions and disk space.")
		} else {
			m.notifyInfo("Exported to " + msg.FilePath)
		}
	}
	return cmds
}
