// messages_events.go — handlers for the live Docker-events stream messages,
// moved verbatim from Update's type switch.

package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// handleEventsMessages applies an events-stream message and returns follow-up
// commands.
func (m *Model) handleEventsMessages(msg tea.Msg) []tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case docker.EventsStreamStartedMsg:
		// Arm the listener here (rather than from a separate message) so there is
		// no race between the stream opening and the first read.
		if msg.Gen == m.eventStreamGen {
			m.eventStreamCh = msg.Ch
			cmds = append(cmds, m.dockerService.ReadEventsStreamCmd(msg.Ch, msg.Gen))
		}

	case docker.EventsStreamChunkMsg:
		if msg.Gen == m.eventStreamGen {
			if msg.Err != nil {
				m.notifyError("Cannot receive events: " + msg.Err.Error() + ". Check daemon connection.")
			} else if !m.eventPaused {
				m.events = append(m.events, msg.Events...)
				if len(m.events) > eventBufferCap {
					m.events = m.events[len(m.events)-eventBufferCap:]
				}
				m.updateCounts()
				if m.currentSection == domain.SectionEvents {
					m.markDirty()
				}
			}
			if m.eventStreamCh != nil {
				cmds = append(cmds, m.dockerService.ReadEventsStreamCmd(m.eventStreamCh, msg.Gen))
			}
		}

	case docker.EventsStreamEndedMsg:
		if msg.Gen == m.eventStreamGen {
			m.eventStreamCh = nil
		}

	case tea.KeyMsg:
	}
	return cmds
}
