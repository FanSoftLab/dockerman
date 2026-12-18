package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"dockerman/internal/domain"
)

// TestFrameFitsTerminal checks that every frame is exactly termWidth columns
// wide and termHeight rows tall, with a toast and the palette on top. A wider
// frame is clipped by the terminal and loses the workspace border; a taller
// frame scrolls and shifts every mouse hit-test.
func TestFrameFitsTerminal(t *testing.T) {
	sizes := [][2]int{{140, 40}, {100, 30}, {80, 24}}
	sections := []domain.Section{
		domain.SectionContainers, domain.SectionImages, domain.SectionVolumes,
		domain.SectionNetworks, domain.SectionSystem, domain.SectionDiagnostics,
	}
	for _, sz := range sizes {
		for _, sec := range sections {
			m := newTestModel()
			m.termWidth, m.termHeight = sz[0], sz[1]
			m.currentSection = sec
			m.containers = benchContainers
			m.notifyInfo("Split view enabled")
			check := func(what string) {
				lines := strings.Split(m.View(), "\n")
				if len(lines) != m.termHeight {
					t.Errorf("%dx%d %v %s: %d rows, want %d", sz[0], sz[1], sec, what, len(lines), m.termHeight)
				}
				for i, l := range lines {
					if w := lipgloss.Width(l); w != m.termWidth {
						t.Errorf("%dx%d %v %s: row %d is %d columns, want %d", sz[0], sz[1], sec, what, i, w, m.termWidth)
						break
					}
				}
			}
			check("with toast")
			m.togglePalette()
			m.frameCacheValid = false
			check("with palette")
		}
	}
}
