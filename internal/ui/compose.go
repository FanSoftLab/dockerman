// compose.go — the Compose workspace: a tab bar (Details / Configuration /
// Logs / Services / Containers / Images / Volumes) over the selected stack,
// mirroring the Containers workspace.

package ui

import (
	"fmt"
	"sort"
	"strings"

	"dockerman/internal/domain"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/lipgloss"
)

// renderComposeSection draws the tab bar, the stack table, and the tab-specific
// content for the selected compose stack.
func (m *Model) renderComposeSection() string {
	layout := m.computeLayout()
	wsWidth := layout.WorkspaceWidth
	mainHeight := layout.MainHeight

	tabs := domain.ComposeTabs()
	tabRenders := make([]string, 0, len(tabs))
	for _, t := range tabs {
		if t == m.composeTab {
			tabRenders = append(tabRenders, m.styles.TabActive.Render(t.String()))
		} else {
			tabRenders = append(tabRenders, m.styles.TabInactive.Render(t.String()))
		}
	}
	tabBar := m.styles.TabBar.Width(wsWidth).Render(strings.Join(tabRenders, " "))

	dispCompose := m.compose
	composeSel := m.selectedIdx
	if idxs := m.currentListFilterIndices(); idxs != nil {
		dispCompose = make([]domain.ComposeStackItem, len(idxs))
		for i, ix := range idxs {
			dispCompose[i] = m.compose[ix]
		}
		composeSel = indexOfInt(idxs, m.selectedIdx)
	}
	table := m.tableView.RenderCompose(dispCompose, composeSel)

	var content string
	switch m.composeTab {
	case domain.ComposeTabDetails:
		content = m.renderComposeDetails(wsWidth)
	case domain.ComposeTabConfig:
		content = m.renderComposeConfig(wsWidth, mainHeight)
	case domain.ComposeTabLogs:
		content = m.renderComposeLogs(wsWidth, mainHeight)
	case domain.ComposeTabServices:
		content = m.renderComposeServices(wsWidth)
	case domain.ComposeTabContainers:
		content = m.renderComposeContainers(wsWidth)
	case domain.ComposeTabImages:
		content = m.renderComposeImages(wsWidth)
	case domain.ComposeTabVolumes:
		content = m.renderComposeVolumes(wsWidth)
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, "", table, "", content)
}

func (m *Model) selectedCompose() *domain.ComposeStackItem {
	if len(m.compose) == 0 || m.selectedIdx < 0 || m.selectedIdx >= len(m.compose) {
		return nil
	}
	return &m.compose[m.selectedIdx]
}

