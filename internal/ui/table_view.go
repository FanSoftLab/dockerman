// table_view.go

package ui

import "dockerman/internal/domain"

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

type TableView struct {
	width  int
	height int
	styles Styles
}

func NewTableView(styles Styles) *TableView {
	return &TableView{styles: styles}
}

func (t *TableView) SetDimensions(width, height int) {
	t.width = width
	t.height = height
}

// row renders a data row padded to the full table width so both the selection
// highlight and the row itself span the entire right-hand block instead of
// stopping short of its edge. Content longer than the width is ellipsis-truncated.
func (t *TableView) row(s string, selected bool) string {
	padded := padLine(truncateString(s, t.width), t.width)
	if selected {
		return t.styles.TableRowSelected.Render(padded)
	}
	return t.styles.TableRow.Render(padded)
}

// header renders a column-header row padded to the full table width.
func (t *TableView) header(s string) string {
	return t.styles.TableHeader.Render(padLine(truncateString(s, t.width), t.width))
}

// calculateScrollOffset keeps the selected row visible with a comfortable
// context margin (≈1/3 of the viewport above the selection when possible).
// This avoids the jarring "selected always sticks to the bottom edge" behaviour
// of a pure clamp-to-end algorithm and makes long lists feel more natural.
func calculateScrollOffset(selectedIdx, totalItems, maxLines int) int {
	if totalItems <= maxLines || maxLines <= 0 {
		return 0
	}
	if selectedIdx < 0 {
		selectedIdx = 0
	}
	if selectedIdx >= totalItems {
		selectedIdx = totalItems - 1
	}

	// Prefer ~⅓ of the visible area above the selection so the user sees
	// preceding context; fall back to top/bottom when near the ends.
	margin := maxLines / 3
	if margin < 1 {
		margin = 1
	}
	offset := selectedIdx - margin
	if offset < 0 {
		offset = 0
	}
	maxOffset := totalItems - maxLines
	if offset > maxOffset {
		offset = maxOffset
	}
	return offset
}


// withListScrollbar appends a selection-position scrollbar to a windowed table.
// The bar height matches the table (header + data rows); the thumb tracks the
// first visible index so it moves as the user navigates the list.
func (t *TableView) withListScrollbar(content string, total, maxLines, startIdx int) string {
	if total <= maxLines || maxLines <= 0 {
		return content
	}
	styles := DefaultScrollbarStyles(t.styles)
	bar := ListScrollbarView(styles, total, maxLines, startIdx)
	if bar == "" {
		return content
	}
	// Header row sits above the data window — give it a track cell so the bar
	// aligns with every table line under JoinHorizontal.
	bar = styles.Track.Render("│") + "\n" + bar
	return JoinWithScrollbar(content, bar, " ")
}

func (t *TableView) RenderContainers(containers []domain.ContainerItem, selectedIdx int) string {
	if len(containers) == 0 {
		return t.styles.MutedText.Render("No containers found.")
	}

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(containers), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(containers) {
		endIdx = len(containers)
	}

	visibleCount := endIdx - startIdx
	var b strings.Builder
	b.Grow((visibleCount + 1) * (t.width + 1))

	headers := fmt.Sprintf("%-14s %-20s %-22s %-12s %-20s %s", "CONTAINER ID", "NAME", "IMAGE", "STATE", "PORTS", "IP ADDRESS")
	b.WriteString(t.header(headers))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		c := containers[i]
		stateStyle := t.styles.StatusStopped
		if c.State == "running" {
			stateStyle = t.styles.StatusRunning
		} else if c.State == "restarting" || c.State == "paused" {
			stateStyle = t.styles.StatusWarning
		}

		// Pad the plain state text first, then colorize: padding the styled
		// string would count ANSI escapes as width and truncate mid-sequence,
		// corrupting the row ("exited" rendering as a stray "e").
		state := stateStyle.Render(padLine(c.State, 12))

		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, c.ID, 14)
		row.WriteByte(' ')
		padWrite(&row, c.Name, 18)
		row.WriteByte(' ')
		padWrite(&row, c.Image, 20)
		row.WriteByte(' ')
		row.WriteString(state) // already padded to the column width
		row.WriteByte(' ')
		padWrite(&row, c.Ports, 18)
		row.WriteByte(' ')
		row.WriteString(c.IPAddress)

		rowStr := row.String()
		if i == selectedIdx {
			b.WriteString(t.row(rowStr, true))
		} else {
			b.WriteString(t.row(rowStr, false))
		}
		b.WriteByte('\n')
	}

	return t.withListScrollbar(b.String(), len(containers), maxLines, startIdx)
}

