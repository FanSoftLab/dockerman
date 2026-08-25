package ui

import (
	"dockerman/internal/domain"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// diagnosticActionsList returns the intent-based Actions hub shown in the
// Diagnostics section. Each entry maps to an existing domain.ActionType so the
// keyboard shortcuts keep working.
func (m *Model) diagnosticActionsList() []domain.DiagnosticAction {
	// Local copy so we can take its address for the Navigate field.
	sys := domain.SectionSystem
	return []domain.DiagnosticAction{
		// Safe
		{Key: "p", Label: "Prune Docker", Desc: "Unused containers, networks & images — keeps volumes", Risk: domain.RiskSafe, Kind: domain.ActionPruneSystem},
		{Key: "b", Label: "Clean Build Cache", Desc: "Build artifacts only (keeps source cache)", Risk: domain.RiskSafe, Kind: domain.ActionPruneBuildxSourceCache},
		{Key: "l", Label: "Prune Unused Networks", Desc: "Remove dangling networks", Risk: domain.RiskSafe, Kind: domain.ActionPruneNetworks},
		{Key: "g", Label: "Generate Diagnostic Report", Desc: "Snapshot daemon, disk, counts and alerts into a saveable report", Risk: domain.RiskSafe, Kind: domain.ActionGenerateReport},
		{Key: "c", Label: "Disk Cleanup", Desc: "Open the System cleanup hub", Risk: domain.RiskSafe, Navigate: &sys},
		// Moderate
		{Key: "P", Label: "Update All Images", Desc: "Pull latest tags for every image", Risk: domain.RiskModerate, Kind: domain.ActionUpdateAllImages},
		{Key: "C", Label: "Remove All Stopped", Desc: "Force-remove all stopped containers", Risk: domain.RiskModerate, Kind: domain.ActionRemoveStopped},
		{Key: "v", Label: "Prune Orphan Volumes", Desc: "Remove volumes not used by any container", Risk: domain.RiskModerate, Kind: domain.ActionPruneOrphanVolumes},
		// Aggressive
		{Key: "B", Label: "Clean ALL Build Cache", Desc: "Removes all Buildx cache (sources may re-download)", Risk: domain.RiskAggressive, Kind: domain.ActionPruneBuildxAll},
		{Key: "R", Label: "Restart All Containers", Desc: "Restart every container", Risk: domain.RiskAggressive, Kind: domain.ActionRestartAll},
	}
}

func riskLabel(r domain.RiskLevel) string {
	return r.Badge()
}

// storageAnalyzerLines builds the per-category reclaimable breakdown shown on
// the Storage analyzer tab.
func (m *Model) storageAnalyzerLines() []string {
	du := m.diskUsage
	return []string{
		m.styles.TableHeader.Render("STORAGE ANALYZER (per-category)"),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Images:"), m.styles.FieldValue.Render(fmt.Sprintf("size %d MB | reclaimable %d MB", du.ImagesSize/(1024*1024), du.ImagesReclaimable/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Containers:"), m.styles.FieldValue.Render(fmt.Sprintf("size %d MB | reclaimable %d MB", du.ContainersSize/(1024*1024), du.ContainersReclaimable/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Volumes:"), m.styles.FieldValue.Render(fmt.Sprintf("size %d MB | reclaimable %d MB", du.VolumesSize/(1024*1024), du.VolumesReclaimable/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Build Cache:"), m.styles.FieldValue.Render(fmt.Sprintf("size %d MB | reclaimable %d MB", du.BuildCacheSize/(1024*1024), du.BuildCacheReclaimable/(1024*1024)))),
	}
}

func (m *Model) renderDiagnosticsSection() string {
	width := m.tableView.width
	if width <= 0 {
		width = 80
	}

	tabs := domain.DiagnosticTabs()
	tabRenders := make([]string, 0, len(tabs))
	for _, t := range tabs {
		if t == m.diagnosticTab {
			tabRenders = append(tabRenders, m.styles.TabActive.Render(t.String()))
		} else {
			tabRenders = append(tabRenders, m.styles.TabInactive.Render(t.String()))
		}
	}
	tabBar := m.styles.TabBar.Width(width).Render(strings.Join(tabRenders, " "))

	var body string
	switch m.diagnosticTab {
	case domain.DiagTabAlerts:
		body = m.renderDiagAlerts(width)
	case domain.DiagTabHistory:
		body = m.renderResourceHistoryPanel(width)
	case domain.DiagTabStorage:
		body = strings.Join([]string{
			strings.Join(m.storageAnalyzerLines(), "\n"),
			m.renderReclaimableBar(width),
		}, "\n\n")
	case domain.DiagTabHub:
		body = m.renderDiagHub(width)
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, "", body)
}

