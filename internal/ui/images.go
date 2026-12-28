// images.go — the Images workspace: a tab bar (Details / History /
// Containers) over the selected image, mirroring the Containers workspace.

package ui

import (
	"fmt"
	"regexp"
	"strings"

	"dockerman/internal/domain"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/lipgloss"
)

// renderImagesSection draws the tab bar plus the table and the tab-specific
// detail of the currently selected image.
func (m *Model) renderImagesSection() string {
	layout := m.computeLayout()
	wsWidth := layout.WorkspaceWidth

	tabs := domain.ImageTabs()
	tabRenders := make([]string, 0, len(tabs))
	for _, t := range tabs {
		if t == m.imageTab {
			tabRenders = append(tabRenders, m.styles.TabActive.Render(t.String()))
		} else {
			tabRenders = append(tabRenders, m.styles.TabInactive.Render(t.String()))
		}
	}
	tabBar := m.filterPromptRow(m.styles.TabBar.Width(wsWidth).Render(strings.Join(tabRenders, " ")), wsWidth, m.getCurrentSectionListLength())

	// Details keeps the entity list above the details block; the other tabs
	// are full workspaces that replace the list entirely.
	var content string
	switch m.imageTab {
	case domain.ImageTabDetails:
		dispImages := m.images
		imgSel := m.selectedIdx
		if idxs := m.currentListFilterIndices(); idxs != nil {
			dispImages = make([]domain.ImageItem, len(idxs))
			for i, ix := range idxs {
				dispImages[i] = m.images[ix]
			}
			imgSel = indexOfInt(idxs, m.selectedIdx)
		}
		var table string
		if len(dispImages) == 0 {
			table = m.listEmptyMessage(domain.SectionImages, "images")
		} else {
			table = m.tableView.RenderImages(dispImages, imgSel)
		}
		content = lipgloss.JoinVertical(lipgloss.Left, table, "", m.renderImageDetails(wsWidth))
	case domain.ImageTabHistory:
		content = m.renderImageHistory(wsWidth)
	case domain.ImageTabContainers:
		content = m.renderImageContainers(wsWidth)
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, content)
}

func (m *Model) renderImageDetails(wsWidth int) string {
	if len(m.images) == 0 || m.selectedIdx >= len(m.images) {
		return m.styles.MutedText.Render("Select an image to view its details.")
	}
	d := m.imageDetail
	if d.ID == "" {
		return m.styles.MutedText.Render("Loading image details…")
	}

	kv := func(k, v string) string {
		return fmt.Sprintf("  %s %s", m.styles.FieldKey.Render(k+":"), m.styles.FieldValue.Render(v))
	}

	var b strings.Builder
	b.WriteString(m.styles.TableHeader.Render(fmt.Sprintf("IMAGE DETAILS (%s):", d.Tag)))
	b.WriteString("\n")
	b.WriteString(kv("ID", truncateString(d.ID, wsWidth-8)))
	b.WriteString("\n")
	b.WriteString(kv("Tag", d.Tag))
	b.WriteString("\n")
	b.WriteString(kv("Digest", truncateString(d.Digest, wsWidth-10)))
	b.WriteString("\n")
	b.WriteString(kv("Platforms", d.Platforms))
	b.WriteString("\n")
	b.WriteString(kv("Created", d.Created))
	b.WriteString("\n")
	b.WriteString(kv("Parent", truncateString(d.Parent, wsWidth-10)))
	b.WriteString("\n")
	b.WriteString(kv("Layers", fmt.Sprintf("%d", len(d.Layers))))
	b.WriteString("\n")
	b.WriteString(kv("Containers using", fmt.Sprintf("%d", len(d.ContainersUsing))))
	return b.String()
}

// historyCommand extracts a human-readable command from a Docker history
// "created by" entry. Raw entries look like `/bin/sh -c apt-get install …` or
// `#(nop) COPY file:… in /usr/local/bin/`; the shell wrapper and the build
// step marker are noise for a human reader.
func historyCommand(createdBy string) string {
	s := strings.TrimSpace(createdBy)
	if idx := strings.Index(s, "/bin/sh -c"); idx >= 0 {
		s = s[idx+len("/bin/sh -c"):]
	}
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "#(nop)"))
	if s == "" {
		s = strings.TrimSpace(createdBy)
	}
	return s
}

