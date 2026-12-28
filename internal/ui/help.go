// help.go — context-sensitive ModalHelp cheatsheets and compact action-bar /
// dynamic-footer helpers.

package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"

	"dockerman/internal/domain"
)

// openHelp builds the section/tab cheatsheet, loads it into inspectViewport
// (reused as a scrollable text pane), and opens ModalHelp.
func (m *Model) openHelp() {
	body := m.helpContent()
	m.inspectTitle = "Help — " + m.helpTitle()
	m.inspectContent = body
	m.inspectViewport.SetContent(body)
	m.inspectViewport.GotoTop()
	m.activeModal = domain.ModalHelp
}

func (m *Model) helpTitle() string {
	sec := m.currentSection.String()
	switch m.currentSection {
	case domain.SectionContainers:
		return sec + " / " + m.currentTab.String()
	case domain.SectionImages:
		return sec + " / " + m.imageTab.String()
	case domain.SectionVolumes:
		return sec + " / " + m.volumeTab.String()
	case domain.SectionCompose:
		return sec + " / " + m.composeTab.String()
	case domain.SectionDiagnostics:
		return sec + " / " + m.diagnosticTab.String()
	default:
		return sec
	}
}

// helpContent returns a multi-section cheatsheet for the current context.
func (m *Model) helpContent() string {
	var b strings.Builder
	b.WriteString("GLOBAL\n")
	b.WriteString("  [1-8]          Jump to section\n")
	b.WriteString("  [ / ]          Previous / next tab (also х / ї on a Cyrillic layout)\n")
	b.WriteString("  [Tab]          Next tab; in the sidebar, or a section without tabs: focus\n")
	b.WriteString("  [Shift+Tab]    Previous tab\n")
	b.WriteString("  [←/→]          Previous / next tab (not in file browsers)\n")
	b.WriteString("  [Esc]          Workspace → sidebar focus\n")
	b.WriteString("  [Ctrl+K]       Command palette (fuzzy search)\n")
	b.WriteString("  [Ctrl+X]       Tasks: progress, output, stop\n")
	b.WriteString("  [?]            This help\n")
	b.WriteString("  [/]            Quick-find filter on list sections\n")
	b.WriteString("  [z]            Toggle master-detail split\n")
	b.WriteString("  [ctrl+r]       Refresh the current section\n")
	b.WriteString("  [.]            Expand / collapse action bar\n")
	b.WriteString("  [q]            Quit   [Esc] Close modal\n")
	b.WriteString("\n")
	b.WriteString("SORTING & FILTERING (list tables)\n")
	b.WriteString("  [S]            Cycle sort column (ID → Name → Image → …)\n")
	b.WriteString("  [r]            Toggle sort direction (↑ ascending / ↓ descending)\n")
	b.WriteString("  Click a column header to sort by it; click again to reverse.\n")
	b.WriteString("  [/]            Fuzzy filter; type to narrow the list, Esc to clear\n")
	b.WriteString("  Active column shows ↑/↓ in the table header and a chip in the footer.\n")
	b.WriteString("\n")

	switch m.currentSection {
	case domain.SectionContainers:
		b.WriteString(m.helpContainers())
	case domain.SectionImages:
		b.WriteString(m.helpImages())
	case domain.SectionVolumes:
		b.WriteString(m.helpVolumes())
	case domain.SectionNetworks:
		b.WriteString("NETWORKS\n")
		b.WriteString("  [c]  Create   [d]  Remove   [i]  Inspect   [t]  Connectivity test\n")
		b.WriteString("  [Enter] Inspect selected network\n")
		b.WriteString("  [S] Sort column   [r] Sort direction   [/] Filter\n")
	case domain.SectionCompose:
		b.WriteString(m.helpCompose())
	case domain.SectionSystem:
		b.WriteString("SYSTEM\n")
		b.WriteString("  Host CPU / memory / disk overview and Docker engine info.\n")
		b.WriteString("  [↑/↓ PgUp/PgDn] Scroll   [ctrl+r] Refresh\n")
	case domain.SectionDiagnostics:
		b.WriteString("DIAGNOSTICS\n")
		b.WriteString("  Tabs: [ / ] previous / next   Alerts · History · Storage · Actions\n")
		b.WriteString("  [Enter] Run selected action   [r]/[g] Report   [i] View report\n")
		b.WriteString("  Prune operations show progress in the footer status line.\n")
	case domain.SectionEvents:
		b.WriteString("EVENTS\n")
		b.WriteString("  [Space] Pause/Resume stream   [c] Clear   [f] Filter\n")
	}
	b.WriteString("\n")
	b.WriteString("Tip: the workspace action bar always lists keys for the current tab.\n")
	b.WriteString("Press [.] to expand it when only the primary row is shown.\n")
	return b.String()
}

