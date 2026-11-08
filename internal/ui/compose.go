// compose.go — the Compose workspace: a tab bar (Details / Configuration /
// Logs / Services / Containers / Images / Volumes) over the selected stack,
// mirroring the Containers workspace.

package ui

import (
	"fmt"
	"os"
	"path/filepath"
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
	tabBar := m.filterPromptRow(m.styles.TabBar.Width(wsWidth).Render(strings.Join(tabRenders, " ")), wsWidth, m.getCurrentSectionListLength())

	dispCompose := m.compose
	composeSel := m.selectedIdx
	if idxs := m.currentListFilterIndices(); idxs != nil {
		dispCompose = make([]domain.ComposeStackItem, len(idxs))
		for i, ix := range idxs {
			dispCompose[i] = m.compose[ix]
		}
		composeSel = indexOfInt(idxs, m.selectedIdx)
	}

	var body string
	if m.composeHasSubList() {
		// Dual-list tabs: one-line stack context + the tab list (no cramped dual tables).
		body = lipgloss.JoinVertical(lipgloss.Left,
			m.renderComposeStackBanner(wsWidth),
			"",
			m.renderComposeTabBody(wsWidth, mainHeight),
		)
	} else {
		// Details / Logs: full stack table + detail content under it.
		var table string
		if len(dispCompose) == 0 {
			table = m.listEmptyMessage(domain.SectionCompose, "stacks")
		} else {
			table = m.tableView.RenderCompose(dispCompose, composeSel)
		}
		body = lipgloss.JoinVertical(lipgloss.Left, table, "", m.renderComposeTabBody(wsWidth, mainHeight))
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, "", body)
}

// renderComposeStackBanner is a single-line context for dual-list tabs.
func (m *Model) renderComposeStackBanner(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("  No stack selected")
	}
	focus := "list"
	if !m.composeSubListFocus {
		focus = "stacks"
	}
	line := fmt.Sprintf("  Stack: %s   %d/%d running   [%d/%d]   focus: %s  (Tab switch · ↑↓ navigate)",
		st.Name, st.RunningCount, st.TotalContainers, m.selectedIdx+1, len(m.compose), focus)
	style := m.styles.TableHeader
	if !m.composeSubListFocus {
		style = m.styles.TableRowSelected
	}
	return style.Render(padLine(truncateString(line, wsWidth-2), wsWidth-2))
}

func (m *Model) renderComposeTabBody(wsWidth, mainHeight int) string {
	switch m.composeTab {
	case domain.ComposeTabDetails:
		return m.renderComposeDetails(wsWidth)
	case domain.ComposeTabConfig:
		return m.renderComposeConfig(wsWidth, mainHeight)
	case domain.ComposeTabLogs:
		return m.renderComposeLogs(wsWidth, mainHeight)
	case domain.ComposeTabServices:
		return m.renderComposeServices(wsWidth)
	case domain.ComposeTabContainers:
		return m.renderComposeContainers(wsWidth)
	case domain.ComposeTabImages:
		return m.renderComposeImages(wsWidth)
	case domain.ComposeTabVolumes:
		return m.renderComposeVolumes(wsWidth)
	}
	return ""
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
	section := func(title string) string {
		return "  " + m.styles.TableHeader.Render(title)
	}

	// Aggregate and per-service resource stats (sum all containers of a service).
	var totalCPU float64
	var totalMemUsage uint64
	var totalMemLimit uint64
	var totalNetRx uint64
	var totalNetTx uint64

	type svcAgg struct {
		cpu, memPct                      float64
		memUsage, memLimit, netRx, netTx uint64
		containers                       []string
	}
	serviceStats := make(map[string]*svcAgg)
	for _, c := range st.Containers {
		svcName := c.Labels["com.docker.compose.service"]
		if svcName == "" {
			for _, svc := range st.Services {
				if strings.HasPrefix(c.Name, st.Name+"-"+svc.Name) {
					svcName = svc.Name
					break
				}
			}
		}
		if svcName == "" {
			continue
		}
		agg, ok := serviceStats[svcName]
		if !ok {
			agg = &svcAgg{}
			serviceStats[svcName] = agg
		}
		agg.containers = append(agg.containers, c.Name)
		if stats, ok := m.composeContainerStats[c.ID]; ok {
			totalCPU += stats.CPUPercent
			totalMemUsage += stats.MemoryUsage
			totalMemLimit += stats.MemoryLimit
			totalNetRx += stats.NetworkRx
			totalNetTx += stats.NetworkTx
			agg.cpu += stats.CPUPercent
			agg.memUsage += stats.MemoryUsage
			agg.memLimit += stats.MemoryLimit
			agg.netRx += stats.NetworkRx
			agg.netTx += stats.NetworkTx
		}
	}
	for _, agg := range serviceStats {
		if agg.memLimit > 0 {
			agg.memPct = float64(agg.memUsage) / float64(agg.memLimit) * 100
		}
	}

	var b strings.Builder
	b.WriteString(section(fmt.Sprintf("COMPOSE STACK (%s):", st.Name)))
	b.WriteString("\n")
	b.WriteString(kv("Health", st.Health))
	b.WriteString("\n")
	b.WriteString(kv("Running / Total", fmt.Sprintf("%d / %d", st.RunningCount, st.TotalContainers)))
	b.WriteString("\n")
	b.WriteString(kv("Services", fmt.Sprintf("%d", len(st.Services))))
	b.WriteString("\n")
	if st.CreatedAt != "" {
		b.WriteString(kv("Created", st.CreatedAt))
		b.WriteString("\n")
	}
	b.WriteString(kv("Config path", truncateString(st.ConfigPath, wsWidth-16)))
	b.WriteString("\n")

	// Services list — full names, wrapped across lines when needed.
	if len(st.Services) > 0 {
		b.WriteString("\n")
		b.WriteString(section("SERVICES:"))
		b.WriteString("\n")
		var names []string
		for _, s := range st.Services {
			label := s.Name
			if s.State != "" {
				label = fmt.Sprintf("%s (%s)", s.Name, s.State)
			}
			names = append(names, label)
		}
		b.WriteString(wrapListLines(names, wsWidth-4, "  "))
		b.WriteString("\n")
	}

	// Aggregate resource usage
	if totalMemLimit > 0 || totalCPU > 0 {
		memPct := 0.0
		if totalMemLimit > 0 {
			memPct = float64(totalMemUsage) / float64(totalMemLimit) * 100
		}
		b.WriteString("\n")
		b.WriteString(section("AGGREGATE RESOURCE USAGE:"))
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
		b.WriteString("\n")
	}

	// Per-service resource usage as a compact aligned table.
	if len(serviceStats) > 0 {
		b.WriteString("\n")
		b.WriteString(section("PER-SERVICE RESOURCE USAGE:"))
		b.WriteString("\n")
		svcW, cpuW, memW, netW := 18, 9, 9, 10
		b.WriteString(m.styles.MutedText.Render(fmt.Sprintf("  %-*s %*s %*s %*s  %s",
			svcW, "SERVICE", cpuW, "CPU", memW, "MEM", netW, "NET", "CONTAINERS")))
		b.WriteString("\n")
		for _, svc := range st.Services {
			agg, ok := serviceStats[svc.Name]
			if !ok {
				continue
			}
			cont := strings.Join(agg.containers, ", ")
			b.WriteString(fmt.Sprintf("  %-*s %*s %*s %*s  %s\n",
				svcW, truncateString(svc.Name, svcW),
				cpuW, fmt.Sprintf("%.2f%%", agg.cpu),
				memW, fmt.Sprintf("%.2f%%", agg.memPct),
				netW, formatBytes(int64(agg.netRx+agg.netTx)),
				truncateString(cont, max(8, wsWidth-svcW-cpuW-memW-netW-8)),
			))
		}
	}

	return b.String()
}

