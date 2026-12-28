// modal_view_diff_env.go — renderers for the Wave 2 modals: the read-only file
// diff (2.2) and the environment manager (2.3).

package ui

import "dockerman/internal/docker"

import (
	"fmt"
	"strings"
)

// diffWindow returns the slice of diff rows visible for a given offset, plus a
// "(a-b of n)" position label.
func diffWindow(lines []docker.DiffLine, offset, maxRows int) ([]docker.DiffLine, string) {
	if maxRows < 3 {
		maxRows = 3
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(lines) {
		offset = len(lines)
	}
	end := offset + maxRows
	if end > len(lines) {
		end = len(lines)
	}
	label := ""
	if len(lines) > maxRows {
		label = fmt.Sprintf("(%d-%d of %d)", offset+1, end, len(lines))
	}
	return lines[offset:end], label
}

// RenderDiff renders the read-only diff modal, either inline (unified) or side
// by side. Changed lines are highlighted and the summary names the changed
// configuration keys (e.g. "changed: DB_HOST").
func (m *ModalView) RenderDiff(data docker.FileDiffData, termWidth, termHeight int) string {
	var b strings.Builder
	mode := "inline"
	if data.SideBySide {
		mode = "side-by-side"
	}
	b.WriteString(m.styles.TableHeader.Render("FILE DIFF (read-only, " + mode + ")"))
	b.WriteString("\n\n")
	b.WriteString(m.formatField("  Left  (local):    ", truncateString(data.LeftLabel, 90)) + "\n")
	b.WriteString(m.formatField("  Right (container):", truncateString(data.RightLabel, 90)) + "\n\n")

	switch {
	case data.Err != "":
		b.WriteString(m.styles.StatusStopped.Render("  "+truncateString(data.Err, 100)) + "\n")
	case data.Loading:
		b.WriteString(m.styles.MutedText.Render("  loading both files…") + "\n")
	default:
		summary := data.Result.Summary()
		style := m.styles.StatusWarning
		if data.Result.Identical() {
			style = m.styles.StatusRunning
		}
		b.WriteString("  " + style.Render(summary) + "\n\n")

		maxRows := termHeight - 16
		if maxRows < 5 {
			maxRows = 5
		}
		rows, pos := diffWindow(data.Result.Lines, data.Offset, maxRows)
		if len(rows) == 0 {
			b.WriteString(m.styles.MutedText.Render("  (nothing to display)") + "\n")
		}
		if data.SideBySide {
			b.WriteString(m.renderDiffSideBySide(rows, termWidth))
		} else {
			b.WriteString(m.renderDiffInline(rows, termWidth))
		}
		if pos != "" {
			b.WriteString("\n" + m.styles.MutedText.Render("  "+pos))
		}
	}

	hint := "[ s ] Inline/Side-by-side  |  [ ↑/↓ ] Scroll  |  [ PgUp/PgDn ] Page  |  [ Q / Esc ] Close   (read-only)"
	b.WriteString("\n\n" + m.renderKeyHints(hint))

	box := m.styles.ModalBox.Width(contentModalWidth(termWidth))
	return centerModal(box.Render(b.String()), termWidth, termHeight)
}

// renderDiffInline renders a unified diff: "-" for the local side, "+" for the
// container side.
func (m *ModalView) renderDiffInline(rows []docker.DiffLine, termWidth int) string {
	width := termWidth - 16
	if width < 20 {
		width = 20
	}
	var out []string
	for _, l := range rows {
		switch l.Kind {
		case docker.DiffEqual:
			out = append(out, m.styles.MutedText.Render(fmt.Sprintf("  %4d   %s", l.LeftNum, truncateString(l.Left, width))))
		case docker.DiffDelete:
			out = append(out, m.styles.StatusStopped.Render(fmt.Sprintf("  %4d - %s", l.LeftNum, truncateString(l.Left, width))))
		case docker.DiffAdd:
			out = append(out, m.styles.StatusRunning.Render(fmt.Sprintf("  %4d + %s", l.RightNum, truncateString(l.Right, width))))
		case docker.DiffChange:
			out = append(out,
				m.styles.StatusStopped.Render(fmt.Sprintf("  %4d - %s", l.LeftNum, truncateString(l.Left, width))),
				m.styles.StatusRunning.Render(fmt.Sprintf("  %4d + %s", l.RightNum, truncateString(l.Right, width))))
		}
	}
	return strings.Join(out, "\n")
}

// renderDiffSideBySide renders the local file on the left and the container
// file on the right, with a marker column between them.
func (m *ModalView) renderDiffSideBySide(rows []docker.DiffLine, termWidth int) string {
	col := (termWidth - 22) / 2
	if col < 12 {
		col = 12
	}
	var out []string
	for _, l := range rows {
		marker, style := " ", m.styles.MutedText
		switch l.Kind {
		case docker.DiffChange:
			marker, style = "~", m.styles.StatusWarning
		case docker.DiffAdd:
			marker, style = "+", m.styles.StatusRunning
		case docker.DiffDelete:
			marker, style = "-", m.styles.StatusStopped
		}
		var left, right string
		if l.LeftNum > 0 {
			left = fmt.Sprintf("%4d %s", l.LeftNum, pad(truncateString(l.Left, col), col))
		} else {
			left = strings.Repeat(" ", col+5)
		}
		if l.RightNum > 0 {
			right = fmt.Sprintf("%4d %s", l.RightNum, truncateString(l.Right, col))
		}
		out = append(out, style.Render(fmt.Sprintf("  %s │ %s │ %s", marker, left, right)))
	}
	return strings.Join(out, "\n")
}

// ---------------------------------------------------------------------------
// 2.3 Environment manager
// ---------------------------------------------------------------------------

// RenderEnvManager renders the environment manager: the (masked) variable list,
// the baseline comparison with missing/unused/changed detection and the
// diff-before-restart panel.
func (m *ModalView) RenderEnvManager(s EnvManagerState, termWidth, termHeight int) string {
	var b strings.Builder

	maskState := "masked"
	if s.Reveal {
		maskState = "revealed"
	}
	title := fmt.Sprintf("ENVIRONMENT MANAGER — %s  (%d variables, secrets %s)",
		orNone(s.ContainerName), len(s.Vars), maskState)
	b.WriteString(m.styles.ModalTitle.Render(title))
	b.WriteString("\n")
	if s.Dirty() {
		b.WriteString(m.styles.StatusWarning.Render("  working set edited — [d] shows the restart diff, [E] exports, [r] resets") + "\n")
	}
	b.WriteString("\n")

	// Variable list.
	valWidth := termWidth - 44
	if valWidth < 16 {
		valWidth = 16
	}
	rows := make([]string, 0, len(s.Vars))
	for i, v := range s.Vars {
		badge := " "
		if IsSecretKey(v.Key) {
			badge = "*"
		}
		line := fmt.Sprintf("%s %-30s %s", badge, truncateString(v.Key, 29),
			truncateString(RenderEnvValue(v.Key, v.Value, s.Reveal), valWidth))
		rows = append(rows, m.rowStyle(line, i == s.Sel))
	}
	listHeight := termHeight / 2
	if listHeight < 8 {
		listHeight = 8
	}
	b.WriteString(m.listBody(fmt.Sprintf("VARIABLES (%d)", len(s.Vars)), rows, s.Sel, "", listHeight))
	b.WriteString("\n")

	// Baseline comparison (missing / unused / changed).
	if s.HasBaseline {
		b.WriteString("\n" + m.styles.TableHeader.Render("BASELINE COMPARISON") + "\n")
		b.WriteString(m.formatField("  Baseline:", truncateString(s.BaselinePath, 80)) + "\n")
		b.WriteString("  " + m.styles.FieldValue.Render(s.Compare.Summary()) + "\n")
		b.WriteString(m.renderEnvComparison(s.Compare, "missing in container", "unused (not in baseline)", "changed (container → baseline)", s.Reveal))
	} else {
		b.WriteString("\n" + m.styles.MutedText.Render("  No baseline selected — [c] compares the working set with a .env file.") + "\n")
	}

	// Diff before restart.
	if s.ShowRestartDiff {
		pending := s.PendingChanges()
		b.WriteString("\n" + m.styles.TableHeader.Render("DIFF BEFORE RESTART (working set vs container)") + "\n")
		if pending.Empty() {
			b.WriteString("  " + m.styles.StatusRunning.Render("no changes — a restart would keep the same environment") + "\n")
		} else {
			b.WriteString("  " + m.styles.FieldValue.Render(pending.Summary()) + "\n")
			b.WriteString(m.renderEnvComparison(pending, "would be added", "would be removed", "would change (now → after restart)", s.Reveal))
			b.WriteString("  " + m.styles.MutedText.Render("Applying needs a recreate ([w] on the Details tab); this modal never writes.") + "\n")
		}
	}

	if s.Status != "" {
		b.WriteString("\n  " + m.styles.AccentText.Render(truncateString(s.Status, 100)) + "\n")
	}

	// Active sub-prompt or the key hints.
	if s.Mode != EnvInputNone {
		b.WriteString("\n" + m.styles.FieldKey.Render("  "+s.Mode.Prompt()) + " " +
			m.styles.FieldValue.Render(s.Input+"█") + "\n")
		b.WriteString(m.renderKeyHints("[ Enter ] Apply  |  [ Esc ] Cancel"))
	} else {
		hint := "[ ↑/↓ ] Select  |  [ h ] Show/hide secrets  |  [ a ] Add  |  [ x ] Remove  |  [ r ] Reset\n" +
			"[ i ] Import merge  |  [ I ] Import replace  |  [ E ] Export .env\n" +
			"[ c ] Compare baseline  |  [ d ] Restart diff  |  [ t ] Text editor  |  [ Esc ] Close"
		b.WriteString("\n" + m.renderKeyHints(hint))
	}

	box := m.styles.ModalBox.Width(contentModalWidth(termWidth))
	return centerModal(box.Render(b.String()), termWidth, termHeight)
}

// renderEnvComparison lists the missing/unused/changed entries of a comparison
// with masking applied, capped so the modal cannot overflow.
func (m *ModalView) renderEnvComparison(c EnvComparison, missingLabel, unusedLabel, changedLabel string, reveal bool) string {
	const maxRows = 5
	var b strings.Builder

	if len(c.Missing) > 0 {
		b.WriteString("  " + m.styles.StatusStopped.Render(fmt.Sprintf("%s (%d):", missingLabel, len(c.Missing))) + "\n")
		for i, v := range c.Missing {
			if i >= maxRows {
				b.WriteString(m.styles.MutedText.Render(fmt.Sprintf("      … %d more\n", len(c.Missing)-maxRows)))
				break
			}
			b.WriteString(fmt.Sprintf("      %s=%s\n", v.Key, RenderEnvValue(v.Key, v.Value, reveal)))
		}
	}
	if len(c.Unused) > 0 {
		b.WriteString("  " + m.styles.StatusWarning.Render(fmt.Sprintf("%s (%d):", unusedLabel, len(c.Unused))) + "\n")
		for i, v := range c.Unused {
			if i >= maxRows {
				b.WriteString(m.styles.MutedText.Render(fmt.Sprintf("      … %d more\n", len(c.Unused)-maxRows)))
				break
			}
			b.WriteString(fmt.Sprintf("      %s=%s\n", v.Key, RenderEnvValue(v.Key, v.Value, reveal)))
		}
	}
	if len(c.Changed) > 0 {
		b.WriteString("  " + m.styles.AccentText.Render(fmt.Sprintf("%s (%d):", changedLabel, len(c.Changed))) + "\n")
		for i, ch := range c.Changed {
			if i >= maxRows {
				b.WriteString(m.styles.MutedText.Render(fmt.Sprintf("      … %d more\n", len(c.Changed)-maxRows)))
				break
			}
			b.WriteString(fmt.Sprintf("      %s: %s → %s\n", ch.Key,
				RenderEnvValue(ch.Key, ch.From, reveal), RenderEnvValue(ch.Key, ch.To, reveal)))
		}
	}
	return b.String()
}