// renderDiagAlerts shows the threshold alerts plus the derived observations.
func (m *Model) renderDiagAlerts(width int) string {
	var b strings.Builder
	b.WriteString(m.renderResourceAlerts())
	b.WriteString("\n")

	if alerts := m.computeAlerts(); len(alerts) > 0 {
		b.WriteString("\n")
		b.WriteString(m.styles.StatusWarning.Render("OBSERVATIONS"))
		b.WriteString("\n")
		for _, a := range alerts {
			b.WriteString("  - " + truncateString(a, width-4) + "\n")
		}
	}
	return b.String()
}

// renderDiagHub renders the risk-ordered actions hub and the report summary.
// The rows are recorded before they are written so a click can be mapped back
// to its action (the workspace content starts below the tab bar).
func (m *Model) renderDiagHub(width int) string {
	if width <= 0 {
		width = 80
	}
	var b strings.Builder
	b.WriteString(m.styles.TableHeader.Render("ACTIONS HUB - RISK AND WHAT IS PRESERVED"))
	b.WriteString("\n")
	m.diagnosticSel = m.selectedIdx
	m.diagnosticActionRows = make(map[int]int, len(m.diagnosticActions))
	for i, a := range m.diagnosticActions {
		// Between workspaceFirstRow and the first hub row sit the tab bar,
		// its blank separator and the header's underline rule — three extra
		// terminal rows on top of the lines already written to the builder.
		m.diagnosticActionRows[workspaceFirstRow+3+strings.Count(b.String(), "\n")] = i
		cursor := "  "
		// Rows are bounded so none of them wraps: a wrapped row would shift
		// every row below it and break the click hit-test recorded above.
		descBudget := width - 2 - 12 - 4 - 26 - 2
		if descBudget < 12 {
			descBudget = 12
		}
		line := fmt.Sprintf("%-12s [%s] %-26s %s",
			riskLabel(a.Risk), a.Key, truncateString(a.Label, 26), truncateString(a.Desc, descBudget))
		if i == m.diagnosticSel {
			cursor = "> "
			b.WriteString(m.styles.SidebarActive.Render(cursor + line))
		} else {
			b.WriteString(m.styles.SidebarItem.Render(cursor + line))
		}
		b.WriteString("\n")
	}

	if m.diagnosticReport.Body != "" {
		b.WriteString("\n")
		b.WriteString(m.styles.FieldKey.Render("Report: "))
		b.WriteString(m.styles.MutedText.Render("ready — [i] view, [r] regenerate"))
	}

	return b.String()
}

func (m *Model) computeAlerts() []string {
	var alerts []string
	if m.systemStats.CPUUsagePct > 85 {
		alerts = append(alerts, fmt.Sprintf("Host CPU at %.0f%%", m.systemStats.CPUUsagePct))
	}
	if m.systemStats.RAMUsagePct > 85 {
		alerts = append(alerts, fmt.Sprintf("Host memory at %.0f%%", m.systemStats.RAMUsagePct))
	}
	if m.diskUsage.HostTotalBytes > 0 {
		pct := float64(m.diskUsage.HostUsedBytes) / float64(m.diskUsage.HostTotalBytes) * 100
		if pct > 85 {
			alerts = append(alerts, fmt.Sprintf("Host disk at %.0f%%", pct))
		}
	}
	if m.diskUsage.ReclaimableSpace > 1024*1024*1024 {
		alerts = append(alerts, fmt.Sprintf("%.1f GB reclaimable storage available", float64(m.diskUsage.ReclaimableSpace)/(1024*1024*1024)))
	}
	orphans := 0
	for _, v := range m.volumes {
		if v.IsOrphan {
			orphans++
		}
	}
	if orphans > 0 {
		alerts = append(alerts, fmt.Sprintf("%d orphan volumes (not used by any container)", orphans))
	}
	return alerts
}