// wrapListLines joins items with ", " and wraps into multiple indented lines
// so the full list is readable within width.
func wrapListLines(items []string, width int, indent string) string {
	if len(items) == 0 {
		return indent + "—"
	}
	if width < 10 {
		width = 10
	}
	var lines []string
	var cur strings.Builder
	cur.WriteString(indent)
	for i, it := range items {
		part := it
		if i < len(items)-1 {
			part += ", "
		}
		if cur.Len() > len(indent) && cur.Len()+len(part) > width {
			lines = append(lines, cur.String())
			cur.Reset()
			cur.WriteString(indent)
		}
		cur.WriteString(part)
	}
	if cur.Len() > len(indent) {
		lines = append(lines, cur.String())
	}
	return strings.Join(lines, "\n")
}

// composeConfigFiles returns known compose file paths for the selected stack
// (primary ConfigPath plus any comma-separated paths still present in labels).
func (m *Model) composeConfigFiles(st *domain.ComposeStackItem) []string {
	if st == nil {
		return nil
	}
	seen := map[string]bool{}
	var paths []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}
	if st.ConfigPath != "" {
		// ConfigPath may itself be comma-separated from older detections.
		for _, part := range strings.Split(st.ConfigPath, ",") {
			add(part)
		}
	}
	// Also scan live container labels for additional config files.
	for _, c := range st.Containers {
		cfg := c.Labels["com.docker.compose.project.config_files"]
		if cfg == "" {
			continue
		}
		for _, part := range strings.Split(cfg, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if !filepath.IsAbs(part) {
				if wd := c.Labels["com.docker.compose.project.working_dir"]; wd != "" {
					part = filepath.Join(wd, part)
				}
			}
			add(part)
		}
	}
	return paths
}

type composeConfigFileInfo struct {
	Path    string
	Size    string
	ModTime string
	Created string
	Exists  bool
	Error   string
}

func statComposeConfigFile(path string) composeConfigFileInfo {
	info := composeConfigFileInfo{Path: path, Size: "—", ModTime: "—", Created: "—"}
	st, err := os.Stat(path)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	info.Exists = true
	info.Size = formatBytes(st.Size())
	info.ModTime = st.ModTime().Format("2006-01-02 15:04")
	// Created: use birth time when available via syscall; fall back to ModTime.
	info.Created = fileCreatedAt(st)
	return info
}

func fileCreatedAt(st os.FileInfo) string {
	// Best-effort: many platforms expose birth/ctime via Sys(); fall back to mtime.
	if st == nil {
		return "—"
	}
	return st.ModTime().Format("2006-01-02 15:04")
}

func (m *Model) renderComposeConfig(wsWidth, mainHeight int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its configuration.")
	}
	paths := m.composeConfigFiles(st)
	if len(paths) == 0 {
		return lipgloss.JoinVertical(lipgloss.Left,
			m.styles.TableHeader.Render("  CONFIGURATION FILES"),
			m.styles.MutedText.Render("  No configuration file path known for this stack."),
			m.styles.MutedText.Render("  Tip: set DOCKERMAN_COMPOSE_PATHS or ensure compose labels include config_files."),
		)
	}

	if m.composeConfigSel < 0 {
		m.composeConfigSel = 0
	}
	if m.composeConfigSel >= len(paths) {
		m.composeConfigSel = len(paths) - 1
	}

	files := make([]composeConfigFileInfo, len(paths))
	for i, p := range paths {
		files[i] = statComposeConfigFile(p)
	}

	sizeW, modW, creW := 10, 16, 16
	pathW := wsWidth - 2 - sizeW - modW - creW - 3
	if pathW < 20 {
		pathW = 20
	}
	header := m.styles.TableHeader.Render(padLine(
		fmt.Sprintf("%-*s %*s %-*s %-*s", pathW, "PATH", sizeW, "SIZE", modW, "MODIFIED", creW, "CREATED"),
		wsWidth-2))
	hint := m.styles.MutedText.Render("  Enter / i — open file in modal viewer")

	var data []string
	for i, f := range files {
		pathDisp := f.Path
		if !f.Exists {
			pathDisp = f.Path + " (missing)"
		}
		row := fmt.Sprintf("%-*s %*s %-*s %-*s",
			pathW, truncateString(pathDisp, pathW),
			sizeW, truncateString(f.Size, sizeW),
			modW, truncateString(f.ModTime, modW),
			creW, truncateString(f.Created, creW))
		style := m.styles.TableRow
		if i == m.composeConfigSel {
			style = m.styles.TableRowSelected
		}
		data = append(data, style.Render(padLine(row, wsWidth-2)))
	}
	return header + "\n" + hint + "\n" + strings.Join(data, "\n")
}

