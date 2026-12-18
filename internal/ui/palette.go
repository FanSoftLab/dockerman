// palette.go — the Ctrl+K command palette. It overlays a centered, fuzzy-
// searchable command list on top of the existing layout (never disturbing
// chrome heights) and runs the selected command through the real key handlers.

package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// PaletteState holds the open/closed state and the live search of the palette.
type PaletteState struct {
	open    bool
	query   string
	input   textinput.Model
	results []UICommand
	sel     int
}

const paletteMaxVisible = 12
const paletteBoxWidth = 64

// togglePalette opens (seeding the registry + input) or closes the palette.
func (m *Model) togglePalette() {
	if m.palette.open {
		m.palette.open = false
		return
	}
	ti := textinput.New()
	ti.Placeholder = "Type a command or key hint… (Esc/? to close)"
	ti.Prompt = "" // the palette draws its own "❯ " prompt
	ti.Focus()
	ti.Width = paletteBoxWidth - 6
	m.palette.input = ti
	m.palette.query = ""
	m.palette.results = m.commandRegistry()
	m.palette.sel = 0
	m.palette.open = true
}

// handlePaletteKey routes a key while the palette is open.
func (m *Model) handlePaletteKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+k", "?":
		m.palette.open = false
		return m, nil
	case "up", "k":
		if m.palette.sel > 0 {
			m.palette.sel--
		}
		return m, nil
	case "down", "j":
		if m.palette.sel < len(m.palette.results)-1 {
			m.palette.sel++
		}
		return m, nil
	case "enter":
		return m.runSelectedCommand()
	case "tab":
		if m.palette.sel < len(m.palette.results)-1 {
			m.palette.sel++
		} else {
			m.palette.sel = 0
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.palette.input, cmd = m.palette.input.Update(msg)
	if v := m.palette.input.Value(); v != m.palette.query {
		m.palette.query = v
		m.palette.results = rankCommands(m.commandRegistry(), v)
		m.palette.sel = 0
	}
	return m, cmd
}

// runSelectedCommand executes the highlighted command and closes the palette.
func (m *Model) runSelectedCommand() (tea.Model, tea.Cmd) {
	if m.palette.sel < 0 || m.palette.sel >= len(m.palette.results) {
		m.palette.open = false
		return m, nil
	}
	cmd := m.palette.results[m.palette.sel]
	m.palette.open = false
	return cmd.Run(m)
}

// paletteLines renders the palette box into full-width lines (left-padded to
// center it) so the caller can composite it over the layout.
func (m *Model) paletteLines() ([]string, int, int) {
	boxW := paletteBoxWidth
	if boxW > m.termWidth-4 {
		boxW = m.termWidth - 4
	}
	if boxW < 30 {
		boxW = 30
	}
	// ModalBox adds padding 3+3 inside Width and a border 1+1 outside it.
	inner := boxW - 6
	outerW := boxW + 2
	leftPad := (m.termWidth - outerW) / 2
	if leftPad < 0 {
		leftPad = 0
	}

	var b strings.Builder
	b.WriteString(m.styles.FieldKey.Render("COMMAND PALETTE"))
	b.WriteString("\n")
	b.WriteString(m.styles.AccentText.Render("❯ " + m.palette.input.View()))
	b.WriteString("\n")
	b.WriteString(m.styles.MutedText.Render(strings.Repeat("─", inner)))
	b.WriteString("\n")

	if len(m.palette.results) == 0 {
		b.WriteString(m.styles.MutedText.Render("(no matching commands)"))
	} else {
		start := 0
		if m.palette.sel >= paletteMaxVisible {
			start = m.palette.sel - paletteMaxVisible + 1
		}
		end := start + paletteMaxVisible
		if end > len(m.palette.results) {
			end = len(m.palette.results)
		}
		for i := start; i < end; i++ {
			c := m.palette.results[i]
			title := truncateString(c.Title, max(10, inner-14))
			line := fmt.Sprintf("%-*s %s", max(10, inner-14), title, m.styles.KeyHint.Render(c.KeyHint))
			if i == m.palette.sel {
				b.WriteString(m.styles.TabActive.UnsetPadding().Width(inner).Render("▌ " + line))
			} else {
				b.WriteString(m.styles.MutedText.Render("  " + line))
			}
			b.WriteString("\n")
		}
		if len(m.palette.results) > paletteMaxVisible {
			b.WriteString(m.styles.MutedText.Render(fmt.Sprintf("… %d more", len(m.palette.results)-paletteMaxVisible)))
			b.WriteString("\n")
		}
	}
	b.WriteString(m.styles.MutedText.Render("↑/↓ navigate · enter run · esc close"))

	box := m.styles.ModalBox.Width(boxW).Render(b.String())
	lines := strings.Split(box, "\n")
	return lines, leftPad, outerW
}

// composePalette overlays the palette box onto base (an already-rendered
// layout) without changing chrome heights.
func (m *Model) composePalette(base string) string {
	if !m.palette.open {
		return base
	}
	lines, leftPad, boxW := m.paletteLines()
	baseLines := strings.Split(base, "\n")
	for i := 0; i < len(baseLines) && i < len(lines); i++ {
		baseLines[i] = replaceDisplayRange(baseLines[i], leftPad, leftPad+boxW, lines[i])
	}
	return strings.Join(baseLines, "\n")
}
