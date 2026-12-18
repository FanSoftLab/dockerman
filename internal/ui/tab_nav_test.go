package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

func tabNavModel(sec domain.Section) *Model {
	m := newTestModel()
	m.dockerService = &docker.DockerService{} // builds commands, never runs them
	m.containers = benchContainers
	m.counts.Containers = len(benchContainers)
	m.images = []domain.ImageItem{{ID: "1", Tag: "a"}}
	m.volumes = []domain.VolumeItem{{Name: "v"}}
	m.compose = []domain.ComposeStackItem{{Name: "s"}}
	m.switchSection(sec)
	m.currentFocus = domain.FocusWorkspace
	return m
}

func tabKey(s string) tea.KeyMsg {
	switch s {
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// TestTabKeysCycleEveryTab walks all tabs of every tabbed section with each
// "next" key. No tab may swallow the key: a regression made "]" stop on the
// Compose Logs tab, because its log handler claimed the key first.
func TestTabKeysCycleEveryTab(t *testing.T) {
	sections := []domain.Section{domain.SectionContainers, domain.SectionImages,
		domain.SectionVolumes, domain.SectionCompose, domain.SectionDiagnostics}
	for _, key := range []string{"]", "ї", "tab", "right"} {
		for _, sec := range sections {
			m := tabNavModel(sec)
			_, count, ok := m.currentTabIndex()
			if !ok {
				t.Fatalf("%v has no tabs", sec)
			}
			for step := 0; step < count; step++ {
				before, _, _ := m.currentTabIndex()
				volumeFiles := sec == domain.SectionVolumes && m.volumeTab == domain.VolumeTabFiles
				m.Update(tabKey(key))
				after, _, _ := m.currentTabIndex()
				// Files: Tab first walks local → container pane, then leaves
				// the tab. → belongs to the file browsers: step over with ].
				containerFiles := sec == domain.SectionContainers && before == int(domain.TabFiles)
				if containerFiles && key == "tab" {
					for i := 0; i < 2 && after == before; i++ {
						m.Update(tabKey("tab"))
						after, _, _ = m.currentTabIndex()
					}
				}
				if (containerFiles && key == "right") || (volumeFiles && key == "right") {
					m.Update(tabKey("]"))
					after, _, _ = m.currentTabIndex()
				}
				if after != (before+1)%count {
					t.Errorf("%q on %v: tab %d -> %d, want %d", key, sec, before, after, (before+1)%count)
					break
				}
			}
		}
	}
}

func TestTabKeysPrevious(t *testing.T) {
	for _, key := range []string{"[", "х", "shift+tab", "left"} {
		m := tabNavModel(domain.SectionImages)
		_, count, _ := m.currentTabIndex()
		m.Update(tabKey(key))
		if idx, _, _ := m.currentTabIndex(); idx != count-1 {
			t.Errorf("%q from the first tab must wrap to the last, got %d", key, idx)
		}
	}
}

// TestTabKeysLeaveSearchPromptAlone checks that typed text reaches an open
// log search prompt instead of switching the tab.
func TestTabKeysLeaveSearchPromptAlone(t *testing.T) {
	m := tabNavModel(domain.SectionContainers)
	m.currentTab = domain.TabLogs
	m.logSearchMode = true
	m.Update(tabKey("]"))
	if m.currentTab != domain.TabLogs || m.logSearchInput != "]" {
		t.Errorf("search prompt must get the key: tab=%v input=%q", m.currentTab, m.logSearchInput)
	}
}

func TestEscAndTabMoveFocus(t *testing.T) {
	m := tabNavModel(domain.SectionImages)
	m.Update(tabKey("esc"))
	if m.currentFocus != domain.FocusSidebar {
		t.Fatalf("Esc in the workspace must focus the sidebar, got %v", m.currentFocus)
	}
	m.Update(tabKey("tab"))
	if m.currentFocus != domain.FocusWorkspace {
		t.Errorf("Tab in the sidebar must focus the workspace, got %v", m.currentFocus)
	}
	m.Update(tabKey("esc"))
	m.Update(tabKey("right"))
	if m.currentFocus != domain.FocusWorkspace {
		t.Errorf("→ in the sidebar must focus the workspace, got %v", m.currentFocus)
	}
}

func TestComposeArrowsCrossLists(t *testing.T) {
	m := tabNavModel(domain.SectionCompose)
	m.compose[0].Services = []domain.ComposeService{{Name: "a"}, {Name: "b"}}
	m.composeTab = domain.ComposeTabServices
	m.composeListMove(1)
	if !m.composeSubListFocus {
		t.Fatal("↓ past the last stack must enter the service list")
	}
	m.composeListMove(-1)
	if m.composeSubListFocus {
		t.Error("↑ above the first service must return to the stack table")
	}
}

// TestTabLeavesFilesTab is the regression for a trap: Tab on the Files tab
// only toggled the two panes, so Tab could never leave the tab.
func TestTabLeavesFilesTab(t *testing.T) {
	m := tabNavModel(domain.SectionContainers)
	m.currentTab = domain.TabFiles
	steps := []domain.FocusArea{domain.FocusFilePaneLocal, domain.FocusFilePaneContainer}
	for _, want := range steps {
		m.Update(tabKey("tab"))
		if m.currentTab != domain.TabFiles || m.currentFocus != want {
			t.Fatalf("Tab: tab=%v focus=%v, want Files/%v", m.currentTab, m.currentFocus, want)
		}
	}
	m.Update(tabKey("tab"))
	if m.currentTab == domain.TabFiles {
		t.Fatal("Tab from the container pane must leave the Files tab")
	}
	if m.currentFocus != domain.FocusWorkspace {
		t.Errorf("focus after leaving Files = %v, want workspace", m.currentFocus)
	}
	m.Update(tabKey("shift+tab"))
	if m.currentTab != domain.TabFiles {
		t.Fatalf("Shift+Tab must come back to Files, got %v", m.currentTab)
	}
}
