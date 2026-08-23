package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// TestLogStreamInitialLoadPaintsThroughDebounce verifies the full log-stream
// message path: the initial burst is buffered silently, the debounce tick
// (logRenderTickMsg) paints it once, and the viewport ends up non-empty.
// Regression: commit 08727c7 added the debounce tick but left it unrouted in
// Update's message dispatcher, so it never reached handleLogMessages and the
// initial load never painted — logs stayed blank.
func TestLogStreamInitialLoadPaintsThroughDebounce(t *testing.T) {
	m := NewModel()
	m.termWidth, m.termHeight = 120, 40
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabLogs
	m.logFollow = true

	ch := make(chan docker.LogChunkMsg, 8)
	defer close(ch)

	// LogStreamStartedMsg begins the stream and arms the initial-load flag.
	m.handleLogMessages(docker.LogStreamStartedMsg{ContainerID: "c1", Name: "box", Ch: ch, Gen: 1})
	if !m.logInitialLoad {
		t.Fatal("stream start must enter initial-load state")
	}

	// Initial chunks accumulate silently (no per-chunk paint) and keep the
	// initial-load flag set until the debounce tick fires.
	m.handleLogMessages(docker.LogChunkMsg{ContainerID: "c1", Gen: 1, Lines: []string{"line-one", "line-two"}})
	if !m.logInitialLoad {
		t.Fatal("chunks during initial load must keep the flag set until the tick")
	}
	if len(m.logLines) != 2 {
		t.Fatalf("chunks must accumulate, got %d lines", len(m.logLines))
	}

	// The debounce tick paints the buffer. Before the routing fix this case
	// was dead code because Update never delivered logRenderTickMsg.
	m.handleLogMessages(logRenderTickMsg{gen: 1})
	if m.logInitialLoad {
		t.Error("debounce tick must finish the initial load")
	}

	m.View() // exercise the render path so it cannot panic
	content := m.logsViewport.View()
	if !strings.Contains(content, "line-one") || !strings.Contains(content, "line-two") {
		t.Errorf("logs must be visible after the debounce paint, got:\n%s", content)
	}
}

// TestLogChunkWrongGenIgnored ensures a stale stream's chunks cannot corrupt
// the active buffer.
func TestLogChunkWrongGenIgnored(t *testing.T) {
	m := NewModel()
	m.termWidth, m.termHeight = 120, 40
	ch := make(chan docker.LogChunkMsg, 8)
	defer close(ch)
	m.handleLogMessages(docker.LogStreamStartedMsg{Ch: ch, Gen: 5})
	m.handleLogMessages(docker.LogChunkMsg{Gen: 4, Lines: []string{"stale"}})
	if len(m.logLines) != 0 {
		t.Errorf("stale-gen chunks must be ignored, got %d lines", len(m.logLines))
	}
}

// TestImageVolumeClickTracksRenderedRows verifies that clicking the row drawn
// for image/volume N actually selects N — the tabbed sections start their
// data rows two terminal rows lower than the (broken) hard-coded constant used
// to assume, which shifted every click by two.
func TestImageVolumeClickTracksRenderedRows(t *testing.T) {
	for _, sec := range []domain.Section{domain.SectionImages, domain.SectionVolumes, domain.SectionCompose} {
		m := NewModel()
		m.termWidth, m.termHeight = 120, 40
		m.currentSection = sec
		m.currentTab = domain.TabDetails
		var want int
		switch sec {
		case domain.SectionImages:
			for i := 0; i < 8; i++ {
				m.images = append(m.images, domain.ImageItem{ID: "id", Tag: "img" + string(rune('A'+i))})
			}
		case domain.SectionVolumes:
			for i := 0; i < 8; i++ {
				m.volumes = append(m.volumes, domain.VolumeItem{Name: "vol" + string(rune('A'+i))})
			}
		case domain.SectionCompose:
			for i := 0; i < 8; i++ {
				m.compose = append(m.compose, domain.ComposeStackItem{Name: "stk" + string(rune('A'+i))})
			}
		}

		// Click the actually-rendered row of the 3rd entry (tag/name volC / imgC / stkC).
		label := map[domain.Section]string{
			domain.SectionImages:  "imgC",
			domain.SectionVolumes: "volC",
			domain.SectionCompose: "stkC",
		}[sec]
		want = int("C"[0] - 'A') // 2

		lines := strings.Split(m.View(), "\n")
		row := -1
		for i, l := range lines {
			if i < 3 {
				continue
			}
			if strings.Contains(l, label) {
				row = i
				break
			}
		}
		if row < 0 {
			t.Fatalf("%s: %s not found in rendered frame", sec, label)
		}
		layout := m.computeLayout()
		m.handleMouseMsg(tea.MouseMsg{Button: tea.MouseButtonLeft, Action: tea.MouseActionPress,
			X: layout.SidebarWidth + 4, Y: row})
		if m.selectedIdx != want {
			t.Errorf("%s: clicking rendered row of %s (row %d) selected idx %d, want %d",
				sec, label, row, m.selectedIdx, want)
		}
	}
}

