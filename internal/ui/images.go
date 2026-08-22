// images.go — the Images workspace: a tab bar (Details / History /
// Containers) over the selected image, mirroring the Containers workspace.
package ui

import (
	"fmt"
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
