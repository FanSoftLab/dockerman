package main

import (
	"fmt"
	"strings"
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

func (t *TableView) RenderContainers(containers []ContainerItem, selectedIdx int) string {
	if len(containers) == 0 {
		return t.styles.MutedText.Render("No containers found.")
	}

	headers := fmt.Sprintf("%-14s %-20s %-22s %-12s %-20s %s", "CONTAINER ID", "NAME", "IMAGE", "STATE", "PORTS", "IP ADDRESS")
	var lines []string
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	for i, c := range containers {
		if len(lines) >= maxLines {
			break
		}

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
	var lines []string
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	for i, img := range images {
		if len(lines) >= maxLines {
			break
		}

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
	var lines []string
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	for i, n := range networks {
		if len(lines) >= maxLines {
			break
		}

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
	var lines []string
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	for i, v := range volumes {
		if len(lines) >= maxLines {
			break
		}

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
	var lines []string
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	for i, st := range stacks {
		if len(lines) >= maxLines {
			break
		}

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
	var lines []string
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, t.width)))

	maxLines := t.height - 2
	if maxLines < 1 {
		maxLines = 10
	}

	for i, p := range procs {
		if len(lines) >= maxLines {
			break
		}

		rowStr := fmt.Sprintf("%-10s %-12s %-10s %-10s %s",
			p.PID,
			truncateString(p.User, 10),
			p.CPU,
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

func (t *TableView) RenderFiles(files []FileItem, selectedIdx int, paneWidth int) string {
	if len(files) == 0 {
		return t.styles.MutedText.Render("Directory is empty.")
	}

	if paneWidth <= 0 {
		paneWidth = t.width / 2
	}

	headers := fmt.Sprintf("%-22s %-10s %-10s %s", "NAME", "SIZE", "MODE", "MODIFIED")
	var lines []string
	lines = append(lines, t.styles.TableHeader.Render(truncateString(headers, paneWidth)))

	maxLines := t.height - 4
	if maxLines < 1 {
		maxLines = 8
	}

	for i, f := range files {
		if len(lines) >= maxLines {
			break
		}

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

		rowStr := fmt.Sprintf("%-22s %-10s %-10s %s",
			truncateString(name, 20),
			sizeStr,
			f.Mode,
			modStr,
		)

		if i == selectedIdx {
			lines = append(lines, t.styles.TableRowSelected.Render(truncateString(rowStr, paneWidth)))
		} else {
			lines = append(lines, t.styles.TableRow.Render(truncateString(rowStr, paneWidth)))
		}
	}

	return strings.Join(lines, "\n")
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
