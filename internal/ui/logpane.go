package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// logPane is a virtualized log viewer. It keeps only a scroll position and a
// cursor; each frame wraps and styles just the lines that are on screen, so
// the cost of a frame or a keypress does not grow with the buffer size.
//
// Scrolling is by logical line: the top of the pane is always the first row
// of line `top`. The cursor is a logical line index and always stays on
// screen. In follow mode the cursor sits on the last line and the pane is
// anchored to the bottom.
type logPane struct {
	top    int
	cursor int
	follow bool
}

// logPaneSource describes the lines a logPane shows. Only line, gutter and
// n are required.
type logPaneSource struct {
	n int
	// line returns the text of logical line i. It may hold ANSI colors and
	// embedded newlines (pretty-printed JSON).
	line func(i int) string
	// gutter returns the plain gutter text of line i (line number or
	// timestamp); gutterW is its fixed display width.
	gutter  func(i int) string
	gutterW int
	// dim reports context lines shown muted (dim-non-match filter).
	dim func(i int) bool
	// hit reports search hits: 0 none, 1 match, 2 the current match.
	hit func(i int) int
	// rows, when set, caches lineRows for long lines (see logRowsCache).
	rows *logRowsCache
}

// textWidth is the column budget for log text after the gutter and "│ ".
func (s logPaneSource) textWidth(width int) int {
	w := width - s.gutterW - 2
	if w < 10 {
		w = 10
	}
	return w
}

// wrapLogText wraps one segment of a log line to textW columns at word
// boundaries, falling back to a hard break inside words longer than a row.
func wrapLogText(seg string, textW int) []string {
	// Display width never exceeds the byte length, so short lines skip the
	// grapheme scan.
	if len(seg) <= textW || ansi.StringWidth(seg) <= textW {
		return []string{seg}
	}
	return strings.Split(ansi.Wrap(seg, textW, ""), "\n")
}

// logRowsCache remembers how many rows a long line wraps to at one width.
// Wrapping needs a grapheme scan of the whole line, and every frame measures
// up to a screen of lines above the cursor; a map lookup is much cheaper.
type logRowsCache struct {
	width int
	rows  map[string]int
}

const logRowsCacheMax = 20000

func (c *logRowsCache) get(line string, textW int, measure func() int) int {
	if c.width != textW || len(c.rows) > logRowsCacheMax {
		c.width, c.rows = textW, make(map[string]int)
	}
	if r, ok := c.rows[line]; ok {
		return r
	}
	r := measure()
	c.rows[line] = r
	return r
}

// lineRows is how many screen rows line i takes when wrapped to textW. It
// uses the same wrap as the renderer, so scroll math matches the screen.
func (s logPaneSource) lineRows(i, textW int) int {
	line := s.line(i)
	if len(line) <= textW {
		return 1
	}
	if s.rows != nil {
		return s.rows.get(line, textW, func() int { return measureLineRows(line, textW) })
	}
	return measureLineRows(line, textW)
}

func measureLineRows(line string, textW int) int {
	if strings.IndexByte(line, '\n') < 0 {
		if ansi.StringWidth(line) <= textW {
			return 1
		}
		return len(wrapLogText(line, textW))
	}
	rows := 0
	for _, seg := range strings.Split(line, "\n") {
		rows += len(wrapLogText(seg, textW))
	}
	return rows
}

