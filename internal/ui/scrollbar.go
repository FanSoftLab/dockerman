// scrollbar.go — reusable scrollbar component for viewports.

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
func DefaultScrollbarStyles(s Styles) ScrollbarStyles {
	return ScrollbarStyles{
		Track: lipgloss.NewStyle().
			Foreground(s.MutedText.GetForeground()).
			Background(lipgloss.Color("")).
			Width(1),
		Thumb: lipgloss.NewStyle().
			Foreground(lipgloss.Color("")).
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

// View renders the scrollbar as a string to be placed next to the viewport.
// Returns empty string if no scrollbar is needed (content fits in viewport).
func (s *Scrollbar) View() string {
	if s.vp == nil {
		return ""
	}

	totalLines := s.vp.TotalLineCount()
	visibleLines := s.vp.Height
	if totalLines <= visibleLines {
		return "" // No scrollbar needed
	}

	// Calculate thumb size (at least 1 line)
	thumbSize := max(1, visibleLines*visibleLines/totalLines)
	if thumbSize > visibleLines {
		thumbSize = visibleLines
	}

	// Calculate thumb position
	scrollPercent := 0.0
	if totalLines > visibleLines {
		scrollPercent = float64(s.vp.YOffset) / float64(totalLines-visibleLines)
	}
	thumbPos := int(scrollPercent * float64(visibleLines-thumbSize))
	if thumbPos < 0 {
		thumbPos = 0
	}
	if thumbPos+thumbSize > visibleLines {
		thumbPos = visibleLines - thumbSize
	}

	// Build scrollbar
	var sb strings.Builder
	sb.Grow(visibleLines * 2)

	// Top padding (before thumb)
	for i := 0; i < thumbPos; i++ {
		sb.WriteString(s.styles.Track.Render("│"))
		sb.WriteString("\n")
	}

	// Thumb
	for i := 0; i < thumbSize; i++ {
		sb.WriteString(s.styles.Thumb.Render("█"))
		sb.WriteString("\n")
	}

	// Bottom padding (after thumb)
	remaining := visibleLines - thumbPos - thumbSize
	for i := 0; i < remaining; i++ {
		sb.WriteString(s.styles.Track.Render("│"))
		sb.WriteString("\n")
	}

	// Remove trailing newline
	result := sb.String()
	if len(result) > 0 && result[len(result)-1] == '\n' {
		result = result[:len(result)-1]
	}

	return result
}

// ScrollbarView returns a combined view of viewport + scrollbar side by side.
func (s *Scrollbar) ScrollbarView() string {
	vpView := s.vp.View()
	sbView := s.View()
	if sbView == "" {
		return vpView
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, vpView, " ", sbView)
}

// ScrollbarViewWithGap returns viewport + scrollbar with customizable gap.
func (s *Scrollbar) ScrollbarViewWithGap(gap string) string {
	vpView := s.vp.View()
	sbView := s.View()
	if sbView == "" {
		return vpView
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, vpView, gap, sbView)
}

// max returns the larger of two integers.
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}