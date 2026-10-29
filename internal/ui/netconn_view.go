// netconn_view.go — the scrollable / filterable / searchable socket list shown
// on the container Diagnostics tab.

package ui

import "dockerman/internal/domain"

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// netConnFiltered returns the socket rows currently visible, i.e. the decoded
// table of the selected container narrowed by the active filter expression.
func (m *Model) netConnFiltered() []domain.NetConn {
	return domain.FilterNetConns(m.containerDetail.Connections, m.netConnFilter)
}

// resetNetConnView clears the per-container list state. It runs when the
// Diagnostics tab is opened for a different container so a filter from the
// previous container cannot hide everything without explanation.
func (m *Model) resetNetConnView() {
	m.netConnScroll = 0
	m.netConnSel = 0
	m.netConnMatches = nil
	m.netConnMatchIdx = 0
}

// clampNetConnView keeps the cursor inside the list and the scroll window
// around the cursor.
func (m *Model) clampNetConnView(total int) {
	if total <= 0 {
		m.netConnSel, m.netConnScroll = 0, 0
		return
	}
	if m.netConnSel >= total {
		m.netConnSel = total - 1
	}
	if m.netConnSel < 0 {
		m.netConnSel = 0
	}
	rows := m.netConnRows
	if rows < 1 {
		rows = 10
	}
	if m.netConnSel < m.netConnScroll {
		m.netConnScroll = m.netConnSel
	}
	if m.netConnSel >= m.netConnScroll+rows {
		m.netConnScroll = m.netConnSel - rows + 1
	}
	maxScroll := total - rows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.netConnScroll > maxScroll {
		m.netConnScroll = maxScroll
	}
	if m.netConnScroll < 0 {
		m.netConnScroll = 0
	}
}

// moveNetConnSel moves the cursor by delta rows.
func (m *Model) moveNetConnSel(delta int) {
	total := len(m.netConnFiltered())
	m.netConnSel += delta
	m.clampNetConnView(total)
}

// scrollNetConn moves the window without moving the cursor out of it (used by
// the mouse wheel).
func (m *Model) scrollNetConn(delta int) {
	total := len(m.netConnFiltered())
	m.netConnScroll += delta
	rows := m.netConnRows
	if rows < 1 {
		rows = 10
	}
	maxScroll := total - rows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.netConnScroll > maxScroll {
		m.netConnScroll = maxScroll
	}
	if m.netConnScroll < 0 {
		m.netConnScroll = 0
	}
	if m.netConnSel < m.netConnScroll {
		m.netConnSel = m.netConnScroll
	}
	if m.netConnSel >= m.netConnScroll+rows {
		m.netConnSel = m.netConnScroll + rows - 1
	}
	m.clampNetConnView(total)
}

// netConnRowIndex maps a terminal row to the socket index under it, or -1 when
// the click was not on a data row. netConnDataTop is recorded by the renderer.
func (m *Model) netConnRowIndex(y int) int {
	if m.netConnDataTop <= 0 || y < m.netConnDataTop {
		return -1
	}
	rows := m.netConnRows
	if rows < 1 {
		return -1
	}
	offset := y - m.netConnDataTop
	if offset >= rows {
		return -1
	}
	idx := m.netConnScroll + offset
	if idx < 0 || idx >= len(m.netConnFiltered()) {
		return -1
	}
	return idx
}

// runNetConnSearch recomputes the `/` match set and jumps to the first hit at
// or after the cursor.
func (m *Model) runNetConnSearch() {
	rows := m.netConnFiltered()
	m.netConnMatches = domain.SearchNetConns(rows, m.netConnSearch)
	if len(m.netConnMatches) == 0 {
		if m.netConnSearch != "" {
			m.statusNotification = "No socket matches " + m.netConnSearch
		}
		return
	}
	m.netConnMatchIdx = 0
	for i, idx := range m.netConnMatches {
		if idx >= m.netConnSel {
			m.netConnMatchIdx = i
			break
		}
	}
	m.netConnSel = m.netConnMatches[m.netConnMatchIdx]
	m.clampNetConnView(len(rows))
	m.statusNotification = fmt.Sprintf("Socket match %d/%d for %q",
		m.netConnMatchIdx+1, len(m.netConnMatches), m.netConnSearch)
}