func (m *Model) renderComposeDetails(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its details.")
	}
	kv := func(k, v string) string {
		return fmt.Sprintf("  %s %s", m.styles.FieldKey.Render(k+":"), m.styles.FieldValue.Render(v))
	}

	// Calculate aggregate and per-service resource stats
	var totalCPU float64
	var totalMemUsage uint64
	var totalMemLimit uint64
	var totalNetRx uint64
	var totalNetTx uint64

	// Build service stats map: service name -> stats (from first container of that service)
	serviceStats := make(map[string]domain.ContainerRealtimeStats)
	for _, c := range st.Containers {
		if stats, ok := m.composeContainerStats[c.ID]; ok {
			totalCPU += stats.CPUPercent
			totalMemUsage += stats.MemoryUsage
			totalMemLimit += stats.MemoryLimit
			totalNetRx += stats.NetworkRx
			totalNetTx += stats.NetworkTx

			// Map container to service (using the first container found for each service)
			for _, svc := range st.Services {
				if svc.Name == c.Labels["com.docker.compose.service"] || strings.HasPrefix(c.Name, st.Name+"-"+svc.Name) {
					if _, exists := serviceStats[svc.Name]; !exists {
						serviceStats[svc.Name] = stats
					}
					break
				}
			}
		}
	}

	var b strings.Builder
	b.WriteString(m.styles.TableHeader.Render(fmt.Sprintf("COMPOSE STACK (%s):", st.Name)))
	b.WriteString("\n")
	b.WriteString(kv("Health", st.Health))
	b.WriteString("\n")
	b.WriteString(kv("Running / Total", fmt.Sprintf("%d / %d", st.RunningCount, st.TotalContainers)))
	b.WriteString("\n")
	b.WriteString(kv("Services", fmt.Sprintf("%d", len(st.Services))))
	b.WriteString("\n")
	b.WriteString(kv("Config path", truncateString(st.ConfigPath, wsWidth-14)))
	b.WriteString("\n")

	// Aggregate resource usage
	if totalMemLimit > 0 {
		memPct := float64(totalMemUsage) / float64(totalMemLimit) * 100
		b.WriteString("\n")
		b.WriteString(m.styles.TableHeader.Render("AGGREGATE RESOURCE USAGE:"))
		b.WriteString("\n")
		b.WriteString(fmt.Sprintf("  %s %s  %s %s  %s %s  %s %s",
			m.styles.FieldKey.Render("CPU:"),
			m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", totalCPU)),
			m.styles.FieldKey.Render("MEM:"),
			m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", memPct)),
			m.styles.FieldKey.Render("NET RX:"),
			m.styles.FieldValue.Render(formatBytes(int64(totalNetRx))),
			m.styles.FieldKey.Render("NET TX:"),
			m.styles.FieldValue.Render(formatBytes(int64(totalNetTx))),
		))
	}

	// Per-service resource usage
	if len(serviceStats) > 0 {
		b.WriteString("\n")
		b.WriteString(m.styles.TableHeader.Render("PER-SERVICE RESOURCE USAGE:"))
		b.WriteString("\n")
		for _, svc := range st.Services {
			if stats, ok := serviceStats[svc.Name]; ok {
				memPct := 0.0
				if stats.MemoryLimit > 0 {
					memPct = float64(stats.MemoryUsage) / float64(stats.MemoryLimit) * 100
				}
				b.WriteString(fmt.Sprintf("  %s %s  %s %s  %s %s  %s %s",
					m.styles.FieldKey.Render(svc.Name+":"),
					m.styles.FieldValue.Render(""),
					m.styles.FieldKey.Render("CPU:"),
					m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", stats.CPUPercent)),
					m.styles.FieldKey.Render("MEM:"),
					m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", memPct)),
					m.styles.FieldKey.Render("NET:"),
					m.styles.FieldValue.Render(formatBytes(int64(stats.NetworkRx+stats.NetworkTx))),
				))
				b.WriteString("\n")
			}
		}
	}

	b.WriteString("\n")
	b.WriteString(kv("Config path", truncateString(st.ConfigPath, wsWidth-14)))
	return b.String()
}

func (m *Model) renderComposeConfig(wsWidth, mainHeight int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its configuration.")
	}
	if !m.composeConfigLoaded {
		return m.styles.MutedText.Render("Loading docker-compose configuration…")
	}
	vp := &m.composeInspectViewport
	vp.Width = wsWidth
	vp.Height = mainHeight - 6
	if vp.Height < 3 {
		vp.Height = 3
	}
	vp.SetContent(m.composeConfig)
	return vp.View()
}

func (m *Model) renderComposeLogs(wsWidth, mainHeight int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its logs.")
	}
	if !m.composeLogsLoaded {
		return m.styles.MutedText.Render("Loading compose logs…")
	}
	vp := &m.composeInspectViewport
	vp.Width = wsWidth
	vp.Height = mainHeight - 6
	if vp.Height < 3 {
		vp.Height = 3
	}
	vp.SetContent(m.composeLogs)
	return vp.View()
}

