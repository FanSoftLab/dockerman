// resource_format.go — formatting helpers for the host/container
// resource-history panels: sparkline sizing, ASCII bars and window averages.

package ui

import (
	"fmt"
	"strings"
	"time"

	"dockerman/internal/domain"
)

func asciiBar(value, total int64, width int) string {
	if width < 4 {
		width = 4
	}
	if total <= 0 {
		return "[" + strings.Repeat("·", width) + "]"
	}
	filled := int(float64(value) / float64(total) * float64(width))
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", width-filled) + "]"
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
