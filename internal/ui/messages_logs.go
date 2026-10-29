// messages_logs.go — handlers for the container-log streaming messages,
// moved verbatim from Update's type switch. Returns stop=true when the
// original body exited Update early.

package ui

import (
	tea "github.com/charmbracelet/bubbletea"
	"time"

	"dockerman/internal/docker"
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
			m.activeLogs = msg.Logs
			m.logLines = splitLogLines(msg.Logs)
			m.setLogsContent()
		}

	case docker.AllContainerLogsMsg:
		if msg.Err != nil {
			m.notifyError("Cannot load all container logs: " + msg.Err.Error() + ". Check daemon connection.")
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
		m.logInitialLoad = true
		m.logRenderScheduled = false
		m.logTruncatedLines = 0
		m.setLogsContent()
		cmds = append(cmds, listenLogStream(msg.Ch))

	case docker.LogChunkMsg:
		if msg.Gen != m.logGen {
			return true, cmds
		}
		if msg.Err != nil {
			m.notifyError("Cannot stream logs: " + msg.Err.Error() + ". Check container exists and daemon connection.")
			return true, cmds
		}
		m.logLines = append(m.logLines, msg.Lines...)
		if len(m.logLines) > 5000 {
			// Track how much of the head was dropped so the status line can
			// show "head 5000/N" instead of implying the buffer is complete.
			m.logTruncatedLines += int64(len(m.logLines) - 5000)
			m.logLines = m.logLines[len(m.logLines)-5000:]
		}
		if m.logFilter.Paused {
			// Paused freezes the visible buffer while the stream keeps
			// accumulating, so resuming shows everything that arrived.
			cmds = append(cmds, listenLogStream(m.logStreamCh))
			return true, cmds
		}
		if m.logInitialLoad {
			// Initial burst: accumulate silently and paint ONCE after a short
			// quiet period, so the first load never visibly scrolls. Only a
			// live tail (chunks arriving after the debounce) sticks to the
			// bottom in plain sight.
			if !m.logRenderScheduled {
				m.logRenderScheduled = true
				gen := m.logGen
				cmds = append(cmds, tea.Tick(250*time.Millisecond,
					func(time.Time) tea.Msg { return logRenderTickMsg{gen: gen} }))
			}
			cmds = append(cmds, listenLogStream(m.logStreamCh))
			return true, cmds
		}
		m.refreshLogView()
		if m.logSearchQuery != "" {
			m.recomputeLogSearch()
		}
		m.setLogsContent()
		if m.logFollow {
			m.logsViewport.GotoBottom()
		}
		cmds = append(cmds, listenLogStream(m.logStreamCh))

	case logRenderTickMsg:
		if msg.gen == m.logGen && m.logInitialLoad {
			m.logRenderScheduled = false
			m.logInitialLoad = false
			m.refreshLogView()
			if m.logSearchQuery != "" {
				m.recomputeLogSearch()
			}
			m.setLogsContent()
			if m.logFollow {
				m.logsViewport.GotoBottom()
			}
		}

	case docker.LogStreamEndedMsg:
		if msg.Gen == m.logGen {
			m.logStreamCh = nil
			if m.logInitialLoad {
				m.logRenderScheduled = false
				m.logInitialLoad = false
				m.refreshLogView()
				if m.logSearchQuery != "" {
					m.recomputeLogSearch()
				}
				m.setLogsContent()
				if m.logFollow {
					m.logsViewport.GotoBottom()
				}
			}
		}

	}
	return false, cmds
}
