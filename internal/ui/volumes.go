// volumes.go — the Volumes workspace: tabs for Details and Files browser.

package ui

import (
	"fmt"
	"strings"

	"dockerman/internal/domain"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/lipgloss"
)

// renderVolumesSection draws the tab bar plus the content for the selected tab.
func (m *Model) renderVolumesSection() string {
	layout := m.computeLayout()
	wsWidth := layout.WorkspaceWidth
	mainHeight := layout.MainHeight

	tabs := domain.VolumeTabs()
	tabRenders := make([]string, 0, len(tabs))
	for _, t := range tabs {
		if t == m.volumeTab {
			tabRenders = append(tabRenders, m.styles.TabActive.Render(t.String()))
		} else {
			tabRenders = append(tabRenders, m.styles.TabInactive.Render(t.String()))
		}
	}
	tabBar := m.filterPromptRow(m.styles.TabBar.Width(wsWidth).Render(strings.Join(tabRenders, " ")), wsWidth, m.getCurrentSectionListLength())

	// Details keeps the entity list above the details block; Files is a full
	// workspace tab that replaces the list entirely.
	var content string
	switch m.volumeTab {
	case domain.VolumeTabDetails:
		dispVols := m.volumes
		volSel := m.selectedIdx
		if idxs := m.currentListFilterIndices(); idxs != nil {
			dispVols = make([]domain.VolumeItem, len(idxs))
			for i, ix := range idxs {
				dispVols[i] = m.volumes[ix]
			}
			volSel = indexOfInt(idxs, m.selectedIdx)
		}
		var table string
		if len(dispVols) == 0 {
			table = m.listEmptyMessage(domain.SectionVolumes, "volumes")
		} else {
			table = m.tableView.RenderVolumes(dispVols, volSel)
		}
		content = lipgloss.JoinVertical(lipgloss.Left, table, "", m.renderVolumeDetails(wsWidth))
	case domain.VolumeTabFiles:
		content = m.renderVolumeFiles(wsWidth, mainHeight)
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, "", content)
}

func (m *Model) renderVolumeDetails(wsWidth int) string {
	if len(m.volumes) == 0 || m.selectedIdx >= len(m.volumes) {
		return m.styles.MutedText.Render("Select a volume to view its details.")
	}
	v := m.volumes[m.selectedIdx]

	kv := func(k, v string) string {
		return fmt.Sprintf("  %s %s", m.styles.FieldKey.Render(k+":"), m.styles.FieldValue.Render(v))
	}

	var b strings.Builder
	b.WriteString(m.styles.TableHeader.Render(fmt.Sprintf("VOLUME (%s):", v.Name)))
	b.WriteString("\n")
	b.WriteString(kv("Name", v.Name))
	b.WriteString("\n")
	b.WriteString(kv("Driver", v.Driver))
	b.WriteString("\n")
	b.WriteString(kv("Mount Point", v.MountPoint))
	b.WriteString("\n")
	b.WriteString(kv("Created", v.CreatedAt))
	b.WriteString("\n")
	b.WriteString(kv("Scope", v.Scope))
	if v.UsageBytes > 0 {
		b.WriteString("\n")
		b.WriteString(kv("Size", formatVolumeSize(v.UsageBytes)))
	}
	if len(v.UsedByContainers) > 0 {
		b.WriteString("\n")
		b.WriteString(kv("Used by", strings.Join(v.UsedByContainers, ", ")))
	}
	if v.IsOrphan {
		b.WriteString("\n")
		b.WriteString(m.styles.StatusWarning.Render("  ⚠ This volume is orphaned (not used by any container)"))
	}
	return b.String()
}

func (m *Model) renderVolumeFiles(wsWidth, mainHeight int) string {
	if len(m.volumes) == 0 || m.selectedIdx >= len(m.volumes) {
		return m.styles.MutedText.Render("Select a volume to browse its files.")
	}
	name := m.volumeBrowseName
	if name == "" {
		name = m.volumes[m.selectedIdx].Name
	}
	header := m.styles.TableHeader.Render(
		fmt.Sprintf("VOLUME FILES (%s)%s", name, m.volumeBrowseSub))

	// Use full width for the file browser, with proper scrolling
	maxLines := mainHeight - 6
	if maxLines < 3 {
		maxLines = 3
	}

	// Render files with full width support
	files := m.tableView.RenderFiles(m.volumeBrowseFiles, m.volumeBrowseSel, map[int]bool{}, wsWidth, maxLines)

	var content string
	if len(m.volumeBrowseFiles) == 0 {
		content = lipgloss.JoinVertical(lipgloss.Left, header,
			m.styles.MutedText.Render("Loading files… (use [b] to open the full browser)"))
	} else {
		content = lipgloss.JoinVertical(lipgloss.Left, header, files)
	}
	return content
}

// loadVolumeTabContentCmd loads the data for the selected volume's current tab.
func (m *Model) loadVolumeTabContentCmd() tea.Cmd {
	if len(m.volumes) == 0 || m.selectedIdx >= len(m.volumes) {
		return nil
	}
	v := m.volumes[m.selectedIdx]
	switch m.volumeTab {
	case domain.VolumeTabFiles:
		m.volumeBrowseName = v.Name
		m.volumeBrowseSub = ""
		return m.dockerService.VolumeBrowseCmd(v.Name, "")
	}
	return nil
}
