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
	// sortCol is the zero-based column currently sorted; -1 means none.
	// sortAsc controls the direction glyph shown in the header.
	sortCol int
	sortAsc bool
	// headerText and headerStarts describe the last sortable header drawn:
	// its plain text and the column offset where each field begins. Mouse
	// clicks on the header are resolved against them.
	headerText   string
	headerStarts []int
}

// NewTableView creates a new table renderer with the given styles. The zero
// value has no sort column; call SetSort to enable header glyphs.
func NewTableView(styles Styles) *TableView {
	return &TableView{styles: styles, sortCol: -1, sortAsc: true}
}

func (t *TableView) SetDimensions(width, height int) {
	t.width = width
	t.height = height
}

// SetSort configures the active sort column and direction so table headers
// can show a clear ↑/↓ glyph next to the sorted field.
func (t *TableView) SetSort(col int, asc bool) {
	t.sortCol = col
	t.sortAsc = asc
}

// row renders a data row padded to the full table width so both the selection
// highlight and the row itself span the entire right-hand block. A thin accent
// mark on the left edge makes the active row obvious even on dim terminals.
func (t *TableView) row(s string, selected bool) string {
	mark := " "
	if selected {
		mark = "▌"
	}
	// Content area is width-1 for the mark; pad then prefix.
	bodyW := t.width - 1
	if bodyW < 1 {
		bodyW = t.width
		mark = ""
	}
	body := padLine(s, bodyW)
	if selected {
		return t.styles.TableRowSelected.Render(t.styles.AccentText.Render(mark) + body)
	}
	return t.styles.TableRow.Render(mark + body)
}

// header renders a column-header row padded to the full table width, with a
// leading spacer so columns line up under the selection mark of data rows.
func (t *TableView) header(s string) string {
	bodyW := t.width - 1
	if bodyW < 1 {
		bodyW = t.width
		return t.styles.TableHeader.Render(padLine(s, t.width))
	}
	return t.styles.TableHeader.Render(" " + padLine(s, bodyW))
}

// sortableHeader renders a header row and records where each column starts, so
// headerColumnAt can map a click back to the column. widths are the drawn
// column widths in sort-column order.
func (t *TableView) sortableHeader(s string, widths ...int) string {
	bodyW := t.width - 1
	if bodyW < 1 {
		bodyW = t.width
	}
	t.headerText = strings.TrimRight(padLine(s, bodyW), " ")
	t.headerStarts = t.headerStarts[:0]
	pos := 0
	for _, w := range widths {
		t.headerStarts = append(t.headerStarts, pos)
		pos += w + colGap
	}
	return t.header(s)
}

// headerColumnAt returns the column drawn at offset x of the last sortable
// header, or -1. The gap after a column belongs to that column.
func (t *TableView) headerColumnAt(x int) int {
	if x < 0 || x >= lipgloss.Width(t.headerText) {
		return -1
	}
	col := -1
	for i, start := range t.headerStarts {
		if x >= start {
			col = i
		}
	}
	return col
}

