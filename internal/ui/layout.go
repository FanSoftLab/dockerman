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
}

func (m *Model) computeLayout() Layout {
	sidebarWidth := 26
	if sidebarWidth > m.termWidth/3 {
		sidebarWidth = m.termWidth / 3
	}
	if sidebarWidth < 15 {
		sidebarWidth = 15
	}

	wsWidth := m.termWidth - sidebarWidth - 2
	if wsWidth < 20 {
		wsWidth = 20
	}

	// Measure the real footer instead of guessing its height. The alert
	// banner wraps onto extra lines whenever several alerts or long messages
	// exceed the terminal width, and the operation-progress state renders as
	// a single line without a banner. A wrong guess makes header + content +
	// footer taller than the terminal; the terminal then scrolls every frame
	// and ALL mouse hit-testing shifts by the overflow amount — clicks on
	// list rows select the wrong item. renderFooter does not call
	// computeLayout, so this cannot recurse. It costs a few small string
	// builds per frame, which is negligible for a TUI redraw.
	footerHeight := lipgloss.Height(m.renderFooter())
	mainHeight := m.termHeight - 1 - footerHeight // header occupies one row
	if mainHeight < 5 {
		mainHeight = 5
	}

	return Layout{
		TermWidth:      m.termWidth,
		TermHeight:     m.termHeight,
		SidebarWidth:   sidebarWidth,
		WorkspaceWidth: wsWidth,
		MainHeight:     mainHeight,
	}
}
