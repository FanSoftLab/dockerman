package ui

import "dockerman/internal/docker"
import "dockerman/internal/domain"

import (
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// ansiRe strips styling so a rendered frame can be inspected line by line.
var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// viewLines renders the whole frame and returns its unstyled lines, which is how
// the mouse hit-tests are verified: the row a click maps to must really hold the
// row the model thinks it does.
func viewLines(m *Model) []string {
	layout := m.computeLayout()
	m.tableView.SetDimensions(layout.WorkspaceWidth, layout.MainHeight-2)
	return strings.Split(ansiRe.ReplaceAllString(m.View(), ""), "\n")
}

// runeKey builds a rune key message ("k", "j", "/", ...).
func runeKey(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

// ---------------------------------------------------------------------------
// Task 1: no emoji in user-facing strings
// ---------------------------------------------------------------------------

func TestUIStringsAreEmojiFree(t *testing.T) {
	m := newTestModel()
	m.systemActions = systemActionHub()
	m.diagnosticActions = m.diagnosticActionsList()

	var surfaces []string
	for _, a := range m.systemActions {
		surfaces = append(surfaces, a.Label, a.Desc, a.WhatFrees, a.WhatKeeps)
	}
	for _, a := range m.diagnosticActions {
		surfaces = append(surfaces, a.Label, a.Desc)
	}
	for _, r := range []domain.RiskLevel{domain.RiskSafe, domain.RiskModerate, domain.RiskAggressive} {
		surfaces = append(surfaces, r.Badge())
	}
	surfaces = append(surfaces,
		m.renderActionsHub(80),
		m.systemContextMenu(),
		m.renderContainerContextMenu(),
		m.renderResourceAlerts(),
	)

	for _, s := range surfaces {
		for _, r := range s {
			// Pictographs, emoji symbols and dingbats must not reach the UI.
			if (r >= 0x1F000 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) || r == 0xFE0F {
				t.Errorf("emoji %q (U+%04X) found in UI string %q", r, r, s)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Task 2: the System workspace scrolls
// ---------------------------------------------------------------------------

func TestSystemSectionScrolls(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionSystem
	m.currentFocus = domain.FocusWorkspace
	m.systemActions = systemActionHub()
	m.termWidth, m.termHeight = 120, 24 // deliberately short

	first := m.renderSystemSection()
	total := m.systemLineCount
	rows := m.systemVisibleRows
	if total <= rows {
		t.Fatalf("expected the System body (%d lines) to overflow %d rows", total, rows)
	}
	if got, budget := strings.Count(first, "\n")+1, rows+m.systemTitleHeight(); got > budget {
		t.Errorf("rendered %d lines for a %d-row viewport (budget %d)", got, rows, budget)
	}
	if !strings.Contains(first, "more below") {
		t.Error("a clipped System view must advertise that there is more below")
	}

	// Down / PgDn / End move the offset; Home returns to the top.
	m.scrollSystem(3)
	if m.systemScroll != 3 {
		t.Errorf("scrollSystem(3) => offset %d", m.systemScroll)
	}
	m.scrollSystemTo(m.systemLineCount) // "end"
	if want := total - rows; m.systemScroll != want {
		t.Errorf("End should clamp to %d, got %d", want, m.systemScroll)
	}
	bottom := m.renderSystemSection()
	if !strings.Contains(bottom, "more above") {
		t.Error("the bottom of the System view must advertise that there is more above")
	}
	// The content that used to be clipped is now reachable.
	if !strings.Contains(bottom, "Manage runtime") {
		t.Error("the last Actions hub entry must be reachable by scrolling to the end")
	}
	m.scrollSystemTo(0)
	if m.systemScroll != 0 {
		t.Errorf("Home should return to 0, got %d", m.systemScroll)
	}
	m.scrollSystem(-5)
	if m.systemScroll != 0 {
		t.Errorf("scrolling above the top must clamp to 0, got %d", m.systemScroll)
	}
}

func TestSystemArrowsScrollAndJKSelect(t *testing.T) {
	m := NewModel()
	m.currentSection = domain.SectionSystem
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 120, 24
	m.renderSystemSection() // prime the line budget

	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.selectedIdx != 1 {
		t.Errorf("the down arrow must move the hub selection, got %d", m.selectedIdx)
	}

	before := m.systemScroll
	m.Update(runeKey("j"))
	if m.selectedIdx != 2 {
		t.Errorf("[j] must move the hub selection, got %d", m.selectedIdx)
	}
	m.Update(runeKey("k"))
	if m.selectedIdx != 1 {
		t.Errorf("[k] must move the hub selection back, got %d", m.selectedIdx)
	}
	_ = before

	m.systemScroll = 0
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.systemScroll == 0 {
		t.Error("PgDn must scroll the System workspace")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.systemScroll != 0 {
		t.Errorf("Home must reset the offset, got %d", m.systemScroll)
	}
}

func TestSystemScrollResetsOnSectionEntry(t *testing.T) {
	m := NewModel()
	m.termWidth, m.termHeight = 120, 24
	m.currentSection = domain.SectionSystem
	m.currentFocus = domain.FocusWorkspace
	m.renderSystemSection()
	m.scrollSystem(5)
	if m.systemScroll == 0 {
		t.Fatal("expected a non-zero offset to start from")
	}
	m.Update(runeKey("2")) // leave for Images
	m.Update(runeKey("6")) // and come back
	if m.currentSection != domain.SectionSystem {
		t.Fatalf("section = %v", m.currentSection)
	}
	if m.systemScroll != 0 {
		t.Errorf("re-entering System must start at the top, got offset %d", m.systemScroll)
	}
}

func TestSystemWheelAndActionClick(t *testing.T) {
	m := NewModel()
	m.currentSection = domain.SectionSystem
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 120, 40
	m.renderSystemSection()

	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.systemScroll == 0 {
		t.Error("the wheel must scroll the System workspace")
	}
	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	if m.systemScroll != 0 {
		t.Errorf("wheel up must scroll back, got %d", m.systemScroll)
	}

	// Clicking an Actions hub row selects and launches it. The hub sits at the
	// bottom of the body, so scroll there first.
	layout := m.computeLayout()
	click := func(row int) {
		m.handleMouseMsg(tea.MouseMsg{
			Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
			X: layout.SidebarWidth + 4, Y: row,
		})
	}
	m.scrollSystemTo(m.systemLineCount)
	m.renderSystemSection()

	// "Clean up disk" is destructive, so it must route through the confirm modal.
	row, ok := rowForAction(m.systemActionRows, 4)
	if !ok {
		t.Fatalf("no terminal row recorded for hub entry 4 (Clean up disk): %v", m.systemActionRows)
	}
	click(row)
	if m.selectedIdx != 4 {
		t.Errorf("clicking hub entry 4 (Clean up disk) must select it, got %d", m.selectedIdx)
	}
	if m.activeModal != domain.ModalConfirm {
		t.Errorf("clicking 'Clean up disk' must ask for confirmation, got %v", m.activeModal)
	}

	// "Diagnose Docker" only navigates, so it is safe to trigger directly.
	m.activeModal = domain.ModalNone
	m.renderSystemSection()
	row, ok = rowForAction(m.systemActionRows, 0)
	if !ok {
		t.Fatalf("no terminal row recorded for hub entry 0 (Diagnose Docker): %v", m.systemActionRows)
	}
	click(row)
	if m.currentSection != domain.SectionDiagnostics {
		t.Errorf("clicking 'Diagnose Docker' must navigate to Diagnostics, got %v", m.currentSection)
	}
}

func rowForAction(rows map[int]int, action int) (int, bool) {
	for row, idx := range rows {
		if idx == action {
			return row, true
		}
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// Tasks 3 + 4: the Diagnostics container tab and its socket list
// ---------------------------------------------------------------------------

func TestContainerTabsIncludeDiagnosticsAfterEnv(t *testing.T) {
	tabs := domain.ContainerTabs()
	if len(tabs) != 6 {
		t.Fatalf("expected 6 container tabs, got %d", len(tabs))
	}
	if tabs[3] != domain.TabEnv || tabs[4] != domain.TabFiles || tabs[5] != domain.TabDiagnostics {
		t.Errorf("expected Details,Logs,Top,Env,Files,Diagnostics; got %v", tabs)
	}
	if domain.TabDiagnostics.String() != "Diagnostics" {
		t.Errorf("tab label = %q", domain.TabDiagnostics.String())
	}
}

func TestAltSixSelectsDiagnosticsTab(t *testing.T) {
	m := NewModel()
	m.currentSection = domain.SectionContainers
	m.containers = []domain.ContainerItem{{ID: "abc123", Name: "web", State: "running"}}
	m.selectedContainerID = "abc123"

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("6"), Alt: true})
	if m.currentTab != domain.TabDiagnostics {
		t.Fatalf("alt+6 must open the Diagnostics tab, got %v", m.currentTab)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1"), Alt: true})
	if m.currentTab != domain.TabDetails {
		t.Errorf("alt+1 must return to Details, got %v", m.currentTab)
	}
}

func TestDiagnosticsTabClickAndRender(t *testing.T) {
	m := NewModel()
	m.termWidth, m.termHeight = 140, 45
	m.currentSection = domain.SectionContainers
	m.currentFocus = domain.FocusWorkspace
	m.containers = []domain.ContainerItem{{ID: "abc123456789", Name: "web", State: "running"}}
	m.selectedContainerID = "abc123456789"
	m.containerDetailID = "abc123456789"
	m.containerDetail = domain.ContainerDetail{
		ID: "abc123456789", Name: "web", State: "running", Healthcheck: "healthy",
		Mounts:      []string{"data -> /var/lib/postgresql/data (volume, rw)"},
		Connections: domain.ParseProcNetTCP(procNetTCPSample, "tcp"),
	}
	m.tableView.SetDimensions(120, 30)

	// The tab bar exposes Diagnostics and clicking it switches over.
	body := m.renderContainersSection()
	if !strings.Contains(body, "Diagnostics") {
		t.Error("the container tab bar must list the Diagnostics tab")
	}
	m.currentTab = domain.TabDetails
	pos := 0
	for _, tb := range domain.ContainerTabs() {
		w := lipglossWidth(m, tb)
		if tb == domain.TabDiagnostics {
			if cmd := m.sectionTabClick(pos + 1); cmd != nil {
				cmd()
			}
			break
		}
		pos += w + 1
	}
	if m.currentTab != domain.TabDiagnostics {
		t.Fatalf("clicking the Diagnostics tab must select it, got %v", m.currentTab)
	}

	out := m.renderContainersSection()
	for _, want := range []string{"CONTAINER DIAGNOSTICS", "healthy", "NETWORK CONNECTIONS", "LISTEN", "postgres", "/var/lib/postgresql/data"} {
		if !strings.Contains(out, want) {
			t.Errorf("Diagnostics tab is missing %q", want)
		}
	}
	if strings.Contains(out, "4EA0") || strings.Contains(out, "0100007F") {
		t.Error("the Diagnostics tab must never show raw /proc/net/tcp hex")
	}

	// Clicking a socket row selects it: the row the renderer recorded as the
	// first data row must map back to the first visible socket.
	layout := m.computeLayout()
	m.netConnSel = 3
	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
		X: layout.SidebarWidth + 4, Y: m.netConnDataTop})
	if m.netConnSel != m.netConnScroll {
		t.Errorf("clicking the first data row => index %d, want %d", m.netConnSel, m.netConnScroll)
	}
}

func lipglossWidth(m *Model, t domain.ContainerTab) int {
	if t == m.currentTab {
		return len(m.styles.TabActive.Render(t.String()))
	}
	return len(m.styles.TabInactive.Render(t.String()))
}

func TestNetConnListNavigationFilterAndSearch(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDiagnostics
	m.containerDetail = domain.ContainerDetail{Connections: domain.ParseProcNetTCP(procNetTCPSample, "tcp")}
	m.netConnRows = 2

	// Navigation is bounded on both ends.
	m.moveNetConnSel(1)
	if m.netConnSel != 1 {
		t.Errorf("down => %d", m.netConnSel)
	}
	m.moveNetConnSel(-5)
	if m.netConnSel != 0 {
		t.Errorf("up past the top must clamp, got %d", m.netConnSel)
	}
	m.moveNetConnSel(99)
	if m.netConnSel != 3 {
		t.Errorf("down past the end must clamp to 3, got %d", m.netConnSel)
	}
	if m.netConnScroll == 0 {
		t.Error("the window must follow the cursor")
	}

	// The filter prompt: [f] then text then enter.
	m.netConnSel, m.netConnScroll = 0, 0
	if _, handled := m.handleNetConnKeys(runeKey("f")); !handled || !m.netConnFilterMode {
		t.Fatal("[f] must open the filter prompt")
	}
	for _, r := range "state:listen" {
		m.handleNetConnKeys(runeKey(string(r)))
	}
	m.handleNetConnKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if m.netConnFilterMode {
		t.Error("enter must close the filter prompt")
	}
	if got := len(m.netConnFiltered()); got != 2 {
		t.Errorf("state:listen must keep the 2 listeners, got %d", got)
	}

	// The search prompt: [/] then text then enter, then n/N to jump.
	m.handleNetConnKeys(runeKey("/"))
	if !m.netConnSearchMode {
		t.Fatal("[/] must open the search prompt")
	}
	for _, r := range "5432" {
		m.handleNetConnKeys(runeKey(string(r)))
	}
	m.handleNetConnKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if m.netConnSearch != "5432" || len(m.netConnMatches) != 1 {
		t.Errorf("search state wrong: q=%q matches=%v", m.netConnSearch, m.netConnMatches)
	}
	if m.netConnSel != m.netConnMatches[0] {
		t.Errorf("search must jump to the hit, got %d", m.netConnSel)
	}
	m.handleNetConnKeys(runeKey("n")) // wraps around the single match
	if m.netConnSel != m.netConnMatches[0] {
		t.Errorf("n must stay on the only match, got %d", m.netConnSel)
	}

	// [esc] clears both, [s] cycles the state filter.
	m.handleNetConnKeys(tea.KeyMsg{Type: tea.KeyEsc})
	if m.netConnFilter != "" || m.netConnSearch != "" {
		t.Errorf("esc must clear filter and search, got %q / %q", m.netConnFilter, m.netConnSearch)
	}
	m.handleNetConnKeys(runeKey("s"))
	if m.netConnFilter != "state:listen" {
		t.Errorf("[s] must cycle to the listen filter, got %q", m.netConnFilter)
	}

	// Unclaimed keys fall through to the global shortcuts.
	if _, handled := m.handleNetConnKeys(runeKey("q")); handled {
		t.Error("[q] must not be claimed by the socket list")
	}
}

func TestNetConnPanelRendersNoteWhenEmpty(t *testing.T) {
	m := newTestModel()
	m.containerDetail = domain.ContainerDetail{
		ConnectionsNote: "Container is not running - sockets are only visible while it runs.",
	}
	out := m.renderNetConnPanel(100, 10)
	if !strings.Contains(out, "not running") {
		t.Errorf("an empty list must explain itself: %q", out)
	}

	m.containerDetail = domain.ContainerDetail{Connections: domain.ParseProcNetTCP(procNetTCPSample, "tcp")}
	m.netConnFilter = "port:1"
	if got := m.renderNetConnPanel(100, 10); !strings.Contains(got, "No socket matches") {
		t.Errorf("a filter with no hits must say so: %q", got)
	}
}

func TestNetConnRowIndexHitTest(t *testing.T) {
	m := newTestModel()
	m.containerDetail = domain.ContainerDetail{Connections: domain.ParseProcNetTCP(procNetTCPSample, "tcp")}
	m.netConnRows = 4
	m.netConnDataTop = 20
	if got := m.netConnRowIndex(19); got != -1 {
		t.Errorf("a click above the data rows is not a row, got %d", got)
	}
	if got := m.netConnRowIndex(21); got != 1 {
		t.Errorf("row 21 => index 1, got %d", got)
	}
	if got := m.netConnRowIndex(99); got != -1 {
		t.Errorf("a click below the list is not a row, got %d", got)
	}
}

// ---------------------------------------------------------------------------
// Task 5: volume browsing
// ---------------------------------------------------------------------------

func TestParseLsLongOutput(t *testing.T) {
	out := `total 20
drwxr-xr-x    4 root     root          4096 Aug 22 06:00 .
drwxr-xr-x    1 root     root          4096 Aug 21 11:12 ..
-rw-r--r--    1 root     root          1024 Aug 22 06:01 dump.sql
drwxr-xr-x    2 999      999           4096 Jul  4 2024  pg_wal
lrwxrwxrwx    1 root     root            11 Aug 22 06:02 latest -> dump.sql
-rw-r--r--    1 root     root            42 Aug 22 06:03 my notes.txt
`
	items := docker.ParseLsLongOutput(out, true)
	names := map[string]domain.FileItem{}
	for _, it := range items {
		names[it.Name] = it
	}
	if items[0].Name != ".." {
		t.Errorf("the parent entry must be first, got %q", items[0].Name)
	}
	if _, ok := names["."]; ok {
		t.Error("the '.' entry must be dropped")
	}
	if f, ok := names["dump.sql"]; !ok || f.Size != 1024 || f.IsDir {
		t.Errorf("dump.sql parsed wrong: %+v", f)
	}
	if d, ok := names["pg_wal"]; !ok || !d.IsDir {
		t.Errorf("pg_wal must be a directory: %+v", d)
	}
	if _, ok := names["latest"]; !ok {
		t.Error("a symlink must be listed under its own name")
	}
	if f, ok := names["my notes.txt"]; !ok || f.Size != 42 {
		t.Errorf("names with spaces must survive: %+v", f)
	}
	// Directories sort before files (after "..").
	if !items[1].IsDir {
		t.Errorf("directories must sort first, got %+v", items[1])
	}
}

func TestVolumeSubPathAndNavigation(t *testing.T) {
	if got := docker.VolumeSubPath("/var/lib/docker/volumes/db/_data", ""); got != "/var/lib/docker/volumes/db/_data" {
		t.Errorf("root path = %q", got)
	}
	if got := docker.VolumeSubPath("/data", "pg/base"); got != "/data/pg/base" {
		t.Errorf("sub path = %q", got)
	}
	// A traversal attempt cannot escape the volume root.
	if got := docker.VolumeSubPath("/data", "../../etc"); got != "/data/etc" {
		t.Errorf("path traversal must be contained, got %q", got)
	}
	if got := docker.VolumeDisplayPath("db", ""); got != "db:/" {
		t.Errorf("root display path = %q", got)
	}
	if got := docker.VolumeDisplayPath("db", "sub/dir"); got != "db:/sub/dir" {
		t.Errorf("display path = %q", got)
	}
	if got := joinSub("", "pg"); got != "pg" {
		t.Errorf("joinSub root = %q", got)
	}
	if got := joinSub("pg", "base"); got != "pg/base" {
		t.Errorf("joinSub = %q", got)
	}
	if got := parentSub("pg/base"); got != "pg" {
		t.Errorf("parentSub = %q", got)
	}
	if got := parentSub("pg"); got != "" {
		t.Errorf("parentSub of a top-level dir = %q", got)
	}
	if got := parentSub(""); got != "" {
		t.Errorf("parentSub of the root = %q", got)
	}
}

func TestVolumeBrowseOpensAndReportsMode(t *testing.T) {
	m := NewModel()
	m.volumes = []domain.VolumeItem{{Name: "db-data", MountPoint: "/var/lib/docker/volumes/db-data/_data"}}
	m.selectedIdx = 0
	m.currentSection = domain.SectionVolumes

	cmd, handled := m.volumeKeys("b")
	if !handled || cmd == nil {
		t.Fatal("[b] on the Volumes list must start a browse")
	}
	if m.activeModal != domain.ModalVolumeBrowse {
		t.Fatalf("browse must open its modal, got %v", m.activeModal)
	}
	if m.volumeBrowseName != "db-data" {
		t.Errorf("browse target = %q", m.volumeBrowseName)
	}

	// A helper-container listing is surfaced read-only, with an explanation.
	m.Update(docker.VolumeBrowseMsg{
		VolumeName:  "db-data",
		MountPoint:  "/var/lib/docker/volumes/db-data/_data",
		DisplayPath: "db-data:/",
		Files:       []domain.FileItem{{Name: "dump.sql", Size: 10}},
		ViaHelper:   true,
		Note:        "read-only listing via a temporary alpine container (host mountpoint not readable)",
	})
	if !m.volumeBrowseHelper || len(m.volumeBrowseFiles) != 1 {
		t.Fatalf("helper listing not applied: helper=%v files=%d", m.volumeBrowseHelper, len(m.volumeBrowseFiles))
	}
	if got := m.volumeBrowseModeLabel(); !strings.Contains(got, "helper") {
		t.Errorf("mode label = %q", got)
	}
	if got := m.volumeBrowseHint(); strings.Contains(got, "[ e ] Edit") {
		t.Error("editing must not be offered for a read-only helper listing")
	}
	// Editing is refused with an explanation rather than doing nothing.
	m.volumeBrowseSel = 0
	if cmd := m.volumeBrowseEdit(); cmd != nil {
		t.Error("edit must not run in helper mode")
	}
	if !strings.Contains(m.statusNotification, "read-only") {
		t.Errorf("edit refusal must be explained, got %q", m.statusNotification)
	}

	// A failed listing keeps the modal open and shows the reason.
	m.Update(docker.VolumeBrowseMsg{VolumeName: "db-data", Err: errNoAccess{}})
	if m.activeModal != domain.ModalVolumeBrowse {
		t.Error("a browse failure must not silently close the modal")
	}
	if !strings.Contains(m.volumeBrowseNote, "denied") || !strings.Contains(m.statusNotification, "denied") {
		t.Errorf("failure must be explained: note=%q status=%q", m.volumeBrowseNote, m.statusNotification)
	}
}

type errNoAccess struct{}

func (errNoAccess) Error() string { return "permission denied" }

func TestVolumeBrowseHostModeSupportsViewEditCopy(t *testing.T) {
	m := NewModel()
	m.volumeBrowseName = "db-data"
	m.volumeBrowseMount = "/tmp/vol"
	m.volumeBrowseHelper = false
	m.volumeBrowseFiles = []domain.FileItem{{Name: "conf.yaml", Size: 12}}
	m.volumeBrowseSel = 0
	m.activeModal = domain.ModalVolumeBrowse

	if got := m.volumeBrowseHint(); !strings.Contains(got, "[ e ] Edit") || !strings.Contains(got, "[ c ] Copy") {
		t.Errorf("host mode must offer edit and copy: %q", got)
	}
	if cmd := m.handleVolumeBrowseKeys("v"); cmd == nil {
		t.Error("[v] must load the file for viewing")
	}
	if !m.volumeBrowseReturn {
		t.Error("viewing must remember to return to the browser")
	}
	if cmd := m.handleVolumeBrowseKeys("e"); cmd == nil || m.activeModal != domain.ModalEditFile {
		t.Errorf("[e] must open the editor, modal=%v", m.activeModal)
	}
	// Closing the editor returns to the listing instead of the section.
	m.returnToVolumeBrowse(domain.ModalEditFile)
	if m.activeModal != domain.ModalVolumeBrowse {
		t.Errorf("closing the editor must return to the browser, got %v", m.activeModal)
	}
	m.activeModal = domain.ModalVolumeBrowse
	if cmd := m.handleVolumeBrowseKeys("c"); cmd == nil {
		t.Error("[c] must copy the file out")
	}
	if cmd := m.handleVolumeBrowseKeys("d"); cmd == nil {
		t.Error("[d] must download the file to the home directory")
	}
	m.handleVolumeBrowseKeys("esc")
	if m.activeModal != domain.ModalNone {
		t.Errorf("esc must close the browser, got %v", m.activeModal)
	}
}

func TestOrphanModalCanBrowseVolume(t *testing.T) {
	m := NewModel()
	m.volumes = []domain.VolumeItem{{Name: "orphan-1", IsOrphan: true}, {Name: "used", IsOrphan: false}}
	m.openOrphanVolumesModal()
	if m.activeModal != domain.ModalOrphanVolumes {
		t.Fatalf("orphan modal did not open: %v", m.activeModal)
	}
	m.orphanSel = 0
	if cmd := m.handleModalKeys(runeKey("b")); cmd == nil {
		t.Fatal("[b] in the orphan modal must start a browse")
	}
	if m.activeModal != domain.ModalVolumeBrowse || m.volumeBrowseName != "orphan-1" {
		t.Errorf("orphan browse target = %q (modal %v)", m.volumeBrowseName, m.activeModal)
	}
}

// ---------------------------------------------------------------------------
// Task 6: mouse coverage for the new surfaces
// ---------------------------------------------------------------------------

func TestSidebarClickReachesDiagnosticsAndEvents(t *testing.T) {
	for _, tc := range []struct {
		row  int
		want domain.Section
	}{
		{2, domain.SectionContainers},
		{12, domain.SectionSystem},
		{14, domain.SectionDiagnostics},
		{16, domain.SectionEvents},
	} {
		m := NewModel()
		m.termWidth, m.termHeight = 120, 40
		m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, X: 1, Y: tc.row})
		if m.currentSection != tc.want {
			t.Errorf("clicking sidebar row %d => %v, want %v", tc.row, m.currentSection, tc.want)
		}
		if m.currentFocus != domain.FocusSidebar {
			t.Errorf("a sidebar click must focus the sidebar, got %v", m.currentFocus)
		}
	}
}

func TestDiagnosticsTabWheelScrollsSocketList(t *testing.T) {
	m := NewModel()
	m.termWidth, m.termHeight = 120, 40
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDiagnostics
	m.currentFocus = domain.FocusWorkspace
	m.containerDetail = domain.ContainerDetail{Connections: domain.ParseProcNetTCP(procNetTCPSample, "tcp")}
	m.netConnRows = 2

	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.netConnScroll == 0 {
		t.Error("the wheel must scroll the socket list")
	}
	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	if m.netConnScroll != 0 {
		t.Errorf("wheel up must scroll back, got %d", m.netConnScroll)
	}
}

func TestExistingMouseNavigationStillWorks(t *testing.T) {
	m := NewModel()
	m.termWidth, m.termHeight = 120, 40
	m.currentSection = domain.SectionImages
	m.images = []domain.ImageItem{{ID: "1", Tag: "a"}, {ID: "2", Tag: "b"}, {ID: "3", Tag: "c"}}
	m.tableView.SetDimensions(100, 30)
	layout := m.computeLayout()

	// The second image renders at a row derived from the real frame: the
	// tabbed Images section starts its data rows at terminal row 7. Clicking
	// the row that is actually drawn must land on index 1.
	row := 7 + 1
	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
		X: layout.SidebarWidth + 4, Y: row})
	if m.selectedIdx != 1 {
		t.Errorf("clicking the second image row => %d", m.selectedIdx)
	}
	if m.currentFocus != domain.FocusWorkspace {
		t.Errorf("a list click must focus the workspace, got %v", m.currentFocus)
	}

	// The file panes still respond: the left pane takes focus and selects a row.
	m.currentSection = domain.SectionContainers
	m.containers = []domain.ContainerItem{{ID: "abc", Name: "web"}}
	m.currentTab = domain.TabFiles
	m.localFiles = []domain.FileItem{{Name: ".."}, {Name: "a.txt"}, {Name: "b.txt"}}
	m.containerFiles = []domain.FileItem{{Name: ".."}, {Name: "etc", IsDir: true}}
	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
		X: layout.SidebarWidth + 4, Y: 9})
	if m.currentFocus != domain.FocusFilePaneLocal {
		t.Errorf("clicking the left pane must focus it, got %v", m.currentFocus)
	}
	if m.selectedLocalIdx != 1 {
		t.Errorf("clicking the second local row => %d", m.selectedLocalIdx)
	}
	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
		X: layout.SidebarWidth + 2 + (layout.WorkspaceWidth-4)/2 + 4, Y: 8})
	if m.currentFocus != domain.FocusFilePaneContainer {
		t.Errorf("clicking the right pane must focus it, got %v", m.currentFocus)
	}

	// Container tabs still respond on row 2.
	m.currentSection = domain.SectionContainers
	m.containers = []domain.ContainerItem{{ID: "abc", Name: "web"}}
	m.currentTab = domain.TabDetails
	m.currentFocus = domain.FocusWorkspace
	m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
		X: layout.SidebarWidth + 2 + len(m.styles.TabActive.Render("Details")) + 2, Y: 2})
	if m.currentTab != domain.TabLogs {
		t.Errorf("clicking the Logs tab => %v", m.currentTab)
	}
}

