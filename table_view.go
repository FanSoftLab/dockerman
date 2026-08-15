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

	headers := fmt.Sprintf("%-14s %-20s %-22s %-12s %-20s %s", "CONTAINER ID", "NAME", "IMAGE", "STATE", "PORTS", "IP ADDRESS")
	lines := make([]string, 0, 128)
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	startIdx := calculateScrollOffset(selectedIdx, len(containers), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(containers) {
		endIdx = len(containers)
	}

	for i := startIdx; i < endIdx; i++ {
		c := containers[i]
		stateStyle := t.styles.StatusStopped
		if c.State == "running" {
			stateStyle = t.styles.StatusRunning
		} else if c.State == "restarting" || c.State == "paused" {
			stateStyle = t.styles.StatusWarning
		}

		rowStr := fmt.Sprintf("%-14s %-20s %-22s %-12s %-20s %s",
			c.ID,
			truncateString(c.Name, 18),
			truncateString(c.Image, 20),
			stateStyle.Render(c.State),
			truncateString(c.Ports, 18),
			c.IPAddress,
		)

		if i == selectedIdx {
			lines = append(lines, t.styles.TableRowSelected.Render(truncateString(rowStr, t.width)))
		} else {
			lines = append(lines, t.styles.TableRow.Render(truncateString(rowStr, t.width)))
		}
	}

	return strings.Join(lines, "\n")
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

	headers := fmt.Sprintf("%-30s %-12s %-10s %s", "VOLUME NAME", "DRIVER", "SCOPE", "MOUNT POINT")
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
		rowStr := fmt.Sprintf("%-30s %-12s %-10s %s",
			truncateString(v.Name, 28),
			v.Driver,
			v.Scope,
			truncateString(v.MountPoint, 40),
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

	header := fmt.Sprintf("%-*s %-*s %-*s %s",
		nameCol, "NAME", sizeCol, "SIZE", modeCol, "MODE", "MODIFIED")
	lines := make([]string, 0, maxLines+1)
	lines = append(lines, t.styles.TableHeader.Render(padLine(truncateString(header, paneWidth), paneWidth)))

	if maxLines < 1 {
		maxLines = 8
	}

	startIdx := calculateScrollOffset(selectedIdx, len(files), maxLines)
	endIdx := startIdx + maxLines
	if endIdx > len(files) {
		endIdx = len(files)
	}

	for i := startIdx; i < endIdx; i++ {
		f := files[i]
		name := f.Name
		if f.IsDir && name != ".." {
			name += "/"
		}

		sizeStr := fmt.Sprintf("%d B", f.Size)
		if f.IsDir {
			sizeStr = "<DIR>"
		}

		modStr := ""
		if !f.ModTime.IsZero() {
			modStr = f.ModTime.Format("2006-01-02 15:04")
		}

		mark := "  "
		if selected != nil && selected[i] {
			mark = "✓ "
		}
		rowStr := fmt.Sprintf("%s%-*s %-*s %-*s %s",
			mark,
			nameCol, truncateString(name, nameCol),
			sizeCol, truncateString(sizeStr, sizeCol),
			modeCol, truncateString(f.Mode, modeCol),
			modStr,
		)

		// Directories are coloured differently from regular files so the two are
		// easy to tell apart at a glance.
		var rowStyle lipgloss.Style
		if f.IsDir {
			rowStyle = t.styles.FileDir
		} else {
			rowStyle = t.styles.FileRegular
		}

		if i == selectedIdx {
			lines = append(lines, t.styles.TableRowSelected.Render(padLine(rowStr, paneWidth)))
		} else {
			lines = append(lines, rowStyle.Render(padLine(rowStr, paneWidth)))
		}
	}

	// Pad with empty lines to ensure consistent height
	for len(lines) < maxLines+1 { // +1 for header
		lines = append(lines, strings.Repeat(" ", paneWidth))
	}

	return strings.Join(lines, "\n")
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
	runes := []rune(s)
	if len(runes) > maxLen {
		if maxLen > 3 {
			return string(runes[:maxLen-3]) + "..."
		}
		return string(runes[:maxLen])
	}
	return s
}