// colHeader returns the display label for a column, appending a sort glyph
// when this column is the active sort key.
func (t *TableView) colHeader(label string, colIdx int) string {
	if t.sortCol != colIdx {
		return label
	}
	if t.sortAsc {
		return label + " ↑"
	}
	return label + " ↓"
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
	// The header (title row + rule) sits above the data window: give each of
	// its rows a track cell so the thumb lines up with the data rows.
	headRows := lipgloss.Height(t.header("x"))
	bar = strings.Repeat(styles.Track.Render("│")+"\n", headRows) + bar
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

	bodyW := t.width - 1
	if bodyW < 20 {
		bodyW = t.width
	}
	// Preferred widths are [ID 8, IMAGE 16, STATE 12, PORTS 14, IP 12]; the
	// trailing flexible slot from distributeCols is reassigned to NAME, the
	// column users scan by (compose-style names truncate first otherwise).
	// STATE gets 12 so "◐ restarting" (12 runes) fits instead of clipping
	// exactly when the state differs from running.
	cols := distributeCols(bodyW, []int{12, 16, 12, 14, 15}, 6)
	idW, nameW, imgW, stateW, portsW, ipW := cols[0], cols[5], cols[1], cols[2], cols[3], cols[4]
	// A wide terminal leaves NAME far wider than any name. Hand the spare
	// columns to IMAGE and PORTS, which truncate first; IP takes the rest.
	{
		var longName, longImg, longPorts int
		for _, c := range containers {
			longName = max(longName, lipgloss.Width(c.Name))
			longImg = max(longImg, lipgloss.Width(shortImageName(c.Image)))
			longPorts = max(longPorts, lipgloss.Width(c.Ports))
		}
		longName = max(longName, 8)
		if spare := nameW - longName; spare > 0 {
			nameW = longName
			give := func(w *int, want int) {
				if d := min(spare, want-*w); d > 0 {
					*w += d
					spare -= d
				}
			}
			give(&imgW, longImg)
			give(&portsW, longPorts)
			ipW += spare
		}
	}

	// Pre-render header
	var hdr strings.Builder
	hdr.Grow(t.width)
	padWrite(&hdr, t.colHeader("CONTAINER ID", 0), idW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("NAME", 1), nameW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("IMAGE", 2), imgW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("STATE", 3), stateW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("PORTS", 4), portsW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("IP ADDRESS", 5), ipW)
	b.WriteString(t.sortableHeader(hdr.String(), idW, nameW, imgW, stateW, portsW, ipW))
	b.WriteByte('\n')

	// Pre-compute state strings for common states to avoid per-row style.Render
	runningState := t.styles.StatusRunning.Render(padLine("● running", stateW))
	restartingState := t.styles.StatusWarning.Render(padLine("◐ restarting", stateW))
	pausedState := t.styles.StatusWarning.Render(padLine("◐ paused", stateW))
	stoppedStateBase := padLine("○ ", stateW) // base for other stopped states

	// Reusable row builder to avoid per-row allocation
	var row strings.Builder

	for i := startIdx; i < endIdx; i++ {
		c := containers[i]

		// Select pre-rendered state or render on the fly for less common states
		var state string
		switch c.State {
		case "running":
			state = runningState
		case "restarting":
			state = restartingState
		case "paused":
			state = pausedState
		case "":
			state = t.styles.StatusStopped.Render(stoppedStateBase)
		default:
			state = t.styles.StatusStopped.Render(padLine("○ "+c.State, stateW))
		}

		row.Reset()
		row.Grow(t.width)
		padWrite(&row, c.ID, idW)
		writeGap(&row)
		padWrite(&row, c.Name, nameW)
		writeGap(&row)
		padWrite(&row, shortImageName(c.Image), imgW)
		writeGap(&row)
		row.WriteString(state)
		writeGap(&row)
		padWrite(&row, c.Ports, portsW)
		writeGap(&row)
		padWrite(&row, c.IPAddress, ipW)

		b.WriteString(t.row(row.String(), i == selectedIdx))
		b.WriteByte('\n')
	}
	return t.withListScrollbar(b.String(), len(containers), maxLines, startIdx)
}

// shortImageName trims a fully-qualified image reference to its display form:
// the registry prefix (and everything before the last path segment) is dropped
// so the useful repo:tag tail fits the narrow IMAGE column. E.g.
// "ghcr.io/org/app:1.2" renders as "app:1.2"; the full reference remains in
// the detail pane and inspect output.
func shortImageName(ref string) string {
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		ref = ref[i+1:]
	}
	return ref
}

// padWrite appends s truncated (with ellipsis) to width runes, or right-padded
// with spaces to exactly width runes.
func padWrite(b *strings.Builder, s string, width int) {
	if width <= 0 {
		return
	}
	// Fast path for ASCII strings (most container fields): avoid []rune allocation.
	// If all bytes are < 0x80, byte length == rune count.
	isASCII := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			isASCII = false
			break
		}
	}
	if isASCII {
		if len(s) > width {
			if width == 1 {
				b.WriteRune('…')
				return
			}
			b.WriteString(s[:width-1])
			b.WriteRune('…')
			return
		}
		b.WriteString(s)
		if n := width - len(s); n > 0 {
			b.WriteString(spaces(n))
		}
		return
	}
	// Fallback for non-ASCII: use rune-based logic.
	runes := []rune(s)
	if len(runes) > width {
		if width == 1 {
			b.WriteRune('…')
			return
		}
		b.WriteString(string(runes[:width-1]))
		b.WriteRune('…')
		return
	}
	b.WriteString(s)
	if n := width - len(runes); n > 0 {
		b.WriteString(strings.Repeat(" ", n))
	}
}

// spaces returns a string of n spaces, using a small cache to avoid allocations.
func spaces(n int) string {
	// Common small widths are cached.
	const maxCached = 64
	if n <= maxCached {
		return spaceCache[n]
	}
	return strings.Repeat(" ", n)
}

// spaceCache holds pre-computed space strings for common widths.
var spaceCache [65]string