func (m *Model) helpContainers() string {
	var b strings.Builder
	b.WriteString("CONTAINERS — tabs: Details Logs Top Env Files Diagnostics  ([ / ] switch)\n\n")
	switch m.currentTab {
	case domain.TabDetails:
		b.WriteString("DETAILS (primary)\n")
		b.WriteString("  [s] Start     [t] Stop      [R] Restart   [p]/[u] Pause/Unpause\n")
		b.WriteString("  [e] Shell     [d] Remove    [i] Inspect   [c] Run new\n")
		b.WriteString("  [o] Select    [m] Rename    [C] Commit    [w] Recreate\n")
		b.WriteString("  [l] Limits    [y] Clone     [E] Export    [T] Connectivity  [D] Dockerfile\n")
		b.WriteString("  [S] Sort col  [r] Sort dir  [/] Filter\n")
		b.WriteString("  [PgUp/PgDn] Page  [Home/End or g/G] Top/Bottom  [ctrl+u/d] Half page\n")
	case domain.TabLogs:
		b.WriteString("LOGS\n")
		b.WriteString("  [↑/↓ PgUp/PgDn Home/End] Scroll   [G] Bottom\n")
		b.WriteString("  [f] Follow    [g] Goto line  [/] Search   [n]/[N] Next/Prev match\n")
		b.WriteString("  [F] Filter    [p] Pause      [C] Clear    [d] Save log\n")
		b.WriteString("  [J] JSON      [T] Timestamps [D] Dim non-match  [A] All containers\n")
	case domain.TabTop:
		b.WriteString("TOP (processes)\n")
		b.WriteString("  [↑/↓] Select process   [x] Kill process   [o] Select container\n")
		b.WriteString("  [PgUp/PgDn Home/End g/G] Page/Jump\n")
	case domain.TabEnv:
		b.WriteString("ENV\n")
		b.WriteString("  [e] Env Manager   [h] Show/hide secrets   [s] Export .env   [o] Select\n")
	case domain.TabFiles:
		b.WriteString("FILES (local ↔ container)\n")
		b.WriteString("  [Tab] Switch pane   [Enter] Open   [Space] Select   [c] Copy\n")
		b.WriteString("  [v] View   [e] Edit   [m] Move/Rename   [x] Delete   [D] Diff\n")
	case domain.TabDiagnostics:
		b.WriteString("CONTAINER DIAGNOSTICS\n")
		b.WriteString("  [↑/↓ PgUp/PgDn Home/End g/G] Sockets   [ctrl+u/d] Half page\n")
		b.WriteString("  [ctrl+r] Refresh   [/] Search   [n]/[N] Jump   [f] Filter\n")
		b.WriteString("  [s] State filter   [esc] Clear   [o] Select container\n")
	}
	return b.String()
}

func (m *Model) helpImages() string {
	var b strings.Builder
	b.WriteString("IMAGES — tabs: Details History Containers  ([ / ] switch)\n\n")
	b.WriteString("  [i] Inspect   [l] Layers    [u] Update   [t] Tag    [p] Pull\n")
	b.WriteString("  [P] Push      [s] Save      [d] Remove   [Enter] Run  [V] Run form\n")
	b.WriteString("  [v] Vuln scan [X] Dangling  [Z] Unused   [h] History tab  [c] Containers tab\n")
	b.WriteString("  [D] Details tab / Dockerfile   [F] Hub search  [S] Sort col  [r] Sort dir  [/] Filter\n")
	b.WriteString("  [PgUp/PgDn] Page  [Home/End or g/G] Top/Bottom  [ctrl+u/d] Half page\n")
	return b.String()
}

func (m *Model) helpVolumes() string {
	var b strings.Builder
	b.WriteString("VOLUMES — tabs: Details Files  ([ / ] switch)\n\n")
	if m.volumeTab == domain.VolumeTabFiles {
		b.WriteString("FILES\n")
		b.WriteString("  [↑/↓ PgUp/PgDn Home/End] Navigate   [Enter/→] Open   [Backspace/←] Up\n")
		b.WriteString("  [v] View  [e] Edit  [c] Copy out  [d] Download  [ctrl+r] Refresh\n")
	} else {
		b.WriteString("DETAILS\n")
		b.WriteString("  [c] Create  [d] Remove  [i] Inspect  [o] Orphans\n")
		b.WriteString("  [B] Backup  [Z] Restore  [X] Export   [b] Browse files\n")
		b.WriteString("  [S] Sort column  [r] Sort direction  [/] Filter\n")
		b.WriteString("  [PgUp/PgDn] Page  [Home/End or g/G] Top/Bottom\n")
	}
	return b.String()
}