// jumpNetConnSearch moves to the next (dir=1) or previous (dir=-1) match.
func (m *Model) jumpNetConnSearch(dir int) {
	if m.netConnSearch == "" {
		m.statusNotification = "No active search - press [/] to search sockets"
		return
	}
	rows := m.netConnFiltered()
	m.netConnMatches = domain.SearchNetConns(rows, m.netConnSearch)
	if len(m.netConnMatches) == 0 {
		m.statusNotification = "No socket matches " + m.netConnSearch
		return
	}
	m.netConnMatchIdx = (m.netConnMatchIdx + dir + len(m.netConnMatches)) % len(m.netConnMatches)
	m.netConnSel = m.netConnMatches[m.netConnMatchIdx]
	m.clampNetConnView(len(rows))
	m.statusNotification = fmt.Sprintf("Socket match %d/%d for %q",
		m.netConnMatchIdx+1, len(m.netConnMatches), m.netConnSearch)
}

// cycleNetConnState rotates the quick state filter (all -> listen ->
// established -> time_wait -> close).
func (m *Model) cycleNetConnState() {
	m.netConnStateIdx = (m.netConnStateIdx + 1) % len(domain.NetConnStateCycle)
	m.netConnFilter = domain.NetConnStateCycle[m.netConnStateIdx]
	m.resetNetConnView()
	if m.netConnFilter == "" {
		m.statusNotification = "Socket filter cleared"
	} else {
		m.statusNotification = "Socket filter: " + m.netConnFilter
	}
}

// handleNetConnKeys drives the socket list on the container Diagnostics tab. It
// returns handled=false for keys it does not claim so the global shortcuts
// (sections, tabs, quit) keep working.
func (m *Model) handleNetConnKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	key := msg.String()

	// The filter and search prompts take over the keyboard while open.
	if m.netConnFilterMode || m.netConnSearchMode {
		input := &m.netConnFilterInput
		if m.netConnSearchMode {
			input = &m.netConnSearchInput
		}
		switch key {
		case "enter":
			if m.netConnSearchMode {
				m.netConnSearch = *input
				m.netConnSearchMode = false
				m.runNetConnSearch()
			} else {
				m.netConnFilter = strings.TrimSpace(*input)
				m.netConnFilterMode = false
				m.resetNetConnView()
				if m.netConnFilter == "" {
					m.statusNotification = "Socket filter cleared"
				} else {
					m.statusNotification = "Socket filter: " + m.netConnFilter
				}
			}
			*input = ""
		case "esc":
			m.netConnFilterMode, m.netConnSearchMode = false, false
			*input = ""
		case "backspace":
			if len(*input) > 0 {
				*input = (*input)[:len(*input)-1]
			}
		default:
			for _, r := range msg.Runes {
				if r >= 32 && r != 127 {
					*input += string(r)
				}
			}
		}
		return nil, true
	}

	total := len(m.netConnFiltered())
	page := m.netConnRows
	if page < 1 {
		page = 10
	}

	switch key {
	case "up", "k":
		m.moveNetConnSel(-1)
	case "down", "j":
		m.moveNetConnSel(1)
	case "pgup":
		m.moveNetConnSel(-page)
	case "pgdown":
		m.moveNetConnSel(page)
	case "home":
		m.netConnSel = 0
		m.clampNetConnView(total)
	case "end":
		m.netConnSel = total - 1
		m.clampNetConnView(total)
	case "g":
		m.netConnSel = 0
		m.clampNetConnView(total)
	case "G":
		m.netConnSel = total - 1
		m.clampNetConnView(total)
	case "ctrl+u":
		m.moveNetConnSel(-page)
	case "ctrl+d":
		m.moveNetConnSel(page)
	case "/":
		m.netConnSearchMode = true
		m.netConnSearchInput = m.netConnSearch
	case "n":
		m.jumpNetConnSearch(1)
	case "N":
		m.jumpNetConnSearch(-1)
	case "f":
		m.netConnFilterMode = true
		m.netConnFilterInput = m.netConnFilter
	case "s":
		m.cycleNetConnState()
	case "esc":
		if m.netConnFilter == "" && m.netConnSearch == "" {
			return nil, false
		}
		m.netConnFilter, m.netConnSearch = "", ""
		m.netConnStateIdx = 0
		m.resetNetConnView()
		m.statusNotification = "Socket filter and search cleared"
	default:
		return nil, false
	}
	return nil, true
}