// openSelectedComposeConfig opens the selected config file in the inspect modal.
// Reads the file synchronously so the modal appears immediately (no async race).
func (m *Model) openSelectedComposeConfig() tea.Cmd {
	st := m.selectedCompose()
	if st == nil {
		return nil
	}
	paths := m.composeConfigFiles(st)
	if len(paths) == 0 {
		m.statusNotification = "No compose config path known for this stack"
		return nil
	}
	if m.composeConfigSel < 0 || m.composeConfigSel >= len(paths) {
		m.composeConfigSel = 0
	}
	path := paths[m.composeConfigSel]
	data, err := os.ReadFile(path)
	if err != nil {
		m.notifyError("Cannot read " + path + ": " + err.Error() + ". Check file exists and permissions.")
		return nil
	}
	content := string(data)
	m.inspectTitle = filepath.Base(path)
	m.inspectContent = content
	m.inspectViewport.SetContent(content)
	m.inspectViewport.GotoTop()
	m.activeModal = domain.ModalInspect
	m.statusNotification = "Loaded " + path + " — press [S] to save a copy"
	return nil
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
	if m.composeLogsContent != content || m.composeLogsWidth != logW {
		vp.SetContent(content)
		m.composeLogsContent = content
		m.composeLogsWidth = logW
	}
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

// ansiEscapeRe strips SGR color codes so mouse hit-tests can match plain text.
var ansiEscapeRe = regexp.MustCompile("\033\\[[0-9;]*m")

func stripANSI(s string) string {
	return ansiEscapeRe.ReplaceAllString(s, "")
}

// composeFrameLines returns the current full-frame view as individual rows.
// Mouse Y coordinates are absolute terminal rows into this frame (same basis
// as the existing image/volume click tests).
func (m *Model) composeFrameLines() []string {
	return strings.Split(m.View(), "\n")
}

// hitComposeListRow maps a terminal row Y to a sub-list item index by matching
// the rendered line text against item labels. Returns -1 when the row is not a
// data row (header, hint, blank, detail panel, etc.).
func (m *Model) hitComposeListRow(y int) int {
	st := m.selectedCompose()
	if st == nil {
		return -1
	}
	lines := m.composeFrameLines()
	if y < 0 || y >= len(lines) {
		return -1
	}
	line := strings.TrimSpace(stripANSI(lines[y]))
	if line == "" {
		return -1
	}
	upper := strings.ToUpper(line)
	if strings.HasPrefix(upper, "PATH") || strings.HasPrefix(upper, "SERVICE") ||
		strings.HasPrefix(upper, "CONTAINER") || strings.HasPrefix(upper, "IMAGE") ||
		strings.HasPrefix(upper, "VOLUME") || strings.HasPrefix(upper, "STACK") ||
		strings.Contains(line, "↑↓") || strings.Contains(line, "Enter /") ||
		strings.Contains(line, "focus:") || strings.Contains(line, "[Tab]") ||
		strings.HasPrefix(line, "Stack:") {
		return -1
	}

	labels := m.composeListLabels(st)
	bestIdx, bestLen := -1, 0
	for i, lab := range labels {
		if lab == "" {
			continue
		}
		if !composeLabelInLine(line, lab) {
			continue
		}
		if len(lab) > bestLen {
			bestIdx, bestLen = i, len(lab)
		}
	}
	return bestIdx
}

// composeLabelInLine reports whether a (possibly truncated) form of lab appears in line.
func composeLabelInLine(line, lab string) bool {
	if lab == "" || line == "" {
		return false
	}
	if strings.Contains(line, lab) {
		return true
	}
	// Rendered rows truncate long names; try common column widths.
	for _, w := range []int{40, 36, 28, 22, 18, 16, 14, 12, 10} {
		tr := truncateString(lab, w)
		if tr != "" && strings.Contains(line, tr) {
			return true
		}
	}
	return false
}

// composeListLabels returns searchable labels for the active compose sub-list,
// in the same order as the rendered rows.
func (m *Model) composeListLabels(st *domain.ComposeStackItem) []string {
	if st == nil {
		return nil
	}
	switch m.composeTab {
	case domain.ComposeTabConfig:
		return m.composeConfigFiles(st)
	case domain.ComposeTabServices:
		out := make([]string, len(st.Services))
		for i, s := range st.Services {
			out[i] = s.Name
		}
		return out
	case domain.ComposeTabContainers:
		out := make([]string, len(st.Containers))
		for i, c := range st.Containers {
			if c.Name != "" {
				out[i] = c.Name
			} else {
				out[i] = c.ID
			}
		}
		return out
	case domain.ComposeTabImages:
		imgs := m.composeStackImages(st)
		out := make([]string, len(imgs))
		for i, img := range imgs {
			if img.Tag != "" {
				out[i] = img.Tag
			} else {
				out[i] = img.ID
			}
		}
		return out
	case domain.ComposeTabVolumes:
		vols := m.composeStackVolumes(st)
		out := make([]string, len(vols))
		for i, v := range vols {
			out[i] = v.Name
		}
		return out
	}
	return nil
}

// hitComposeStackRow maps a terminal row to a stack index for Details/Logs tabs.
func (m *Model) hitComposeStackRow(y int) int {
	lines := m.composeFrameLines()
	if y < 0 || y >= len(lines) {
		return -1
	}
	line := strings.TrimSpace(stripANSI(lines[y]))
	if line == "" {
		return -1
	}
	upper := strings.ToUpper(line)
	if strings.HasPrefix(upper, "STACK") || strings.Contains(line, "RUNNING/TOTAL") {
		return -1
	}
	bestIdx, bestLen := -1, 0
	for i, st := range m.compose {
		if st.Name != "" && strings.Contains(line, st.Name) && len(st.Name) > bestLen {
			bestIdx, bestLen = i, len(st.Name)
		}
	}
	return bestIdx
}

// hitComposeBanner reports whether the row is the dual-list stack banner.
func (m *Model) hitComposeBanner(y int) bool {
	lines := m.composeFrameLines()
	if y < 0 || y >= len(lines) {
		return false
	}
	line := stripANSI(lines[y])
	return strings.Contains(line, "Stack:") && strings.Contains(line, "focus:")
}

// composeHasSubList reports whether the active compose tab shows a second
// (lower) selectable list under the stack table.
func (m *Model) composeHasSubList() bool {
	switch m.composeTab {
	case domain.ComposeTabConfig, domain.ComposeTabServices, domain.ComposeTabContainers,
		domain.ComposeTabImages, domain.ComposeTabVolumes:
		return true
	}
	return false
}

// composeListMove navigates either the upper stack table or the lower
// tab-specific list, depending on composeSubListFocus. Crossing the edge of
// the lower list moves focus to the stack table (and vice versa with ↓).
// delta is typically ±1; large values act as page/home/end jumps.
func (m *Model) composeListMove(delta int) tea.Cmd {
	if !m.composeHasSubList() {
		// Details / Logs: navigate the stack table only.
		n := len(m.compose)
		if n == 0 {
			return nil
		}
		next := m.selectedIdx + delta
		if next < 0 {
			next = 0
		}
		if next >= n {
			next = n - 1
		}
		if next == m.selectedIdx {
			return nil
		}
		m.selectedIdx = next
		m.selectedComposeName = m.compose[next].Name
		m.resetComposeSubSelection()
		m.markDirty()
		return m.loadComposeTabContentCmd()
	}

	// Dual-list tabs: Tab switches focus between stacks and the lower list.
	if !m.composeSubListFocus {
		n := len(m.compose)
		if n == 0 {
			return nil
		}
		next := m.selectedIdx + delta
		if next < 0 {
			next = 0
		}
		if next >= n {
			next = n - 1
		}
		if next == m.selectedIdx {
			return nil
		}
		m.selectedIdx = next
		m.selectedComposeName = m.compose[next].Name
		m.resetComposeSubSelection()
		m.markDirty()
		return m.loadComposeTabContentCmd()
	}

	st := m.selectedCompose()
	if st == nil {
		return nil
	}
	var cur, n int
	switch m.composeTab {
	case domain.ComposeTabConfig:
		cur, n = m.composeConfigSel, len(m.composeConfigFiles(st))
	case domain.ComposeTabServices:
		cur, n = m.composeServiceSel, len(st.Services)
	case domain.ComposeTabContainers:
		cur, n = m.composeContainerSelIdx, len(st.Containers)
	case domain.ComposeTabImages:
		cur, n = m.composeImageSelIdx, len(m.composeStackImages(st))
	case domain.ComposeTabVolumes:
		cur, n = m.composeVolumeSelIdx, len(m.composeStackVolumes(st))
	}
	if n <= 0 {
		return nil
	}
	if cur < 0 {
		cur = 0
	}
	next := cur + delta
	if next < 0 {
		next = 0
	}
	if next >= n {
		next = n - 1
	}
	if next == cur {
		return nil
	}
	switch m.composeTab {
	case domain.ComposeTabConfig:
		m.composeConfigSel = next
	case domain.ComposeTabServices:
		m.composeServiceSel = next
	case domain.ComposeTabContainers:
		m.composeContainerSelIdx = next
	case domain.ComposeTabImages:
		m.composeImageSelIdx = next
	case domain.ComposeTabVolumes:
		m.composeVolumeSelIdx = next
	}
	m.markDirty()
	return nil
}

func clampDir(delta int) int {
	if delta < 0 {
		return -1
	}
	if delta > 0 {
		return 1
	}
	return 0
}

func (m *Model) ensureComposeSubSelection() {
	st := m.selectedCompose()
	if st == nil {
		return
	}
	switch m.composeTab {
	case domain.ComposeTabConfig:
		if m.composeConfigSel < 0 && len(m.composeConfigFiles(st)) > 0 {
			m.composeConfigSel = 0
		}
	case domain.ComposeTabServices:
		if m.composeServiceSel < 0 && len(st.Services) > 0 {
			m.composeServiceSel = 0
		}
	case domain.ComposeTabContainers:
		if m.composeContainerSelIdx < 0 && len(st.Containers) > 0 {
			m.composeContainerSelIdx = 0
		}
	case domain.ComposeTabImages:
		if m.composeImageSelIdx < 0 && len(m.composeStackImages(st)) > 0 {
			m.composeImageSelIdx = 0
		}
	case domain.ComposeTabVolumes:
		if m.composeVolumeSelIdx < 0 && len(m.composeStackVolumes(st)) > 0 {
			m.composeVolumeSelIdx = 0
		}
	}
}

func composeSepWidth(wsWidth int) int {
	w := wsWidth - 2
	if w > 60 {
		w = 60
	}
	if w < 10 {
		w = 10
	}
	return w
}

// composeStateCell returns a colored state label matching the Containers section.
func (m *Model) composeStateCell(state string, width int) string {
	label := state
	style := m.styles.StatusStopped
	switch strings.ToLower(state) {
	case "running":
		style = m.styles.StatusRunning
		label = "● " + state
	case "restarting", "paused", "healthy":
		style = m.styles.StatusWarning
		if state == "healthy" {
			style = m.styles.StatusRunning
		}
		label = "◐ " + state
	case "exited", "dead", "stopped", "created":
		label = "○ " + state
	case "":
		label = "—"
	default:
		if state != "" {
			label = "○ " + state
		}
	}
	return style.Render(padLine(truncateString(label, width), width))
}

// composeHealthCell colors health strings.
func (m *Model) composeHealthCell(health string, width int) string {
	if health == "" {
		return padLine("—", width)
	}
	style := m.styles.MutedText
	switch strings.ToLower(health) {
	case "healthy":
		style = m.styles.StatusRunning
	case "unhealthy":
		style = m.styles.StatusStopped
	case "starting":
		style = m.styles.StatusWarning
	}
	return style.Render(padLine(truncateString(health, width), width))
}

func (m *Model) renderComposeServices(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its services.")
	}
	if len(st.Services) == 0 {
		return m.styles.MutedText.Render("No services found in this stack.")
	}
	// Map service -> container names for the CONTAINERS column.
	svcContainers := make(map[string][]string)
	for _, c := range st.Containers {
		svcName := ""
		if c.Labels != nil {
			svcName = c.Labels["com.docker.compose.service"]
		}
		if svcName == "" {
			for _, svc := range st.Services {
				if strings.HasPrefix(c.Name, st.Name+"-"+svc.Name) {
					svcName = svc.Name
					break
				}
			}
		}
		if svcName != "" {
			svcContainers[svcName] = append(svcContainers[svcName], c.Name)
		}
	}

	maxLines := m.composeListMaxLines()
	// Reserve lines for the selected-service detail panel below the list.
	if maxLines > 6 {
		maxLines = maxLines - 4
	}
	if maxLines < 3 {
		maxLines = 3
	}
	total := len(st.Services)
	if m.composeServiceSel < 0 {
		m.composeServiceSel = 0
	}
	if m.composeServiceSel >= total {
		m.composeServiceSel = total - 1
	}
	start, end := WindowedRows(total, m.composeServiceSel, maxLines)
	nameW, stateW, healthW, contW := 16, 11, 10, 18
	header := m.styles.TableHeader.Render(padLine(
		fmt.Sprintf("%-*s %-*s %-*s %-*s %s", nameW, "SERVICE", stateW, "STATE", healthW, "HEALTH", contW, "CONTAINERS", "IMAGE"),
		wsWidth-2))
	hint := m.styles.MutedText.Render("  [Tab] switch lists · ↑↓ move · u start · t/s stop · r restart · R rebuild · b build")
	var data []string
	for i := start; i < end; i++ {
		s := st.Services[i]
		cNames := svcContainers[s.Name]
		contStr := strings.Join(cNames, ", ")
		if contStr == "" {
			contStr = "-"
		}
		nameCell := padLine(truncateString(s.Name, nameW), nameW)
		stateCell := m.composeStateCell(s.State, stateW)
		healthCell := m.composeHealthCell(s.Health, healthW)
		contCell := padLine(truncateString(contStr, contW), contW)
		imgW := wsWidth - 2 - nameW - stateW - healthW - contW - 4
		if imgW < 8 {
			imgW = 8
		}
		imgCell := truncateString(s.Image, imgW)
		if i == m.composeServiceSel {
			nameCell = m.styles.TableRowSelected.Render(nameCell)
			contCell = m.styles.TableRowSelected.Render(contCell)
			imgCell = m.styles.TableRowSelected.Render(padLine(imgCell, imgW))
		} else {
			nameCell = m.styles.TableRow.Render(nameCell)
			contCell = m.styles.TableRow.Render(contCell)
			imgCell = m.styles.TableRow.Render(padLine(imgCell, imgW))
		}
		row := nameCell + " " + stateCell + " " + healthCell + " " + contCell + " " + imgCell
		data = append(data, row)
	}
	list := WithAutoScrollbar(DefaultScrollbarStyles(m.styles), header+"\n"+hint+"\n"+strings.Join(data, "\n"), total, maxLines, start, 2)

	detail := m.renderSelectedComposeServiceDetail(st, svcContainers, wsWidth)
	sep := m.styles.MutedText.Render(strings.Repeat("─", composeSepWidth(wsWidth)))
	return lipgloss.JoinVertical(lipgloss.Left, list, sep, detail)
}

