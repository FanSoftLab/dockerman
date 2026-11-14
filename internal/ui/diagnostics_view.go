package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// diagnosticActionsList returns the intent-based Actions hub shown in the
// Diagnostics section. Each entry maps to an existing domain.ActionType so the
// keyboard shortcuts keep working. Order matches hub groups in renderDiagHub:
// cleanup → maintenance → tools.
func (m *Model) diagnosticActionsList() []domain.DiagnosticAction {
	caps := docker.Caps()
	pruneLabel := "Prune System"
	if caps.Engine == docker.EngineDocker {
		pruneLabel = "Prune Docker"
	}
	all := []domain.DiagnosticAction{
		{Key: "p", Label: pruneLabel, Desc: "Unused containers, networks and images (no volumes). Default: no age filter.", Risk: domain.RiskSafe, Kind: domain.ActionPruneSystem},
		{Key: "b", Label: "Clean Build Cache", Desc: "builder prune: removes dangling/unused build cache.", Risk: domain.RiskSafe, Kind: domain.ActionPruneBuildxSourceCache},
		{Key: "C", Label: "Remove Stopped", Desc: "Force-removes stopped/exited containers. Running stay.", Risk: domain.RiskModerate, Kind: domain.ActionRemoveStopped},
		{Key: "v", Label: "Prune Orphan Volumes", Desc: "Deletes volumes not attached to any container.", Risk: domain.RiskModerate, Kind: domain.ActionPruneOrphanVolumes},
		{Key: "B", Label: "Clean ALL Build Cache", Desc: "builder prune -a: all unused build cache (not just dangling).", Risk: domain.RiskAggressive, Kind: domain.ActionPruneBuildxAll},
		{Key: "l", Label: "Prune Networks", Desc: "Removes unused networks.", Risk: domain.RiskSafe, Kind: domain.ActionPruneNetworks},
		{Key: "P", Label: "Update All Images", Desc: "Pulls latest tags for every local image.", Risk: domain.RiskModerate, Kind: domain.ActionUpdateAllImages},
		{Key: "R", Label: "Restart All", Desc: "Restarts every running container.", Risk: domain.RiskAggressive, Kind: domain.ActionRestartAll},
		{Key: "g", Label: "Diagnostic Report", Desc: "Snapshots daemon info, disk, counts and alerts.", Risk: domain.RiskSafe, Kind: domain.ActionGenerateReport},
		{Key: "c", Label: "Disk Cleanup", Desc: "Full form: scopes + optional until/label/build-cache filters.", Risk: domain.RiskSafe, Kind: domain.ActionOpenCleanupForm},
	}
	out := make([]domain.DiagnosticAction, 0, len(all))
	for _, a := range all {
		if !engineSupportsAction(a.Kind, caps) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// engineSupportsAction reports whether the action is available on the engine.
func engineSupportsAction(kind domain.ActionType, caps docker.EngineCaps) bool {
	switch kind {
	case domain.ActionPruneBuildxSourceCache, domain.ActionPruneBuildxAll:
		// builder prune works on Docker Engine; only Podman is excluded.
		return caps.Engine != docker.EnginePodman
	default:
		return true
	}
}

func riskLabel(r domain.RiskLevel) string {
	return r.Badge()
}

// storageCategory describes one Docker disk bucket for the analyzer UI.
type storageCategory struct {
	Label       string
	Size        int64
	Reclaimable int64
	HowToFree   string // shortcut hint → Actions Hub
	SafeNote    string
}

func (m *Model) storageCategories() []storageCategory {
	du := m.diskUsage
	caps := docker.Caps()
	pruneKey := "[p] Prune System"
	if caps.Engine == docker.EngineDocker {
		pruneKey = "[p] Prune Docker"
	}
	cats := []storageCategory{
		{
			Label: "Images", Size: du.ImagesSize, Reclaimable: du.ImagesReclaimable,
			HowToFree: pruneKey,
			SafeNote:  "keeps images still used by containers",
		},
		{
			Label: "Containers (writable layers)", Size: du.ContainersSize, Reclaimable: du.ContainersReclaimable,
			HowToFree: "[C] Remove Stopped",
			SafeNote:  "running containers are never removed",
		},
		{
			Label: "Volumes", Size: du.VolumesSize, Reclaimable: du.VolumesReclaimable,
			HowToFree: "[v] Prune Orphan Volumes",
			SafeNote:  "only volumes not attached to any container",
		},
	}
	if caps.Engine != docker.EnginePodman {
		cats = append(cats, storageCategory{
			Label: "Build Cache", Size: du.BuildCacheSize, Reclaimable: du.BuildCacheReclaimable,
			HowToFree: "[b] Clean Build Cache   [B] Clean ALL",
			SafeNote:  "[b] dangling/unused · [B] all unused (-a)",
		})
	}
	return cats
}

// storageAnalyzerBody renders the Storage tab: host overview, per-category
// bars (used + reclaimable), and a clear map from size → how to free it.
func (m *Model) storageAnalyzerBody(width int) string {
	if width <= 0 {
		width = 80
	}
	du := m.diskUsage
	cats := m.storageCategories()

	var dockerTotal, reclaimTotal int64
	for _, c := range cats {
		dockerTotal += c.Size
		reclaimTotal += c.Reclaimable
	}
	if dockerTotal == 0 {
		dockerTotal = du.LayersSize + du.ImagesSize + du.ContainersSize + du.VolumesSize + du.BuildCacheSize
	}
	// Do not substitute ReclaimableSpace when category reclaim sums to 0 —
	// after prune that space is genuinely gone and the analyzer must show 0.

	barW := width - 48
	if barW < 10 {
		barW = 10
	}
	if barW > 28 {
		barW = 28
	}
	div := m.styles.MutedText.Render(strings.Repeat("─", minInt(width-2, 56)))

	var b strings.Builder
	b.WriteString(m.styles.TableHeader.Render("STORAGE ANALYZER"))
	b.WriteString("\n")
	b.WriteString(m.styles.MutedText.Render("  Disk use by Docker · how much you can free · which action to use"))
	b.WriteString("\n\n")

	// Overview block
	b.WriteString(m.styles.TableHeader.Render("OVERVIEW"))
	b.WriteString("\n")
	if du.HostTotalBytes > 0 {
		hostPct := float64(du.HostUsedBytes) / float64(du.HostTotalBytes) * 100
		b.WriteString(m.styles.FieldKey.Render("  Host disk"))
		b.WriteString("\n    ")
		b.WriteString(styledBar(m.styles, du.HostUsedBytes, du.HostTotalBytes, barW))
		b.WriteString("  ")
		b.WriteString(m.styles.FieldValue.Render(fmt.Sprintf("%s / %s  (%.0f%%)",
			formatBytes(du.HostUsedBytes), formatBytes(du.HostTotalBytes), hostPct)))
		b.WriteString("\n    ")
		b.WriteString(m.styles.MutedText.Render("free " + formatBytes(du.HostFreeBytes)))
		b.WriteString("\n")
	}
	b.WriteString(m.styles.FieldKey.Render("  Docker data"))
	b.WriteString("\n    ")
	b.WriteString(styledBar(m.styles, dockerTotal, maxInt64(dockerTotal, du.HostTotalBytes), barW))
	b.WriteString("  ")
	b.WriteString(m.styles.FieldValue.Render(formatBytes(dockerTotal)))
	if du.HostTotalBytes > 0 && dockerTotal > 0 {
		b.WriteString(m.styles.MutedText.Render(fmt.Sprintf("  ·  %.0f%% of host",
			float64(dockerTotal)/float64(du.HostTotalBytes)*100)))
	}
	b.WriteString("\n\n")
	b.WriteString(div)
	b.WriteString("\n\n")

	// Categories
	b.WriteString(m.styles.TableHeader.Render("BY CATEGORY"))
	b.WriteString("\n")
	b.WriteString(m.styles.MutedText.Render("  size = share of Docker   ·   free = can reclaim"))
	b.WriteString("\n")

	for i, c := range cats {
		if i > 0 {
			b.WriteString("\n")
		}
		sharePct := 0.0
		if dockerTotal > 0 {
			sharePct = float64(c.Size) / float64(dockerTotal) * 100
		}
		reclPct := 0.0
		if c.Size > 0 {
			reclPct = float64(c.Reclaimable) / float64(c.Size) * 100
		}

		b.WriteString(m.styles.FieldKey.Render("  " + c.Label))
		b.WriteString("\n")
		b.WriteString(fmt.Sprintf("    %-5s %s  %s\n",
			m.styles.MutedText.Render("size"),
			styledBar(m.styles, c.Size, dockerTotal, barW),
			m.styles.FieldValue.Render(fmt.Sprintf("%s  (%.0f%%)", formatBytes(c.Size), sharePct))))
		b.WriteString(fmt.Sprintf("    %-5s %s  %s\n",
			m.styles.MutedText.Render("free"),
			styledBar(m.styles, c.Reclaimable, maxInt64(c.Size, 1), barW),
			m.styles.FieldValue.Render(fmt.Sprintf("%s  (%.0f%% of category)", formatBytes(c.Reclaimable), reclPct))))
		b.WriteString("    ")
		b.WriteString(m.styles.AccentText.Render(c.HowToFree))
		b.WriteString("\n    ")
		b.WriteString(m.styles.MutedText.Render(c.SafeNote))
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(div)
	b.WriteString("\n\n")
	b.WriteString(m.styles.TableHeader.Render("TOTAL RECLAIMABLE"))
	b.WriteString("\n  ")
	b.WriteString(styledBar(m.styles, reclaimTotal, maxInt64(dockerTotal, 1), barW))
	b.WriteString("  ")
	pct := 0.0
	if dockerTotal > 0 {
		pct = float64(reclaimTotal) / float64(dockerTotal) * 100
	}
	b.WriteString(m.styles.FieldValue.Render(fmt.Sprintf("%s of %s  (%.0f%%)",
		formatBytes(reclaimTotal), formatBytes(dockerTotal), pct)))
	b.WriteString("\n\n  ")
	b.WriteString(m.styles.MutedText.Render("Actions Hub  ·  or  [c] Disk Cleanup for a guided policy"))
	return b.String()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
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
	// Sticky tab bar (not scrolled).
	tabBar := m.styles.TabBar.Width(width - 2).Render(strings.Join(tabRenders, " "))
	tabH := lipgloss.Height(tabBar) + 1 // tab bar + blank separator

	var body string
	switch m.diagnosticTab {
	case domain.DiagTabAlerts:
		body = m.renderDiagAlerts(width - 2)
	case domain.DiagTabHistory:
		body = m.renderResourceHistoryPanel(width - 2)
	case domain.DiagTabStorage:
		body = m.storageAnalyzerBody(width - 2)
	case domain.DiagTabHub:
		body = m.renderDiagHub(width - 2)
	}

	lines := strings.Split(body, "\n")
	// Drop a trailing empty line from Split so counts stay honest.
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	m.diagnosticLineCount = len(lines)
	m.diagnosticVisibleRows = m.diagnosticScrollRows(tabH)
	m.clampDiagnosticScroll()
	// Keep hub selection in view when moving with j/k.
	if m.diagnosticTab == domain.DiagTabHub {
		m.ensureDiagnosticSelectionVisible()
	}

	start := m.diagnosticScroll
	end := start + m.diagnosticVisibleRows
	if end > len(lines) {
		end = len(lines)
	}
	if start > end {
		start = end
	}
	visible := ""
	if start < end {
		visible = strings.Join(lines[start:end], "\n")
	}

	// Absolute body line → action was recorded in renderDiagHub using line
	// indices into the full body; clicks convert terminal y via scroll.
	m.diagnosticBodyTop = m.workspaceTopRow() + tabH

	content := lipgloss.JoinVertical(lipgloss.Left, tabBar, "", visible)
	styles := DefaultScrollbarStyles(m.styles)
	bar := ListScrollbarView(styles, m.diagnosticLineCount, m.diagnosticVisibleRows, m.diagnosticScroll)
	if bar == "" {
		return content
	}
	// Pad track for sticky tab bar + separator so the thumb aligns with body.
	pad := strings.Repeat(styles.Track.Render("│")+"\n", tabH)
	return JoinWithScrollbar(content, pad+bar, " ")
}

func (m *Model) diagnosticScrollRows(tabBarHeight int) int {
	rows := m.workspaceContentRows() - tabBarHeight
	if rows < 5 {
		rows = 5
	}
	return rows
}

func (m *Model) clampDiagnosticScroll() {
	maxScroll := m.diagnosticLineCount - m.diagnosticVisibleRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.diagnosticScroll > maxScroll {
		m.diagnosticScroll = maxScroll
	}
	if m.diagnosticScroll < 0 {
		m.diagnosticScroll = 0
	}
}

func (m *Model) scrollDiagnostics(delta int) {
	m.diagnosticScroll += delta
	m.clampDiagnosticScroll()
}

func (m *Model) scrollDiagnosticsTo(offset int) {
	m.diagnosticScroll = offset
	m.clampDiagnosticScroll()
}

// ensureDiagnosticSelectionVisible shifts the body window so the selected hub
// action row stays on screen (mirrors list selection windowing).
func (m *Model) ensureDiagnosticSelectionVisible() {
	if m.diagnosticActionRows == nil || m.diagnosticVisibleRows <= 0 {
		return
	}
	// diagnosticActionRows maps absolute body line → action index.
	selLine := -1
	for line, idx := range m.diagnosticActionRows {
		if idx == m.selectedIdx {
			selLine = line
			break
		}
	}
	if selLine < 0 {
		return
	}
	if selLine < m.diagnosticScroll {
		m.diagnosticScroll = selLine
	}
	if selLine >= m.diagnosticScroll+m.diagnosticVisibleRows {
		m.diagnosticScroll = selLine - m.diagnosticVisibleRows + 1
	}
	m.clampDiagnosticScroll()
}

// renderDiagAlerts shows the threshold alerts plus the derived observations
// with a breakdown of the numbers behind each observation.
func (m *Model) renderDiagAlerts(width int) string {
	if width <= 0 {
		width = 80
	}
	var b strings.Builder
	b.WriteString(m.renderResourceAlerts())
	b.WriteString("\n")

	obs := m.computeAlertObservations()
	if len(obs) == 0 {
		b.WriteString("\n")
		b.WriteString(m.styles.MutedText.Render("Observations — none (within soft thresholds)"))
		return b.String()
	}
	b.WriteString("\n")
	b.WriteString(m.styles.StatusWarning.Render("OBSERVATIONS"))
	b.WriteString("\n")
	b.WriteString(m.styles.MutedText.Render("  What stands out · figures behind each item"))
	b.WriteString("\n")
	for i, o := range obs {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("  ")
		b.WriteString(m.styles.FieldValue.Render("• " + truncateString(o.Title, width-6)))
		b.WriteString("\n")
		for _, d := range o.Details {
			b.WriteString("      ")
			b.WriteString(m.styles.MutedText.Render(truncateString(d, width-8)))
			b.WriteString("\n")
		}
	}
	return b.String()
}

// alertObservation is one derived insight with supporting figure breakdown.
type alertObservation struct {
	Title   string
	Details []string
}

// computeAlertObservations builds human-readable observations with the
// concrete counters / byte sizes that produced each line.
func (m *Model) computeAlertObservations() []alertObservation {
	var out []alertObservation
	du := m.diskUsage
	st := m.systemStats

	if st.CPUUsagePct > 85 {
		out = append(out, alertObservation{
			Title: fmt.Sprintf("Host CPU at %.0f%%", st.CPUUsagePct),
			Details: []string{
				fmt.Sprintf("threshold soft-alert above 85%% · current %.1f%%", st.CPUUsagePct),
				"source: host /proc load sampled with system stats",
			},
		})
	}
	if st.RAMUsagePct > 85 {
		out = append(out, alertObservation{
			Title: fmt.Sprintf("Host memory at %.0f%%", st.RAMUsagePct),
			Details: []string{
				fmt.Sprintf("threshold soft-alert above 85%% · current %.1f%%", st.RAMUsagePct),
				"source: host memory from system stats",
			},
		})
	}
	if du.HostTotalBytes > 0 {
		pct := float64(du.HostUsedBytes) / float64(du.HostTotalBytes) * 100
		if pct > 85 {
			out = append(out, alertObservation{
				Title: fmt.Sprintf("Host disk at %.0f%%", pct),
				Details: []string{
					fmt.Sprintf("used %s · free %s · total %s",
						formatBytes(du.HostUsedBytes), formatBytes(du.HostFreeBytes), formatBytes(du.HostTotalBytes)),
					"path measured: Docker root (usually /var/lib/docker)",
				},
			})
		}
	}

	imgsR, contR, volsR, buildR := du.ImagesReclaimable, du.ContainersReclaimable, du.VolumesReclaimable, du.BuildCacheReclaimable
	reclaim := imgsR + contR + volsR + buildR
	if reclaim > 1024*1024*1024 {
		out = append(out, alertObservation{
			Title: fmt.Sprintf("%.1f GB reclaimable storage available", float64(reclaim)/(1024*1024*1024)),
			Details: []string{
				fmt.Sprintf("images %s   containers %s   volumes %s   build cache %s",
					formatBytes(imgsR), formatBytes(contR), formatBytes(volsR), formatBytes(buildR)),
				"Storage analyzer for bars   ·   Actions Hub to free space",
			},
		})
	}

	// Entity counts that feed observations
	stopped, running := 0, 0
	for _, c := range m.containers {
		switch strings.ToLower(c.State) {
		case "running":
			running++
		default:
			if c.State != "" {
				stopped++
			}
		}
	}
	orphans := 0
	for _, v := range m.volumes {
		if v.IsOrphan {
			orphans++
		}
	}
	if orphans > 0 {
		out = append(out, alertObservation{
			Title: fmt.Sprintf("%d orphan volume(s)", orphans),
			Details: []string{
				fmt.Sprintf("%d of %d volumes unused   ·   reclaimable %s",
					orphans, len(m.volumes), formatBytes(du.VolumesReclaimable)),
				"Actions Hub  [v]  Prune Orphan Volumes",
			},
		})
	}
	if stopped > 0 {
		out = append(out, alertObservation{
			Title: fmt.Sprintf("%d stopped container(s)", stopped),
			Details: []string{
				fmt.Sprintf("running %d   stopped %d   reclaimable layers %s",
					running, stopped, formatBytes(du.ContainersReclaimable)),
				"Actions Hub  [C] Remove Stopped   or   [p] Prune Docker",
			},
		})
	}
	// Only surface build-cache noise when something is actually freeable.
	if du.BuildCacheReclaimable > 512*1024*1024 {
		out = append(out, alertObservation{
			Title: fmt.Sprintf("Build cache reclaimable %s", formatBytes(du.BuildCacheReclaimable)),
			Details: []string{
				fmt.Sprintf("total cache %s   ·   reclaimable %s", formatBytes(du.BuildCacheSize), formatBytes(du.BuildCacheReclaimable)),
				"[b] Clean Build Cache   ·   [B] Clean ALL",
			},
		})
	}
	return out
}

// computeAlerts keeps a flat string list for older call sites / tests.
func (m *Model) computeAlerts() []string {
	obs := m.computeAlertObservations()
	out := make([]string, 0, len(obs))
	for _, o := range obs {
		out = append(out, o.Title)
	}
	return out
}

// hubGroup is a visual section in the Actions Hub (headers are not selectable).
type hubGroup struct {
	Title string
	Blurb string
	// Start/End are inclusive indices into m.diagnosticActions.
	Start, End int
}

func hubGroups() []hubGroup {
	// Ranges match diagnosticActionsList() after engine filtering.
	// FREE DISK SPACE kinds, then MAINTENANCE, then TOOLS — consecutive blocks.
	actions := []domain.ActionType{}
	// Recompute from a fresh list to keep Start/End accurate.
	// (Model is not available here; ranges are derived from the same filter rules.)
	caps := docker.Caps()
	type item struct {
		kind domain.ActionType
		cat  int // 0 free, 1 maint, 2 tools
	}
	raw := []item{
		{domain.ActionPruneSystem, 0},
		{domain.ActionPruneBuildxSourceCache, 0},
		{domain.ActionRemoveStopped, 0},
		{domain.ActionPruneOrphanVolumes, 0},
		{domain.ActionPruneBuildxAll, 0},
		{domain.ActionPruneNetworks, 0},
		{domain.ActionUpdateAllImages, 1},
		{domain.ActionRestartAll, 1},
		{domain.ActionGenerateReport, 2},
		{domain.ActionOpenCleanupForm, 2},
	}
	filtered := make([]item, 0, len(raw))
	for _, it := range raw {
		if !engineSupportsAction(it.kind, caps) {
			continue
		}
		filtered = append(filtered, it)
	}
	_ = actions
	groups := []hubGroup{}
	add := func(title, blurb string, cat int) {
		start, end := -1, -1
		for i, it := range filtered {
			if it.cat != cat {
				continue
			}
			if start < 0 {
				start = i
			}
			end = i
		}
		if start >= 0 {
			groups = append(groups, hubGroup{Title: title, Blurb: blurb, Start: start, End: end})
		}
	}
	add("FREE DISK SPACE", "removes unused data · estimated free from system df", 0)
	add("MAINTENANCE", "little or no disk freed · runtime / image hygiene", 1)
	add("TOOLS", "reports and guided cleanup", 2)
	return groups
}

// estimateActionFreeBytes returns bytes an action can actually reclaim from the
// current DiskUsage snapshot. Only real reclaimable figures are used — never
// invent Size/2 guesses (that left "~2.7 GB free" next to "~0 B reclaimable"
// after system prune when nothing was left to free).
func (m *Model) estimateActionFreeBytes(kind domain.ActionType) int64 {
	du := m.diskUsage
	switch kind {
	case domain.ActionPruneSystem:
		// system prune -a: unused images + stopped container layers (not volumes).
		// Build cache is also touched by system prune; include it so the hub
		// estimate drops after [p] the same way disk df does.
		return du.ImagesReclaimable + du.ContainersReclaimable + du.BuildCacheReclaimable
	case domain.ActionPruneBuildxSourceCache:
		// Dangling/unused build cache only (builder prune without -a).
		return du.BuildCacheReclaimable
	case domain.ActionPruneBuildxAll:
		// All unused build cache (builder prune -a). In-use records stay;
		// never advertise the full Size as freeable.
		return du.BuildCacheReclaimable
	case domain.ActionRemoveStopped:
		return du.ContainersReclaimable
	case domain.ActionPruneOrphanVolumes:
		return du.VolumesReclaimable
	case domain.ActionPruneNetworks, domain.ActionRestartAll, domain.ActionGenerateReport:
		return 0
	case domain.ActionUpdateAllImages, domain.ActionUpdateImage:
		return 0
	case domain.ActionOpenCleanupForm:
		return du.ImagesReclaimable + du.ContainersReclaimable + du.VolumesReclaimable + du.BuildCacheReclaimable
	default:
		return 0
	}
}

// recommendedActionKinds marks Actions Hub entries that are worth running
// *right now*. Policy (all must hold for a badge):
//
//  1. The action would free a meaningful amount (or fix a concrete hygiene
//     problem) — never recommend on Size alone or on 0 reclaimable.
//  2. Under normal load the bar is higher; under host/Docker disk pressure it
//     lowers slightly, but never to "any positive byte".
//  3. Prefer the safest action that covers the bulk of reclaimable data;
//     aggressive [B] only under severe pressure.
//  4. Badges clear as soon as diskUsage / lists refresh after a successful run.
func (m *Model) recommendedActionKinds() map[domain.ActionType]bool {
	du := m.diskUsage
	rec := map[domain.ActionType]bool{}

	const mb = int64(1024 * 1024)
	const gb = 1024 * mb

	dockerTotal := du.ImagesSize + du.ContainersSize + du.VolumesSize + du.BuildCacheSize
	if dockerTotal == 0 {
		dockerTotal = du.LayersSize
	}
	hostPct := 0.0
	if du.HostTotalBytes > 0 {
		hostPct = float64(du.HostUsedBytes) / float64(du.HostTotalBytes) * 100
	}
	dockerOfHost := 0.0
	if du.HostTotalBytes > 0 && dockerTotal > 0 {
		dockerOfHost = float64(dockerTotal) / float64(du.HostTotalBytes) * 100
	}
	// Pressure = host nearly full or Docker owns a large slice of the disk.
	pressure := hostPct >= 85 || dockerOfHost >= 25
	severe := hostPct >= 90 || dockerOfHost >= 40

	// Minimum reclaim before a disk action earns Recommended.
	minFree := int64(100 * mb) // ~100 MiB — below this the win is noise
	if pressure {
		minFree = 50 * mb
	}

	imgsR := du.ImagesReclaimable
	contR := du.ContainersReclaimable
	volsR := du.VolumesReclaimable
	buildR := du.BuildCacheReclaimable
	sysR := imgsR + contR + buildR // what [p] actually targets (no volumes)

	stopped := 0
	for _, c := range m.containers {
		if c.State != "" && !strings.EqualFold(c.State, "running") {
			stopped++
		}
	}
	orphans := 0
	for _, v := range m.volumes {
		if v.IsOrphan {
			orphans++
		}
	}

	// --- [p] Prune System / Prune Docker ---
	// Broad safe cleanup when combined unused images+containers+build cache
	// is worth the run. Requires real reclaimable, not just "pressure".
	if sysR >= minFree {
		rec[domain.ActionPruneSystem] = true
	}

	// --- [b] Clean Build Cache ---
	// Targeted alternative to [p] when unused build cache itself is large.
	// Skip if build cache is a tiny slice of an already-recommended [p]
	// (user should just run system prune once).
	if buildR >= minFree {
		buildDominates := sysR == 0 || buildR*100/sysR >= 40 || buildR >= 300*mb
		if buildDominates || !rec[domain.ActionPruneSystem] {
			rec[domain.ActionPruneBuildxSourceCache] = true
		}
	}

	// --- [C] Remove Stopped ---
	// Only when stopped containers exist AND their layers are worth removing.
	// Count-only recommendations (stopped>=3, 0 bytes) produced badges with
	// "no disk freed" — not a recommendation.
	if stopped > 0 && contR >= minFree {
		rec[domain.ActionRemoveStopped] = true
	}
	// Hygiene exception: many stopped containers even if layers are modest.
	if stopped >= 5 && contR >= 10*mb {
		rec[domain.ActionRemoveStopped] = true
	}

	// --- [v] Prune Orphan Volumes ---
	// Meaningful volume data only — never recommend for a few KB.
	if volsR >= minFree {
		rec[domain.ActionPruneOrphanVolumes] = true
	}
	if orphans >= 2 && volsR >= 50*mb {
		rec[domain.ActionPruneOrphanVolumes] = true
	}

	// --- [B] Clean ALL Build Cache (aggressive) ---
	// Same reclaimable pool as [b] for unused records; only push the
	// aggressive path when the host is in trouble and the win is large.
	if severe && buildR >= 1*gb {
		rec[domain.ActionPruneBuildxAll] = true
	}

	// --- [c] Disk Cleanup (guided form) ---
	// Multi-scope form when total reclaimable is large enough to plan.
	totalR := imgsR + contR + volsR + buildR
	if totalR >= 2*gb {
		rec[domain.ActionOpenCleanupForm] = true
	}

	return rec
}

func (m *Model) isHubRecommended(a domain.DiagnosticAction, rec map[domain.ActionType]bool) bool {
	if a.Navigate != nil || a.Kind == domain.ActionOpenCleanupForm {
		return rec[domain.ActionOpenCleanupForm]
	}
	return rec[a.Kind]
}

func formatFreeEstimate(n int64) string {
	if n <= 0 {
		return "no disk freed"
	}
	return "~" + formatBytes(n) + " free"
}

// renderDiagHub renders grouped actions with risk, estimated reclaim, and a
// Recommended badge when disk pressure or reclaimable size justifies it.
// Action rows are recorded for click hit-testing (group headers are skipped).
func (m *Model) renderDiagHub(width int) string {
	if width <= 0 {
		width = 80
	}
	rec := m.recommendedActionKinds()
	var b strings.Builder
	b.WriteString(m.styles.TableHeader.Render("ACTIONS HUB"))
	b.WriteString("\n")
	b.WriteString(m.styles.MutedText.Render("[key]/Enter = run defaults (no filters)  ·  Alt+[key] / Alt+Enter = options form"))
	b.WriteString("\n")

	m.diagnosticSel = m.selectedIdx
	m.diagnosticActionRows = make(map[int]int, len(m.diagnosticActions))

	writeAction := func(i int, a domain.DiagnosticAction) {
		// Body-line index (0-based within the hub body string). Clicks convert
		// terminal y → body line via diagnosticScroll + diagnosticBodyTop.
		m.diagnosticActionRows[strings.Count(b.String(), "\n")] = i
		cursor := "  "
		if i == m.diagnosticSel {
			cursor = "> "
		}
		est := formatFreeEstimate(m.estimateActionFreeBytes(a.Kind))
		if a.Navigate != nil {
			est = "guided"
		}
		if a.Kind == domain.ActionGenerateReport {
			est = "report only"
		}
		// Risk badge (plain) + optional Recommended in accent color (no star).
		risk := riskLabel(a.Risk)
		recBadge := ""
		if m.isHubRecommended(a, rec) {
			recBadge = m.styles.AccentText.Bold(true).Render(" Recommended")
		}
		left := risk + recBadge
		// Pad left column by visible width so columns stay aligned with ANSI styles.
		for lipgloss.Width(left) < 22 {
			left += " "
		}
		if lipgloss.Width(left) > 22 {
			left = risk // fall back if terminal is narrow
			if m.isHubRecommended(a, rec) {
				left = risk + " " + m.styles.AccentText.Bold(true).Render("Rec")
			}
			for lipgloss.Width(left) < 14 {
				left += " "
			}
		}
		rest := fmt.Sprintf("[%s] %-22s %s", a.Key, truncateString(a.Label, 22), est)
		line := left + " " + rest
		if width > 0 && lipgloss.Width(cursor+line) > width {
			line = truncateString(line, width-lipgloss.Width(cursor))
		}
		if i == m.diagnosticSel {
			b.WriteString(m.styles.SidebarActive.Render(cursor) + line)
		} else {
			b.WriteString(m.styles.SidebarItem.Render(cursor) + line)
		}
		b.WriteString("\n")
	}

	for _, g := range hubGroups() {
		b.WriteString("\n")
		b.WriteString(m.styles.TableHeader.Render(g.Title))
		b.WriteString("  ")
		b.WriteString(m.styles.MutedText.Render(g.Blurb))
		b.WriteString("\n")
		for i := g.Start; i <= g.End && i < len(m.diagnosticActions); i++ {
			writeAction(i, m.diagnosticActions[i])
		}
	}

	// Detail pane for the highlighted action.
	if m.diagnosticSel >= 0 && m.diagnosticSel < len(m.diagnosticActions) {
		a := m.diagnosticActions[m.diagnosticSel]
		b.WriteString("\n")
		b.WriteString(m.styles.FieldKey.Render("Selected: "))
		b.WriteString(m.styles.FieldValue.Render(a.Label))
		if m.isHubRecommended(a, rec) {
			b.WriteString("  ")
			b.WriteString(m.styles.AccentText.Bold(true).Render("Recommended"))
		}
		b.WriteString("\n")
		b.WriteString(m.styles.MutedText.Render(wrapHubDesc(a.Desc, width-2)))
		b.WriteString("\n")
		frees, keeps := diagnosticActionCopy(a.Kind, m.diskUsage)
		if a.Navigate != nil {
			frees, keeps = "depends on policy options", "whatever the form leaves checked off"
		}
		b.WriteString(m.styles.FieldKey.Render("  Frees: "))
		b.WriteString(m.styles.FieldValue.Render(frees))
		b.WriteString("\n")
		b.WriteString(m.styles.FieldKey.Render("  Keeps: "))
		b.WriteString(m.styles.FieldValue.Render(keeps))
		b.WriteString("\n")
		b.WriteString(m.styles.MutedText.Render("  Enter = run defaults  ·  Alt+Enter = filters/scopes form  ·  risk in confirm"))
	}

	if m.diagnosticReport.Body != "" {
		b.WriteString("\n")
		b.WriteString(m.styles.FieldKey.Render("Report: "))
		b.WriteString(m.styles.MutedText.Render("ready — [i] view, [r] regenerate"))
	}

	return b.String()
}

func wrapHubDesc(s string, width int) string {
	if width < 20 {
		width = 20
	}
	s = strings.TrimSpace(s)
	if len(s) <= width {
		return "  " + s
	}
	var lines []string
	for len(s) > 0 {
		if len(s) <= width {
			lines = append(lines, "  "+s)
			break
		}
		cut := strings.LastIndex(s[:width], " ")
		if cut < 10 {
			cut = width
		}
		lines = append(lines, "  "+strings.TrimSpace(s[:cut]))
		s = strings.TrimSpace(s[cut:])
	}
	return strings.Join(lines, "\n")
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
	var rows strings.Builder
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
		rows.WriteString(style.Render(truncateString(line, width-2)) + "\n")
	}
	header := b.String()
	body := strings.TrimRight(rows.String(), "\n")
	styles := DefaultScrollbarStyles(m.styles)
	bar := ListScrollbarView(styles, len(m.events), maxRows, start)
	if bar == "" {
		return header + body
	}
	// Align bar under the 2-line header (title + blank-ish spacing).
	headerH := lipgloss.Height(header)
	pad := strings.Repeat(styles.Track.Render("│")+"\n", headerH)
	return JoinWithScrollbar(header+body, pad+bar, " ")
}

// sparkline renders a compact block-char sparkline from a series of 0..100.
// Each column takes the max of its sample bucket (peaks stay visible) and is
// colored by intensity so trends read at a glance without a legend.
func (m *Model) sparkline(series []float64, width int) string {
	if width <= 0 {
		width = 20
	}
	if len(series) == 0 {
		return m.styles.MutedText.Render(strings.Repeat("·", width))
	}
	bars := []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	n := len(series)
	var b strings.Builder
	b.Grow(width * 16)
	for i := 0; i < width; i++ {
		start := i * n / width
		end := (i + 1) * n / width
		if end <= start {
			end = start + 1
		}
		if end > n {
			end = n
		}
		v := series[start]
		for _, s := range series[start:end] {
			if s > v {
				v = s
			}
		}
		if v < 0 {
			v = 0
		}
		if v > 100 {
			v = 100
		}
		bi := int(v / 100 * float64(len(bars)-1) + 0.5)
		if bi < 0 {
			bi = 0
		}
		if bi >= len(bars) {
			bi = len(bars) - 1
		}
		cell := string(bars[bi])
		var tone lipgloss.TerminalColor
		switch {
		case v >= 90:
			tone = ColorDanger
		case v >= 70:
			tone = ColorWarning
		case v >= 35:
			tone = ColorAccent
		case v > 0:
			tone = ColorRunning
		default:
			tone = ColorMuted
		}
		b.WriteString(lipgloss.NewStyle().Foreground(tone).Inline(true).Render(cell))
	}
	return b.String()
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
	case domain.ActionPruneSystem:
		n := du.ImagesReclaimable + du.ContainersReclaimable + du.BuildCacheReclaimable
		return fmt.Sprintf("unused images+containers+build cache (~%s)", formatBytes(n)), "volumes, running containers, in-use build cache"
	case domain.ActionPruneBuildxSourceCache:
		return fmt.Sprintf("unused build cache (~%s reclaimable)", formatBytes(du.BuildCacheReclaimable)), "in-use build cache records"
	case domain.ActionPruneBuildxAll:
		return fmt.Sprintf("all unused build cache (~%s reclaimable)", formatBytes(du.BuildCacheReclaimable)), "in-use build cache; sources may re-download"
	case domain.ActionPruneNetworks:
		return "dangling/unused networks", "networks still attached to containers"
	case domain.ActionPruneOrphanVolumes:
		return fmt.Sprintf("orphan volumes (~%s reclaimable)", formatBytes(du.VolumesReclaimable)), "volumes mounted by any container"
	case domain.ActionRemoveStopped:
		return fmt.Sprintf("stopped containers (~%s layers)", formatBytes(du.ContainersReclaimable)), "running containers"
	case domain.ActionUpdateAllImages, domain.ActionUpdateImage:
		return "superseded image layers after re-pull", "containers keep their current image until recreate"
	case domain.ActionRestartAll:
		return "none (no disk freed)", "all container data and volumes"
	case domain.ActionRemoveImage:
		return "unused images", "images used by running containers"
	default:
		return "see description", "see description"
	}
}
