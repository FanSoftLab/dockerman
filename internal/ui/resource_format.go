// resource_format.go — formatting helpers for the host/container
// resource-history panels: sparkline sizing, ASCII bars and window averages.

package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"dockerman/internal/domain"
)

// eighthBlocks are used for the trailing partial cell so bars read smoothly
// at any fill ratio (not just 1/width steps).
var eighthBlocks = []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}

// asciiBar builds a compact horizontal bar with eighth-cell resolution.
// Shape: [████████░░] — brackets stay plain so callers can style the whole
// string; use styledBar when the fill must change color by load level.
func asciiBar(value, total int64, width int) string {
	if width < 4 {
		width = 4
	}
	if total <= 0 {
		return "[" + strings.Repeat("·", width) + "]"
	}
	// Map value into [0, width*8] eighths for smooth partial cells.
	eighths := int(float64(value) / float64(total) * float64(width*8))
	if eighths < 0 {
		eighths = 0
	}
	if eighths > width*8 {
		eighths = width * 8
	}
	full := eighths / 8
	part := eighths % 8
	var b strings.Builder
	b.Grow(width + 2)
	b.WriteByte('[')
	for i := 0; i < width; i++ {
		switch {
		case i < full:
			b.WriteRune('█')
		case i == full && part > 0:
			b.WriteRune(eighthBlocks[part])
		default:
			b.WriteRune('░')
		}
	}
	b.WriteByte(']')
	return b.String()
}

// barTone picks a semantic color for a 0..1 fill ratio.
func barTone(ratio float64) lipgloss.TerminalColor {
	switch {
	case ratio >= 0.90:
		return ColorDanger
	case ratio >= 0.75:
		return ColorWarning
	case ratio >= 0.40:
		return ColorAccent
	case ratio > 0:
		return ColorRunning
	default:
		return ColorMuted
	}
}

// styledBar is asciiBar with per-fill coloring: track muted, fill by load.
func styledBar(styles Styles, value, total int64, width int) string {
	if width < 4 {
		width = 4
	}
	if total <= 0 {
		return styles.MutedText.Render("[" + strings.Repeat("·", width) + "]")
	}
	ratio := float64(value) / float64(total)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	eighths := int(ratio * float64(width*8))
	if eighths > width*8 {
		eighths = width * 8
	}
	full := eighths / 8
	part := eighths % 8

	fillStyle := lipgloss.NewStyle().Foreground(barTone(ratio)).Inline(true)
	trackStyle := styles.MutedText

	var body strings.Builder
	body.Grow(width * 12)
	for i := 0; i < width; i++ {
		switch {
		case i < full:
			body.WriteString(fillStyle.Render("█"))
		case i == full && part > 0:
			body.WriteString(fillStyle.Render(string(eighthBlocks[part])))
		default:
			body.WriteString(trackStyle.Render("░"))
		}
	}
	return styles.MutedText.Render("[") + body.String() + styles.MutedText.Render("]")
}

func sparkWidth(width int) int {
	sw := width - 58
	if sw < 12 {
		sw = 12
	}
	if sw > 60 {
		sw = 60
	}
	return sw
}

func formatAvgPct(a domain.ResourceAverages, value float64) string {
	if value == 0 {
		return "avg: n/a"
	}
	return fmt.Sprintf("avg: %.1f%%", value)
}

func formatAvgRate(a domain.ResourceAverages) string {
	return fmt.Sprintf("avg: %s", formatBytes(int64(a.NetRate+a.NetRate)))
}

func aggregateLine(samples []domain.ResourceSample, now time.Time, pick func(domain.ResourceAverages) string) string {
	if len(samples) < 2 {
		return ""
	}
	avg := domain.AverageOver(samples, time.Minute, time.Now())
	return "  " + pick(avg)
}
