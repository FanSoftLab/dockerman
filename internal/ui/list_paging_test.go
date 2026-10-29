package ui

import (
	"strconv"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

// TestPlainListPagingSupportsPgUpPgDn guards the T4 fix: the main entity lists
// must page and jump like the System/Compose panes already do.
func TestPlainListPaging(t *testing.T) {
	m := NewModel()
	if m.dockerService == nil {
		t.Skip("paging flows through the global key switch, which needs a docker client")
	}
	m.currentSection = domain.SectionImages
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 120, 40
	m.images = make([]domain.ImageItem, 50)
	for i := range m.images {
		m.images[i] = domain.ImageItem{ID: "sha" + strconv.Itoa(i), Tag: "img"}
	}
	m.selectedIdx = 10

	// PgDn pages down (page = termHeight/3 = 13).
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.selectedIdx != 23 {
		t.Errorf("PgDn from 10 with page 13 should select 23, got %d", m.selectedIdx)
	}

	// G jumps to the bottom, g back to the top.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	if m.selectedIdx != 49 {
		t.Errorf("G must jump to the last item, got idx %d", m.selectedIdx)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	if m.selectedIdx != 0 {
		t.Errorf("g must jump to the first item, got idx %d", m.selectedIdx)
	}

	// ctrl+d scrolls by half a screen (termHeight/6 = 6) and clamps at the end.
	m.selectedIdx = 44
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.selectedIdx != 49 {
		t.Errorf("ctrl+d must clamp to the last item, got idx %d", m.selectedIdx)
	}

	// PgUp jumps back up a page.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if m.selectedIdx != 36 {
		t.Errorf("PgUp from 49 must land on 36, got %d", m.selectedIdx)
	}
}