func (m *Model) renderSelectedComposeServiceDetail(st *domain.ComposeStackItem, svcContainers map[string][]string, wsWidth int) string {
	if st == nil || len(st.Services) == 0 || m.composeServiceSel < 0 || m.composeServiceSel >= len(st.Services) {
		return ""
	}
	s := st.Services[m.composeServiceSel]
	kv := func(k, v string) string {
		return fmt.Sprintf("  %s %s", m.styles.FieldKey.Render(k+":"), m.styles.FieldValue.Render(v))
	}
	section := func(title string) string {
		return "  " + m.styles.TableHeader.Render(title)
	}

	var b strings.Builder
	b.WriteString(section(fmt.Sprintf("SERVICE (%s):", s.Name)))
	b.WriteString("\n")
	b.WriteString(kv("State", s.State))
	b.WriteString("\n")
	if s.Health != "" {
		b.WriteString(kv("Health", s.Health))
		b.WriteString("\n")
	}
	if s.Image != "" {
		b.WriteString(kv("Image", truncateString(s.Image, wsWidth-14)))
		b.WriteString("\n")
	}
	if s.Ports != "" {
		b.WriteString(kv("Ports", truncateString(s.Ports, wsWidth-14)))
		b.WriteString("\n")
	}

	cNames := svcContainers[s.Name]
	if len(cNames) > 0 {
		b.WriteString(kv("Containers", fmt.Sprintf("%d", len(cNames))))
		b.WriteString("\n")
		b.WriteString(wrapListLines(cNames, wsWidth-4, "    "))
		b.WriteString("\n")
	} else {
		b.WriteString(kv("Containers", "none"))
		b.WriteString("\n")
	}

	// Start time: earliest CreatedAt among this service's containers.
	var started string
	for _, c := range st.Containers {
		svcName := c.Labels["com.docker.compose.service"]
		if svcName == "" && strings.HasPrefix(c.Name, st.Name+"-"+s.Name) {
			svcName = s.Name
		}
		if svcName != s.Name {
			continue
		}
		if c.CreatedAt != "" && (started == "" || c.CreatedAt < started) {
			started = c.CreatedAt
		}
	}
	if started != "" {
		b.WriteString(kv("Created", started))
		b.WriteString("\n")
	}

	// Resource usage for this service's containers.
	var cpu float64
	var memUsage, memLimit, netRx, netTx uint64
	for _, c := range st.Containers {
		svcName := c.Labels["com.docker.compose.service"]
		if svcName == "" && strings.HasPrefix(c.Name, st.Name+"-"+s.Name) {
			svcName = s.Name
		}
		if svcName != s.Name {
			continue
		}
		if stats, ok := m.composeContainerStats[c.ID]; ok {
			cpu += stats.CPUPercent
			memUsage += stats.MemoryUsage
			memLimit += stats.MemoryLimit
			netRx += stats.NetworkRx
			netTx += stats.NetworkTx
		}
	}
	if memLimit > 0 || cpu > 0 {
		memPct := 0.0
		if memLimit > 0 {
			memPct = float64(memUsage) / float64(memLimit) * 100
		}
		b.WriteString("\n")
		b.WriteString(section("RESOURCE USAGE:"))
		b.WriteString("\n")
		b.WriteString(fmt.Sprintf("  %s %s  %s %s  %s %s  %s %s",
			m.styles.FieldKey.Render("CPU:"),
			m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", cpu)),
			m.styles.FieldKey.Render("MEM:"),
			m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", memPct)),
			m.styles.FieldKey.Render("NET RX:"),
			m.styles.FieldValue.Render(formatBytes(int64(netRx))),
			m.styles.FieldKey.Render("NET TX:"),
			m.styles.FieldValue.Render(formatBytes(int64(netTx))),
		))
		b.WriteString("\n")
	}

	if len(s.Volumes) > 0 {
		b.WriteString("\n")
		b.WriteString(section("VOLUMES:"))
		b.WriteString("\n")
		b.WriteString(wrapListLines(s.Volumes, wsWidth-4, "  "))
		b.WriteString("\n")
	}
	if len(s.DependsOn) > 0 {
		b.WriteString(kv("Depends on", strings.Join(s.DependsOn, ", ")))
		b.WriteString("\n")
	}
	return b.String()
}

