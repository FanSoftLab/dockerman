package ui

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"dockerman/internal/docker"
)

// logBufferCap is how many raw log lines a log buffer keeps; older lines are
// dropped from the head.
const logBufferCap = 5000

// sanitizeLogLine makes a raw log line safe to measure and draw: carriage
// returns are dropped, tabs become 4 spaces and other control characters and
// escape sequences (except colors) are removed. Without this, width
// math and the terminal disagree and wrapped rows drift.
func sanitizeLogLine(s string) string {
	if strings.IndexByte(s, 0x1b) >= 0 || strings.IndexByte(s, 0xc2) >= 0 {
		s = stripUnsafeEscapes(s)
	}
	clean := true
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 && c != 0x1b || c == 0x7f {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == 0x1b:
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			// drop
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// projectLogLine returns the line as shown, whether it is muted context, and
// whether it is shown at all.
func projectLogLine(line, level string, dimNonMatch, jsonMode bool, re *regexp.Regexp) (string, bool, bool) {
	if !docker.LogLineMatchesFilter(line, level, re) {
		if !dimNonMatch {
			return "", false, false
		}
		return line, true, true
	}
	if jsonMode {
		line = docker.PrettyJSONLine(line)
	}
	return line, false, true
}

// appendLogLines adds freshly received lines: they are sanitized, appended to
// the capped raw buffer and projected on their own, so a new chunk costs
// O(chunk) instead of re-filtering the whole buffer.
func (m *Model) appendLogLines(lines []string) {
	if len(lines) == 0 {
		return
	}
	reArg := docker.CompileLogRegex(m.logFilter.Regex)
	for _, raw := range lines {
		line := sanitizeLogLine(raw)
		m.logLines = append(m.logLines, line)
		m.logReceived++
		shown, dim, ok := projectLogLine(line, m.logFilter.Level, m.logFilter.DimNonMatch, m.logFilter.JSONMode, reArg)
		if !ok {
			continue
		}
		m.logView = append(m.logView, shown)
		m.logViewDim = append(m.logViewDim, dim)
		m.logViewNum = append(m.logViewNum, m.logReceived)
		if m.logSearchQuery != "" && strings.Contains(strings.ToLower(shown), m.logSearchQuery) {
			m.logSearchMatches = append(m.logSearchMatches, len(m.logView)-1)
		}
	}
	m.trimLogBuffer()
	m.logFilter.RatePerSec = docker.ComputeLogRate(m.logLines)
}

// trimLogBuffer drops the oldest lines past logBufferCap from the raw buffer
// and the projection, shifting the cursor, scroll position and search hits.
func (m *Model) trimLogBuffer() {
	if over := len(m.logLines) - logBufferCap; over > 0 {
		m.logLines = append(m.logLines[:0:0], m.logLines[over:]...)
		m.logTruncatedLines += int64(over)
	}
	firstKept := m.logTruncatedLines + 1 // stream number of the oldest kept line
	drop := sort.Search(len(m.logViewNum), func(i int) bool { return m.logViewNum[i] >= firstKept })
	if drop == 0 {
		return
	}
	m.logView = append(m.logView[:0:0], m.logView[drop:]...)
	m.logViewDim = append(m.logViewDim[:0:0], m.logViewDim[drop:]...)
	m.logViewNum = append(m.logViewNum[:0:0], m.logViewNum[drop:]...)
	m.logPane.top -= drop
	m.logPane.cursor -= drop
	m.logPane.clamp(len(m.logView))
	if len(m.logSearchMatches) > 0 {
		kept := m.logSearchMatches[:0]
		for _, idx := range m.logSearchMatches {
			if idx >= drop {
				kept = append(kept, idx-drop)
			}
		}
		m.logSearchMatches = kept
		if m.logSearchIdx >= len(kept) {
			m.logSearchIdx = 0
		}
	}
}

// refreshLogView rebuilds the whole projection. It runs only when the filter
// itself changes; streaming uses appendLogLines.
func (m *Model) refreshLogView() {
	reArg := docker.CompileLogRegex(m.logFilter.Regex)
	m.logView = m.logView[:0]
	m.logViewDim = m.logViewDim[:0]
	m.logViewNum = m.logViewNum[:0]
	if m.logReceived < int64(len(m.logLines)) {
		m.logReceived = int64(len(m.logLines))
	}
	base := m.logReceived - int64(len(m.logLines))
	for i, line := range m.logLines {
		shown, dim, ok := projectLogLine(line, m.logFilter.Level, m.logFilter.DimNonMatch, m.logFilter.JSONMode, reArg)
		if !ok {
			continue
		}
		m.logView = append(m.logView, shown)
		m.logViewDim = append(m.logViewDim, dim)
		m.logViewNum = append(m.logViewNum, base+int64(i)+1)
	}
	m.logFilter.RatePerSec = docker.ComputeLogRate(m.logLines)
	m.logPane.clamp(len(m.logView))
	m.recomputeLogSearch()
	m.markDirty()
}

// resetLogBuffer empties the buffer for a new stream.
func (m *Model) resetLogBuffer() {
	m.logLines = nil
	m.logView, m.logViewDim, m.logViewNum = nil, nil, nil
	m.logReceived = 0
	m.logTruncatedLines = 0
	m.logSearchMatches = nil
	m.logSearchIdx = 0
	m.logPane = logPane{follow: m.logPane.follow}
}

// setLogLines replaces the buffer with a complete set of lines (one-shot
// loads such as the all-containers view).
func (m *Model) setLogLines(lines []string) {
	m.resetLogBuffer()
	m.appendLogLines(lines)
}

// logPaneSrc describes the container log projection for the pane.
func (m *Model) logPaneSrc() logPaneSource {
	gw := 5
	if n := len(m.logViewNum); n > 0 {
		if d := len(strconv.FormatInt(m.logViewNum[n-1], 10)); d > gw {
			gw = d
		}
	}
	cur := -1
	if m.logSearchQuery != "" && len(m.logSearchMatches) > 0 && m.logSearchIdx < len(m.logSearchMatches) {
		cur = m.logSearchMatches[m.logSearchIdx]
	}
	return logPaneSource{
		rows:    &m.logRows,
		n:       len(m.logView),
		line:    func(i int) string { return m.logView[i] },
		gutter:  func(i int) string { return strconv.FormatInt(m.logViewNum[i], 10) },
		gutterW: gw,
		dim:     func(i int) bool { return i < len(m.logViewDim) && m.logViewDim[i] },
		hit: func(i int) int {
			if i == cur {
				return 2
			}
			if m.logSearchQuery != "" && containsSorted(m.logSearchMatches, i) {
				return 1
			}
			return 0
		},
	}
}

// containsSorted reports whether sorted xs holds x.
func containsSorted(xs []int, x int) bool {
	i := sort.SearchInts(xs, x)
	return i < len(xs) && xs[i] == x
}

// logPaneSize is the size of the container log pane: the workspace content
// minus the tab bar (2 rows) and the status line.
func (m *Model) logPaneSize() (width, height int) {
	width = m.computeLayout().WorkspaceWidth
	height = m.workspaceContentRows() - 3
	if height < 3 {
		height = 3
	}
	return width, height
}

// gotoLogLine moves the cursor to stream line number n (as shown in the
// gutter), or the nearest kept line after it.
func (m *Model) gotoLogLine(n int) {
	if len(m.logViewNum) == 0 {
		return
	}
	i := sort.Search(len(m.logViewNum), func(i int) bool { return m.logViewNum[i] >= int64(n) })
	if i >= len(m.logViewNum) {
		i = len(m.logViewNum) - 1
	}
	m.logPane.follow = false
	m.logPane.cursor = i
	m.centerLogCursor()
}

// centerLogCursor scrolls so the cursor line sits mid-pane (for jumps).
func (m *Model) centerLogCursor() {
	_, h := m.logPaneSize()
	m.logPane.top = m.logPane.cursor - h/2
	m.logPane.clamp(len(m.logView))
	m.markDirty()
}

// recomputeLogSearch rebuilds the search hits over the projection.
func (m *Model) recomputeLogSearch() {
	m.logSearchMatches = nil
	if m.logSearchQuery == "" {
		return
	}
	for i, line := range m.logView {
		if strings.Contains(strings.ToLower(line), m.logSearchQuery) {
			m.logSearchMatches = append(m.logSearchMatches, i)
		}
	}
	if m.logSearchIdx >= len(m.logSearchMatches) {
		m.logSearchIdx = 0
	}
}

// runLogSearch commits the typed query and jumps to the first hit at or
// after the cursor.
func (m *Model) runLogSearch() {
	m.logSearchQuery = strings.ToLower(m.logSearchInput)
	m.logSearchIdx = 0
	m.recomputeLogSearch()
	if len(m.logSearchMatches) > 0 {
		m.logSearchIdx = sort.SearchInts(m.logSearchMatches, m.logPane.cursor) % len(m.logSearchMatches)
		m.logPane.cursor = m.logSearchMatches[m.logSearchIdx]
		m.logPane.follow = false
		m.centerLogCursor()
		return
	}
	if m.logSearchQuery != "" {
		m.notifyWarn(fmt.Sprintf("No matches for %q in the log buffer. Try a different search term.", m.logSearchQuery))
	}
}

// nextLogSearch moves to the next (dir=+1) or previous (dir=-1) hit.
func (m *Model) nextLogSearch(dir int) {
	if len(m.logSearchMatches) == 0 {
		return
	}
	m.logSearchIdx = (m.logSearchIdx + dir + len(m.logSearchMatches)) % len(m.logSearchMatches)
	m.logPane.cursor = m.logSearchMatches[m.logSearchIdx]
	m.logPane.follow = false
	m.centerLogCursor()
}

// logStatusLine renders the line under the log pane.
func (m *Model) logStatusLine() string {
	if m.logGotoMode {
		return m.styles.AccentText.Render("Go to line: "+m.logGotoInput) + m.styles.MutedText.Render("_  Enter go · Esc cancel")
	}
	if m.logSearchMode {
		return m.styles.AccentText.Render("Search: "+m.logSearchInput) + m.styles.MutedText.Render("_  Enter find · Esc cancel")
	}
	mode := m.styles.StatusRunning.Render("● following")
	if m.logFilter.Paused {
		mode = m.styles.StatusWarning.Render("❚❚ paused")
	} else if !m.logPane.follow {
		mode = m.styles.MutedText.Render("○ scroll") + m.styles.MutedText.Render(" (End to follow)")
	}
	pos := ""
	if n := len(m.logView); n > 0 {
		pos = fmt.Sprintf("line %d/%d", m.logPane.cursor+1, n)
	}
	parts := []string{mode, pos}
	if m.logTruncatedLines > 0 {
		parts = append(parts, fmt.Sprintf("last %d of %d", len(m.logLines), m.logReceived))
	}
	if m.logFilter.RatePerSec > 0 {
		parts = append(parts, fmt.Sprintf("%.1f/s", m.logFilter.RatePerSec))
	}
	if m.logSearchQuery != "" {
		cur := 0
		if len(m.logSearchMatches) > 0 {
			cur = m.logSearchIdx + 1
		}
		parts = append(parts, fmt.Sprintf("/%s %d/%d (n/N)", m.logSearchQuery, cur, len(m.logSearchMatches)))
	}
	return strings.Join(parts, m.styles.MutedText.Render("  ·  ")) + m.styles.MutedText.Render(m.logFilterSummary())
}

// renderContainerLogs renders the log pane and its status line.
func (m *Model) renderContainerLogs() string {
	w, h := m.logPaneSize()
	if len(m.logView) == 0 {
		msg := "Waiting for log output…"
		if len(m.logLines) > 0 {
			msg = "No lines match the filter. Press F to change it."
		}
		return lipgloss.JoinVertical(lipgloss.Left,
			lipgloss.NewStyle().Height(h).Render(m.styles.MutedText.Render(msg)), m.logStatusLine())
	}
	return lipgloss.JoinVertical(lipgloss.Left, m.logPane.view(m.styles, m.logPaneSrc(), w, h), m.logStatusLine())
}
