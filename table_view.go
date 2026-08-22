// table_view.go
package main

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

func calculateScrollOffset(selectedIdx, totalItems, maxLines int) int {
	if totalItems <= maxLines || maxLines <= 0 {
		return 0
	}
	if selectedIdx < 0 {
		return 0
	}
	if selectedIdx >= totalItems {
		selectedIdx = totalItems - 1
	}

	offset := 0
	if selectedIdx >= maxLines {
		offset = selectedIdx - maxLines + 1
	}
	return offset
}

func (t *TableView) RenderContainers(containers []ContainerItem, selectedIdx int) string {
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
	b.WriteString(t.styles.TableHeader.Render(truncateString(headers, t.width)))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		c := containers[i]
		stateStyle := t.styles.StatusStopped
		if c.State == "running" {
			stateStyle = t.styles.StatusRunning
		} else if c.State == "restarting" || c.State == "paused" {
			stateStyle = t.styles.StatusWarning
		}

		state := stateStyle.Render(c.State)

		var row strings.Builder
		row.Grow(t.width)
		writePadded(&row, c.ID, 14)
		row.WriteByte(' ')
		writePaddedTrunc(&row, c.Name, 18)
		row.WriteByte(' ')
		writePaddedTrunc(&row, c.Image, 20)
		row.WriteByte(' ')
		writePadded(&row, state, 12)
		row.WriteByte(' ')
		writePaddedTrunc(&row, c.Ports, 18)
		row.WriteByte(' ')
		row.WriteString(c.IPAddress)

		rowStr := row.String()
		if i == selectedIdx {
			b.WriteString(t.styles.TableRowSelected.Render(truncateString(rowStr, t.width)))
		} else {
			b.WriteString(t.styles.TableRow.Render(truncateString(rowStr, t.width)))
		}
		b.WriteByte('\n')
	}

	return b.String()
}

func writePadded(b *strings.Builder, s string, width int) {
	runes := []rune(s)
	if len(runes) >= width {
		b.WriteString(string(runes[:width]))
		return
	}
	b.WriteString(s)
	b.WriteString(strings.Repeat(" ", width-len(runes)))
}

func writePaddedTrunc(b *strings.Builder, s string, width int) {
	runes := []rune(s)
	if len(runes) > width {
		b.WriteString(string(runes[:width]))
		return
	}
	b.WriteString(s)
	b.WriteString(strings.Repeat(" ", width-len(runes)))
}

func (t *TableView) RenderImages(images []ImageItem, selectedIdx int) string {
	if len(images) == 0 {
		return t.styles.MutedText.Render("No images found.")
	}

	headers := fmt.Sprintf("%-14s %-40s %-15s %s", "IMAGE ID", "TAG", "SIZE", "CREATED AT")
	lines := make([]string, 0, 128)
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(images), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(images) {
		endIdx = len(images)
	}

	for i := startIdx; i < endIdx; i++ {
		img := images[i]
		rowStr := fmt.Sprintf("%-14s %-40s %-15s %s",
			img.ID,
			truncateString(img.Tag, 38),
			img.Size,
			img.CreatedAt,
		)

		if i == selectedIdx {
			lines = append(lines, t.styles.TableRowSelected.Render(truncateString(rowStr, t.width)))
		} else {
			lines = append(lines, t.styles.TableRow.Render(truncateString(rowStr, t.width)))
		}
	}

	return strings.Join(lines, "\n")
}

func (t *TableView) RenderNetworks(networks []NetworkItem, selectedIdx int) string {
	if len(networks) == 0 {
		return t.styles.MutedText.Render("No networks found.")
	}

	headers := fmt.Sprintf("%-14s %-25s %-12s %-10s %-18s %s", "NETWORK ID", "NAME", "DRIVER", "SCOPE", "SUBNET", "GATEWAY")
	lines := make([]string, 0, 128)
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(networks), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(networks) {
		endIdx = len(networks)
	}

	for i := startIdx; i < endIdx; i++ {
		n := networks[i]
		rowStr := fmt.Sprintf("%-14s %-25s %-12s %-10s %-18s %s",
			n.ID,
			truncateString(n.Name, 23),
			n.Driver,
			n.Scope,
			n.Subnet,
			n.Gateway,
		)

		if i == selectedIdx {
			lines = append(lines, t.styles.TableRowSelected.Render(truncateString(rowStr, t.width)))
		} else {
			lines = append(lines, t.styles.TableRow.Render(truncateString(rowStr, t.width)))
		}
	}

	return strings.Join(lines, "\n")
}