func (m *Model) renderImageHistory(wsWidth int) string {
	if len(m.images) == 0 || m.selectedIdx >= len(m.images) {
		return m.styles.MutedText.Render("Select an image to view its history.")
	}
	if len(m.imageHistory) == 0 {
		return m.styles.MutedText.Render("Loading image history…")
	}

	// COMMAND takes all the width the fixed columns leave.
	cw := fitCols(wsWidth-2-3, []int{4, 10, 16, 20}, []int{4, 10, 16, 20}, 3)
	numW, sizeW, dateW, cmdW := cw[0], cw[1], cw[2], cw[3]

	maxLines := m.tableView.height - 3
	if maxLines < 5 {
		maxLines = 10
	}
	// History rows are not driven by selectedIdx (that selects the image);
	// window from the top unless content is long — use offset 0 windowed by height.
	total := len(m.imageHistory)
	start, end := 0, total
	if total > maxLines {
		start, end = WindowedRows(total, 0, maxLines)
	}

	header := m.styles.TableHeader.Render(
		padLine(fmt.Sprintf("%-*s %-*s %-*s %s", numW, "#", sizeW, "SIZE", dateW, "CREATED", "COMMAND"), wsWidth-2))
	hint := m.styles.MutedText.Render("  layer stack (newest first) · size is that layer only")
	var data []string
	for i := start; i < end; i++ {
		h := m.imageHistory[i]
		line := fmt.Sprintf("%-*d %-*s %-*s %s",
			numW, total-i,
			sizeW, h.SizeStr,
			dateW, truncateString(h.Created, dateW),
			truncateString(historyCommand(h.CreatedBy), cmdW),
		)
		data = append(data, m.styles.TableRow.Render(padLine(truncateString(line, wsWidth-2), wsWidth-2)))
	}
	content := header + "\n" + hint + "\n" + strings.Join(data, "\n")
	return WithAutoScrollbar(DefaultScrollbarStyles(m.styles), content, total, maxLines, start, 2)
}

func (m *Model) renderImageContainers(wsWidth int) string {
	if len(m.images) == 0 || m.selectedIdx >= len(m.images) {
		return m.styles.MutedText.Render("Select an image to view the containers using it.")
	}
	if len(m.imageContainers) == 0 {
		return m.styles.MutedText.Render("No running or stopped containers use this image.")
	}
	maxLines := m.tableView.height - 2
	if maxLines < 5 {
		maxLines = 10
	}
	total := len(m.imageContainers)
	start, end := 0, total
	if total > maxLines {
		start, end = WindowedRows(total, 0, maxLines)
	}
	var names []string
	for _, c := range m.imageContainers {
		names = append(names, c.Name)
	}
	nameW := fitCols(wsWidth-2-1, []int{12, 10}, []int{maxWidth(9, names...), 10}, 1)[0]
	header := m.styles.TableHeader.Render(padLine(fmt.Sprintf("%-*s %s", nameW, "CONTAINER", "STATE"), wsWidth-2))
	hint := m.styles.MutedText.Render("  containers that reference this image tag")
	var data []string
	for i := start; i < end; i++ {
		c := m.imageContainers[i]
		row := fmt.Sprintf("%-*s %s", nameW, truncateString(c.Name, nameW), c.State)
		data = append(data, m.styles.TableRow.Render(padLine(truncateString(row, wsWidth-2), wsWidth-2)))
	}
	content := header + "\n" + hint + "\n" + strings.Join(data, "\n")
	return WithAutoScrollbar(DefaultScrollbarStyles(m.styles), content, total, maxLines, start, 2)
}

