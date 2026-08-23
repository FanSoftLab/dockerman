package ui

import (
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A model built without a reachable daemon must still respond to the quit
// keys: the nil-service guard in Update swallows every other message, but it
// must never trap the user in an app they cannot exit.
func TestDegradedModelCanQuit(t *testing.T) {
	m := &Model{
		styles:    DefaultStyles(),
		tableView: NewTableView(DefaultStyles()),
		modalView: NewModalView(DefaultStyles()),
		err:       errors.New("cannot connect to Docker daemon"),
	}
	if m.dockerService != nil {
		t.Fatal("precondition: degraded model has no service")
	}

	for _, key := range []string{"q", "ctrl+c", "esc"} {
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		if cmd == nil {
			t.Errorf("key %q on a degraded model must return tea.Quit, got nil cmd", key)
		}
	}

	if cmd := m.Init(); cmd != nil {
		t.Error("degraded model Init must not schedule docker fetch commands")
	}

	// Any non-key message stays inert instead of panicking on the nil
	// service.
	got, cmd := m.Update(tea.MouseMsg{})
	_ = got
	if cmd != nil {
		t.Error("degraded model must not schedule commands for unrelated messages")
	}
}