func (t *TableView) RenderVolumes(volumes []VolumeItem, selectedIdx int) string {
	if len(volumes) == 0 {
		return t.styles.MutedText.Render("No volumes found.")
	}

	headers := fmt.Sprintf("%-30s %-10s %-10s %-22s %s", "VOLUME NAME", "DRIVER", "SIZE", "USED BY", "MOUNT POINT")
	lines := make([]string, 0, 128)
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(volumes), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(volumes) {
		endIdx = len(volumes)
	}

	for i := startIdx; i < endIdx; i++ {
		v := volumes[i]
		rowStr := fmt.Sprintf("%-30s %-10s %-10s %-22s %s",
			truncateString(v.Name, 28),
			truncateString(v.Driver, 9),
			formatVolumeSize(v.UsageBytes),
			truncateString(volumeUsedByLabel(v), 21),
			truncateString(v.MountPoint, 36),
		)

		if i == selectedIdx {
			lines = append(lines, t.styles.TableRowSelected.Render(truncateString(rowStr, t.width)))
		} else {
			lines = append(lines, t.styles.TableRow.Render(truncateString(rowStr, t.width)))
		}
	}

	return strings.Join(lines, "\n")
}

func (t *TableView) RenderCompose(stacks []ComposeStackItem, selectedIdx int) string {
	if len(stacks) == 0 {
		return t.styles.MutedText.Render("No docker-compose stacks detected.")
	}

	headers := fmt.Sprintf("%-25s %-18s %s", "STACK NAME", "RUNNING / TOTAL", "CONTAINERS")
	lines := make([]string, 0, 128)
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(stacks), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(stacks) {
		endIdx = len(stacks)
	}

	for i := startIdx; i < endIdx; i++ {
		st := stacks[i]
		var cNames []string
		for _, c := range st.Containers {
			cNames = append(cNames, c.Name)
		}

		countsStr := fmt.Sprintf("%d / %d", st.RunningCount, st.TotalContainers)
		rowStr := fmt.Sprintf("%-25s %-18s %s",
			truncateString(st.Name, 23),
			countsStr,
			strings.Join(cNames, ", "),
		)

		if i == selectedIdx {
			lines = append(lines, t.styles.TableRowSelected.Render(truncateString(rowStr, t.width)))
		} else {
			lines = append(lines, t.styles.TableRow.Render(truncateString(rowStr, t.width)))
		}
	}

	return strings.Join(lines, "\n")
}

func (t *TableView) RenderProcesses(procs []ProcessItem, selectedIdx int) string {
	if len(procs) == 0 {
		return t.styles.MutedText.Render("No active processes.")
	}

	headers := fmt.Sprintf("%-10s %-12s %-10s %-10s %s", "PID", "USER", "CPU %", "MEM", "COMMAND")
	lines := make([]string, 0, 128)
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(procs), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(procs) {
		endIdx = len(procs)
	}

	for i := startIdx; i < endIdx; i++ {
		p := procs[i]
		cpuDisplay := p.CPU
		if cpuVal, err := strconv.ParseFloat(p.CPU, 64); err == nil {
			cpuDisplay = fmt.Sprintf("%.1f%%", cpuVal)
		} else if !strings.HasSuffix(p.CPU, "%") {
			cpuDisplay = p.CPU + "%"
		}
		rowStr := fmt.Sprintf("%-10s %-12s %-10s %-10s %s",
			p.PID,
			truncateString(p.User, 10),
			cpuDisplay,
			p.Mem,
			p.Command,
		)

		if i == selectedIdx {
			lines = append(lines, t.styles.TableRowSelected.Render(truncateString(rowStr, t.width)))
		} else {
			lines = append(lines, t.styles.TableRow.Render(truncateString(rowStr, t.width)))
		}
	}

	return strings.Join(lines, "\n")
}

func (t *TableView) RenderFiles(files []FileItem, selectedIdx int, selected map[int]bool, paneWidth, maxLines int) string {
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
	writePadded(&headerBuilder, "NAME", nameCol)
	headerBuilder.WriteByte(' ')
	writePadded(&headerBuilder, "SIZE", sizeCol)
	headerBuilder.WriteByte(' ')
	writePadded(&headerBuilder, "MODE", modeCol)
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
			// Avoid fmt.Sprintf by building manually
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
		writePaddedTrunc(&rowBuilder, name, nameCol)
		rowBuilder.WriteByte(' ')
		writePaddedTrunc(&rowBuilder, sizeStr, sizeCol)
		rowBuilder.WriteByte(' ')
		writePaddedTrunc(&rowBuilder, f.Mode, modeCol)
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

	return b.String()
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
func volumeUsedByLabel(v VolumeItem) string {
	switch len(v.UsedByContainers) {
	case 0:
		return "— ORPHAN"
	case 1:
		return v.UsedByContainers[0]
	default:
		return fmt.Sprintf("%s +%d", v.UsedByContainers[0], len(v.UsedByContainers)-1)
	}
}
