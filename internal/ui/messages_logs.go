// messages_logs.go — handlers for the container-log streaming messages,
// moved verbatim from Update's type switch. Returns stop=true when the
// original body exited Update early.

package ui

import (
	tea "github.com/charmbracelet/bubbletea"
	"time"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// logRenderTickMsg fires once after the initial log burst settles so the
// buffer can be painted in a single invisible step instead of chunk-by-chunk.
type logRenderTickMsg struct{ gen int }

// handleLogMessages applies a log-stream message and returns any follow-up
// commands plus whether the original case returned early.
func (m *Model) handleLogMessages(msg tea.Msg) (stop bool, cmds []tea.Cmd) {
	switch msg := msg.(type) {
	case docker.ContainerLogsLoadedMsg:
		if msg.Err == nil {
			m.setLogLines(splitLogLines(msg.Logs))
			m.markDirty()
		}

	case docker.AllContainerLogsMsg:
		if msg.Err != nil {
			m.notifyError("Cannot load all container logs: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.setLogLines(msg.Lines)
			m.markDirty()
		}

	case docker.LogStreamStartedMsg:
		if msg.Gen < m.logGen {
			break // stopped or replaced while it was opening
		}
		m.logStreamCh = msg.Ch
		m.logStreamContainer = msg.ContainerID
		m.logGen = msg.Gen
		m.resetLogBuffer()
		m.logPane.follow = true
		m.logInitialLoad = true
		m.logRenderScheduled = false
		m.markDirty()
		cmds = append(cmds, listenLogStream(msg.Ch, msg.Gen))

	case docker.LogChunkMsg:
		if msg.Gen != m.logGen {
			return true, cmds
		}
		if msg.Err != nil {
			m.notifyError("Cannot stream logs: " + msg.Err.Error() + ". Check container exists and daemon connection.")
			return true, cmds
		}
		cmds = append(cmds, listenLogStream(m.logStreamCh, m.logGen))
		if m.logFilter.Paused {
			// Paused freezes the screen: keep the raw lines (capped) so
			// resuming shows what arrived meanwhile.
			m.logPendingLines = append(m.logPendingLines, msg.Lines...)
			if over := len(m.logPendingLines) - logBufferCap; over > 0 {
				m.logPendingLines = m.logPendingLines[over:]
			}
			return true, cmds
		}
		m.appendLogLines(msg.Lines)
		if m.logInitialLoad {
			// Initial burst: accumulate and paint once after a short quiet
			// period, so the first load does not flicker.
			if !m.logRenderScheduled {
				m.logRenderScheduled = true
				gen := m.logGen
				cmds = append(cmds, tea.Tick(150*time.Millisecond,
					func(time.Time) tea.Msg { return logRenderTickMsg{gen: gen} }))
			}
			return true, cmds
		}
		if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabLogs {
			m.markDirty()
		}

	case logRenderTickMsg:
		if msg.gen == m.logGen && m.logInitialLoad {
			m.logRenderScheduled = false
			m.logInitialLoad = false
			m.markDirty()
		}

	case docker.LogStreamEndedMsg:
		if msg.Gen == m.logGen {
			m.logStreamCh = nil
			m.logInitialLoad = false
			m.logRenderScheduled = false
			m.markDirty()
		}
	}
	return false, cmds
}

// resumeLogs flushes the lines that arrived while paused.
func (m *Model) resumeLogs() {
	m.appendLogLines(m.logPendingLines)
	m.logPendingLines = nil
	m.markDirty()
}
