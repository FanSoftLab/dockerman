package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

// TestPasteIntoLogSearch verifies T21: a bracketed paste arrives as ONE
// KeyMsg carrying the whole clipboard (Paste=true, many runes); the log
// search prompt must insert the entire text instead of dropping it.
func TestPasteIntoLogSearch(t *testing.T) {
	m := NewModel()
	if m.dockerService == nil {
		t.Skip("key capture flows through Update, which needs a docker client")
	}
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabLogs
	m.currentFocus = domain.FocusWorkspace
	m.logSearchMode = true

	paste := tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("ghcr.io/org/app:1.2")}
	m.Update(paste)
	if m.logSearchInput != "ghcr.io/org/app:1.2" {
		t.Errorf("pasted text must land in the search prompt, got %q", m.logSearchInput)
	}

	// Same for the quick-find capture on a list section: the whole paste is
	// inserted, then the prompt stays active for more typing.
	m2 := NewModel()
	if m2.dockerService == nil {
		t.Skip("key capture needs a docker client")
	}
	m2.termWidth, m2.termHeight = 120, 40
	m2.currentSection = domain.SectionContainers
	m2.currentTab = domain.TabDetails
	m2.currentFocus = domain.FocusWorkspace
	m2.toggleListFilter()
	m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Paste: true, Runes: []rune("api prod")})
	if got := m2.listFilterLabel(); got != "api prod" {
		t.Errorf("pasted filter query = %q, want %q", got, "api prod")
	}
}