// padWrite appends s truncated to width runes, or right-padded with spaces to
// exactly width runes. One helper serves both fixed-width cells and
// truncate-to-fit cells: at len==width both former variants wrote identical
// output, so the boundary condition never mattered.
func padWrite(b *strings.Builder, s string, width int) {
	runes := []rune(s)
	if len(runes) > width {
		b.WriteString(string(runes[:width]))
		return
	}
	b.WriteString(s)
	if n := width - len(runes); n > 0 {
		b.WriteString(strings.Repeat(" ", n))
	}
}

func (t *TableView) RenderImages(images []domain.ImageItem, selectedIdx int) string {
	if len(images) == 0 {
		return t.styles.MutedText.Render("No images found.")
	}

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(images), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(images) {
		endIdx = len(images)
	}

	visibleCount := endIdx - startIdx
	var b strings.Builder
	b.Grow((visibleCount + 1) * (t.width + 1))

	headers := fmt.Sprintf("%-14s %-40s %-15s %s", "IMAGE ID", "TAG", "SIZE", "CREATED AT")
	b.WriteString(t.header(headers))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		img := images[i]
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, img.ID, 14)
		row.WriteByte(' ')
		padWrite(&row, img.Tag, 40)
		row.WriteByte(' ')
		padWrite(&row, img.Size, 15)
		row.WriteByte(' ')
		row.WriteString(img.CreatedAt)

		rowStr := row.String()
		if i == selectedIdx {
			b.WriteString(t.row(rowStr, true))
		} else {
			b.WriteString(t.row(rowStr, false))
		}
		b.WriteByte('\n')
	}

	return t.withListScrollbar(b.String(), len(images), maxLines, startIdx)
}

func (t *TableView) RenderNetworks(networks []domain.NetworkItem, selectedIdx int) string {
	if len(networks) == 0 {
		return t.styles.MutedText.Render("No networks found.")
	}

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(networks), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(networks) {
		endIdx = len(networks)
	}

	visibleCount := endIdx - startIdx
	var b strings.Builder
	b.Grow((visibleCount + 1) * (t.width + 1))

	headers := fmt.Sprintf("%-14s %-25s %-12s %-10s %-18s %s", "NETWORK ID", "NAME", "DRIVER", "SCOPE", "SUBNET", "GATEWAY")
	b.WriteString(t.header(headers))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		n := networks[i]
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, n.ID, 14)
		row.WriteByte(' ')
		padWrite(&row, n.Name, 25)
		row.WriteByte(' ')
		padWrite(&row, n.Driver, 12)
		row.WriteByte(' ')
		padWrite(&row, n.Scope, 10)
		row.WriteByte(' ')
		padWrite(&row, n.Subnet, 18)
		row.WriteByte(' ')
		row.WriteString(n.Gateway)

		rowStr := row.String()
		if i == selectedIdx {
			b.WriteString(t.row(rowStr, true))
		} else {
			b.WriteString(t.row(rowStr, false))
		}
		b.WriteByte('\n')
	}

	return t.withListScrollbar(b.String(), len(networks), maxLines, startIdx)
}

func (t *TableView) RenderVolumes(volumes []domain.VolumeItem, selectedIdx int) string {
	if len(volumes) == 0 {
		return t.styles.MutedText.Render("No volumes found.")
	}

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(volumes), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(volumes) {
		endIdx = len(volumes)
	}

	visibleCount := endIdx - startIdx
	var b strings.Builder
	b.Grow((visibleCount + 1) * (t.width + 1))

	headers := fmt.Sprintf("%-30s %-10s %-10s %-22s %s", "VOLUME NAME", "DRIVER", "SIZE", "USED BY", "MOUNT POINT")
	b.WriteString(t.header(headers))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		v := volumes[i]
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, v.Name, 30)
		row.WriteByte(' ')
		padWrite(&row, v.Driver, 10)
		row.WriteByte(' ')
		padWrite(&row, formatVolumeSize(v.UsageBytes), 10)
		row.WriteByte(' ')
		padWrite(&row, volumeUsedByLabel(v), 22)
		row.WriteByte(' ')
		row.WriteString(truncateString(v.MountPoint, 36))

		rowStr := row.String()
		if i == selectedIdx {
			b.WriteString(t.row(rowStr, true))
		} else {
			b.WriteString(t.row(rowStr, false))
		}
		b.WriteByte('\n')
	}

	return t.withListScrollbar(b.String(), len(volumes), maxLines, startIdx)
}

