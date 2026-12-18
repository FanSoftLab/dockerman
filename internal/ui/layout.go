package ui

import "github.com/charmbracelet/lipgloss"

// Layout holds the derived dimensions used across the UI. Computing these in a
// single place keeps the sidebar, workspace and table views aligned.
type Layout struct {
	TermWidth      int
	TermHeight     int
	SidebarWidth   int
	WorkspaceWidth int
	MainHeight     int
	// ListPaneWidth / DetailPaneWidth are non-zero only when the opt-in
	// master-detail split is active; otherwise ListPaneWidth == WorkspaceWidth
	// and DetailPaneWidth == 0.
	ListPaneWidth   int
	DetailPaneWidth int
}

func (m *Model) computeLayout() Layout {
	sidebarWidth := 26
	if sidebarWidth > m.termWidth/3 {
		sidebarWidth = m.termWidth / 3
	}
	if sidebarWidth < 15 {
		sidebarWidth = 15
	}

	// The workspace box adds border (2) and padding (2) around wsWidth columns
	// of content, so the full row is sidebarWidth + wsWidth + 4 columns.
	wsWidth := m.termWidth - sidebarWidth - 4
	if wsWidth < 20 {
		wsWidth = 20
	}

	listPaneWidth := wsWidth
	detailPaneWidth := 0
	if m.splitDetailActive() {
		// ~45/55 split of the workspace between list and detail panes.
		listPaneWidth = wsWidth * 45 / 100
		if listPaneWidth < 20 {
			listPaneWidth = 20
		}
		detailPaneWidth = wsWidth - listPaneWidth
		if detailPaneWidth < 20 {
			detailPaneWidth = 20
			listPaneWidth = wsWidth - detailPaneWidth
		}
	}

	// Measure the real chrome heights instead of guessing them. Two inputs
	// grow beyond their nominal single line: the header wraps when host/engine
	// names are long, and the alert banner adds a line above the footer (and
	// can wrap on narrow terminals). A wrong guess makes header + content +
	// footer taller than the terminal; the terminal then scrolls every frame
	// and ALL mouse hit-testing shifts by the overflow amount — clicks on
	// list rows select the wrong item, most visibly whenever an alert banner
	// squeezes the budget. Neither renderHeader nor renderFooter calls
	// computeLayout, so this cannot recurse. It costs a few small string
	// builds per frame, which is negligible for a TUI redraw.
	headerHeight := lipgloss.Height(m.renderHeader())
	footerHeight := lipgloss.Height(m.renderFooter())
	mainHeight := m.termHeight - headerHeight - footerHeight // header + footer occupy the rest
	if mainHeight < 5 {
		mainHeight = 5
	}

	return Layout{
		TermWidth:       m.termWidth,
		TermHeight:      m.termHeight,
		SidebarWidth:    sidebarWidth,
		WorkspaceWidth:  wsWidth,
		MainHeight:      mainHeight,
		ListPaneWidth:   listPaneWidth,
		DetailPaneWidth: detailPaneWidth,
	}
}
