package ui

import (
	"testing"

	"dockerman/internal/domain"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSplitDetailOffByDefault(t *testing.T) {
	m := newTestModel()
	if m.splitDetail {
		t.Fatal("splitDetail must default to off")
	}
}

func TestSplitDetailLayoutWidths(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40
	m.splitDetail = true
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDetails
	m.containers = []domain.ContainerItem{
		{ID: "a", Name: "alpha"},
		{ID: "b", Name: "beta"},
		{ID: "c", Name: "gamma"},
	}
	m.selectedIdx = 0

	layout := m.computeLayout()
	if layout.ListPaneWidth <= 0 || layout.DetailPaneWidth <= 0 {
		t.Fatalf("split must yield both panes: %+v", layout)
	}
	if layout.ListPaneWidth >= layout.WorkspaceWidth {
		t.Fatalf("list pane (%d) should be narrower than workspace (%d)", layout.ListPaneWidth, layout.WorkspaceWidth)
	}

	// Rendering the split workspace must not panic.
	if v := m.View(); v == "" {
		t.Fatal("View returned empty string")
	}
}

func TestSplitDetailClickInDetailPaneIgnored(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40
	m.splitDetail = true
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDetails
	m.containers = []domain.ContainerItem{
		{ID: "a", Name: "alpha"},
		{ID: "b", Name: "beta"},
		{ID: "c", Name: "gamma"},
	}
	m.selectedIdx = 0

	layout := m.computeLayout()
	// A left-press to the right of the list pane (inside the detail pane).
	x := layout.SidebarWidth + 2 + layout.ListPaneWidth + 5
	y := 8
	mm, _ := m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = mm.(*Model)
	if m.selectedIdx != 0 {
		t.Fatalf("click in detail pane must not move selection, got %d", m.selectedIdx)
	}
}

func TestSplitDetailListRowMapping(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40
	m.splitDetail = true
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDetails
	m.containers = []domain.ContainerItem{
		{ID: "a", Name: "alpha"},
		{ID: "b", Name: "beta"},
		{ID: "c", Name: "gamma"},
	}
	m.selectedIdx = 0

	// Mimic the split pane geometry: the list pane is narrower, but row math is
	// height-based so the same terminal row must still map to the same item.
	layout := m.computeLayout()
	m.tableView.SetDimensions(layout.ListPaneWidth-2, layout.MainHeight-2)

	if got := m.visibleListIndex(len(m.containers), 8, 6, 0); got != 2 {
		t.Fatalf("row 8 (dataTop 6) should map to item 2, got %d", got)
	}
	if got := m.visibleListIndex(len(m.containers), 6, 6, 0); got != 0 {
		t.Fatalf("row 6 (dataTop 6) should map to item 0, got %d", got)
	}
	if got := m.visibleListIndex(len(m.containers), 3, 6, 0); got != -1 {
		t.Fatalf("row above data area must return -1, got %d", got)
	}
}
