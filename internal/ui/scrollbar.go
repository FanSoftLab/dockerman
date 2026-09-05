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
// Track is a subtle muted vertical line; thumb is a solid accent block that
// stands out without dominating the content.
func DefaultScrollbarStyles(s Styles) ScrollbarStyles {
	return ScrollbarStyles{
		Track: lipgloss.NewStyle().
			Foreground(s.MutedText.GetForeground()).
			Width(1),
		Thumb: lipgloss.NewStyle().
			Foreground(ColorActiveBorder).
			Background(ColorActiveBorder).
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
			sb.WriteString(styles.Thumb.Render("█"))
		} else {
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
func (s *Scrollbar) ScrollbarViewWithGap(gap string) string {
	vpView := s.vp.View()
	sbView := s.View()
	if sbView == "" {
		return vpView
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, vpView, gap, sbView)
}

// ListScrollbarView renders a scrollbar for a selection-windowed list
// (tables that use calculateScrollOffset). totalItems is the full list
// length, visible is how many rows fit, offset is the first visible index.
func ListScrollbarView(styles ScrollbarStyles, totalItems, visible, offset int) string {
	return renderBar(styles, totalItems, visible, offset)
}

// JoinWithScrollbar places content and an optional scrollbar side by side.
// If bar is empty, content is returned unchanged.
func JoinWithScrollbar(content, bar, gap string) string {
	if bar == "" {
		return content
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, content, gap, bar)
}

// max returns the larger of two integers.
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