func (m *Model) renderEventsSection() string {
	width := m.tableView.width
	if width <= 0 {
		width = 100
	}
	var b strings.Builder
	title := "EVENTS STREAM"
	if m.eventPaused {
		title += " [PAUSED]"
	}
	if f := m.eventFilterSummary(); f != "" {
		title += "  filter: " + f
	}
	b.WriteString(m.styles.TableHeader.Render(title))
	b.WriteString(fmt.Sprintf("  (%d events)\n\n", len(m.events)))

	if len(m.events) == 0 {
		b.WriteString(m.styles.MutedText.Render("Waiting for events… (ctrl+r to restart)"))
		return b.String()
	}

	maxRows := m.tableView.height - 4
	if maxRows < 5 {
		maxRows = 20
	}
	start := 0
	if len(m.events) > maxRows {
		start = len(m.events) - maxRows
	}
	for _, e := range m.events[start:] {
		style := m.styles.TableRow
		switch e.Action {
		case "die", "kill", "oom", "destroy":
			style = m.styles.StatusStopped
		case "start", "create":
			style = m.styles.StatusRunning
		case "stop", "pause", "restart":
			style = m.styles.StatusWarning
		}
		line := fmt.Sprintf("%s  %-12s %-14s %s",
			e.Time.Format("15:04:05"), e.Type, e.Action, truncateString(e.Actor, 44))
		b.WriteString(style.Render(truncateString(line, width)) + "\n")
	}
	return b.String()
}

// sparkline renders a compact block-char sparkline from a series of 0..100.
func (m *Model) sparkline(series []float64, width int) string {
	if width <= 0 {
		width = 20
	}
	if len(series) == 0 {
		return strings.Repeat("·", width)
	}
	bars := []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	step := float64(len(series)) / float64(width)
	var out []rune
	for i := 0; i < width; i++ {
		idx := int(float64(i) * step)
		if idx >= len(series) {
			idx = len(series) - 1
		}
		v := series[idx]
		if v < 0 {
			v = 0
		}
		if v > 100 {
			v = 100
		}
		bi := int(v / 100 * float64(len(bars)-1))
		out = append(out, bars[bi])
	}
	return string(out)
}

func cpuSeries(samples []domain.ResourceSample) []float64 {
	out := make([]float64, len(samples))
	for i, s := range samples {
		out[i] = s.CPU
	}
	return out
}
func memSeries(samples []domain.ResourceSample) []float64 {
	out := make([]float64, len(samples))
	for i, s := range samples {
		out[i] = s.Mem
	}
	return out
}

// eventFilterSummary renders the active docker-events filters for the header.
func (m *Model) eventFilterSummary() string {
	f := m.eventFilterOpts
	pairs := [][2]string{
		{"container", f.Container}, {"image", f.Image}, {"network", f.Network},
		{"volume", f.Volume}, {"service", f.Service}, {"type", f.Type},
	}
	var parts []string
	for _, p := range pairs {
		if p[1] != "" {
			parts = append(parts, p[0]+"="+p[1])
		}
	}
	return strings.Join(parts, " ")
}

func riskBadgeText(risk domain.RiskLevel) string {
	return lipgloss.NewStyle().Foreground(riskColor(risk)).Render(risk.Badge())
}

func defaultReportFileName(now time.Time) string {
	return fmt.Sprintf("dockerman-report-%s.txt", now.Format("20060102-150405"))
}

func diagnosticActionCopy(kind domain.ActionType, du domain.DiskUsageInfo) (frees, keeps string) {
	switch kind {
	case domain.ActionRemoveImage:
		return "unused images", "running containers' images"
	case domain.ActionPruneBuildxSourceCache:
		return "buildx source cache", "buildx cache"
	case domain.ActionPruneBuildxAll:
		return "all buildx cache", "buildx cache metadata"
	case domain.ActionPruneOrphanVolumes:
		return "orphan volumes", "volumes in use"
	case domain.ActionRestartAll:
		return "none", "all containers"
	case domain.ActionUpdateImage:
		return "old image layers", "current image layers"
	default:
		return "unknown", "unknown"
	}
}