func (m *Model) helpCompose() string {
	var b strings.Builder
	b.WriteString("COMPOSE — tabs: Details Config Logs Services Containers Images Volumes  ([ / ] switch)\n\n")
	b.WriteString("  [u] Up     [d] Down    [R] Restart   [s] Scale   [l] Logs\n")
	b.WriteString("  [v] Services modal   [p] Pull   [b] Build   [w] Recreate   [U] Update\n")
	b.WriteString("  [W] Watch on/off  [Enter] Inspect stack\n")
	b.WriteString("  [S] Sort column  [r] Sort direction  [/] Filter\n")
	return b.String()
}

// primaryFooterKeys returns 2–4 short key chips for the current section/tab,
// used by the dynamic footer.
func (m *Model) primaryFooterKeys() string {
	switch m.currentSection {
	case domain.SectionContainers:
		switch m.currentTab {
		case domain.TabDetails:
			return "[s] Start  [t] Stop  [e] Shell  [d] Remove"
		case domain.TabLogs:
			return "[f] Follow  [/] Search  [F] Filter"
		case domain.TabTop:
			return "[x] Kill  [↑/↓] Select"
		case domain.TabEnv:
			return "[e] Env Mgr  [h] Secrets  [s] Export"
		case domain.TabFiles:
			return "[Tab] Pane  [c] Copy  [e] Edit"
		case domain.TabDiagnostics:
			return "[ctrl+r] Refresh  [/] Search"
		}
	case domain.SectionImages:
		return "[p] Pull  [d] Remove  [i] Inspect  [Enter] Run"
	case domain.SectionVolumes:
		if m.volumeTab == domain.VolumeTabFiles {
			return "[Enter] Open  [v] View  [e] Edit"
		}
		return "[c] Create  [d] Remove  [b] Browse"
	case domain.SectionNetworks:
		return "[c] Create  [d] Remove  [i] Inspect"
	case domain.SectionCompose:
		return "[u] Up  [d] Down  [R] Restart  [l] Logs"
	case domain.SectionDiagnostics:
		return "[Enter] Run  [r] Report"
	case domain.SectionEvents:
		return "[Space] Pause  [f] Filter  [c] Clear"
	case domain.SectionSystem:
		return "[↑/↓] Scroll  [ctrl+r] Refresh"
	}
	return ""
}

// actionBarLines returns (compact primary line, full multi-line body).
// When actionBarExpanded is false only the compact line (+ " [.] more") is shown.
func (m *Model) actionBarLines() (compact, full string) {
	switch m.currentSection {
	case domain.SectionContainers:
		return m.containerActionBars()
	case domain.SectionImages:
		full = "Actions: [i] Inspect | [l] Layers | [u] Update | [t] Tag | [p] Pull | [P] Push\n" +
			"         [s] Save | [d] Remove | [X] Dangling | [Z] Unused | [Enter] Run | [v] Vuln scan\n" +
			"         [F] Hub search | Sort: [S] column | [r] direction | [/] filter\n" +
			"Tabs: [D] Details | [h] History | [c] Containers | [ / ] Previous / next"
		compact = "Actions: [p] Pull | [d] Remove | [i] Inspect | [S] Sort | [.] more"
		return compact, full
	case domain.SectionNetworks:
		full = "Actions: [c] Create | [d] Remove | [i] Inspect | [t] Connectivity Test\n" +
			"         Sort: [S] column | [r] direction | [/] filter"
		return full, full
	case domain.SectionVolumes:
		if m.volumeTab == domain.VolumeTabFiles {
			full = "Files: [up/down PgUp/PgDn Home/End] navigate | [Enter/right] open dir or view file | [backspace/left] up\n" +
				"       [v] View | [e] Edit | [c] Copy out | [d] Download | [ctrl+r] Refresh\n" +
				"Tabs: [ / ] or [Tab] Previous / next tab"
			compact = "Files: [Enter] Open | [v] View | [e] Edit | [.] more"
			return compact, full
		}
		full = "Actions: [c] Create | [d] Remove | [i] Inspect | [o] Orphan Volumes\n" +
			"         [B] Backup | [Z] Restore | [X] Export | [b] Browse files\n" +
			"         Sort: [S] column | [r] direction | [/] filter\n" +
			"Tabs: [ / ] or [Tab] Previous / next tab"
		compact = "Actions: [c] Create | [d] Remove | [b] Browse | [S] Sort | [.] more"
		return compact, full
	case domain.SectionCompose:
		return m.composeActionBars()
	case domain.SectionSystem:
		return m.systemActionBars()
	case domain.SectionDiagnostics:
		full = "Actions: [↑/↓] Select | [Enter] Run | [r/g] Report | [i] View report\n" +
			"Tabs: [ / ] or [Tab] Previous / next tab"
		compact = "Actions: [Enter] Run | [r] Report | [.] more"
		return compact, full
	case domain.SectionEvents:
		full = "Actions: [space] Pause/Resume | [c] Clear | [f] Filter"
		return full, full
	}
	return "", ""
}

