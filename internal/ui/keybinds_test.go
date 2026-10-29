package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

// TestKeybindRemapQuit guards T24: a rebound physical key ("x" for quit)
// behaves exactly like the canonical binding ("q") in the workspace dispatch,
// while typing stays untouched inside text-capture contexts.
func TestKeybindRemapQuit(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40
	m.keybinds = domain.Keybinds{"quit": "x"}
	m.rebuildKeyAliases()

	// The alias maps physical → canonical.
	if got := m.keyAliases["x"]; got != "q" {
		t.Fatalf("alias for x = %q, want q", got)
	}

	// The canonical key still works: Update in degraded-free form would quit;
	// assert the translation itself here (Update needs a docker client).
	if canon, ok := m.remapKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}); !ok {
		t.Fatal("rebound key must be remapped")
	} else if canon.String() != "q" {
		t.Fatalf("remapped key = %q, want q", canon.String())
	}

	// While a text prompt owns the keyboard, the remap must not fire so the
	// user's typed "x" lands in the input verbatim.
	m2 := newTestModel()
	m2.currentSection = domain.SectionContainers
	m2.currentFocus = domain.FocusWorkspace
	m2.keybinds = domain.Keybinds{"quit": "x"}
	m2.rebuildKeyAliases()
	m2.logSearchMode = true
	if _, ok := m2.remapKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}); ok {
		t.Error("keybinds must not rewrite keys while a text prompt is open")
	}
}

// TestKeybindRemapSkipsCaptureContexts covers the guard: with the quick-find
// capture open, a rebound key is typed into the query, not translated.
func TestKeybindRemapSkipsCaptures(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDetails
	m.currentFocus = domain.FocusWorkspace
	m.keybinds = domain.Keybinds{"quit": "x"}
	m.rebuildKeyAliases()

	m.toggleListFilter()
	if _, ok := m.remapKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}); ok {
		t.Error("remap must not fire while the quick-find capture is open")
	}

	// Modals and the palette also own the keyboard.
	m.activeModal = domain.ModalHelp
	if _, ok := m.remapKeyMsg(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}); ok {
		t.Error("remap must not fire while a modal is open")
	}
}

// TestSynthKeyMsgRoundTrip checks the canonical-key reconstruction used by the
// remap layer.
func TestSynthKeyMsgRoundTrip(t *testing.T) {
	for _, name := range []string{"q", "?", "/", "S", "ctrl+r", "ctrl+k"} {
		msg, ok := synthKeyMsg(name)
		if !ok {
			t.Fatalf("synthKeyMsg(%q) must succeed", name)
		}
		if msg.String() != name {
			t.Errorf("synthKeyMsg(%q).String() = %q", name, msg.String())
		}
	}
}