func (t *TableView) RenderCompose(stacks []domain.ComposeStackItem, selectedIdx int) string {
	if len(stacks) == 0 {
		return t.styles.MutedText.Render("No docker-compose stacks detected.")
	}

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(stacks), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(stacks) {
		endIdx = len(stacks)
	}

	visibleCount := endIdx - startIdx
	var b strings.Builder
	b.Grow((visibleCount + 1) * (t.width + 1))

	headers := fmt.Sprintf("%-25s %-18s %s", "STACK NAME", "RUNNING / TOTAL", "CONTAINERS")
	b.WriteString(t.header(headers))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		st := stacks[i]
		var cNames []string
		for _, c := range st.Containers {
			cNames = append(cNames, c.Name)
		}

		countsStr := fmt.Sprintf("%d / %d", st.RunningCount, st.TotalContainers)
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, st.Name, 25)
		row.WriteByte(' ')
		padWrite(&row, countsStr, 18)
		row.WriteByte(' ')
		row.WriteString(strings.Join(cNames, ", "))

		rowStr := row.String()
		if i == selectedIdx {
			b.WriteString(t.row(rowStr, true))
		} else {
			b.WriteString(t.row(rowStr, false))
		}
		b.WriteByte('\n')
	}

	return t.withListScrollbar(b.String(), len(stacks), maxLines, startIdx)
}

func (t *TableView) RenderProcesses(procs []domain.ProcessItem, selectedIdx int) string {
	if len(procs) == 0 {
		return t.styles.MutedText.Render("No active processes.")
	}

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(procs), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(procs) {
		endIdx = len(procs)
	}

	visibleCount := endIdx - startIdx
	var b strings.Builder
	b.Grow((visibleCount + 1) * (t.width + 1))

	headers := fmt.Sprintf("%-10s %-12s %-10s %-10s %s", "PID", "USER", "CPU %", "MEM", "COMMAND")
	b.WriteString(t.header(headers))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		p := procs[i]
		cpuDisplay := p.CPU
		if cpuVal, err := strconv.ParseFloat(p.CPU, 64); err == nil {
			cpuDisplay = fmt.Sprintf("%.1f%%", cpuVal)
		} else if !strings.HasSuffix(p.CPU, "%") {
			cpuDisplay = p.CPU + "%"
		}
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, p.PID, 10)
		row.WriteByte(' ')
		padWrite(&row, p.User, 12)
		row.WriteByte(' ')
		padWrite(&row, cpuDisplay, 10)
		row.WriteByte(' ')
		padWrite(&row, p.Mem, 10)
		row.WriteByte(' ')
		row.WriteString(p.Command)

		rowStr := row.String()
		if i == selectedIdx {
			b.WriteString(t.row(rowStr, true))
		} else {
			b.WriteString(t.row(rowStr, false))
		}
		b.WriteByte('\n')
	}

	return t.withListScrollbar(b.String(), len(procs), maxLines, startIdx)
}

