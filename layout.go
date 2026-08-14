package main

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

	mainHeight := m.termHeight - 3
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
