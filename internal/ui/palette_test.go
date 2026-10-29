package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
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

// TestPaletteRegistryCoversUIKeys guards the T23 completeness additions: the
// UI-level keys (help, split, quit, refresh, action bar) and the previously
// missing image actions must be discoverable in the palette.
func TestPaletteRegistryCoversUICommands(t *testing.T) {
	m := newTestModel()
	registry := m.commandRegistry()
	byID := map[string]UICommand{}
	for _, c := range registry {
		byID[c.ID] = c
	}
	for _, id := range []string{
		"ui.help", "ui.split", "ui.quit", "ui.refresh", "ui.actionbar",
		"image.Save image", "image.Run container from image", "image.Scan image vulnerabilities",
		"container.Inspect container",
	} {
		if _, ok := byID[id]; !ok {
			t.Errorf("palette command %q is missing from the registry", id)
		}
	}
}

// TestPaletteOpenBlocksMouseClicks verifies the palette intercepts mouse
// clicks so they cannot select list rows or sections underneath the overlay.
func TestPaletteOpenBlocksMouse(t *testing.T) {
	m := NewModel()
	if m.dockerService == nil {
		t.Skip("mouse handling flows through Update, which needs a docker client")
	}
	m.termWidth, m.termHeight = 120, 40
	m.currentSection = domain.SectionContainers
	m.currentFocus = domain.FocusWorkspace
	m.togglePalette()

	next, _ := m.Update(tea.MouseMsg{X: 3, Y: m.workspaceTopRow(), Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	got := next.(*Model)
	if got.currentSection != domain.SectionContainers {
		t.Errorf("click with palette open must not change the section")
	}
	if got.currentFocus != domain.FocusWorkspace {
		t.Errorf("sidebar click must not pass through the open palette, focus=%v", got.currentFocus)
	}
}