// TestSystemUpDownSelectsAction confirms that in the System section up/down
// (and j/k) move the Actions-hub selection rather than scrolling the page,
// so an action can actually be chosen; PgDn/Home still scroll.
func TestSystemUpDownSelectsAction(t *testing.T) {
	m := NewModel()
	m.termWidth, m.termHeight = 120, 40
	m.currentSection = domain.SectionSystem
	m.currentFocus = domain.FocusWorkspace

	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.selectedIdx != 1 {
		t.Errorf("down must move hub selection to 1, got %d", m.selectedIdx)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.selectedIdx != 0 {
		t.Errorf("up must move hub selection back to 0, got %d", m.selectedIdx)
	}

	// Render once so the scroll budget is measured, then PgDn must move it.
	m.View()
	beforeScroll := m.systemScroll
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.systemScroll == beforeScroll {
		t.Error("PgDn must still scroll the System page")
	}
}

// TestFooterCollapsesMultiLineStatus verifies the cleanup-output regression:
// an action result whose message embeds raw multi-line CLI output (the
// build-cache table with a Total line) must render as a single footer line,
// never as extra styled rows below the frame.
func TestFooterCollapsesMultiLineStatus(t *testing.T) {
	m := NewModel()
	m.termWidth, m.termHeight = 120, 40
	// Events has no sort state, so the footer prefix (and thus the status
	// truncation point) is deterministic regardless of restored prefs.
	m.currentSection = domain.SectionEvents

	pruneOutput := "ID\tRECLAIMABLE\tSIZE\tLAST ACCESSED\np7yfp76*\ttrue\t1.135MB\t2 minutes ago\nTotal:\t1.074GB"
	msg := docker.ActionResultMsg{Message: "Buildx source cache pruned (git, local context preserved; exec.cachemount kept)\n" + pruneOutput}
	if stop, _ := m.handleCoreMessages(msg); stop {
		t.Fatal("ActionResultMsg must not short-circuit")
	}

	footer := m.renderFooter()
	if strings.Contains(footer, "\n") && !strings.Contains(footer, "ALERT:") {
		t.Errorf("footer must stay one line without a banner, got %d lines", strings.Count(footer, "\n")+1)
	}
	if lipgloss.Height(footer) != 1 {
		t.Errorf("footer height = %d, want 1", lipgloss.Height(footer))
	}
	if !strings.Contains(footer, "pruned") || strings.Contains(footer, "RECLAIMABLE") {
		t.Errorf("footer must carry the summary and drop the raw table, got: %q", footer)
	}
}

// singleLineStatus unit coverage.
func TestSingleLineStatusNormalizes(t *testing.T) {
	got := singleLineStatus("a\tb\nc\r\nd   e")
	if got != "a b c d e" {
		t.Errorf("singleLineStatus = %q", got)
	}
}
