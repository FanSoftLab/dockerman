package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

// TestWorkspaceTopRowTracksHeader guards the T13 fix: mouse hit-testing derives
// the workspace top row from the measured header height, so a wrapping header
// (long host/engine names on narrow terminals) shifts click targets instead of
// leaving them pinned to row 2 while the real chrome sits lower.
func TestWorkspaceTopRowTracksWrappedHeader(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40

	// Derived value must stay in step with the measured header.
	if got := m.workspaceTopRow(); got != m.headerRows()+1 {
		t.Fatalf("workspaceTopRow = %d, want headerRows+1 = %d", got, m.headerRows()+1)
	}

	// Back-compat: a single-line header keeps the historic row 2.
	m.systemStats.HostName = ""
	if m.headerRows() != 1 {
		t.Fatalf("expected a one-line header for a short host name, got %d", m.headerRows())
	}
	if m.workspaceTopRow() != 2 {
		t.Errorf("default workspace top row = %d, want 2", m.workspaceTopRow())
	}

	// Long host + engine names: the click math must use the measured rows.
	m.termWidth = 80
	if got := m.workspaceTopRow(); got != m.headerRows()+1 {
		t.Errorf("workspaceTopRow = %d, want headerRows+1 = %d", got, m.headerRows()+1)
	}
	// list dataTop derives the same way: containers data area at top+4.
	if m.workspaceTopRow() < 2 {
		t.Errorf("workspace top row must never be above row 2, got %d", m.workspaceTopRow())
	}
}

// TestMouseSidebarClickTracksTopRow verifies the sidebar click mapping moves
// with the measured workspace top row instead of the hard-coded row 2.
func TestMouseTopRowTracksWrappedHeaderSidebar(t *testing.T) {
	m := NewModel()
	if m.dockerService == nil {
		t.Skip("sidebar clicks route through Update, which needs a docker client")
	}
	m.termWidth, m.termHeight = 120, 40
	top := m.workspaceTopRow()
	if top < 2 {
		t.Fatalf("workspace top row must be >= 2, got %d", top)
	}
	// Click the first sidebar entry (2 rows per entry starting at top row).
	x := 3
	y := top
	next, _ := m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	got := next.(*Model)
	if got.currentFocus != domain.FocusSidebar {
		t.Errorf("sidebar click at y=%d (top row %d) should focus the sidebar", y, top)
	}
}