// ---------------------------------------------------------------------------
// Task 6/7: the recorded click rows must match what is actually drawn
// ---------------------------------------------------------------------------

func TestRecordedClickRowsMatchRenderedFrame(t *testing.T) {
	// System actions hub.
	sys := NewModel()
	sys.termWidth, sys.termHeight = 130, 40
	sys.currentSection = domain.SectionSystem
	sys.currentFocus = domain.FocusWorkspace
	viewLines(sys)
	sys.scrollSystemTo(sys.systemLineCount)
	lines := viewLines(sys)
	if len(sys.systemActionRows) == 0 {
		t.Fatal("no Actions hub rows were recorded for hit-testing")
	}
	for row, idx := range sys.systemActionRows {
		if row >= len(lines) {
			t.Fatalf("recorded row %d is outside the frame (%d lines)", row, len(lines))
		}
		if want := sys.systemActions[idx].Label; !strings.Contains(lines[row], want) {
			t.Errorf("System row %d should hold %q, got %q", row, want, strings.TrimSpace(lines[row]))
		}
	}

	// Diagnostics section hub.
	diag := NewModel()
	diag.termWidth, diag.termHeight = 130, 45
	diag.currentSection = domain.SectionDiagnostics
	diag.currentFocus = domain.FocusWorkspace
	dLines := viewLines(diag)
	if len(diag.diagnosticActionRows) == 0 {
		t.Fatal("no Diagnostics hub rows were recorded for hit-testing")
	}
	for row, idx := range diag.diagnosticActionRows {
		if row >= len(dLines) {
			t.Fatalf("recorded row %d is outside the frame (%d lines)", row, len(dLines))
		}
		if want := diag.diagnosticActions[idx].Label; !strings.Contains(dLines[row], want) {
			t.Errorf("Diagnostics row %d should hold %q, got %q", row, want, strings.TrimSpace(dLines[row]))
		}
	}

	// Container Diagnostics tab socket list.
	c := NewModel()
	c.termWidth, c.termHeight = 130, 40
	c.currentSection = domain.SectionContainers
	c.currentTab = domain.TabDiagnostics
	c.currentFocus = domain.FocusWorkspace
	c.containers = []domain.ContainerItem{{ID: "abc", Name: "web", State: "running"}}
	c.selectedContainerID = "abc"
	c.containerDetailID = "abc"
	c.containerDetail = domain.ContainerDetail{ID: "abc", Name: "web", Connections: domain.ParseProcNetTCP(procNetTCPSample, "tcp")}
	cLines := viewLines(c)
	if c.netConnDataTop <= 0 || c.netConnDataTop >= len(cLines) {
		t.Fatalf("socket data row %d is outside the frame (%d lines)", c.netConnDataTop, len(cLines))
	}
	if !strings.Contains(cLines[c.netConnDataTop], "LISTEN") {
		t.Errorf("row %d should hold the first socket, got %q", c.netConnDataTop, strings.TrimSpace(cLines[c.netConnDataTop]))
	}
}

const procNetTCPSample = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:4EA0 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 15347 1 0000000000000000 100 0 0 10 0
   1: 0100007F:1538 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 22119 1 0000000000000000 100 0 0 10 0
   2: 1100A8C0:C1B0 0F02A8C0:01BB 01 00000000:00000000 02:00000B54 00000000  1000        0 33871 2 0000000000000000 24 4 30 10 -1
   3: 0100007F:8B5A 0100007F:1F90 06 00000000:00000000 00:00000000 00000000     0        0 0 0 0000000000000000 0 0 0 10 0
`
