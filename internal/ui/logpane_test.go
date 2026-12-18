package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func testPaneSrc(lines []string) logPaneSource {
	return logPaneSource{
		n:       len(lines),
		line:    func(i int) string { return lines[i] },
		gutter:  func(i int) string { return fmt.Sprint(i + 1) },
		gutterW: 5,
	}
}

func paneLines(n int) []string {
	var lines []string
	for i := 0; i < n; i++ {
		l := fmt.Sprintf("line %d", i)
		if i%7 == 0 { // some lines wrap onto several rows
			l += " " + strings.Repeat("word ", 40)
		}
		lines = append(lines, l)
	}
	return lines
}

// cursorOnScreen reports whether the rendered pane shows the cursor's line
// number in its gutter.
func cursorOnScreen(view string, cursor int) bool {
	want := fmt.Sprintf("%5d│", cursor+1)
	return strings.Contains(view, want)
}

func TestLogPaneViewSize(t *testing.T) {
	src := testPaneSrc(paneLines(500))
	p := logPane{follow: true}
	view := p.view(DefaultStyles(), src, 80, 20)
	rows := strings.Split(view, "\n")
	if len(rows) != 20 {
		t.Fatalf("pane has %d rows, want 20", len(rows))
	}
	for i, r := range rows {
		if w := lipgloss.Width(r); w != 80 {
			t.Fatalf("row %d is %d wide, want 80", i, w)
		}
	}
}

func TestLogPaneFollowShowsLastLine(t *testing.T) {
	lines := paneLines(500)
	p := logPane{follow: true}
	view := p.view(DefaultStyles(), testPaneSrc(lines), 80, 20)
	if p.cursor != 499 || !cursorOnScreen(view, 499) {
		t.Errorf("following must show the last line, cursor=%d", p.cursor)
	}
	// New lines keep the pane at the bottom.
	lines = append(lines, "fresh line")
	view = p.view(DefaultStyles(), testPaneSrc(lines), 80, 20)
	if !strings.Contains(view, "fresh line") {
		t.Error("a new line must appear while following")
	}
}

// TestLogPaneCursorAlwaysVisible drives every navigation key many times and
// checks after each one that the cursor line is on screen. Before the
// rewrite the cursor and the viewport moved independently, so the cursor
// often left the screen.
func TestLogPaneCursorAlwaysVisible(t *testing.T) {
	src := testPaneSrc(paneLines(400))
	p := logPane{follow: true}
	styles := DefaultStyles()
	p.view(styles, src, 80, 20)
	keys := []string{"up", "pgup", "up", "ctrl+u", "pgup", "home", "down", "pgdown", "pgdown", "ctrl+d", "j", "k", "end", "pgup"}
	for round := 0; round < 3; round++ {
		for _, k := range keys {
			p.handleNavKey(k, src.n, 20)
			view := p.view(styles, src, 80, 20)
			if !cursorOnScreen(view, p.cursor) {
				t.Fatalf("after %q the cursor line %d is off screen (top %d)", k, p.cursor, p.top)
			}
		}
	}
}

func TestLogPaneScrollKeepsCursorAndResumesFollow(t *testing.T) {
	src := testPaneSrc(paneLines(300))
	p := logPane{follow: true}
	styles := DefaultStyles()
	p.view(styles, src, 80, 20)
	for i := 0; i < 10; i++ {
		p.scroll(-3, src, 78, 20)
	}
	if p.follow {
		t.Fatal("wheel up must stop following")
	}
	view := p.view(styles, src, 80, 20)
	if !cursorOnScreen(view, p.cursor) {
		t.Fatalf("wheel up must drag the cursor along (cursor %d, top %d)", p.cursor, p.top)
	}
	for i := 0; i < 200 && !p.follow; i++ {
		p.scroll(3, src, 78, 20)
	}
	if !p.follow {
		t.Error("wheel down to the end must resume following")
	}
}

func TestSanitizeLogLine(t *testing.T) {
	got := sanitizeLogLine("a\tb\rc\x00d\x1b[31mred\x1b[0m")
	if got != "a    bcd\x1b[31mred\x1b[0m" {
		t.Errorf("sanitize = %q", got)
	}
}

// TestAppendLogLinesKeepsNumbersAfterTrim checks the capped buffer: line
// numbers keep counting after the head is dropped, and the cursor stays on
// the same line.
func TestAppendLogLinesKeepsNumbersAfterTrim(t *testing.T) {
	m := newTestModel()
	var lines []string
	for i := 1; i <= logBufferCap; i++ {
		lines = append(lines, fmt.Sprintf("l%d", i))
	}
	m.appendLogLines(lines)
	m.logPane.follow = false
	m.logPane.cursor = 100 // line l101
	m.appendLogLines([]string{"x1", "x2", "x3"})
	if len(m.logLines) != logBufferCap || len(m.logView) != logBufferCap {
		t.Fatalf("buffer = %d / view = %d, want %d", len(m.logLines), len(m.logView), logBufferCap)
	}
	if m.logViewNum[len(m.logViewNum)-1] != int64(logBufferCap+3) {
		t.Errorf("last line number = %d, want %d", m.logViewNum[len(m.logViewNum)-1], logBufferCap+3)
	}
	if m.logView[m.logPane.cursor] != "l101" {
		t.Errorf("cursor moved to %q, want l101", m.logView[m.logPane.cursor])
	}
}