func (t *TableView) RenderFiles(files []domain.FileItem, selectedIdx int, selected map[int]bool, paneWidth, maxLines int) string {
	if len(files) == 0 {
		return t.styles.MutedText.Render("Directory is empty.")
	}

	if paneWidth <= 0 {
		paneWidth = t.width / 2
	}

	// Stretch the columns to fill the whole pane width: the NAME column flexes
	// to absorb the available space while SIZE/MODE/MODIFIED keep fixed widths.
	// A 2-char marker column is reserved at the left for multi-selection ticks.
	const sizeCol = 10
	const modeCol = 10
	const modCol = 16 // "2006-01-02 15:04"
	const markCol = 2
	nameCol := paneWidth - (markCol + sizeCol + 1 + modeCol + 1 + modCol)
	if nameCol < 6 {
		nameCol = 6
	}

	if maxLines < 1 {
		maxLines = 8
	}

	startIdx := calculateScrollOffset(selectedIdx, len(files), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(files) {
		endIdx = len(files)
	}

	visibleCount := endIdx - startIdx
	var b strings.Builder
	b.Grow((visibleCount + 1) * (paneWidth + 1))

	// Build header using strings.Builder to avoid fmt.Sprintf allocation
	var headerBuilder strings.Builder
	headerBuilder.Grow(paneWidth)
	padWrite(&headerBuilder, "NAME", nameCol)
	headerBuilder.WriteByte(' ')
	padWrite(&headerBuilder, "SIZE", sizeCol)
	headerBuilder.WriteByte(' ')
	padWrite(&headerBuilder, "MODE", modeCol)
	headerBuilder.WriteByte(' ')
	headerBuilder.WriteString("MODIFIED")

	headerStr := headerBuilder.String()
	b.WriteString(t.styles.TableHeader.Render(padLine(headerStr, paneWidth)))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		f := files[i]
		name := f.Name
		if f.IsDir && name != ".." {
			name += "/"
		}

		sizeStr := "<DIR>"
		if !f.IsDir {
			var sizeBuilder strings.Builder
			sizeBuilder.Grow(16)
			sizeBuilder.WriteString(strconv.FormatInt(f.Size, 10))
			sizeBuilder.WriteString(" B")
			sizeStr = sizeBuilder.String()
		}

		modStr := ""
		if !f.ModTime.IsZero() {
			modStr = f.ModTime.Format("2006-01-02 15:04")
		}

		// Multi-selection marker (plain ASCII); the cursor row is shown by the
		// row style instead, so the two cannot be confused.
		mark := "  "
		if selected != nil && selected[i] {
			mark = "* "
		}

		var rowBuilder strings.Builder
		rowBuilder.Grow(paneWidth)
		rowBuilder.WriteString(mark)
		padWrite(&rowBuilder, name, nameCol)
		rowBuilder.WriteByte(' ')
		padWrite(&rowBuilder, sizeStr, sizeCol)
		rowBuilder.WriteByte(' ')
		padWrite(&rowBuilder, f.Mode, modeCol)
		rowBuilder.WriteByte(' ')
		rowBuilder.WriteString(modStr)

		rowStr := rowBuilder.String()
		paddedRow := padLine(rowStr, paneWidth)

		var rowStyle lipgloss.Style
		if f.IsDir {
			rowStyle = t.styles.FileDir
		} else {
			rowStyle = t.styles.FileRegular
		}

		if i == selectedIdx {
			b.WriteString(t.styles.TableRowSelected.Render(paddedRow))
		} else {
			b.WriteString(rowStyle.Render(paddedRow))
		}
		b.WriteByte('\n')
	}

	// Pad with empty lines to ensure consistent height
	emptyLine := strings.Repeat(" ", paneWidth)
	for i := visibleCount + 1; i < maxLines+1; i++ {
		b.WriteString(emptyLine)
		b.WriteByte('\n')
	}

	return t.withListScrollbar(b.String(), len(files), maxLines, startIdx)
}

// padLine truncates s to width w (if longer) or right-pads it with spaces (if
// shorter) so the rendered line exactly fills the available width.
func padLine(s string, w int) string {
	if w <= 0 {
		return s
	}
	// Fast path: most callers pass a string already exactly w runes wide (rows
	// built with %-*s, or the blank padding line). Avoiding the []rune
	// conversion + string copy here eliminates the dominant per-row allocation in
	// the render hot path (runs on every ticker tick).
	if utf8.RuneCountInString(s) == w {
		return s
	}
	n := utf8.RuneCountInString(s)
	if n > w {
		runes := []rune(s)
		return string(runes[:w])
	}
	var b strings.Builder
	b.Grow(len(s) + (w - n))
	b.WriteString(s)
	for i := n; i < w; i++ {
		b.WriteByte(' ')
	}
	return b.String()
}

func truncateString(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	// Fast path: if byte length <= maxLen, rune count is also <= maxLen
	// (since each rune is at least 1 byte). Avoids []rune allocation.
	if len(s) <= maxLen {
		return s
	}
	runes := []rune(s)
	if len(runes) > maxLen {
		if maxLen > 3 {
			return string(runes[:maxLen-3]) + "..."
		}
		return string(runes[:maxLen])
	}
	return s
}

// volumeUsedByLabel summarizes which containers mount a volume, or flags it as
// an orphan when nothing does.
func volumeUsedByLabel(v domain.VolumeItem) string {
	switch len(v.UsedByContainers) {
	case 0:
		return "— ORPHAN"
	case 1:
		return v.UsedByContainers[0]
	default:
		return fmt.Sprintf("%s +%d", v.UsedByContainers[0], len(v.UsedByContainers)-1)
	}
}
