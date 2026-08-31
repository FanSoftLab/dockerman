package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func feedPalette(m *Model, s string) *Model {
	for _, r := range s {
		mm, _ := m.handlePaletteKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = mm.(*Model)
	}
	return m
}

func TestPaletteToggleAndFilter(t *testing.T) {
	m := newTestModel()
	m.togglePalette()
	if !m.palette.open {
		t.Fatal("palette should be open after toggle")
	}
	if len(m.palette.results) == 0 {
		t.Fatal("palette should seed commands")
	}
	full := len(m.palette.results)

	m = feedPalette(m, "container start")
	if len(m.palette.results) == 0 || len(m.palette.results) >= full {
		t.Fatalf("filter should narrow results: got %d of %d", len(m.palette.results), full)
	}

	mm, _ := m.handlePaletteKey(tea.KeyMsg{Type: tea.KeyEsc})
	m = mm.(*Model)
	if m.palette.open {
		t.Fatal("esc should close palette")
	}
}

func TestPaletteRankingPutsBestFirst(t *testing.T) {
	m := newTestModel()
	m.palette.results = rankCommands(m.commandRegistry(), "stop container")
	if len(m.palette.results) == 0 {
		t.Fatal("expected matches for 'stop container'")
	}
	if m.palette.results[0].ID != "container.Stop container" {
		t.Fatalf("expected Stop container first, got %s", m.palette.results[0].ID)
	}
}

func TestPaletteCtrlKOpensAndCloses(t *testing.T) {
	m := newTestModel()
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	m = mm.(*Model)
	if !m.palette.open {
		t.Fatal("Ctrl+K should open palette")
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	m = mm.(*Model)
	if m.palette.open {
		t.Fatal("Ctrl+K should close palette")
	}
}

func TestPaletteRunCommandReturnsModel(t *testing.T) {
	m := newTestModel()
	m.togglePalette()
	m.palette.sel = 0
	mm, cmd := m.runSelectedCommand()
	m = mm.(*Model)
	if m.palette.open {
		t.Fatal("running a command closes the palette")
	}
	_ = cmd
}
