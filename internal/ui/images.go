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
	tabBar := m.styles.TabBar.Width(wsWidth).Render(strings.Join(tabRenders, " "))

	table := m.tableView.RenderImages(m.images, m.selectedIdx)

	var content string
	switch m.imageTab {
	case domain.ImageTabDetails:
		content = m.renderImageDetails(wsWidth)
	case domain.ImageTabHistory:
		content = m.renderImageHistory(wsWidth)
	case domain.ImageTabContainers:
		content = m.renderImageContainers(wsWidth)
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, "", table, "", content)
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

func (m *Model) renderImageHistory(wsWidth int) string {
	if len(m.images) == 0 || m.selectedIdx >= len(m.images) {
		return m.styles.MutedText.Render("Select an image to view its history.")
	}
	if len(m.imageHistory) == 0 {
		return m.styles.MutedText.Render("Loading image history…")
	}

	rows := make([]string, 0, len(m.imageHistory)+1)
	rows = append(rows, m.styles.TableHeader.Render(
		padLine(fmt.Sprintf("%-14s %-12s %-12s %s", "CREATED BY", "SIZE", "CREATED", "COMMENT"), wsWidth)))
	for i, h := range m.imageHistory {
		line := fmt.Sprintf("%-14s %-12s %-12s %s",
			truncateString(truncateString(h.CreatedBy, 200), 60),
			h.SizeStr,
			truncateString(h.Created, 10),
			truncateString(h.Comment, 30),
		)
		if i == m.selectedIdx {
			rows = append(rows, m.styles.TableRowSelected.Render(padLine(truncateString(line, wsWidth), wsWidth)))
		} else {
			rows = append(rows, m.styles.TableRow.Render(padLine(truncateString(line, wsWidth), wsWidth)))
		}
	}
	return strings.Join(rows, "\n")
}

func (m *Model) renderImageContainers(wsWidth int) string {
	if len(m.images) == 0 || m.selectedIdx >= len(m.images) {
		return m.styles.MutedText.Render("Select an image to view the containers using it.")
	}
	if len(m.imageContainers) == 0 {
		return m.styles.MutedText.Render("No running or stopped containers use this image.")
	}
	rows := make([]string, 0, len(m.imageContainers)+1)
	rows = append(rows, m.styles.TableHeader.Render(padLine(fmt.Sprintf("%-28s %s", "CONTAINER", "STATE"), wsWidth)))
	for _, c := range m.imageContainers {
		row := fmt.Sprintf("%-28s %s", truncateString(c.Name, 26), c.State)
		rows = append(rows, m.styles.TableRow.Render(padLine(truncateString(row, wsWidth), wsWidth)))
	}
	return strings.Join(rows, "\n")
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

func containersUsingText(items []domain.ContainerItem) string {
	if len(items) == 0 {
		return "No containers are using this image."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d container(s) using this image\n\n", len(items))
	fmt.Fprintf(&b, "%-14s %-28s %-12s %s\n", "ID", "NAME", "STATE", "STATUS")
	for _, c := range items {
		fmt.Fprintf(&b, "%-14s %-28s %-12s %s\n", c.ID, c.Name, c.State, c.Status)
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