func (m *Model) containerActionBars() (compact, full string) {
	switch m.currentTab {
	case domain.TabDetails:
		full = "Actions: [o] Select | [c] Run | [s] Start | [t] Stop | [R] Restart | [p] Pause | [u] Unpause | [e] Shell\n" +
			"         [l] Limits/Policy | [m] Rename | [C] Commit | [y] Clone | [w] Recreate | [E] Export | [T] Connectivity | [d] Remove | [i] Inspect | [D] Dockerfile\n" +
			"         Sort: [S] column | [r] direction | [/] filter"
		compact = "Actions: [s] Start | [t] Stop | [e] Shell | [d] Remove | [S] Sort | [.] more"
	case domain.TabLogs:
		full = "Actions: [o] Select | [f] Follow | [g] Goto | [/] Search | [n/N] Next/Prev | [d] Save | [F] Filter\n" +
			"         [p] Pause | [C] Clear | [J] JSON | [T] Timestamps | [D] Dim non-match | [A] All containers"
		compact = "Actions: [f] Follow | [/] Search | [F] Filter | [.] more"
	case domain.TabTop:
		full = "Actions: [o] Select Container | [x] Kill Process | [↑/↓] Select Process"
		compact = full
	case domain.TabFiles:
		full = "Actions: [o] Select Container | [Tab] Switch Pane | [Enter] Open | [Space] Select | [c] Copy | [v] View | [e] Edit\n" +
			"         [m] Move/Rename | [x] Delete | [D] Diff local ↔ container"
		compact = "Actions: [Tab] Pane | [Enter] Open | [c] Copy | [e] Edit | [.] more"
	case domain.TabEnv:
		full = "Actions: [o] Select Container | [e] Env Manager | [h] Show/hide secrets | [s] Export .env"
		compact = full
	case domain.TabDiagnostics:
		full = "Actions: [o] Select Container | [ctrl+r] Refresh | [↑/↓ PgUp/PgDn Home/End g/G] Sockets | [/] Search\n" +
			"         [n/N] Jump | [f] Filter (state:listen port:5432 addr:172.17) | [s] State | [esc] Clear"
		compact = "Actions: [ctrl+r] Refresh | [/] Search | [.] more"
	default:
		return "", ""
	}
	return compact, full
}

func (m *Model) composeActionBars() (compact, full string) {
	full = "Actions: [Enter] Inspect | [v] Services | [u] Up | [d] Down | [R] Restart | [s] Scale | [l] Logs\n" +
		"         [p] Pull | [b] Build | [w] Recreate | [U] Update | [W] Watch\n" +
		"         Sort: [S] column | [r] direction | [/] filter"
	compact = "Actions: [u] Up | [d] Down | [R] Restart | [l] Logs | [S] Sort | [.] more"
	return compact, full
}

func (m *Model) systemActionBars() (compact, full string) {
	full = "Actions: [↑/↓ PgUp/PgDn] Scroll | [ctrl+r] Refresh"
	return full, full
}

// renderWorkspaceActionBar picks the compact or the full action bar text.
// workspaceContextMenuView styles it and wraps it to the workspace width.
func (m *Model) renderWorkspaceActionBar() string {
	compact, full := m.actionBarLines()
	if full == "" && compact == "" {
		return ""
	}
	if m.actionBarExpanded || compact == full || compact == "" {
		return full
	}
	return compact
}

// RenderHelp draws a scrollable context-sensitive cheatsheet modal.
func (mv *ModalView) RenderHelp(title string, vp *viewport.Model, termWidth, termHeight int) string {
	boxW := contentModalWidth(termWidth)
	vp.Width = boxW - 8
	if vp.Width < 20 {
		vp.Width = 20
	}
	vp.Height = termHeight - 12
	if vp.Height < 5 {
		vp.Height = 5
	}
	sb := NewScrollbar(vp, DefaultScrollbarStyles(mv.styles))
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		mv.styles.ModalTitle.Render(title),
		sb.ScrollbarViewWithGap(" "),
		mv.renderKeyHints("[ Q / Esc / ? ] Close  |  [ ↑/↓ PgUp/PgDn ] Scroll  |  [Ctrl+K] Palette"),
	)
	return centerModal(mv.contentBox(termWidth).Render(content), termWidth, termHeight)
}