// renderNetConnPanel renders the socket table: a header with the active
// filter/search state, the column titles and the visible slice of rows.
func (m *Model) renderNetConnPanel(width, height int) string {
	if width < 40 {
		width = 40
	}
	if height < 3 {
		height = 3
	}
	rows := m.netConnFiltered()
	all := len(m.containerDetail.Connections)

	// Chrome = title (the table-header style draws a rule under it) + the
	// filter/search line + the column header + the position footer. Measuring it
	// keeps the panel inside its height budget instead of overflowing the box.
	titleRows := lipgloss.Height(m.styles.TableHeader.Render("X"))
	// Rows above the data: the title (the table-header style draws a rule under
	// it), the filter/search line and the column header. One more row below
	// carries the position footer.
	m.netConnPanelHeaderRows = titleRows + 2
	dataRows := height - m.netConnPanelHeaderRows - 1
	if dataRows < 1 {
		dataRows = 1
	}
	m.netConnRows = dataRows
	m.clampNetConnView(len(rows))

	// Scrollbar calculations
	totalItems := len(rows)
	needsScrollbar := totalItems > dataRows
	var thumbSize, thumbPos int
	if needsScrollbar {
		thumbSize = max(1, dataRows*dataRows/totalItems)
		if thumbSize > dataRows {
			thumbSize = dataRows
		}
		scrollPercent := 0.0
		if totalItems > dataRows {
			scrollPercent = float64(m.netConnScroll) / float64(totalItems-dataRows)
		}
		thumbPos = int(scrollPercent * float64(dataRows-thumbSize))
		if thumbPos < 0 {
			thumbPos = 0
		}
		if thumbPos+thumbSize > dataRows {
			thumbPos = dataRows - thumbSize
		}
	}

	var b strings.Builder
	title := fmt.Sprintf("NETWORK CONNECTIONS (%d of %d)", len(rows), all)
	b.WriteString(m.styles.TableHeader.Render(title))
	b.WriteString("\n")

	switch {
	case m.netConnFilterMode:
		b.WriteString(m.styles.MutedText.Render("FILTER: " + m.netConnFilterInput + "_"))
	case m.netConnSearchMode:
		b.WriteString(m.styles.MutedText.Render("SEARCH: " + m.netConnSearchInput + "_"))
	default:
		hint := "[/] search  [n/N] jump  [f] filter  [s] state  [esc] clear"
		state := ""
		if m.netConnFilter != "" {
			state += "  filter: " + m.netConnFilter
		}
		if m.netConnSearch != "" {
			state += fmt.Sprintf("  search: %s (%d hits)", m.netConnSearch, len(m.netConnMatches))
		}
		b.WriteString(m.styles.MutedText.Render(hint + state))
	}
	b.WriteString("\n")

	if all == 0 {
		note := m.containerDetail.ConnectionsNote
		if note == "" {
			note = "No socket information available yet."
		}
		b.WriteString(m.styles.MutedText.Render("  " + note))
		return b.String()
	}
	if len(rows) == 0 {
		b.WriteString(m.styles.MutedText.Render("  No socket matches the current filter - press [esc] to clear it."))
		return b.String()
	}

	b.WriteString(m.styles.FieldKey.Render(truncateString("  "+domain.NetConnHeaderLine(), width-2)))
	b.WriteString("\n")

	end := m.netConnScroll + dataRows
	if end > len(rows) {
		end = len(rows)
	}
	for i := m.netConnScroll; i < end; i++ {
		line := truncateString("  "+rows[i].Line(), width-2)
		if i == m.netConnSel {
			b.WriteString(m.styles.TableRowSelected.Render(line))
		} else {
			b.WriteString(m.styles.TableRow.Render(line))
		}
		// Scrollbar indicator
		sbChar := " "
		if needsScrollbar {
			relRow := i - m.netConnScroll
			if relRow >= thumbPos && relRow < thumbPos+thumbSize {
				sbChar = "█"
			} else {
				sbChar = "│"
			}
		}
		b.WriteString(sbChar)
		b.WriteString("\n")
	}

	more := len(rows) - end
	footer := fmt.Sprintf("rows %d-%d of %d", m.netConnScroll+1, end, len(rows))
	if more > 0 {
		footer += fmt.Sprintf("  (%d below - [up/down] [pgup/pgdn] [home/end] or wheel)", more)
	}
	b.WriteString(m.styles.MutedText.Render("  " + footer))
	return b.String()
}