// loadImageTabContentCmd fetches the data needed for the selected image's
// current tab.
func (m *Model) loadImageTabContentCmd() tea.Cmd {
	if len(m.images) == 0 || m.selectedIdx >= len(m.images) {
		return nil
	}
	img := m.images[m.selectedIdx]
	switch m.imageTab {
	case domain.ImageTabDetails:
		return m.dockerService.ImageDetailCmd(img.ID, img.Tag, true)
	case domain.ImageTabHistory:
		return m.dockerService.ImageHistoryCmd(img.ID, true)
	case domain.ImageTabContainers:
		return m.dockerService.ContainersUsingImageCmd(img.ID, true)
	}
	return nil
}

func imageHistoryText(rows []domain.ImageHistoryEntry) string {
	if len(rows) == 0 {
		return "No history available."
	}
	// The bar is scaled to the largest layer so the heavy steps of a build are
	// immediately visible (2.1).
	var maxSize int64
	for _, h := range rows {
		if h.Size > maxSize {
			maxSize = h.Size
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-16s %-18s %-10s %-14s %s\n", "LAYER", "CREATED", "SIZE", "SHARE", "CREATED BY")
	for _, h := range rows {
		id := h.ID
		if len(id) > 15 {
			id = id[:15]
		}
		fmt.Fprintf(&b, "%-16s %-18s %-10s %-14s %s\n",
			id, h.Created, h.SizeStr, asciiBar(h.Size, maxSize, 12), strings.TrimSpace(h.CreatedBy))
	}
	return b.String()
}

func imageLayersText(layers []domain.ImageLayer) string {
	if len(layers) == 0 {
		return "No layers available."
	}
	var maxSize int64
	for _, l := range layers {
		if l.Size > maxSize {
			maxSize = l.Size
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d layers\n\n", len(layers))
	for i, l := range layers {
		id := l.ID
		if len(id) > 19 {
			id = id[:19]
		}
		fmt.Fprintf(&b, "%3d. %-20s %-10s %s\n", i+1, id, l.SizeStr, asciiBar(l.Size, maxSize, 24))
		if l.CreatedBy != "" {
			fmt.Fprintf(&b, "     %s\n", strings.TrimSpace(l.CreatedBy))
		}
	}
	return b.String()
}

func imageDetailText(d domain.ImageDetail) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Image:       %s\n", orNone(d.Tag))
	fmt.Fprintf(&b, "ID:          %s\n", d.ID)
	fmt.Fprintf(&b, "Digest:      %s\n", orNone(d.Digest))
	fmt.Fprintf(&b, "Platform:    %s\n", orNone(d.Platforms))
	fmt.Fprintf(&b, "Created:     %s\n", orNone(d.Created))
	fmt.Fprintf(&b, "Parent:      %s\n", orNone(d.Parent))
	fmt.Fprintf(&b, "Used by:     %s\n", orNone(strings.Join(d.ContainersUsing, ", ")))
	fmt.Fprintf(&b, "Layers:      %d\n", len(d.Layers))
	if len(d.History) > 0 {
		b.WriteString("\nHISTORY\n")
		b.WriteString(imageHistoryText(d.History))
	}
	return b.String()
}

const (
	saveKindLogs   = ""
	saveKindEnv    = "env"
	saveKindReport = "report"

	saveKindDockerfile = "dockerfile"
	saveKindCompose    = "compose"
)

func sanitizeImageRepo(name string) string {
	// Remove tag and digest
	if i := strings.Index(name, ":"); i >= 0 {
		name = name[:i]
	}
	if i := strings.Index(name, "@"); i >= 0 {
		name = name[:i]
	}
	// Normalize for use as filename/repo
	name = strings.ToLower(name)
	// Replace spaces with dashes, but keep underscores
	name = strings.ReplaceAll(name, " ", "-")
	// Remove special characters except alphanumeric, dash, dot
	name = regexp.MustCompile(`[^a-z0-9._-]`).ReplaceAllString(name, "")
	if name == "" {
		return "committed-image"
	}
	return name
}

// sanitizeFilename creates a safe filename from a string, preserving case.
func sanitizeFilename(name string) string {
	// Remove special characters except alphanumeric, dash, underscore, dot
	name = regexp.MustCompile(`[^a-zA-Z0-9._-]`).ReplaceAllString(name, "")
	if name == "" {
		return "file"
	}
	return name
}
