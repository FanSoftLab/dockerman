// nav_fallthrough_test.go — guards against navigation keys falling through a
// pane's own handler into the global list navigation, where the same keys
// moved the entity list instead of the pane (the Logs tab switched the active
// container; Top switched containers on PgDn; System/Diagnostics/Compose
// moved a hidden cursor).
package ui

import (
	"fmt"
	"strconv"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// TestLogsTabNavKeysDoNotSwitchContainer pins the main fix: on the Logs tab
// the scroll keys move the log cursor / viewport and never the container
// selection. [d] must still open the save-log modal afterwards.
func TestLogsTabNavKeysDoNotSwitchContainer(t *testing.T) {
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabLogs
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 120, 40

	m.containers = []domain.ContainerItem{
		{ID: "c1", Name: "web", State: "running"},
		{ID: "c2", Name: "api", State: "running"},
		{ID: "c3", Name: "db", State: "running"},
	}
	m.selectedIdx = 0
	m.selectedContainerID = "c1"

	for i := 0; i < 80; i++ {
		m.logLines = append(m.logLines, fmt.Sprintf("2026-01-01T00:%02d:00Z INFO line %d", i%60, i))
	}
	m.refreshLogView()
	m.logsViewport.Width = 100
	m.logsViewport.Height = 10
	m.setLogsContent()
	if len(m.logView) < 20 {
		t.Fatalf("expected a long log view, got %d lines", len(m.logView))
	}
	assertSameContainer := func(stage string) {
		t.Helper()
		if m.selectedIdx != 0 {
			t.Errorf("[%s] selectedIdx = %d, want 0", stage, m.selectedIdx)
		}
		if m.selectedContainerID != "c1" {
			t.Errorf("[%s] selectedContainerID = %q, want c1", stage, m.selectedContainerID)
		}
	}

	// The realistic state: following the stream, then the user presses an
	// arrow to scroll back. Arrow keys must scroll the log (and drop follow),
	// never move the container selection.
	m.logFollow = true
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.logCursorLine != 1 {
		t.Errorf("[down] logCursorLine = %d, want 1", m.logCursorLine)
	}
	if m.logFollow {
		t.Error("[down] must leave follow mode when scrolling back")
	}
	assertSameContainer("down")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.logCursorLine != 0 {
		t.Errorf("[up] logCursorLine = %d, want 0", m.logCursorLine)
	}
	assertSameContainer("up")

	// j also moves the log cursor.
	_, _ = m.Update(runeKey("j"))
	if m.logCursorLine != 1 {
		t.Errorf("[j] logCursorLine = %d, want 1", m.logCursorLine)
	}
	assertSameContainer("j")
	_, _ = m.Update(runeKey("k"))
	if m.logCursorLine != 0 {
		t.Errorf("[k] logCursorLine = %d, want 0", m.logCursorLine)
	}
	assertSameContainer("k")

	// pgdown/ctrl+d scroll the viewport.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.logsViewport.YOffset == 0 {
		t.Error("[pgdown] must scroll the log viewport")
	}
	assertSameContainer("pgdown")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.logsViewport.YOffset == 0 {
		t.Error("[ctrl+d] must scroll the log viewport")
	}
	assertSameContainer("ctrl+d")

	// G = End: cursor to the last line, viewport to the bottom.
	_, _ = m.Update(runeKey("G"))
	if m.logCursorLine != len(m.logView)-1 {
		t.Errorf("[G] logCursorLine = %d, want %d", m.logCursorLine, len(m.logView)-1)
	}
	assertSameContainer("G")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.logCursorLine != 0 {
		t.Errorf("[Home] logCursorLine = %d, want 0", m.logCursorLine)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if m.logCursorLine != len(m.logView)-1 {
		t.Errorf("[End] logCursorLine = %d, want %d", m.logCursorLine, len(m.logView)-1)
	}
	assertSameContainer("G/Home/End")

	// Regression: [d] on Logs still opens the save-log modal.
	_, _ = m.Update(runeKey("d"))
	if m.activeModal != domain.ModalSaveLog {
		t.Errorf("[d] on Logs opened %v, want ModalSaveLog", m.activeModal)
	}
}

// TestTopTabPagingDoesNotSwitchContainer pins the Top-tab routing: paging and
// jump keys move the process cursor (selectedProcIdx), never the container
// list behind the tab.
func TestTopTabPagingDoesNotSwitchContainer(t *testing.T) {
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabTop
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 120, 40

	m.containers = []domain.ContainerItem{
		{ID: "c1", Name: "web", State: "running"},
		{ID: "c2", Name: "api", State: "running"},
		{ID: "c3", Name: "db", State: "running"},
	}
	m.selectedIdx = 0
	m.selectedContainerID = "c1"
	m.activeProcesses = make([]domain.ProcessItem, 30)
	for i := range m.activeProcesses {
		m.activeProcesses[i] = domain.ProcessItem{PID: strconv.Itoa(i + 1), Command: "proc"}
	}
	m.selectedProcIdx = 10

	assertSameContainer := func(stage string) {
		t.Helper()
		if m.selectedIdx != 0 || m.selectedContainerID != "c1" {
			t.Fatalf("[%s] switched container: idx=%d id=%q", stage, m.selectedIdx, m.selectedContainerID)
		}
	}

	// PgDn pages the process list (page = termHeight/3 = 13).
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.selectedProcIdx != 23 {
		t.Errorf("PgDn from 10 should select process 23, got %d", m.selectedProcIdx)
	}
	assertSameContainer("pgdown")

	// G jumps to the last process, g back to the first.
	_, _ = m.Update(runeKey("G"))
	if m.selectedProcIdx != 29 {
		t.Errorf("G must jump to the last process, got %d", m.selectedProcIdx)
	}
	assertSameContainer("G")
	_, _ = m.Update(runeKey("g"))
	if m.selectedProcIdx != 0 {
		t.Errorf("g must jump to the first process, got %d", m.selectedProcIdx)
	}

	// ctrl+d pages by half a screen (termHeight/6 = 6).
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.selectedProcIdx != 6 {
		t.Errorf("ctrl+d from 0 should select process 6, got %d", m.selectedProcIdx)
	}
	assertSameContainer("ctrl+d")

	// End/Home jump the process cursor.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if m.selectedProcIdx != 29 {
		t.Errorf("End must select the last process, got %d", m.selectedProcIdx)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.selectedProcIdx != 0 {
		t.Errorf("Home must select process 0, got %d", m.selectedProcIdx)
	}
	assertSameContainer("end/home")
}

// TestNetConnJumpKeysClaimedLocally pins the container Diagnostics tab: the
// socket list claims g/G/ctrl+u/ctrl+d itself, so they can never switch the
// selected container through the global list navigation.
func TestNetConnJumpKeysClaimedLocally(t *testing.T) {
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDiagnostics
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 140, 45

	m.containers = []domain.ContainerItem{{ID: "abc123456789", Name: "web", State: "running"}}
	m.selectedIdx = 0
	m.selectedContainerID = "abc123456789"
	m.containerDetail = domain.ContainerDetail{
		ID:          "abc123456789",
		Connections: domain.ParseProcNetTCP(procNetTCPSample, "tcp"),
	}
	// Duplicate the sample rows so a page (netConnRows=5) fits inside.
	m.containerDetail.Connections = append(m.containerDetail.Connections, m.containerDetail.Connections...)
	total := len(m.netConnFiltered())
	if total < 5 {
		t.Fatalf("expected several socket rows, got %d", total)
	}
	m.netConnRows = 5
	m.netConnSel = 0

	assertSameContainer := func(stage string) {
		t.Helper()
		if m.selectedIdx != 0 || m.selectedContainerID != "abc123456789" {
			t.Fatalf("[%s] switched container: idx=%d id=%q", stage, m.selectedIdx, m.selectedContainerID)
		}
	}

	_, _ = m.Update(runeKey("G"))
	if m.netConnSel != total-1 {
		t.Errorf("[G] netConnSel = %d, want %d", m.netConnSel, total-1)
	}
	assertSameContainer("G")
	_, _ = m.Update(runeKey("g"))
	if m.netConnSel != 0 {
		t.Errorf("[g] netConnSel = %d, want 0", m.netConnSel)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.netConnSel != 5 {
		t.Errorf("[ctrl+d] netConnSel = %d, want 5", m.netConnSel)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.netConnSel != 0 {
		t.Errorf("[ctrl+u] netConnSel = %d, want 0", m.netConnSel)
	}
	assertSameContainer("ctrl+u")
}

// TestSystemAndDiagnosticsJumpKeysScroll pins the jump routing for the two
// scrollable workspaces and the Hub regression: System scrolls, Diagnostics
// non-Hub scrolls without moving the hidden hub cursor, and on the Hub tab
// [G] still jumps the action list.
func TestSystemAndDiagnosticsJumpKeysScroll(t *testing.T) {
	// System: g/G/ctrl+d scroll the workspace (the section list is empty, so
	// these keys used to be dead).
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	m.currentSection = domain.SectionSystem
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 120, 24
	m.renderSystemSection()
	total := m.systemLineCount
	rows := m.systemVisibleRows
	if total <= rows {
		t.Fatalf("expected the System body (%d lines) to overflow %d rows", total, rows)
	}
	_, _ = m.Update(runeKey("G"))
	if want := total - rows; m.systemScroll != want {
		t.Errorf("[G] systemScroll = %d, want %d", m.systemScroll, want)
	}
	_, _ = m.Update(runeKey("g"))
	if m.systemScroll != 0 {
		t.Errorf("[g] systemScroll = %d, want 0", m.systemScroll)
	}
	half := m.termHeight / 6
	if half < 3 {
		half = 3
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.systemScroll != half {
		t.Errorf("[ctrl+d] systemScroll = %d, want %d", m.systemScroll, half)
	}

	// Diagnostics non-Hub: G/ctrl+d scroll the body window and must not move
	// the hidden Actions-hub cursor. The plain [g] key is claimed by the
	// report action ([r]/[g] Report) before the global switch, so only
	// G/ctrl+u/ctrl+d land in the scroll routing here.
	d := newTestModel()
	d.dockerService = &docker.DockerService{}
	d.currentSection = domain.SectionDiagnostics
	d.diagnosticTab = domain.DiagTabAlerts
	d.currentFocus = domain.FocusWorkspace
	d.termWidth, d.termHeight = 120, 24
	d.diagnosticLineCount = 120
	d.diagnosticVisibleRows = 10
	d.diagnosticScroll = 0

	_, _ = d.Update(runeKey("G"))
	if d.diagnosticScroll != 110 {
		t.Errorf("[G] diagnosticScroll = %d, want 110", d.diagnosticScroll)
	}
	_, _ = d.Update(runeKey("g"))
	if d.diagnosticScroll != 110 {
		t.Errorf("[g] on Diagnostics belongs to the report action and must not scroll, got %d", d.diagnosticScroll)
	}
	_, _ = d.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if d.diagnosticScroll != 110 {
		t.Errorf("[ctrl+d] at the bottom must stay clamped at 110, got %d", d.diagnosticScroll)
	}
	_, _ = d.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if d.diagnosticScroll != 105 {
		t.Errorf("[ctrl+u] diagnosticScroll = %d, want 105", d.diagnosticScroll)
	}
	if d.selectedIdx != 0 {
		t.Errorf("Diagnostics body keys moved the hub cursor: %d", d.selectedIdx)
	}

	// Hub: G still jumps the real actions list.
	h := newTestModel()
	h.dockerService = &docker.DockerService{}
	h.currentSection = domain.SectionDiagnostics
	h.diagnosticTab = domain.DiagTabHub
	h.currentFocus = domain.FocusWorkspace
	h.diagnosticActions = h.diagnosticActionsList()
	if len(h.diagnosticActions) < 2 {
		t.Fatalf("expected a populated hub list, got %d actions", len(h.diagnosticActions))
	}
	_, _ = h.Update(runeKey("G"))
	if h.selectedIdx != len(h.diagnosticActions)-1 {
		t.Errorf("Hub [G] must jump the action list to %d, got %d", len(h.diagnosticActions)-1, h.selectedIdx)
	}
}

// TestComposeJumpKeysRespectSubListFocus pins the Compose routing: with the
// lower (Services) list focused, g/G move the service sub-selection instead of
// always moving the stack table.
func TestComposeJumpKeysRespectSubListFocus(t *testing.T) {
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	m.currentSection = domain.SectionCompose
	m.composeTab = domain.ComposeTabServices
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 120, 40
	m.compose = []domain.ComposeStackItem{
		{Name: "stack1", Services: []domain.ComposeService{{Name: "web"}, {Name: "db"}, {Name: "cache"}}},
		{Name: "stack2", Services: []domain.ComposeService{{Name: "other"}}},
	}
	m.selectedIdx = 0
	m.composeServiceSel = 0
	m.composeSubListFocus = true

	_, _ = m.Update(runeKey("G"))
	if m.composeServiceSel != 2 {
		t.Errorf("[G] composeServiceSel = %d, want 2 (last service)", m.composeServiceSel)
	}
	if m.selectedIdx != 0 {
		t.Errorf("[G] moved the stack cursor to %d, want 0", m.selectedIdx)
	}
	_, _ = m.Update(runeKey("g"))
	if m.composeServiceSel != 0 {
		t.Errorf("[g] composeServiceSel = %d, want 0", m.composeServiceSel)
	}

	// With the focus on the stack table, G still moves the stack selection.
	m.composeSubListFocus = false
	m.selectedIdx = 0
	_, _ = m.Update(runeKey("G"))
	if m.selectedIdx != 1 {
		t.Errorf("[G] with stack focus should select stack 2, got %d", m.selectedIdx)
	}
	if m.composeServiceSel != 0 {
		t.Errorf("[G] on the stack table must not move the service selection, got %d", m.composeServiceSel)
	}
}
