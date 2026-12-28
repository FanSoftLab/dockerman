// commands.go — the command registry backing the Ctrl+K command palette.
//
// Every command reuses the EXISTING key dispatch: Run injects the same
// tea.KeyMsg the user would press, after pointing the model at the right
// section/tab. This is a single source of truth for behaviour — there is no
// parallel copy of the start/stop/remove logic — so the palette can never
// drift from the keyboard shortcuts.

package ui

import (
	"fmt"
	"sort"
	"strings"

	"dockerman/internal/domain"

	tea "github.com/charmbracelet/bubbletea"
)

// UICommand is one entry in the palette. Run executes it and returns the
// resulting model/command, exactly like a normal Update branch.
type UICommand struct {
	ID       string
	Title    string
	Category string
	KeyHint  string
	Run      func(*Model) (tea.Model, tea.Cmd)
}

// execSectionKey points the model at sec (and, for containers, tab) then feeds
// the literal key through Update so the real handler runs.
func (m *Model) execSectionKey(sec domain.Section, tab domain.ContainerTab, key string) (tea.Model, tea.Cmd) {
	m.currentSection = sec
	m.currentFocus = domain.FocusWorkspace
	if sec == domain.SectionContainers {
		m.currentTab = tab
	}
	return m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
}

// commandRegistry builds the full list of palette commands.
func (m *Model) commandRegistry() []UICommand {
	var cmds []UICommand

	// Section navigation (mirrors the 1..8 shortcuts).
	for i, nav := range domain.SectionNavOrder() {
		cmds = append(cmds, UICommand{
			ID:       fmt.Sprintf("nav.%s", nav.Sec),
			Title:    fmt.Sprintf("Go to %s", nav.Label),
			Category: "Navigate",
			KeyHint:  fmt.Sprintf("%d", i+1),
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				m.switchSection(nav.Sec)
				m.currentFocus = domain.FocusWorkspace
				return m, m.refreshCurrentSectionCmd()
			},
		})
	}

	// Containers.
	cont := func(title, key, hint string) UICommand {
		k := key
		return UICommand{
			ID:       "container." + title,
			Title:    title,
			Category: "Containers",
			KeyHint:  hint,
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				return m.execSectionKey(domain.SectionContainers, domain.TabDetails, k)
			},
		}
	}
	cmds = append(cmds,
		cont("Start container", "s", "s"),
		cont("Stop container", "t", "t"),
		cont("Restart container", "R", "R"),
		cont("Pause container", "p", "p"),
		cont("Unpause container", "u", "u"),
		cont("Remove container", "d", "d"),
		cont("Recreate container", "w", "w"),
		cont("Rename container", "m", "m"),
		cont("Commit container", "C", "C"),
		cont("Open Run Container", "c", "c"),
		cont("Container shell (exec)", "e", "e"),
		cont("Inspect container", "i", "i"),
	)

	// Images.
	img := func(title, key, hint string) UICommand {
		k := key
		return UICommand{
			ID:       "image." + title,
			Title:    title,
			Category: "Images",
			KeyHint:  hint,
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				return m.execSectionKey(domain.SectionImages, domain.TabDetails, k)
			},
		}
	}
	cmds = append(cmds,
		img("Pull image", "p", "p"),
		img("Tag image", "t", "t"),
		img("Push image", "P", "P"),
		img("Update image", "u", "u"),
		img("Remove image", "d", "d"),
		img("Search Docker Hub", "F", "F"),
		img("Remove dangling images", "X", "X"),
		img("Remove unused images", "Z", "Z"),
		img("Save image", "s", "s"),
		img("Run container from image", "V", "V"),
		img("Scan image vulnerabilities", "v", "v"),
		img("Show image layers", "l", "l"),
	)

	// Volumes.
	vol := func(title, key, hint string) UICommand {
		k := key
		return UICommand{
			ID:       "volume." + title,
			Title:    title,
			Category: "Volumes",
			KeyHint:  hint,
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				return m.execSectionKey(domain.SectionVolumes, domain.TabDetails, k)
			},
		}
	}
	cmds = append(cmds,
		vol("Create volume", "c", "c"),
		vol("Remove volume", "d", "d"),
		vol("Browse volume files", "b", "b"),
		vol("Orphan volumes", "o", "o"),
	)

	// Networks.
	net := func(title, key, hint string) UICommand {
		k := key
		return UICommand{
			ID:       "network." + title,
			Title:    title,
			Category: "Networks",
			KeyHint:  hint,
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				return m.execSectionKey(domain.SectionNetworks, domain.TabDetails, k)
			},
		}
	}
	cmds = append(cmds,
		net("Create network", "c", "c"),
		net("Remove network", "d", "d"),
	)

	// Compose.
	comp := func(title, key, hint string) UICommand {
		k := key
		return UICommand{
			ID:       "compose." + title,
			Title:    title,
			Category: "Compose",
			KeyHint:  hint,
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				return m.execSectionKey(domain.SectionCompose, domain.TabDetails, k)
			},
		}
	}
	cmds = append(cmds,
		comp("Compose up", "u", "u"),
		comp("Compose down", "d", "d"),
		comp("Compose restart", "R", "R"),
		comp("Compose scale", "s", "s"),
		comp("Compose logs", "l", "l"),
		comp("Compose build", "b", "b"),
		comp("Compose pull", "p", "p"),
		comp("Compose recreate", "w", "w"),
	)

	// System / cleanup.
	cmds = append(cmds, UICommand{
		ID:       "system.cleanup",
		Title:    "Open Cleanup Policies",
		Category: "System",
		KeyHint:  "c",
		Run: func(m *Model) (tea.Model, tea.Cmd) {
			return m.execSectionKey(domain.SectionSystem, domain.TabDetails, "c")
		},
	})

	// UI-level commands (the global keys that had no palette entries).
	cmds = append(cmds,
		UICommand{
			ID: "ui.help", Title: "Open help cheatsheet", Category: "UI", KeyHint: "?",
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				m.openHelp()
				return m, nil
			},
		},
		UICommand{
			ID: "ui.split", Title: "Toggle split detail panes", Category: "UI", KeyHint: "z",
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				return m.execSectionKey(domain.SectionContainers, domain.TabDetails, "z")
			},
		},
		UICommand{
			ID: "ui.actionbar", Title: "Expand / collapse action hints", Category: "UI", KeyHint: ".",
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				return m.execSectionKey(domain.SectionContainers, domain.TabDetails, ".")
			},
		},
		UICommand{
			ID: "ui.refresh", Title: "Refresh current section", Category: "UI", KeyHint: "ctrl+r",
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				m.currentFocus = domain.FocusWorkspace
				return m, m.refreshVisibleCmd()
			},
		},
		UICommand{
			ID: "ui.tasks", Title: "Show and stop tasks", Category: "UI", KeyHint: "ctrl+x",
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				m.openTasks()
				return m, nil
			},
		},
		UICommand{
			ID: "ui.quit", Title: "Quit dockerman", Category: "UI", KeyHint: "q",
			Run: func(m *Model) (tea.Model, tea.Cmd) {
				return m, m.requestQuit()
			},
		},
	)

	return cmds
}

// rankCommands fuzzy-ranks commands by Title+Category+KeyHint and returns the
// matches (best first). Every whitespace-separated token of the query must
// match (as a subsequence) the command corpus, so multi-word queries like
// "container start" narrow sensibly. An empty query returns everything in
// registry order.
func rankCommands(cmds []UICommand, query string) []UICommand {
	tokens := strings.Fields(strings.TrimSpace(query))
	if len(tokens) == 0 {
		return cmds
	}
	type scored struct {
		cmd   UICommand
		score int
	}
	matched := make([]scored, 0, len(cmds))
	for _, c := range cmds {
		corpus := c.Title + " " + c.Category + " " + c.KeyHint
		total := 0
		ok := true
		for _, tok := range tokens {
			s, m := fuzzyMatch(tok, corpus)
			if !m {
				ok = false
				break
			}
			total += s
		}
		if ok {
			matched = append(matched, scored{c, total})
		}
	}
	sort.SliceStable(matched, func(a, b int) bool {
		return matched[a].score > matched[b].score
	})
	out := make([]UICommand, 0, len(matched))
	for _, msc := range matched {
		out = append(out, msc.cmd)
	}
	return out
}