// composeStackImages resolves image refs from the selected stack against the
// global images list so columns match the main Images section.
func (m *Model) composeStackImages(st *domain.ComposeStackItem) []domain.ImageItem {
	if st == nil {
		return nil
	}
	seen := map[string]bool{}
	var refs []string
	for _, s := range st.Services {
		if s.Image != "" && !seen[s.Image] {
			seen[s.Image] = true
			refs = append(refs, s.Image)
		}
	}
	for _, c := range st.Containers {
		if c.Image != "" && !seen[c.Image] {
			seen[c.Image] = true
			refs = append(refs, c.Image)
		}
	}
	sort.Strings(refs)
	out := make([]domain.ImageItem, 0, len(refs))
	for _, ref := range refs {
		item := domain.ImageItem{Tag: ref, ID: "—", Size: "—", CreatedAt: "—"}
		for _, img := range m.images {
			if img.Tag == ref || strings.HasPrefix(img.Tag, ref) || strings.HasPrefix(ref, img.Tag) ||
				(img.ID != "" && (strings.HasPrefix(ref, img.ID) || strings.Contains(ref, img.ID))) {
				item = img
				if item.Tag == "" {
					item.Tag = ref
				}
				break
			}
			// Match by image name without tag
			if strings.Contains(img.Tag, ":") && strings.Split(img.Tag, ":")[0] == strings.Split(ref, ":")[0] &&
				(strings.HasSuffix(ref, ":"+strings.Split(img.Tag, ":")[1]) || !strings.Contains(ref, ":")) {
				item = img
				break
			}
		}
		out = append(out, item)
	}
	return out
}