func init() {
	for i := 0; i <= 64; i++ {
		spaceCache[i] = strings.Repeat(" ", i)
	}
}

// padWriteRight is like padWrite but left-pads so numbers/sizes align on the right.
func padWriteRight(b *strings.Builder, s string, width int) {
	if width <= 0 {
		return
	}
	// Fast path for ASCII strings.
	isASCII := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			isASCII = false
			break
		}
	}
	if isASCII {
		if len(s) > width {
			if width == 1 {
				b.WriteRune('…')
				return
			}
			b.WriteString(s[:width-1])
			b.WriteRune('…')
			return
		}
		if n := width - len(s); n > 0 {
			b.WriteString(spaces(n))
		}
		b.WriteString(s)
		return
	}
	// Fallback for non-ASCII.
	runes := []rune(s)
	if len(runes) > width {
		if width == 1 {
			b.WriteRune('…')
			return
		}
		b.WriteString(string(runes[:width-1]))
		b.WriteRune('…')
		return
	}
	if n := width - len(runes); n > 0 {
		b.WriteString(spaces(n))
	}
	b.WriteString(s)
}

// colGap is the number of spaces between table columns.
const colGap = 2

// distributeCols allocates widths for a flexible last column. fixed is a list
// of preferred widths for leading columns; the remainder of total goes to the
// trailing flexible column (min 6). When the table is narrow, fixed columns
// shrink proportionally but never below minFixed.
func distributeCols(total int, fixed []int, minFixed int) []int {
	if minFixed < 4 {
		minFixed = 4
	}
	n := len(fixed)
	out := make([]int, n+1)
	need := 0
	for i, w := range fixed {
		if w < minFixed {
			w = minFixed
		}
		out[i] = w
		need += w
	}
	need += colGap * n // gaps between fixed cols and before flex
	flex := total - need
	if flex < 6 {
		// Shrink fixed columns from the right until flex fits.
		deficit := 6 - flex
		for i := n - 1; i >= 0 && deficit > 0; i-- {
			can := out[i] - minFixed
			if can <= 0 {
				continue
			}
			if can > deficit {
				can = deficit
			}
			out[i] -= can
			deficit -= can
		}
		flex = total - (sumInts(out[:n]) + colGap*n)
		if flex < 4 {
			flex = 4
		}
	}
	out[n] = flex
	return out
}

func sumInts(a []int) int {
	s := 0
	for _, v := range a {
		s += v
	}
	return s
}

// writeGap appends the standard column gap (constant 2 spaces).
// Uses pre-computed spaceCache to avoid repeated allocations.
func writeGap(b *strings.Builder) {
	b.WriteString(spaceCache[colGap])
}

