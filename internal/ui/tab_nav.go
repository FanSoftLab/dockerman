package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

// textCaptureActive reports whether a prompt on the current tab takes typed
// text (log goto/search, socket filter/search). Tab navigation keys must
// then reach the prompt instead.
func (m *Model) textCaptureActive() bool {
	return m.logGotoMode || m.logSearchMode ||
		m.composeLogGotoMode || m.composeLogSearchMode ||
		m.netConnFilterMode || m.netConnSearchMode
}

// tabNavDelta maps a key to a tab step: -1 previous, +1 next, 0 none.
// "х"/"ї"/"ъ" are the [ and ] keys on Ukrainian and Russian layouts, so tab
// cycling works without switching the keyboard layout.
func (m *Model) tabNavDelta(key string) int {
	switch key {
	case "[", "х", "Х":
		return -1
	case "]", "ї", "Ї", "ъ", "Ъ":
		return 1
	}
	if m.currentFocus == domain.FocusSidebar {
		return 0
	}
	onFiles := m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles
	switch key {
	case "shift+tab":
		// Files: from the container pane, step back to the local pane first.
		if onFiles && m.currentFocus == domain.FocusFilePaneContainer {
			return 0
		}
		return -1
	case "tab":
		// Files: Tab walks local pane → container pane → next tab, so the
		// tab is never a dead end.
		if onFiles && m.currentFocus != domain.FocusFilePaneContainer {
			return 0
		}
		return 1
	case "left", "right":
		// File browsers use ← / → to go up and into directories.
		if m.volumeFilesActive() || (m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles) {
			return 0
		}
		if key == "left" {
			return -1
		}
		return 1
	}
	return 0
}

// handleTabNavKeys switches the workspace tab for [ / ], Tab / Shift+Tab and
// ← / →. It runs before the per-tab key handlers, so no tab can swallow
// these keys and trap the user on it. It does nothing in sections without
// tabs, where Tab keeps toggling the sidebar/workspace focus.
func (m *Model) handleTabNavKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.textCaptureActive() {
		return nil, false
	}
	if msg.String() == "shift+tab" && m.currentSection == domain.SectionContainers &&
		m.currentTab == domain.TabFiles && m.currentFocus == domain.FocusFilePaneContainer {
		m.currentFocus = domain.FocusFilePaneLocal
		m.markDirty()
		return nil, true
	}
	delta := m.tabNavDelta(msg.String())
	if delta == 0 {
		return nil, false
	}
	if _, count, ok := m.currentTabIndex(); !ok || count < 2 {
		return nil, false
	}
	cmd := m.switchTabByDelta(delta)
	// Leaving the Files tab must not leave focus on one of its panes.
	if m.currentFocus == domain.FocusFilePaneLocal || m.currentFocus == domain.FocusFilePaneContainer {
		m.currentFocus = domain.FocusWorkspace
	}
	m.markDirty()
	return cmd, true
}
