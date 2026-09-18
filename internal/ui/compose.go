// compose.go — the Compose workspace: a tab bar (Details / Configuration /
// Logs / Services / Containers / Images / Volumes) over the selected stack,
// mirroring the Containers workspace.

package ui

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"dockerman/internal/docker"
	"dockerman/internal/domain"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/lipgloss"
)

var composeLogTimeRe = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d+Z?)\s*(.*)$`)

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
	if !m.composeLogsLoaded && len(m.composeLogLines) == 0 {
		return m.styles.MutedText.Render("Loading compose logs…")
	}

	// Initialize log view on first render or when logs are loaded
	if len(m.composeLogView) == 0 && len(m.composeLogLines) > 0 {
		m.refreshComposeLogView()
	}

	if len(m.composeLogLines) == 0 {
		return m.styles.MutedText.Render("No logs available for this stack.")
	}

	vp := &m.composeInspectViewport
	prevOff := vp.YOffset
	// Reserve 2 cols for gap + scrollbar so the bar does not push content.
	logW := wsWidth - 2
	if logW < 20 {
		logW = 20
	}
	vp.Width = logW
	vp.Height = mainHeight - 8 // Leave room for status line
	if vp.Height < 3 {
		vp.Height = 3
	}

	// Render log lines with gutter and colors (width-aware wrapping).
	content := m.renderComposeLogLines()
	vp.SetContent(content)
	if m.composeLogFollow {
		vp.GotoBottom()
	} else {
		vp.SetYOffset(prevOff)
	}

	follow := m.styles.MutedText.Render("follow:off")
	if m.composeLogFollow {
		follow = m.styles.StatusRunning.Render("follow:on")
	}
	status := fmt.Sprintf("%s | lines:%d/%d | %.1f/s%s",
		follow, len(m.composeLogView), len(m.composeLogLines), m.composeLogFilter.RatePerSec, m.composeLogFilterSummary())
	if m.composeLogGotoMode {
		status = fmt.Sprintf("GOTO LINE: %s", m.composeLogGotoInput)
	} else if m.composeLogSearchMode {
		status = fmt.Sprintf("SEARCH: %s", m.composeLogSearchInput)
	} else if m.composeLogSearchQuery != "" {
		total := len(m.composeLogSearchMatches)
		cur := 0
		if total > 0 {
			cur = m.composeLogSearchIdx + 1
		}
		status = fmt.Sprintf("match %d/%d | /%s  (n/N to move)", cur, total, m.composeLogSearchQuery)
	}

	// Scrollbar tracks composeInspectViewport (the real scroll owner).
	logSb := NewScrollbar(&m.composeInspectViewport, DefaultScrollbarStyles(m.styles))
	return m.styles.LogsBox.Render(
		lipgloss.JoinVertical(lipgloss.Left, logSb.ScrollbarViewWithGap(" "), m.styles.MutedText.Render(status)),
	)
}

func (m *Model) composeListMaxLines() int {
	n := m.tableView.height - 3
	if n < 5 {
		n = 10
	}
	return n
}

func (m *Model) renderComposeServices(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its services.")
	}
	if len(st.Services) == 0 {
		return m.styles.MutedText.Render("No services found in this stack.")
	}
	maxLines := m.composeListMaxLines()
	total := len(st.Services)
	start, end := WindowedRows(total, m.composeServiceSel, maxLines)
	header := m.styles.TableHeader.Render(
		padLine(fmt.Sprintf("%-20s %-10s %-10s %s", "SERVICE", "STATE", "HEALTH", "IMAGE"), wsWidth-2))
	hint := m.styles.MutedText.Render("  services defined in this stack")
	var data []string
	for i := start; i < end; i++ {
		s := st.Services[i]
		row := fmt.Sprintf("%-20s %-10s %-10s %s",
			truncateString(s.Name, 18), s.State, s.Health, truncateString(s.Image, 40))
		style := m.styles.TableRow
		if i == m.composeServiceSel {
			style = m.styles.TableRowSelected
		}
		data = append(data, style.Render(padLine(truncateString(row, wsWidth-2), wsWidth-2)))
	}
	return WithAutoScrollbar(DefaultScrollbarStyles(m.styles), header+"\n"+hint+"\n"+strings.Join(data, "\n"), total, maxLines, start, 2)
}

func (m *Model) renderComposeContainers(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its containers.")
	}
	if len(st.Containers) == 0 {
		return m.styles.MutedText.Render("No containers in this stack.")
	}
	maxLines := m.composeListMaxLines()
	total := len(st.Containers)
	start, end := WindowedRows(total, m.composeContainerSelIdx, maxLines)
	header := m.styles.TableHeader.Render(
		padLine(fmt.Sprintf("%-24s %-12s %s", "CONTAINER", "STATE", "IMAGE"), wsWidth-2))
	hint := m.styles.MutedText.Render("  containers created by this stack")
	var data []string
	for i := start; i < end; i++ {
		c := st.Containers[i]
		row := fmt.Sprintf("%-24s %-12s %s",
			truncateString(c.Name, 22), c.State, truncateString(c.Image, 40))
		style := m.styles.TableRow
		if i == m.composeContainerSelIdx {
			style = m.styles.TableRowSelected
		}
		data = append(data, style.Render(padLine(truncateString(row, wsWidth-2), wsWidth-2)))
	}
	return WithAutoScrollbar(DefaultScrollbarStyles(m.styles), header+"\n"+hint+"\n"+strings.Join(data, "\n"), total, maxLines, start, 2)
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
	maxLines := m.composeListMaxLines()
	total := len(imgs)
	start, end := WindowedRows(total, m.composeImageSelIdx, maxLines)
	header := m.styles.TableHeader.Render(padLine("IMAGES USED BY STACK", wsWidth-2))
	hint := m.styles.MutedText.Render("  image refs declared by services")
	var data []string
	for i := start; i < end; i++ {
		style := m.styles.TableRow
		if i == m.composeImageSelIdx {
			style = m.styles.TableRowSelected
		}
		data = append(data, style.Render(padLine(truncateString(imgs[i], wsWidth-2), wsWidth-2)))
	}
	return WithAutoScrollbar(DefaultScrollbarStyles(m.styles), header+"\n"+hint+"\n"+strings.Join(data, "\n"), total, maxLines, start, 2)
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
	maxLines := m.composeListMaxLines()
	total := len(vols)
	start, end := WindowedRows(total, m.composeVolumeSelIdx, maxLines)
	header := m.styles.TableHeader.Render(padLine("VOLUMES USED BY STACK", wsWidth-2))
	hint := m.styles.MutedText.Render("  volume mounts declared by services")
	var data []string
	for i := start; i < end; i++ {
		style := m.styles.TableRow
		if i == m.composeVolumeSelIdx {
			style = m.styles.TableRowSelected
		}
		data = append(data, style.Render(padLine(truncateString(vols[i], wsWidth-2), wsWidth-2)))
	}
	return WithAutoScrollbar(DefaultScrollbarStyles(m.styles), header+"\n"+hint+"\n"+strings.Join(data, "\n"), total, maxLines, start, 2)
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
	// Reset selection indices when switching tabs
	m.composeContainerSelIdx = -1
	m.composeImageSelIdx = -1
	m.composeVolumeSelIdx = -1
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

// refreshComposeLogView rebuilds the filtered/formatted projection of the raw
// compose log buffer. Level and regex filtering, plus JSON pretty-printing, are
// applied client-side so they can be toggled without re-fetching from the daemon.
func (m *Model) refreshComposeLogView() {
	re := docker.CompileLogRegex(m.composeLogFilter.Regex)
	level := m.composeLogFilter.Level
	view := make([]string, 0, len(m.composeLogLines))
	dim := make([]bool, 0, len(m.composeLogLines))
	for _, line := range m.composeLogLines {
		if !docker.LogLineMatchesFilter(line, level, re) {
			if !m.composeLogFilter.DimNonMatch {
				continue
			}
			view = append(view, line)
			dim = append(dim, true)
			continue
		}
		if m.composeLogFilter.JSONMode {
			line = docker.PrettyJSONLine(line)
		}
		view = append(view, line)
		dim = append(dim, false)
	}
	m.composeLogView = view
	m.composeLogViewDim = dim
	m.composeLogFilter.RatePerSec = docker.ComputeLogRate(m.composeLogLines)
	if m.composeLogCursorLine >= len(m.composeLogView) {
		m.composeLogCursorLine = len(m.composeLogView) - 1
	}
	if m.composeLogCursorLine < 0 {
		m.composeLogCursorLine = 0
	}
}

// renderComposeLogLines renders the gutter + colorized log lines for compose logs.
func (m *Model) renderComposeLogLines() string {
	if len(m.composeLogView) == 0 {
		return ""
	}
	vw := m.composeInspectViewport.Width
	if vw <= 0 {
		vw = 80
	}
	gutterW := 6
	textW := vw - gutterW - 2
	if textW < 20 {
		textW = 20
	}

	var lines []string
	for i, line := range m.composeLogView {
		isDim := false
		if i < len(m.composeLogViewDim) {
			isDim = m.composeLogViewDim[i]
		}
		isCursor := i == m.composeLogCursorLine
		isMatch := false
		if m.composeLogSearchQuery != "" {
			for _, mi := range m.composeLogSearchMatches {
				if mi == i {
					isMatch = true
					break
				}
			}
		}

		// Parse timestamp and message
		var gutter, text string
		if matches := composeLogTimeRe.FindStringSubmatch(line); len(matches) == 3 {
			gutter = m.styles.LogTime.Render(fmt.Sprintf("%*s", gutterW, matches[1]))
			text = matches[2]
		} else {
			gutter = m.styles.LogGutter.Render(strings.Repeat(" ", gutterW))
			text = line
		}

		// Wrap long lines
		wrapped := m.wrapLogLine(text, textW)
		for j, w := range wrapped {
			var style lipgloss.Style
			if j == 0 {
				if isMatch {
					style = m.styles.LogSearchHit
				} else if isDim {
					style = m.styles.MutedText
				} else if isCursor {
					style = m.styles.LogCursor
				} else {
					style = m.styles.CleanText
				}
			} else {
				style = m.styles.MutedText
			}
			prefix := gutter
			if j > 0 {
				prefix = m.styles.LogGutter.Render(strings.Repeat(" ", gutterW))
			}
			lines = append(lines, prefix+" "+style.Render(w))
		}
	}
	return strings.Join(lines, "\n")
}

// composeLogFilterSummary renders the active advanced-log controls for the status line.
func (m *Model) composeLogFilterSummary() string {
	var parts []string
	if m.composeLogFilter.Paused {
		parts = append(parts, "PAUSED")
	}
	if m.composeLogFilter.Level != "" {
		parts = append(parts, "level>="+m.composeLogFilter.Level)
	}
	if m.composeLogFilter.Regex != "" {
		parts = append(parts, "re:"+m.composeLogFilter.Regex)
	}
	if m.composeLogFilter.JSONMode {
		parts = append(parts, "json")
	}
	if m.composeLogFilter.DimNonMatch {
		parts = append(parts, "dim")
	}
	if !m.composeLogFilter.Timestamps {
		parts = append(parts, "no-ts")
	}
	if m.composeLogFilter.Since != "" {
		parts = append(parts, "since="+m.composeLogFilter.Since)
	}
	if m.composeLogFilter.Until != "" {
		parts = append(parts, "until="+m.composeLogFilter.Until)
	}
	if len(parts) == 0 {
		return ""
	}
	return " | " + strings.Join(parts, " ")
}

// wrapLogLine wraps a single log line to the given width, preserving color codes.
func (m *Model) wrapLogLine(s string, width int) []string {
	if width <= 0 {
		return []string{s}
	}
	var result []string
	for len(s) > width {
		result = append(result, s[:width])
		s = s[width:]
	}
	if s != "" {
		result = append(result, s)
	}
	if len(result) == 0 {
		result = []string{""}
	}
	return result
}

// handleComposeLogKeys handles keyboard input for the Compose Logs tab.
func (m *Model) handleComposeLogKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.currentSection != domain.SectionCompose || m.composeTab != domain.ComposeTabLogs {
		return nil, false
	}
	key := msg.String()

	// Goto-line prompt takes over the keyboard entirely.
	if m.composeLogGotoMode {
		switch key {
		case "enter":
			if n, err := strconv.Atoi(m.composeLogGotoInput); err == nil {
				m.gotoComposeLogLine(n)
				m.composeLogFollow = false
			}
			m.composeLogGotoMode = false
			m.composeLogGotoInput = ""
		case "esc":
			m.composeLogGotoMode = false
			m.composeLogGotoInput = ""
		case "backspace":
			if len(m.composeLogGotoInput) > 0 {
				m.composeLogGotoInput = m.composeLogGotoInput[:len(m.composeLogGotoInput)-1]
			}
		default:
			if len(msg.Runes) == 1 && msg.Runes[0] >= '0' && msg.Runes[0] <= '9' {
				m.composeLogGotoInput += string(msg.Runes[0])
			}
		}
		return nil, true
	}

	// Search prompt also takes over the keyboard entirely.
	if m.composeLogSearchMode {
		switch key {
		case "enter":
			m.runComposeLogSearch()
			m.composeLogSearchMode = false
			m.composeLogSearchInput = ""
		case "esc":
			m.composeLogSearchMode = false
			m.composeLogSearchInput = ""
		case "backspace":
			if len(m.composeLogSearchInput) > 0 {
				m.composeLogSearchInput = m.composeLogSearchInput[:len(m.composeLogSearchInput)-1]
			}
		default:
			if len(msg.Runes) == 1 && msg.Runes[0] >= 32 && msg.Runes[0] != 127 {
				m.composeLogSearchInput += string(msg.Runes[0])
			}
		}
		return nil, true
	}

	// Esc clears an active search; other keys keep the highlight
	// (and the cursor) so next/prev navigation stays usable.
	if m.composeLogSearchQuery != "" && key == "esc" {
		m.composeLogSearchQuery = ""
		m.composeLogSearchMatches = nil
		m.composeLogSearchIdx = 0
		m.composeLogCursorLine = 0
		return nil, true
	}

	switch key {
	case "up", "k":
		if m.composeLogCursorLine > 0 {
			m.composeLogCursorLine--
			m.composeLogFollow = false
		}
	case "down", "j":
		if m.composeLogCursorLine < len(m.composeLogView)-1 {
			m.composeLogCursorLine++
			m.composeLogFollow = false
		}
	case "home":
		m.composeLogCursorLine = 0
		m.composeLogFollow = false
		m.composeInspectViewport.GotoTop()
	case "end":
		if len(m.composeLogView) > 0 {
			m.composeLogCursorLine = len(m.composeLogView) - 1
		} else {
			m.composeLogCursorLine = 0
		}
		m.composeLogFollow = false
		m.composeInspectViewport.GotoBottom()
	case "pgup":
		page := m.termHeight / 3
		if page < 5 {
			page = 5
		}
		m.composeLogCursorLine -= page
		if m.composeLogCursorLine < 0 {
			m.composeLogCursorLine = 0
		}
		m.composeLogFollow = false
		m.composeInspectViewport.LineUp(page)
	case "pgdown":
		page := m.termHeight / 3
		if page < 5 {
			page = 5
		}
		m.composeLogCursorLine += page
		if m.composeLogCursorLine >= len(m.composeLogView) {
			m.composeLogCursorLine = len(m.composeLogView) - 1
		}
		m.composeLogFollow = false
		m.composeInspectViewport.LineDown(page)
	case "f":
		m.composeLogFollow = !m.composeLogFollow
		if m.composeLogFollow {
			m.composeInspectViewport.GotoBottom()
		}
		return nil, true
	case "g":
		m.composeLogGotoMode = true
		m.composeLogGotoInput = ""
		return nil, true
	case "/":
		m.composeLogSearchMode = true
		m.composeLogSearchInput = ""
		return nil, true
	case "n":
		m.nextComposeLogSearch(1)
		return nil, true
	case "N":
		m.nextComposeLogSearch(-1)
		return nil, true

	// --- Advanced log controls ---
	case "F":
		// Filter modal: level threshold, regex, tail N, since/until.
		m.logFilterForm = domain.LogFilterForm{
			TailN: m.composeLogFilter.TailN,
			Since: m.composeLogFilter.Since,
			Until: m.composeLogFilter.Until,
			Level: m.composeLogFilter.Level,
			Regex: m.composeLogFilter.Regex,
		}
		m.formActiveField = 0
		m.activeModal = domain.ModalLogFilter
		return nil, true
	case "p":
		m.composeLogFilter.Paused = !m.composeLogFilter.Paused
		if m.composeLogFilter.Paused {
			m.composeLogFollow = false
			m.statusNotification = "Logs paused (buffer still filling)"
		} else {
			m.statusNotification = "Logs resumed"
			m.setComposeLogsContent()
		}
		return nil, true
	case "C":
		m.composeLogLines = nil
		m.composeLogCursorLine = 0
		m.composeLogSearchMatches = nil
		m.composeLogSearchIdx = 0
		m.setComposeLogsContent()
		return nil, true
	case "J":
		m.composeLogFilter.JSONMode = !m.composeLogFilter.JSONMode
		m.setComposeLogsContent()
		return nil, true
	case "D":
		m.composeLogFilter.DimNonMatch = !m.composeLogFilter.DimNonMatch
		m.setComposeLogsContent()
		return nil, true
	case "T":
		m.composeLogFilter.Timestamps = !m.composeLogFilter.Timestamps
		// Timestamps are a daemon-side option, so we need to re-fetch.
		st := m.selectedCompose()
		if st != nil {
			return m.dockerService.ComposeLogsCmd(st.Name, st.ConfigPath), true
		}
		return nil, true
	}

	var vpCmd tea.Cmd
	m.composeInspectViewport, vpCmd = m.composeInspectViewport.Update(msg)
	if vpCmd != nil {
		return vpCmd, true
	}
	return nil, true
}

// setComposeLogsContent re-renders the compose log lines into the viewport
// and jumps to the bottom when following.
func (m *Model) setComposeLogsContent() {
	m.refreshComposeLogView()
	content := m.renderComposeLogLines()
	m.composeInspectViewport.SetContent(content)
	if m.composeLogFollow {
		m.composeInspectViewport.GotoBottom()
	}
}

// gotoComposeLogLine jumps to a specific line number in the compose log view.
func (m *Model) gotoComposeLogLine(n int) {
	if n < 1 {
		n = 1
	}
	if n > len(m.composeLogView) {
		n = len(m.composeLogView)
	}
	m.composeLogCursorLine = n - 1
	m.composeInspectViewport.SetYOffset(n - 1)
}

// runComposeLogSearch performs a search in the compose log view.
func (m *Model) runComposeLogSearch() {
	query := strings.TrimSpace(m.composeLogSearchInput)
	if query == "" {
		return
	}
	m.composeLogSearchQuery = query
	m.composeLogSearchMatches = nil
	m.composeLogSearchIdx = 0
	for i, line := range m.composeLogView {
		if strings.Contains(strings.ToLower(line), strings.ToLower(query)) {
			m.composeLogSearchMatches = append(m.composeLogSearchMatches, i)
		}
	}
	if len(m.composeLogSearchMatches) > 0 {
		m.composeLogSearchIdx = 0
		m.gotoComposeLogLine(m.composeLogSearchMatches[0] + 1)
	}
}

// nextComposeLogSearch moves to the next/previous search match in compose logs.
func (m *Model) nextComposeLogSearch(delta int) {
	if len(m.composeLogSearchMatches) == 0 {
		return
	}
	m.composeLogSearchIdx += delta
	if m.composeLogSearchIdx < 0 {
		m.composeLogSearchIdx = len(m.composeLogSearchMatches) - 1
	} else if m.composeLogSearchIdx >= len(m.composeLogSearchMatches) {
		m.composeLogSearchIdx = 0
	}
	m.gotoComposeLogLine(m.composeLogSearchMatches[m.composeLogSearchIdx] + 1)
}

// composeContextMenu returns the action hints for the current Compose tab.
func (m *Model) composeContextMenu() string {
	switch m.composeTab {
	case domain.ComposeTabContainers:
		return styleActionBar(m.styles,
			"Actions: [Enter] Inspect | [l] Limits | [r] Restart | [R] Rebuild | [s] Stop | [d] Remove | [C] Compose file\n"+
				"         Tabs: [alt+1] Details  [alt+2] Config  [alt+3] Logs  [alt+4] Services  [alt+5] Containers  [alt+6] Images  [alt+7] Volumes")
	case domain.ComposeTabServices:
		return styleActionBar(m.styles,
			"Actions: [Enter] Inspect | [b] Build | [B] Rebuild | [i] Inspect\n"+
				"         Tabs: [alt+1] Details  [alt+2] Config  [alt+3] Logs  [alt+4] Services  [alt+5] Containers  [alt+6] Images  [alt+7] Volumes")
	case domain.ComposeTabImages:
		return styleActionBar(m.styles,
			"Actions: [Enter] Inspect | [i] Inspect | [p] Pull | [d] Remove | [S] Search\n"+
				"         Tabs: [alt+1] Details  [alt+2] Config  [alt+3] Logs  [alt+4] Services  [alt+5] Containers  [alt+6] Images  [alt+7] Volumes")
	case domain.ComposeTabVolumes:
		return styleActionBar(m.styles,
			"Actions: [Enter] Inspect | [i] Inspect | [d] Remove | [o] Orphan Volumes\n"+
				"         Tabs: [alt+1] Details  [alt+2] Config  [alt+3] Logs  [alt+4] Services  [alt+5] Containers  [alt+6] Images  [alt+7] Volumes")
	default:
		return styleActionBar(m.styles,
			"Actions: [Enter] Inspect | [v] Services | [u] Up | [d] Down | [R] Restart | [s] Scale | [l] Logs\n"+
				"         [w] Recreate | [p] Pull | [b] Build | [U] Update | [W] Watch | [C] Compose file\n"+
				"         Tabs: [alt+1..7] Details Config Logs Services Containers Images Volumes")
	}
}