// clamp keeps top and cursor inside [0, n).
func (p *logPane) clamp(n int) {
	if n <= 0 {
		p.top, p.cursor = 0, 0
		return
	}
	if p.cursor >= n {
		p.cursor = n - 1
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
	if p.top >= n {
		p.top = n - 1
	}
	if p.top < 0 {
		p.top = 0
	}
}

// bottomTop returns the top line that shows the last line at the bottom of a
// pane of the given height.
func (p *logPane) bottomTop(src logPaneSource, textW, height int) int {
	rows := 0
	for i := src.n - 1; i >= 0; i-- {
		rows += src.lineRows(i, textW)
		if rows > height {
			return min(i+1, src.n-1)
		}
	}
	return 0
}

// lastVisible returns the last line whose first row is on screen.
func (p *logPane) lastVisible(src logPaneSource, textW, height int) int {
	rows := 0
	last := p.top
	for i := p.top; i < src.n; i++ {
		if rows >= height {
			break
		}
		last = i
		rows += src.lineRows(i, textW)
	}
	return last
}

// settle applies follow mode and scrolls so the cursor line is fully on
// screen when it fits.
func (p *logPane) settle(src logPaneSource, width, height int) {
	p.clamp(src.n)
	if src.n == 0 {
		return
	}
	textW := src.textWidth(width)
	maxTop := p.bottomTop(src, textW, height)
	if p.follow {
		p.cursor = src.n - 1
		p.top = maxTop
		return
	}
	if p.cursor < p.top {
		p.top = p.cursor
	}
	// The lowest top that still shows the whole cursor line: walk up from
	// the cursor while the lines fit (at most `height` lines are measured).
	rows, lowest := 0, p.cursor
	for i := p.cursor; i >= 0; i-- {
		rows += src.lineRows(i, textW)
		if rows > height {
			break
		}
		lowest = i
	}
	if p.top < lowest {
		p.top = lowest
	}
	if p.top > maxTop {
		p.top = maxTop
	}
}

// moveCursor moves the cursor by delta lines and leaves follow mode.
func (p *logPane) moveCursor(delta, n int) {
	if n == 0 {
		return
	}
	p.follow = false
	p.cursor += delta
	p.clamp(n)
}

// toEnd jumps to the last line and resumes following new output.
func (p *logPane) toEnd(n int) {
	p.follow = true
	p.cursor = n - 1
	p.clamp(n)
}

// toStart jumps to the first line and stops following.
func (p *logPane) toStart() {
	p.follow = false
	p.cursor, p.top = 0, 0
}

// scroll moves the view by delta lines (mouse wheel) and drags the cursor
// along so it stays on screen. Scrolling down to the end resumes following.
func (p *logPane) scroll(delta int, src logPaneSource, width, height int) {
	if src.n == 0 {
		return
	}
	textW := src.textWidth(width)
	maxTop := p.bottomTop(src, textW, height)
	p.top += delta
	if p.top < 0 {
		p.top = 0
	}
	if p.top >= maxTop {
		p.top = maxTop
		if delta > 0 {
			p.follow = true
			p.cursor = src.n - 1
			return
		}
	}
	p.follow = false
	if p.cursor < p.top {
		p.cursor = p.top
	}
	if last := p.lastVisible(src, textW, height); p.cursor > last {
		p.cursor = last
	}
}

// page is the number of lines PgUp/PgDn move: about one screen.
func (p *logPane) page(height int) int {
	if height > 2 {
		return height - 1
	}
	return 1
}

// view renders height rows of width columns (the last column holds the
// scrollbar when the content does not fit).
func (p *logPane) view(styles Styles, src logPaneSource, width, height int) string {
	p.settle(src, width-2, height)
	textW := src.textWidth(width - 2)
	blankGutter := strings.Repeat(" ", src.gutterW)

	rows := make([]string, 0, height)
	for i := p.top; i < src.n && len(rows) < height; i++ {
		hit := 0
		if src.hit != nil {
			hit = src.hit(i)
		}
		dim := src.dim != nil && src.dim(i)
		var lineStyle *lipgloss.Style
		switch {
		case hit > 0:
			lineStyle = &styles.LogSearchHit
		case i == p.cursor:
			lineStyle = &styles.LogCursor
		case dim:
			lineStyle = &styles.MutedText
		}
		first := true
		for _, seg := range strings.Split(src.line(i), "\n") {
			if lineStyle != nil {
				// A highlight must cover the whole row: colors inside the
				// text would cut the background short.
				seg = ansi.Strip(seg)
			}
			for _, part := range wrapLogText(seg, textW) {
				if len(rows) >= height {
					break
				}
				g := blankGutter
				if first {
					g = padLeft(src.gutter(i), src.gutterW)
					first = false
				}
				var row string
				if lineStyle != nil {
					row = lineStyle.Render(g + "│ " + padRight(part, textW))
				} else {
					row = styles.LogGutter.UnsetWidth().Render(g) + styles.LogGutterSep.Render("│") + " " + part + "\x1b[0m"
				}
				rows = append(rows, row)
			}
		}
	}
	for len(rows) < height {
		rows = append(rows, "")
	}

	// Scrollbar: thumb position follows the top line over the scroll range.
	maxTop := p.bottomTop(src, textW, height)
	bar := ""
	if maxTop > 0 {
		sb := DefaultScrollbarStyles(styles)
		thumb := max(1, height*height/max(height, src.n))
		pos := (height - thumb) * p.top / maxTop
		var b strings.Builder
		for r := 0; r < height; r++ {
			if r > 0 {
				b.WriteByte('\n')
			}
			if r >= pos && r < pos+thumb {
				b.WriteString(sb.Thumb.Render("█"))
			} else {
				b.WriteString(sb.Track.Render("│"))
			}
		}
		bar = b.String()
	}
	body := lipgloss.NewStyle().Width(width - 2).MaxWidth(width - 2).Render(strings.Join(rows, "\n"))
	if bar == "" {
		return body
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, body, " ", bar)
}

// padLeft right-aligns s in w columns (truncating when longer).
func padLeft(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return ansi.Truncate(s, w, "")
	}
	return strings.Repeat(" ", w-sw) + s
}

// padRight left-aligns s in w columns.
func padRight(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return s
	}
	return s + strings.Repeat(" ", w-sw)
}

// handleNavKey applies a navigation key to the pane and reports whether it
// was one: ↑/↓ (k/j) move the cursor, PgUp/PgDn and Ctrl+U/Ctrl+D move by a
// page or half a page, Home goes to the first line, End/G to the last line
// (and resumes following), f toggles following.
func (p *logPane) handleNavKey(key string, n, height int) bool {
	page := p.page(height)
	switch key {
	case "up", "k":
		p.moveCursor(-1, n)
	case "down", "j":
		p.moveCursor(1, n)
	case "pgup", "b":
		p.moveCursor(-page, n)
		p.top -= page
		p.clamp(n)
	case "pgdown", " ":
		p.moveCursor(page, n)
		p.top += page
		p.clamp(n)
	case "ctrl+u":
		p.moveCursor(-page/2, n)
	case "ctrl+d":
		p.moveCursor(page/2, n)
	case "home":
		p.toStart()
	case "end", "G":
		p.toEnd(n)
	case "f":
		if p.follow {
			p.follow = false
		} else {
			p.toEnd(n)
		}
	default:
		return false
	}
	return true
}
