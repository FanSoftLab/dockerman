// messages_logs.go — handlers for the container-log streaming messages,
// moved verbatim from Update's type switch. Returns stop=true when the
// original body exited Update early.
package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
)

// handleLogMessages applies a log-stream message and returns any follow-up
// commands plus whether the original case returned early.
func (m *Model) handleLogMessages(msg tea.Msg) (stop bool, cmds []tea.Cmd) {
	switch msg := msg.(type) {
	case docker.ContainerLogsLoadedMsg:
		if msg.Err == nil {
			m.activeLogs = msg.Logs
			m.logLines = splitLogLines(msg.Logs)
			m.setLogsContent()
		}

	case docker.AllContainerLogsMsg:
		if msg.Err != nil {
			m.statusNotification = "All-container logs failed: " + msg.Err.Error()
		} else {
			m.logLines = msg.Lines
			m.logCursorLine = 0
			m.setLogsContent()
			if m.logSearchQuery != "" {
				m.recomputeLogSearch()
			}
		}

	case docker.LogStreamStartedMsg:
		m.logStreamCh = msg.Ch
		m.logStreamContainer = msg.ContainerID
		m.logGen = msg.Gen
		m.logLines = nil
		m.activeLogs = ""
		m.setLogsContent()
		cmds = append(cmds, listenLogStream(msg.Ch))

	case docker.LogChunkMsg:
		if msg.Gen != m.logGen {
			return true, cmds
		}
		if msg.Err != nil {
			m.statusNotification = "Log stream error: " + msg.Err.Error()
			return true, cmds
		}
		m.logLines = append(m.logLines, msg.Lines...)
		if len(m.logLines) > 5000 {
			m.logLines = m.logLines[len(m.logLines)-5000:]
		}
		if m.logFilter.Paused {
			// Paused freezes the visible buffer while the stream keeps
			// accumulating, so resuming shows everything that arrived.
			cmds = append(cmds, listenLogStream(m.logStreamCh))
			return true, cmds
		}
		m.refreshLogView()
		if m.logSearchQuery != "" {
			m.recomputeLogSearch()
		}
		// During initial load, don't auto-scroll to avoid flickering.
		// After first chunk, enable follow if it was set.
		wasInitialLoad := m.logInitialLoad
		m.logInitialLoad = false
		m.setLogsContent()
		if wasInitialLoad && m.logFollow {
			m.logsViewport.GotoBottom()
		}
		cmds = append(cmds, listenLogStream(m.logStreamCh))

	case docker.LogStreamEndedMsg:
		if msg.Gen == m.logGen {
			m.logStreamCh = nil
		}

	}
	return false, cmds
}
