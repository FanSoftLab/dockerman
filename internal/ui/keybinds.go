// keybinds.go — user-customizable keybindings (T24).
//
// prefs.json may carry a "keybinds" section mapping logical action names to a
// physical key ("quit": "x"). At load the mapping is turned into a reverse
// alias table; Update translates a rebound physical key into its canonical
// built-in so the ENTIRE existing dispatch (section keys, palette, help) sees
// the standard binding. Text-capture contexts (modals, palette input, log
// search/goto, quick-find) never remap, so typing is never rewritten.

package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

// keyboardCaptureActive reports whether a text-entry prompt currently owns
// the keyboard, so user keybinds must not rewrite what the user types.
func (m *Model) keyboardCaptureActive() bool {
	if m.activeModal != domain.ModalNone || m.palette.open {
		return true
	}
	return m.listFilterActiveNow() || m.logSearchMode || m.logGotoMode ||
		m.composeLogSearchMode || m.composeLogGotoMode ||
		m.netConnFilterMode || m.netConnSearchMode
}

// remapKeyMsg rewrites an incoming key through the user's keybind prefs so a
// rebound physical key behaves exactly like the canonical one everywhere the
// dispatch runs after text-capture contexts. Returns ok=false when no binding
// applies (including while a capture context is active).
func (m *Model) remapKeyMsg(msg tea.KeyMsg) (tea.KeyMsg, bool) {
	if len(m.keyAliases) == 0 || m.keyboardCaptureActive() {
		return msg, false
	}
	canon, ok := m.keyAliases[msg.String()]
	if !ok {
		return msg, false
	}
	if synth, ok := synthKeyMsg(canon); ok {
		return synth, true
	}
	return msg, false
}

// synthKeyMsg rebuilds a KeyMsg from a canonical key name ("q", "ctrl+r", …).
// Only single runes and ctrl+<letter> are supported — the set the default
// keybinds use.
func synthKeyMsg(s string) (tea.KeyMsg, bool) {
	if len(s) == 1 {
		r := []rune(s)
		if r[0] >= 32 {
			return tea.KeyMsg{Type: tea.KeyRunes, Runes: r}, true
		}
		return tea.KeyMsg{}, false
	}
	if strings.HasPrefix(s, "ctrl+") && len(s) == 6 {
		c := strings.ToLower(s[5:6])[0]
		if c >= 'a' && c <= 'z' {
			return tea.KeyMsg{Type: tea.KeyType(int(tea.KeyCtrlA) + int(c-'a'))}, true
		}
	}
	return tea.KeyMsg{}, false
}

// rebuildKeyAliases derives the physical→canonical alias table from the
// current keybind prefs. The built-in binding always keeps working alongside
// the custom one.
func (m *Model) rebuildKeyAliases() {
	m.keyAliases = map[string]string{}
	for logical, physical := range m.keybinds {
		if physical == "" {
			continue
		}
		if canon, ok := domain.DefaultKeybinds[logical]; ok && physical != canon {
			m.keyAliases[physical] = canon
		}
	}
}