func (m *Model) renderComposeServices(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its services.")
	}
	if len(st.Services) == 0 {
		return m.styles.MutedText.Render("No services found in this stack.")
	}
	rows := make([]string, 0, len(st.Services)+1)
	rows = append(rows, m.styles.TableHeader.Render(
		padLine(fmt.Sprintf("%-20s %-10s %-10s %s", "SERVICE", "STATE", "HEALTH", "IMAGE"), wsWidth)))
	for _, s := range st.Services {
		row := fmt.Sprintf("%-20s %-10s %-10s %s",
			truncateString(s.Name, 18),
			s.State,
			s.Health,
			truncateString(s.Image, 40),
		)
		rows = append(rows, m.styles.TableRow.Render(padLine(truncateString(row, wsWidth), wsWidth)))
	}
	return strings.Join(rows, "\n")
}

func (m *Model) renderComposeContainers(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its containers.")
	}
	if len(st.Containers) == 0 {
		return m.styles.MutedText.Render("No containers in this stack.")
	}
	rows := make([]string, 0, len(st.Containers)+1)
	rows = append(rows, m.styles.TableHeader.Render(
		padLine(fmt.Sprintf("%-24s %-12s %s", "CONTAINER", "STATE", "IMAGE"), wsWidth)))
	for _, c := range st.Containers {
		row := fmt.Sprintf("%-24s %-12s %s",
			truncateString(c.Name, 22),
			c.State,
			truncateString(c.Image, 40),
		)
		rows = append(rows, m.styles.TableRow.Render(padLine(truncateString(row, wsWidth), wsWidth)))
	}
	return strings.Join(rows, "\n")
}

func (m *Model) renderComposeImages(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its images.")
	}
	seen := map[string]bool{}
	var imgs []string
	for _, s := range st.Services {
		if s.Image != "" && !seen[s.Image] {
			seen[s.Image] = true
			imgs = append(imgs, s.Image)
		}
	}
	if len(imgs) == 0 {
		return m.styles.MutedText.Render("No images declared in this stack.")
	}
	sort.Strings(imgs)
	rows := make([]string, 0, len(imgs)+1)
	rows = append(rows, m.styles.TableHeader.Render(padLine("IMAGES USED BY STACK", wsWidth)))
	for _, img := range imgs {
		rows = append(rows, m.styles.TableRow.Render(padLine(truncateString(img, wsWidth), wsWidth)))
	}
	return strings.Join(rows, "\n")
}

func (m *Model) renderComposeVolumes(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its volumes.")
	}
	seen := map[string]bool{}
	var vols []string
	for _, s := range st.Services {
		for _, v := range s.Volumes {
			if !seen[v] {
				seen[v] = true
				vols = append(vols, v)
			}
		}
	}
	if len(vols) == 0 {
		return m.styles.MutedText.Render("No volumes declared in this stack.")
	}
	sort.Strings(vols)
	rows := make([]string, 0, len(vols)+1)
	rows = append(rows, m.styles.TableHeader.Render(padLine("VOLUMES USED BY STACK", wsWidth)))
	for _, v := range vols {
		rows = append(rows, m.styles.TableRow.Render(padLine(truncateString(v, wsWidth), wsWidth)))
	}
	return strings.Join(rows, "\n")
}

// loadComposeTabContentCmd fetches the data needed for the selected stack's
// current tab. Configuration and Logs are loaded lazily on tab entry because
// they shell out to `docker compose` and can be expensive. Details tab loads
// container stats for resource display.
func (m *Model) loadComposeTabContentCmd() tea.Cmd {
	st := m.selectedCompose()
	if st == nil {
		return nil
	}
	switch m.composeTab {
	case domain.ComposeTabDetails:
		if len(st.Containers) > 0 {
			ids := make([]string, len(st.Containers))
			for i, c := range st.Containers {
				ids[i] = c.ID
			}
			return m.dockerService.FetchContainersStatsCmd(ids)
		}
	case domain.ComposeTabConfig:
		return m.dockerService.ComposeInspectCmd(st.Name, st.ConfigPath)
	case domain.ComposeTabLogs:
		return m.dockerService.ComposeLogsCmd(st.Name, st.ConfigPath)
	}
	return nil
}
