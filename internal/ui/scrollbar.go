// scrollbar.go — reusable scrollbar component for viewports and lists.

package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
)

// ScrollbarStyles holds styling options for the scrollbar.
type ScrollbarStyles struct {
	Track lipgloss.Style
	Thumb lipgloss.Style
}

// DefaultScrollbarStyles returns default scrollbar styles using theme colors.
// Track is a faint hairline; thumb is a solid block that reads clearly without
// painting a background (background + block glyph often doubles cell width).
func DefaultScrollbarStyles(s Styles) ScrollbarStyles {
	return ScrollbarStyles{
		Track: lipgloss.NewStyle().
			Foreground(ColorScrollbarTrack).
			Width(1),
		Thumb: lipgloss.NewStyle().
			Foreground(ColorScrollbarThumb).
			Width(1),
	}
}

// Scrollbar renders a vertical scrollbar for a viewport.
type Scrollbar struct {
	styles ScrollbarStyles
	vp     *viewport.Model
}

// NewScrollbar creates a new scrollbar for the given viewport.
func NewScrollbar(vp *viewport.Model, styles ScrollbarStyles) *Scrollbar {
	return &Scrollbar{
		styles: styles,
		vp:     vp,
	}
}

// renderBar builds a scrollbar of exactly `visible` rows for the given
// scroll state. total is the full content length, offset is the current
// top line. Returns "" when nothing to scroll.
func renderBar(styles ScrollbarStyles, total, visible, offset int) string {
	if visible <= 0 || total <= visible {
		return ""
	}
	if offset < 0 {
		offset = 0
	}
	scrollRange := total - visible
	if offset > scrollRange {
		offset = scrollRange
	}

	// Thumb size proportional to the visible fraction, at least 1.
	thumbSize := (visible * visible) / total
	if thumbSize < 1 {
		thumbSize = 1
	}
	if thumbSize > visible {
		thumbSize = visible
	}

	// Map offset onto the track. Use rounding so the thumb reaches the
	// bottom when the viewport is at the last line (and the top when at 0).
	travel := visible - thumbSize
	thumbPos := 0
	if scrollRange > 0 && travel > 0 {
		thumbPos = (offset*travel + scrollRange/2) / scrollRange
	}
	if thumbPos < 0 {
		thumbPos = 0
	}
	if thumbPos > travel {
		thumbPos = travel
	}

	var sb strings.Builder
	sb.Grow(visible * 2)
	for i := 0; i < visible; i++ {
		if i > 0 {
			sb.WriteByte('\n')
		}
		if i >= thumbPos && i < thumbPos+thumbSize {
			// Solid block — foreground only (no background) to keep width = 1.
			sb.WriteString(styles.Thumb.Render("█"))
		} else {
			// Light track so the bar is visible without competing with content.
			sb.WriteString(styles.Track.Render("│"))
		}
	}
	return sb.String()
}

// View renders the scrollbar as a string to be placed next to the viewport.
// Returns empty string if no scrollbar is needed (content fits in viewport).
// The returned string always contains exactly `visibleLines` lines (no trailing
// newline) so lipgloss.JoinHorizontal aligns perfectly with the viewport.
func (s *Scrollbar) View() string {
	if s.vp == nil {
		return ""
	}
	return renderBar(s.styles, s.vp.TotalLineCount(), s.vp.Height, s.vp.YOffset)
}

// ScrollbarView returns a combined view of viewport + scrollbar side by side.
func (s *Scrollbar) ScrollbarView() string {
	return s.ScrollbarViewWithGap(" ")
}

// ScrollbarViewWithGap returns viewport + scrollbar with customizable gap.
// When the scrollbar is not needed the viewport is returned unchanged so the
// layout never jumps when content becomes short enough to fit.
//
// Heights are equalized: if the viewport view has fewer visual lines than the
// scrollbar track (or vice versa after style expansion), empty rows are padded
// so JoinHorizontal does not stretch or clip unevenly — a common source of
// "broken" scrollbars next to log panes.
func (s *Scrollbar) ScrollbarViewWithGap(gap string) string {
	vpView := s.vp.View()
	sbView := s.View()
	if sbView == "" {
		return vpView
	}
	vpLines := strings.Split(vpView, "\n")
	sbLines := strings.Split(sbView, "\n")
	// Prefer scrollbar height (matches vp.Height); pad viewport if short.
	for len(vpLines) < len(sbLines) {
		vpLines = append(vpLines, "")
	}
	// If viewport somehow grew taller, extend the track with empty track cells.
	for len(sbLines) < len(vpLines) {
		sbLines = append(sbLines, s.styles.Track.Render("│"))
	}
	vpView = strings.Join(vpLines, "\n")
	sbView = strings.Join(sbLines, "\n")
	return lipgloss.JoinHorizontal(lipgloss.Top, vpView, gap, sbView)
}

// ListScrollbarView renders a scrollbar for a selection-windowed list
// (tables that use calculateScrollOffset). totalItems is the full list
// length, visible is how many rows fit, offset is the first visible index.
// Returns "" when content fits (total <= visible) so callers can always
// invoke it — the bar appears automatically only when needed.
func ListScrollbarView(styles ScrollbarStyles, totalItems, visible, offset int) string {
	return renderBar(styles, totalItems, visible, offset)
}

// JoinWithScrollbar places content and an optional scrollbar side by side.
// If bar is empty, content is returned unchanged.
func JoinWithScrollbar(content, bar, gap string) string {
	if bar == "" {
		return content
	}
	cLines := strings.Split(content, "\n")
	bLines := strings.Split(bar, "\n")
	for len(cLines) < len(bLines) {
		cLines = append(cLines, "")
	}
	for len(bLines) < len(cLines) {
		bLines = append(bLines, " ")
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, strings.Join(cLines, "\n"), gap, strings.Join(bLines, "\n"))
}

// WithAutoScrollbar attaches a list scrollbar next to content when total >
// visible. stickyHeaderLines pads the track so the thumb lines up with the
// data rows under a title/header. Safe to call when content still fits —
// returns content unchanged.
func WithAutoScrollbar(styles ScrollbarStyles, content string, total, visible, offset, stickyHeaderLines int) string {
	bar := ListScrollbarView(styles, total, visible, offset)
	if bar == "" {
		return content
	}
	if stickyHeaderLines < 0 {
		stickyHeaderLines = 0
	}
	pad := ""
	if stickyHeaderLines > 0 {
		pad = strings.Repeat(styles.Track.Render("│")+"\n", stickyHeaderLines)
	}
	return JoinWithScrollbar(content, pad+bar, " ")
}

// WindowedRows returns the visible slice of rows for a selection-windowed
// list, using the same offset rules as table views.
func WindowedRows(total, selected, maxVisible int) (start, end int) {
	if maxVisible < 1 {
		maxVisible = 1
	}
	if total <= 0 {
		return 0, 0
	}
	start = calculateScrollOffset(selected, total, maxVisible)
	end = start + maxVisible
	if end > total {
		end = total
	}
	return start, end
}

// max returns the larger of two integers.
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