// selectionMark returns a left-edge indicator for the active row.
func (t *TableView) selectionMark(selected bool) string {
	if selected {
		return t.styles.AccentText.Render("▌")
	}
	return " "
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

	bodyW := t.width - 1
	if bodyW < 20 {
		bodyW = t.width
	}
	// TAG is the column users read, so it takes the flexible width.
	cols := distributeCols(bodyW, []int{12, 10, 18}, 6)
	idW, sizeW, createdW, tagW := cols[0], cols[1], cols[2], cols[3]
	// On a narrow table keep the date and drop the time, so TAG gets room.
	if tagW < 24 && createdW > 12 {
		tagW += createdW - 12
		createdW = 12
	}
	if tagW < 16 && idW > 8 {
		tagW += idW - 8
		idW = 8
	}

	var hdr strings.Builder
	padWrite(&hdr, t.colHeader("IMAGE ID", 0), idW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("TAG", 1), tagW)
	writeGap(&hdr)
	padWriteRight(&hdr, t.colHeader("SIZE", 2), sizeW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("CREATED AT", 3), createdW)
	b.WriteString(t.sortableHeader(hdr.String(), idW, tagW, sizeW, createdW))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		img := images[i]
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, img.ID, idW)
		writeGap(&row)
		padWrite(&row, img.Tag, tagW)
		writeGap(&row)
		padWriteRight(&row, img.Size, sizeW)
		writeGap(&row)
		created := img.CreatedAt
		if createdW < 16 && len(created) > 10 {
			created = created[:10]
		}
		padWrite(&row, created, createdW)
		b.WriteString(t.row(row.String(), i == selectedIdx))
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

	bodyW := t.width - 1
	if bodyW < 20 {
		bodyW = t.width
	}
	cols := distributeCols(bodyW, []int{12, 18, 10, 8, 16}, 5)
	idW, nameW, drvW, scopeW, subnetW, gwW := cols[0], cols[1], cols[2], cols[3], cols[4], cols[5]

	var hdr strings.Builder
	padWrite(&hdr, t.colHeader("NETWORK ID", 0), idW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("NAME", 1), nameW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("DRIVER", 2), drvW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("SCOPE", 3), scopeW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("SUBNET", 4), subnetW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("GATEWAY", 5), gwW)
	b.WriteString(t.sortableHeader(hdr.String(), idW, nameW, drvW, scopeW, subnetW, gwW))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		n := networks[i]
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, n.ID, idW)
		writeGap(&row)
		padWrite(&row, n.Name, nameW)
		writeGap(&row)
		padWrite(&row, n.Driver, drvW)
		writeGap(&row)
		padWrite(&row, n.Scope, scopeW)
		writeGap(&row)
		padWrite(&row, n.Subnet, subnetW)
		writeGap(&row)
		padWrite(&row, n.Gateway, gwW)
		b.WriteString(t.row(row.String(), i == selectedIdx))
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

	bodyW := t.width - 1
	if bodyW < 20 {
		bodyW = t.width
	}
	cols := distributeCols(bodyW, []int{22, 8, 10, 16}, 5)
	nameW, drvW, sizeW, usedW, mountW := cols[0], cols[1], cols[2], cols[3], cols[4]
	// Volume names (often 64-char hashes) matter more than the mount point:
	// let NAME grow into the mount column, keeping at least 20 columns there.
	{
		longName := 0
		for _, v := range volumes {
			longName = max(longName, lipgloss.Width(v.Name))
		}
		if d := min(longName-nameW, mountW-20); d > 0 {
			nameW += d
			mountW -= d
		}
	}

	var hdr strings.Builder
	padWrite(&hdr, t.colHeader("VOLUME NAME", 0), nameW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("DRIVER", 1), drvW)
	writeGap(&hdr)
	padWriteRight(&hdr, t.colHeader("SIZE", 2), sizeW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("USED BY", 3), usedW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("MOUNT POINT", 4), mountW)
	b.WriteString(t.sortableHeader(hdr.String(), nameW, drvW, sizeW, usedW, mountW))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		v := volumes[i]
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, v.Name, nameW)
		writeGap(&row)
		padWrite(&row, v.Driver, drvW)
		writeGap(&row)
		padWriteRight(&row, formatVolumeSize(v.UsageBytes), sizeW)
		writeGap(&row)
		padWrite(&row, volumeUsedByLabel(v), usedW)
		writeGap(&row)
		padWrite(&row, v.MountPoint, mountW)
		b.WriteString(t.row(row.String(), i == selectedIdx))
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

	bodyW := t.width - 1
	if bodyW < 20 {
		bodyW = t.width
	}
	cols := distributeCols(bodyW, []int{20, 14}, 6)
	nameW, countsW, svcW := cols[0], cols[1], cols[2]

	var hdr strings.Builder
	padWrite(&hdr, t.colHeader("STACK NAME", 0), nameW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("RUNNING/TOTAL", 1), countsW)
	writeGap(&hdr)
	padWrite(&hdr, t.colHeader("SERVICES", 2), svcW)
	b.WriteString(t.sortableHeader(hdr.String(), nameW, countsW, svcW))
	b.WriteByte('\n')

	for i := startIdx; i < endIdx; i++ {
		st := stacks[i]
		var svcNames []string
		for _, s := range st.Services {
			svcNames = append(svcNames, s.Name)
		}
		// Prefer explicit services list; fall back to container-derived names.
		svcStr := strings.Join(svcNames, ", ")
		if svcStr == "" {
			var cNames []string
			for _, c := range st.Containers {
				cNames = append(cNames, c.Name)
			}
			svcStr = strings.Join(cNames, ", ")
		}

		countsStr := fmt.Sprintf("%d / %d", st.RunningCount, st.TotalContainers)
		var row strings.Builder
		row.Grow(t.width)
		padWrite(&row, st.Name, nameW)
		writeGap(&row)
		padWrite(&row, countsStr, countsW)
		writeGap(&row)
		padWrite(&row, svcStr, svcW)
		b.WriteString(t.row(row.String(), i == selectedIdx))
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

	bodyW := t.width - 1
	if bodyW < 20 {
		bodyW = t.width
	}
	cols := distributeCols(bodyW, []int{8, 10, 8, 8}, 5)
	pidW, userW, cpuW, memW, cmdW := cols[0], cols[1], cols[2], cols[3], cols[4]

	var hdr strings.Builder
	padWrite(&hdr, "PID", pidW)
	writeGap(&hdr)
	padWrite(&hdr, "USER", userW)
	writeGap(&hdr)
	padWriteRight(&hdr, "CPU %", cpuW)
	writeGap(&hdr)
	padWriteRight(&hdr, "MEM", memW)
	writeGap(&hdr)
	padWrite(&hdr, "COMMAND", cmdW)
	b.WriteString(t.header(hdr.String()))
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
		padWrite(&row, p.PID, pidW)
		writeGap(&row)
		padWrite(&row, p.User, userW)
		writeGap(&row)
		padWriteRight(&row, cpuDisplay, cpuW)
		writeGap(&row)
		padWriteRight(&row, p.Mem, memW)
		writeGap(&row)
		padWrite(&row, p.Command, cmdW)
		b.WriteString(t.row(row.String(), i == selectedIdx))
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

	if maxLines < 1 {
		maxLines = 8
	}

	// Reserve 2 columns for the list scrollbar (gap + bar) when the directory
	// is longer than the window. Otherwise JoinHorizontal overflows the pane
	// width, lipgloss wraps each row, and the track/thumb "jumps" into the
	// middle of the file list (the bug visible in the dual-pane Files tab).
	needBar := len(files) > maxLines
	contentWidth := paneWidth
	if needBar {
		contentWidth = paneWidth - 2
		if contentWidth < 16 {
			contentWidth = 16
		}
	}

	// Stretch the columns to fill the content width: the NAME column flexes
	// to absorb the available space while SIZE/MODE/MODIFIED keep fixed widths.
	// A 2-char marker column is reserved at the left for multi-selection ticks.
	const sizeCol = 10
	const modeCol = 10
	const modCol = 16 // "2006-01-02 15:04"
	const markCol = 2
	nameCol := contentWidth - (markCol + sizeCol + 1 + modeCol + 1 + modCol)
	if nameCol < 6 {
		nameCol = 6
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
	b.WriteString(t.styles.TableHeader.Render(padLine(headerStr, contentWidth)))
	b.WriteByte('\n')

	// Reusable row builder to avoid per-row allocation
	var rowBuilder strings.Builder

	for i := startIdx; i < endIdx; i++ {
		f := files[i]
		name := f.Name
		if f.IsDir && name != ".." {
			name += "/"
		}

		var sizeStr string
		if f.IsDir {
			sizeStr = "<DIR>"
		} else {
			// Format size directly without intermediate builder for small values
			sizeStr = strconv.FormatInt(f.Size, 10) + " B"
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

		rowBuilder.Reset()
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
		paddedRow := padLine(rowStr, contentWidth)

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
	emptyLine := strings.Repeat(" ", contentWidth)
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
	// Fast path for ASCII strings: byte length == rune count
	isASCII := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			isASCII = false
			break
		}
	}
	if isASCII {
		if len(s) == w {
			return s
		}
		if len(s) > w {
			return s[:w]
		}
		// pad with spaces
		return s + spaces(w-len(s))
	}
	// Fallback for non-ASCII: use rune-based logic
	n := utf8.RuneCountInString(s)
	if n == w {
		return s
	}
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
	// Fast path for ASCII strings: byte length == rune count
	isASCII := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			isASCII = false
			break
		}
	}
	if isASCII {
		if maxLen > 3 {
			return s[:maxLen-3] + "..."
		}
		return s[:maxLen]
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

// fitCols splits total columns (gaps not included) among table columns.
// Every column gets at least minW[i]; spare width then goes one column at a
// time to columns whose content (wantW[i]) is wider than they are, and what
// is still left goes to the flex column. On a narrow table, columns shrink
// from the widest down to 4 so the row still fits.
func fitCols(total int, minW, wantW []int, flex int) []int {
	w := make([]int, len(minW))
	copy(w, minW)
	spare := total - sumInts(w)
	for spare < 0 {
		widest := 0
		for i := range w {
			if w[i] > w[widest] {
				widest = i
			}
		}
		if w[widest] <= 4 {
			break
		}
		w[widest]--
		spare++
	}
	for spare > 0 {
		grew := false
		for i := range w {
			if spare > 0 && w[i] < wantW[i] {
				w[i]++
				spare--
				grew = true
			}
		}
		if !grew {
			break
		}
	}
	if spare > 0 && flex >= 0 && flex < len(w) {
		w[flex] += spare
	}
	return w
}

// maxWidth returns the widest display width among ss, at least floor.
func maxWidth(floor int, ss ...string) int {
	for _, s := range ss {
		if w := lipgloss.Width(s); w > floor {
			floor = w
		}
	}
	return floor
}