// composeStackVolumes resolves volumes used by this stack:
//  1. named volumes declared in service mount specs
//  2. global volumes mounted by any stack container (UsedByContainers)
//  3. volumes named with the compose project prefix (project_vol)
func (m *Model) composeStackVolumes(st *domain.ComposeStackItem) []domain.VolumeItem {
	if st == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []domain.VolumeItem
	add := func(v domain.VolumeItem) {
		if v.Name == "" || seen[v.Name] {
			return
		}
		seen[v.Name] = true
		out = append(out, v)
	}
	resolve := func(ref string) domain.VolumeItem {
		item := domain.VolumeItem{Name: ref, Driver: "—", MountPoint: "—"}
		for _, vol := range m.volumes {
			if vol.Name == ref || strings.HasSuffix(vol.Name, "_"+ref) {
				return vol
			}
		}
		// Loose match last — prefer exact/suffix first.
		for _, vol := range m.volumes {
			if strings.Contains(vol.Name, ref) {
				return vol
			}
		}
		return item
	}

	// From service volume declarations (compose file).
	for _, s := range st.Services {
		for _, v := range s.Volumes {
			name := v
			if i := strings.IndexByte(v, ':'); i > 0 {
				name = v[:i]
			}
			name = strings.TrimSpace(name)
			if name == "" || strings.HasPrefix(name, "/") || strings.HasPrefix(name, ".") {
				continue // bind mount
			}
			add(resolve(name))
		}
	}

	// From global volume list: volumes used by this stack's containers.
	cNames := map[string]bool{}
	for _, c := range st.Containers {
		cNames[c.Name] = true
		if c.ID != "" {
			cNames[c.ID] = true
		}
	}
	proj := strings.ToLower(st.Name)
	for _, vol := range m.volumes {
		if seen[vol.Name] {
			continue
		}
		used := false
		for _, u := range vol.UsedByContainers {
			if cNames[u] || strings.HasPrefix(u, st.Name+"-") || strings.HasPrefix(u, st.Name+"_") {
				used = true
				break
			}
		}
		// Compose default naming: <project>_<volume>
		if !used && proj != "" && (strings.HasPrefix(strings.ToLower(vol.Name), proj+"_") ||
			strings.HasPrefix(strings.ToLower(vol.Name), proj+"-")) {
			used = true
		}
		if used {
			add(vol)
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (m *Model) composeSelectedVolumeName() string {
	st := m.selectedCompose()
	if st == nil {
		return ""
	}
	vols := m.composeStackVolumes(st)
	if m.composeVolumeSelIdx >= 0 && m.composeVolumeSelIdx < len(vols) {
		return vols[m.composeVolumeSelIdx].Name
	}
	return ""
}

func (m *Model) renderComposeContainers(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its containers.")
	}
	if len(st.Containers) == 0 {
		return m.styles.MutedText.Render("No containers in this stack.")
	}
	// Enrich from global container list (Ports, IP) when available.
	containers := make([]domain.ContainerItem, len(st.Containers))
	copy(containers, st.Containers)
	for i, c := range containers {
		for _, gc := range m.containers {
			if gc.ID == c.ID || gc.Name == c.Name || (len(gc.ID) >= 12 && len(c.ID) >= 12 && gc.ID[:12] == c.ID[:12]) {
				if c.Ports == "" {
					containers[i].Ports = gc.Ports
				}
				if c.IPAddress == "" {
					containers[i].IPAddress = gc.IPAddress
				}
				if c.CreatedAt == "" {
					containers[i].CreatedAt = gc.CreatedAt
				}
				break
			}
		}
	}

	maxLines := m.composeListMaxLines()
	if maxLines > 8 {
		maxLines = maxLines - 5 // room for detail panel
	}
	if maxLines < 3 {
		maxLines = 3
	}
	total := len(containers)
	if m.composeContainerSelIdx < 0 && total > 0 {
		m.composeContainerSelIdx = 0
	}
	if m.composeContainerSelIdx >= total {
		m.composeContainerSelIdx = total - 1
	}
	start, end := WindowedRows(total, m.composeContainerSelIdx, maxLines)

	// Same columns as main Containers table.
	bodyW := wsWidth - 2
	if bodyW < 20 {
		bodyW = 20
	}
	idW, nameW, imgW, stateW, portsW := 12, 16, 18, 12, 14
	ipW := bodyW - (idW + nameW + imgW + stateW + portsW + 5)
	if ipW < 8 {
		ipW = 8
	}
	header := m.styles.TableHeader.Render(padLine(
		fmt.Sprintf("%-*s %-*s %-*s %-*s %-*s %-*s",
			idW, "CONTAINER ID", nameW, "NAME", imgW, "IMAGE", stateW, "STATE", portsW, "PORTS", ipW, "IP ADDRESS"),
		wsWidth-2))
	hint := m.styles.MutedText.Render("  containers of this stack  (↑↓ select · u start · t/s stop · r restart · d remove)")
	var data []string
	for i := start; i < end; i++ {
		c := containers[i]
		idCell := padLine(truncateString(c.ID, idW), idW)
		nameCell := padLine(truncateString(c.Name, nameW), nameW)
		imgCell := padLine(truncateString(c.Image, imgW), imgW)
		stateCell := m.composeStateCell(c.State, stateW)
		portsCell := padLine(truncateString(c.Ports, portsW), portsW)
		ipCell := padLine(truncateString(c.IPAddress, ipW), ipW)
		if i == m.composeContainerSelIdx {
			idCell = m.styles.TableRowSelected.Render(idCell)
			nameCell = m.styles.TableRowSelected.Render(nameCell)
			imgCell = m.styles.TableRowSelected.Render(imgCell)
			portsCell = m.styles.TableRowSelected.Render(portsCell)
			ipCell = m.styles.TableRowSelected.Render(ipCell)
		} else {
			idCell = m.styles.TableRow.Render(idCell)
			nameCell = m.styles.TableRow.Render(nameCell)
			imgCell = m.styles.TableRow.Render(imgCell)
			portsCell = m.styles.TableRow.Render(portsCell)
			ipCell = m.styles.TableRow.Render(ipCell)
		}
		row := idCell + " " + nameCell + " " + imgCell + " " + stateCell + " " + portsCell + " " + ipCell
		data = append(data, row)
	}
	list := WithAutoScrollbar(DefaultScrollbarStyles(m.styles), header+"\n"+hint+"\n"+strings.Join(data, "\n"), total, maxLines, start, 2)
	detail := m.renderSelectedComposeContainerDetail(containers, wsWidth)
	sep := m.styles.MutedText.Render(strings.Repeat("─", composeSepWidth(wsWidth)))
	return lipgloss.JoinVertical(lipgloss.Left, list, sep, detail)
}

func (m *Model) renderSelectedComposeContainerDetail(containers []domain.ContainerItem, wsWidth int) string {
	if m.composeContainerSelIdx < 0 || m.composeContainerSelIdx >= len(containers) {
		return ""
	}
	c := containers[m.composeContainerSelIdx]
	kv := func(k, v string) string {
		return fmt.Sprintf("  %s %s", m.styles.FieldKey.Render(k+":"), m.styles.FieldValue.Render(v))
	}
	section := func(title string) string {
		return "  " + m.styles.TableHeader.Render(title)
	}
	var b strings.Builder
	b.WriteString(section(fmt.Sprintf("CONTAINER (%s):", c.Name)))
	b.WriteString("\n")
	b.WriteString(kv("ID", c.ID))
	b.WriteString("\n")
	b.WriteString(kv("State", c.State))
	b.WriteString("\n")
	if c.Image != "" {
		b.WriteString(kv("Image", truncateString(c.Image, wsWidth-14)))
		b.WriteString("\n")
	}
	if c.Ports != "" {
		b.WriteString(kv("Ports", truncateString(c.Ports, wsWidth-14)))
		b.WriteString("\n")
	}
	if c.IPAddress != "" {
		b.WriteString(kv("IP", c.IPAddress))
		b.WriteString("\n")
	}
	if c.CreatedAt != "" {
		b.WriteString(kv("Created", c.CreatedAt))
		b.WriteString("\n")
	}
	if svc := c.Labels["com.docker.compose.service"]; svc != "" {
		b.WriteString(kv("Service", svc))
		b.WriteString("\n")
	}

	if stats, ok := m.composeContainerStats[c.ID]; ok {
		memPct := 0.0
		if stats.MemoryLimit > 0 {
			memPct = float64(stats.MemoryUsage) / float64(stats.MemoryLimit) * 100
		}
		b.WriteString("\n")
		b.WriteString(section("RESOURCE USAGE:"))
		b.WriteString("\n")
		b.WriteString(fmt.Sprintf("  %s %s  %s %s  %s %s  %s %s",
			m.styles.FieldKey.Render("CPU:"),
			m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", stats.CPUPercent)),
			m.styles.FieldKey.Render("MEM:"),
			m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", memPct)),
			m.styles.FieldKey.Render("NET RX:"),
			m.styles.FieldValue.Render(formatBytes(int64(stats.NetworkRx))),
			m.styles.FieldKey.Render("NET TX:"),
			m.styles.FieldValue.Render(formatBytes(int64(stats.NetworkTx))),
		))
		b.WriteString("\n")
	}
	return b.String()
}

func (m *Model) renderComposeImages(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its images.")
	}
	imgs := m.composeStackImages(st)
	if len(imgs) == 0 {
		return m.styles.MutedText.Render("No images declared in this stack.")
	}
	maxLines := m.composeListMaxLines()
	total := len(imgs)
	if m.composeImageSelIdx < 0 && total > 0 {
		m.composeImageSelIdx = 0
	}
	if m.composeImageSelIdx >= total {
		m.composeImageSelIdx = total - 1
	}
	start, end := WindowedRows(total, m.composeImageSelIdx, maxLines)

	idW, tagW, sizeW, createdW := 12, 28, 10, 16
	header := m.styles.TableHeader.Render(padLine(
		fmt.Sprintf("%-*s %-*s %*s %-*s", idW, "IMAGE ID", tagW, "TAG", sizeW, "SIZE", createdW, "CREATED AT"),
		wsWidth-2))
	hint := m.styles.MutedText.Render("  images used by this stack  (↑↓ select · d remove)")
	var data []string
	for i := start; i < end; i++ {
		img := imgs[i]
		row := fmt.Sprintf("%-*s %-*s %*s %-*s",
			idW, truncateString(img.ID, idW),
			tagW, truncateString(img.Tag, tagW),
			sizeW, truncateString(img.Size, sizeW),
			createdW, truncateString(img.CreatedAt, createdW))
		style := m.styles.TableRow
		if i == m.composeImageSelIdx {
			style = m.styles.TableRowSelected
		}
		data = append(data, style.Render(padLine(truncateString(row, wsWidth-2), wsWidth-2)))
	}
	return WithAutoScrollbar(DefaultScrollbarStyles(m.styles), header+"\n"+hint+"\n"+strings.Join(data, "\n"), total, maxLines, start, 2)
}

func (m *Model) renderComposeVolumes(wsWidth int) string {
	st := m.selectedCompose()
	if st == nil {
		return m.styles.MutedText.Render("Select a compose stack to view its volumes.")
	}
	vols := m.composeStackVolumes(st)
	if len(vols) == 0 {
		return lipgloss.JoinVertical(lipgloss.Left,
			m.styles.MutedText.Render("No named volumes found for this stack."),
			m.styles.MutedText.Render("  Bind mounts are omitted; named volumes show when declared or used by containers."),
		)
	}
	maxLines := m.composeListMaxLines()
	total := len(vols)
	if m.composeVolumeSelIdx < 0 && total > 0 {
		m.composeVolumeSelIdx = 0
	}
	if m.composeVolumeSelIdx >= total {
		m.composeVolumeSelIdx = total - 1
	}
	start, end := WindowedRows(total, m.composeVolumeSelIdx, maxLines)

	nameW, drvW, sizeW, usedW, mountW := 22, 8, 8, 16, 20
	header := m.styles.TableHeader.Render(padLine(
		fmt.Sprintf("%-*s %-*s %*s %-*s %-*s", nameW, "VOLUME NAME", drvW, "DRIVER", sizeW, "SIZE", usedW, "USED BY", mountW, "MOUNT POINT"),
		wsWidth-2))
	hint := m.styles.MutedText.Render("  volumes used by this stack  (↑↓ select · d remove · B backup)")
	var data []string
	for i := start; i < end; i++ {
		v := vols[i]
		row := fmt.Sprintf("%-*s %-*s %*s %-*s %-*s",
			nameW, truncateString(v.Name, nameW),
			drvW, truncateString(v.Driver, drvW),
			sizeW, truncateString(formatVolumeSize(v.UsageBytes), sizeW),
			usedW, truncateString(volumeUsedByLabel(v), usedW),
			mountW, truncateString(v.MountPoint, mountW))
		style := m.styles.TableRow
		if i == m.composeVolumeSelIdx {
			style = m.styles.TableRowSelected
		}
		data = append(data, style.Render(padLine(truncateString(row, wsWidth-2), wsWidth-2)))
	}
	return WithAutoScrollbar(DefaultScrollbarStyles(m.styles), header+"\n"+hint+"\n"+strings.Join(data, "\n"), total, maxLines, start, 2)
}

// loadComposeTabContentCmd fetches the data needed for the selected stack's
// current tab. Does NOT reset list selection — callers that change stack/tab
// must call resetComposeSubSelection() first.
func (m *Model) loadComposeTabContentCmd() tea.Cmd {
	st := m.selectedCompose()
	if st == nil {
		return nil
	}
	if m.composeHasSubList() {
		m.composeSubListFocus = true
		m.ensureComposeSubSelection()
	} else {
		m.composeSubListFocus = false
	}
	// Clamp selection indices to current list lengths (do not zero them).
	m.clampComposeSubSelection()
	switch m.composeTab {
	case domain.ComposeTabDetails, domain.ComposeTabServices, domain.ComposeTabContainers:
		if len(st.Containers) > 0 {
			ids := make([]string, len(st.Containers))
			for i, c := range st.Containers {
				ids[i] = c.ID
			}
			return m.dockerService.FetchContainersStatsCmd(ids)
		}
	case domain.ComposeTabConfig:
		return nil
	case domain.ComposeTabVolumes:
		// Volumes list is derived from m.volumes; only fetch if empty to avoid
		// a VolumesLoadedMsg → loadComposeTabContentCmd → FetchVolumesCmd loop
		// that resets selection on every tick.
		if len(m.volumes) == 0 {
			return m.dockerService.FetchVolumesCmd()
		}
		return nil
	case domain.ComposeTabLogs:
		return m.dockerService.ComposeLogsCmd(st.Name, st.ConfigPath)
	}
	return nil
}

// resetComposeSubSelection clears sub-list selection (call on stack/tab change).
func (m *Model) resetComposeSubSelection() {
	m.composeContainerSelIdx = 0
	m.composeImageSelIdx = 0
	m.composeVolumeSelIdx = 0
	m.composeServiceSel = 0
	m.composeConfigSel = 0
}

// clampComposeSubSelection keeps selection indices in range for the active tab.
func (m *Model) clampComposeSubSelection() {
	st := m.selectedCompose()
	if st == nil {
		return
	}
	clamp := func(idx *int, n int) {
		if n <= 0 {
			*idx = 0
			return
		}
		if *idx < 0 {
			*idx = 0
		}
		if *idx >= n {
			*idx = n - 1
		}
	}
	switch m.composeTab {
	case domain.ComposeTabConfig:
		clamp(&m.composeConfigSel, len(m.composeConfigFiles(st)))
	case domain.ComposeTabServices:
		clamp(&m.composeServiceSel, len(st.Services))
	case domain.ComposeTabContainers:
		clamp(&m.composeContainerSelIdx, len(st.Containers))
	case domain.ComposeTabImages:
		clamp(&m.composeImageSelIdx, len(m.composeStackImages(st)))
	case domain.ComposeTabVolumes:
		clamp(&m.composeVolumeSelIdx, len(m.composeStackVolumes(st)))
	}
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
	m.composeLogViewGen++
	m.composeLogFilter.RatePerSec = docker.ComputeLogRate(m.composeLogLines)
	if m.composeLogCursorLine >= len(m.composeLogView) {
		m.composeLogCursorLine = len(m.composeLogView) - 1
	}
	if m.composeLogCursorLine < 0 {
		m.composeLogCursorLine = 0
	}
}

// composeLogPlainRow renders one logical line as wrapped plain rows (gutter +
// text, no colorization): row 0 carries the timestamp gutter, continuation
// rows carry a blank gutter. The rows are cached per projection + width so
// scrolling re-wraps nothing.
func (m *Model) composeLogPlainRow(i int, textW int) []string {
	line := m.composeLogView[i]
	var gutter, text string
	if matches := composeLogTimeRe.FindStringSubmatch(line); len(matches) == 3 {
		gutter = fmt.Sprintf("%*s", gutterW, matches[1])
		text = matches[2]
	} else {
		gutter = strings.Repeat(" ", gutterW)
		text = line
	}
	wrapped := m.wrapLogLine(text, textW)
	rows := make([]string, len(wrapped))
	for j, w := range wrapped {
		prefix := gutter
		if j > 0 {
			prefix = strings.Repeat(" ", gutterW)
		}
		rows[j] = prefix + " " + w
	}
	return rows
}

// ensureComposeLogPlainRows rebuilds the wrapped plain rows whenever the
// compose log projection or the pane width changes. The cursor and search
// highlights are applied on top at render time, so scrolling a long buffer
// re-styles only the single cursor line instead of the whole buffer.
func (m *Model) ensureComposeLogPlainRows(vw int) {
	textW := vw - gutterW - 2
	if textW < 20 {
		textW = 20
	}
	if len(m.composeLogPlainRows) == len(m.composeLogView) &&
		m.composeLogPlainK.gen == m.composeLogViewGen &&
		m.composeLogPlainK.vw == vw {
		return
	}
	rows := make([][]string, len(m.composeLogView))
	for i := range m.composeLogView {
		rows[i] = m.composeLogPlainRow(i, textW)
	}
	m.composeLogPlainRows = rows
	m.composeLogPlainK.gen = m.composeLogViewGen
	m.composeLogPlainK.vw = vw
}

// renderComposeLogLines renders the gutter + text for compose logs. Per-line
// coloring is deliberately omitted (it cost a regexp + lipgloss render per
// line on every frame); only the cursor and search-hit rows are highlighted.
func (m *Model) renderComposeLogLines() string {
	if len(m.composeLogView) == 0 {
		return ""
	}
	vw := m.composeInspectViewport.Width
	if vw <= 0 {
		vw = 80
	}
	m.ensureComposeLogPlainRows(vw)
	matched := make(map[int]bool)
	if m.composeLogSearchQuery != "" {
		for _, mi := range m.composeLogSearchMatches {
			matched[mi] = true
		}
	}
	var out []string
	for i := range m.composeLogView {
		rows := m.composeLogPlainRows[i]
		if i == m.composeLogCursorLine || matched[i] {
			style := m.styles.LogCursor
			if matched[i] {
				style = m.styles.LogSearchHit
			}
			styled := make([]string, len(rows))
			for j, r := range rows {
				if j == 0 {
					styled[j] = style.Render(r)
				} else {
					styled[j] = r
				}
			}
			out = append(out, styled...)
		} else {
			out = append(out, rows...)
		}
	}
	return strings.Join(out, "\n")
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
			for _, r := range msg.Runes {
				if r >= '0' && r <= '9' {
					m.composeLogGotoInput += string(r)
				}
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
			for _, r := range msg.Runes {
				if r >= 32 && r != 127 {
					m.composeLogSearchInput += string(r)
				}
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
	m.composeLogsContent = content
	m.composeLogsWidth = m.composeInspectViewport.Width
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
