// model_wave2.go — Model wiring for the Wave 2 (Phase 2) features:
//
//	2.2 file diff (ModalDiff)
//	2.3 environment manager (ModalEnvManager)
//	2.4 resource history sparklines + 1m/5m/15m aggregates
//	2.5 diagnostic report save-to-file
package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// save-prompt kinds shared by the ModalSaveLog form, so one prompt can serve
// logs, .env exports and diagnostic reports.
const (
	saveKindLogs   = ""
	saveKindEnv    = "env"
	saveKindReport = "report"
)

// ---------------------------------------------------------------------------
// Key routing
// ---------------------------------------------------------------------------

// handleWave2Keys claims the keys introduced by Wave 2. Like the Phase 1
// dispatcher it only takes (section, tab, key) combinations that would
// otherwise be unhandled — except `e` on the Env tab, which now opens the
// richer manager (the raw text editor is still one keystroke away, `[t]`).
func (m *Model) handleWave2Keys(key string) (tea.Cmd, bool) {
	if m.currentSection != SectionContainers {
		return nil, false
	}
	switch m.currentTab {
	case TabFiles:
		if key == "D" {
			return m.openFileDiff(), true
		}
	case TabEnv:
		switch key {
		case "e":
			return m.openEnvManager(), true
		case "h":
			m.envReveal = !m.envReveal
			if m.envReveal {
				return m.setStatus("Secrets revealed"), true
			}
			return m.setStatus("Secrets masked"), true
		}
	}
	return nil, false
}

// ---------------------------------------------------------------------------
// 2.2 File diff
// ---------------------------------------------------------------------------

// openFileDiff pairs a local and a container file and starts the read-only
// diff. Both panes are considered: the focused pane's selection wins and is
// matched by name in the other pane, falling back to whatever is selected in
// each pane.
func (m *Model) openFileDiff() tea.Cmd {
	c := m.getSelectedContainer()
	if c == nil {
		return m.setStatus("Diff needs a selected container")
	}
	localName, containerName, ok := pairDiffTargets(m.localFiles, m.containerFiles, m.selectedLocalIdx, m.selectedContIdx, m.currentFocus)
	if !ok {
		return m.setStatus("Diff needs a file in both panes (same name, or one selected per pane)")
	}
	localPath := filepath.Join(m.localPath, localName)
	containerPath := filepath.Join(m.containerPath, containerName)
	m.diffData = FileDiffData{
		LeftLabel:  "local " + localPath,
		RightLabel: c.Name + " " + containerPath,
		LeftPath:   localPath,
		RightPath:  containerPath,
		Loading:    true,
	}
	m.activeModal = ModalDiff
	return m.dockerService.FileDiffCmd(localPath, containerPath, c.ID)
}

// applyFileDiff turns the two fetched file bodies into a rendered diff.
func (m *Model) applyFileDiff(msg FileDiffMsg) {
	m.diffData.Loading = false
	if msg.Err != nil {
		m.diffData.Err = msg.Err.Error()
		m.statusNotification = "Diff failed: " + msg.Err.Error()
		return
	}
	m.diffData.Err = ""
	m.diffData.Result = ComputeLineDiff(splitDiffLines(msg.Local), splitDiffLines(msg.Container))
	m.diffData.Offset = 0
	m.statusNotification = "Diff " + filepath.Base(msg.LocalPath) + ": " + m.diffData.Result.Summary()
}

// handleDiffKeys drives the read-only diff modal (scroll + layout toggle).
func (m *Model) handleDiffKeys(key string) tea.Cmd {
	switch key {
	case "q", "esc":
		m.activeModal = ModalNone
		return nil
	case "s":
		m.diffData.SideBySide = !m.diffData.SideBySide
	case "up", "k":
		m.diffData.Offset--
	case "down", "j":
		m.diffData.Offset++
	case "pgup":
		m.diffData.Offset -= 10
	case "pgdown":
		m.diffData.Offset += 10
	case "home", "g":
		m.diffData.Offset = 0
	case "end", "G":
		m.diffData.Offset = len(m.diffData.Result.Lines)
	}
	if max := len(m.diffData.Result.Lines) - 1; m.diffData.Offset > max {
		m.diffData.Offset = max
	}
	if m.diffData.Offset < 0 {
		m.diffData.Offset = 0
	}
	return nil
}

// ---------------------------------------------------------------------------
// 2.3 Environment manager
// ---------------------------------------------------------------------------

// openEnvManager opens the env manager for the selected container, requesting
// the env list when it has not been loaded yet.
func (m *Model) openEnvManager() tea.Cmd {
	c := m.getSelectedContainer()
	if c == nil {
		return m.setStatus("No container selected")
	}
	m.envManager = NewEnvManagerState(c.ID, c.Name, c.Env)
	m.envManager.Reveal = m.envReveal
	m.activeModal = ModalEnvManager
	if len(c.Env) == 0 {
		return m.dockerService.FetchContainerEnvCmd(c.ID)
	}
	return nil
}

// envManagerEnvLoaded reseeds the manager when the container's env arrives
// after the modal was opened.
func (m *Model) envManagerEnvLoaded(containerID string, env []string) {
	if m.activeModal != ModalEnvManager || m.envManager.ContainerID != containerID {
		return
	}
	if len(m.envManager.Original) > 0 || m.envManager.Dirty() {
		return
	}
	reveal := m.envManager.Reveal
	name := m.envManager.ContainerName
	m.envManager = NewEnvManagerState(containerID, name, env)
	m.envManager.Reveal = reveal
}

// handleEnvManagerKeys drives ModalEnvManager: list navigation, masking,
// add/remove, import/export, baseline comparison and the restart diff.
func (m *Model) handleEnvManagerKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	s := &m.envManager

	// A sub-prompt (add/import/export/compare) owns the keyboard while active.
	if s.Mode != EnvInputNone {
		switch key {
		case "esc":
			s.Mode = EnvInputNone
			s.Input = ""
		case "enter":
			return m.submitEnvManagerInput()
		case "backspace":
			r := []rune(s.Input)
			if len(r) > 0 {
				s.Input = string(r[:len(r)-1])
			}
		default:
			if len(msg.Runes) == 1 {
				s.Input += string(msg.Runes)
			} else if key == " " {
				s.Input += " "
			}
		}
		return nil
	}

	switch key {
	case "q", "esc":
		m.activeModal = ModalNone
	case "up", "k":
		s.Sel--
		s.ClampSel()
	case "down", "j":
		s.Sel++
		s.ClampSel()
	case "h":
		s.Reveal = !s.Reveal
		m.envReveal = s.Reveal
	case "a":
		s.Mode = EnvInputAdd
		s.Input = ""
	case "x", "delete":
		s.ClampSel()
		if s.Sel < len(s.Vars) {
			removed := s.Vars[s.Sel].Key
			s.Vars = RemoveEnvVar(s.Vars, removed)
			s.ClampSel()
			s.Recompare()
			s.Status = "Removed " + removed + " from the working set"
		}
	case "i":
		s.Mode = EnvInputImportMerge
		s.Input = ""
	case "I":
		s.Mode = EnvInputImportReplace
		s.Input = ""
	case "E":
		s.Mode = EnvInputExport
		s.Input = filepath.Join(userHomeDir(), s.ContainerName+".env")
	case "c":
		s.Mode = EnvInputBaseline
		s.Input = s.BaselinePath
	case "d":
		s.ShowRestartDiff = !s.ShowRestartDiff
	case "r":
		s.Vars = make([]EnvVar, len(s.Original))
		copy(s.Vars, s.Original)
		s.ClampSel()
		s.Recompare()
		s.Status = "Working set reset to the container's environment"
	case "t":
		// Hand over to the pre-existing raw text editor, seeded with the
		// working set so edits made here are not lost.
		m.editEnvForm = EnvEditFormFromVars(s.ContainerID, s.Vars)
		m.activeModal = ModalEditEnv
	}
	return nil
}

// EnvEditFormFromVars seeds the legacy raw env editor from a variable set.
func EnvEditFormFromVars(containerID string, vars []EnvVar) EditEnvForm {
	lines := make([]string, 0, len(vars))
	for _, v := range vars {
		lines = append(lines, v.String())
	}
	return EditEnvForm{ContainerID: containerID, EnvContent: strings.Join(lines, "\n")}
}

// submitEnvManagerInput applies the active sub-prompt.
func (m *Model) submitEnvManagerInput() tea.Cmd {
	s := &m.envManager
	input := strings.TrimSpace(s.Input)
	mode := s.Mode
	s.Mode = EnvInputNone
	s.Input = ""

	switch mode {
	case EnvInputAdd:
		key, value, found := strings.Cut(input, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" {
			s.Status = "Expected KEY=VALUE"
			return nil
		}
		s.Vars = SetEnvVar(s.Vars, key, value)
		s.Recompare()
		s.Status = "Added " + key + " to the working set"
	case EnvInputImportMerge:
		if input == "" {
			return nil
		}
		return LoadEnvFileCmd(input, EnvPurposeMerge)
	case EnvInputImportReplace:
		if input == "" {
			return nil
		}
		return LoadEnvFileCmd(input, EnvPurposeReplace)
	case EnvInputBaseline:
		if input == "" {
			return nil
		}
		return LoadEnvFileCmd(input, EnvPurposeBaseline)
	case EnvInputExport:
		if input == "" {
			return nil
		}
		s.Status = "Exporting to " + input
		return WriteEnvFileCmd(input, s.Vars)
	}
	return nil
}

// applyEnvFile folds a loaded `.env` file into the manager (merge, replace or
// baseline comparison).
func (m *Model) applyEnvFile(msg EnvFileLoadedMsg) {
	s := &m.envManager
	if msg.Err != nil {
		s.Status = "Failed to read " + msg.Path + ": " + msg.Err.Error()
		m.statusNotification = s.Status
		return
	}
	switch msg.Purpose {
	case EnvPurposeMerge:
		s.Vars = MergeEnv(s.Vars, msg.Vars)
		s.Status = fmt.Sprintf("Merged %d variable(s) from %s", len(msg.Vars), msg.Path)
	case EnvPurposeReplace:
		s.Vars = append([]EnvVar(nil), msg.Vars...)
		s.Status = fmt.Sprintf("Replaced the working set with %d variable(s) from %s", len(msg.Vars), msg.Path)
	case EnvPurposeBaseline:
		s.Baseline = append([]EnvVar(nil), msg.Vars...)
		s.BaselinePath = msg.Path
		s.HasBaseline = true
		s.Status = "Comparing against " + msg.Path
	}
	s.ClampSel()
	s.Recompare()
	m.statusNotification = s.Status
}

// envVarsForSave returns the variables the `.env` export should write: the
// manager's working set when it targets this container, else its live env.
func (m *Model) envVarsForSave(containerID string) []EnvVar {
	if m.envManager.ContainerID == containerID && len(m.envManager.Vars) > 0 {
		return m.envManager.Vars
	}
	for _, c := range m.containers {
		if c.ID == containerID {
			return ParseEnvEntries(c.Env)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// 2.4 Resource history
// ---------------------------------------------------------------------------

// recordResourceSample stores a host sample, enriched with the aggregate
// container load the model last received, in the bounded ring buffer.
func (m *Model) recordResourceSample(s ResourceSample) {
	s.DockerCPU = m.allContainerCPU
	if m.allContainerMemLimit > 0 {
		s.DockerMem = float64(m.allContainerMemUsage) / float64(m.allContainerMemLimit) * 100
	}
	if s.Time.IsZero() {
		s.Time = time.Now()
	}
	m.resourceHistory.Add(s)
}

// recordContainerSample stores a per-container sample, resetting the ring when
// the selected container changed so two containers' series never mix.
func (m *Model) recordContainerSample(containerID string, st ContainerRealtimeStats) {
	if containerID == "" {
		return
	}
	if m.containerHistoryID != containerID {
		m.containerHistory.Reset()
		m.containerHistoryID = containerID
	}
	m.containerHistory.Add(containerSampleFrom(st, time.Now()))
}

// currentResourceSample returns the newest host sample, falling back to the
// system-stats snapshot when no sample has been taken yet.
func (m *Model) currentResourceSample() ResourceSample {
	if s, ok := m.resourceHistory.Last(); ok {
		return s
	}
	s := ResourceSample{
		Time:      time.Now(),
		CPU:       m.systemStats.CPUUsagePct,
		Mem:       m.systemStats.RAMUsagePct,
		DockerCPU: m.allContainerCPU,
	}
	if m.allContainerMemLimit > 0 {
		s.DockerMem = float64(m.allContainerMemUsage) / float64(m.allContainerMemLimit) * 100
	}
	return s
}

// formatAvgPct renders one aggregate window as "1m 12.3%" (or "1m n/a").
func formatAvgPct(a ResourceAverages, value float64) string {
	if a.Samples == 0 {
		return a.Label() + " n/a"
	}
	return fmt.Sprintf("%s %.1f%%", a.Label(), value)
}

// formatAvgRate renders one aggregate window as "1m 1.2 MB/s".
func formatAvgRate(a ResourceAverages) string {
	if a.Samples == 0 {
		return a.Label() + " n/a"
	}
	return a.Label() + " " + formatRate(a.NetRate)
}

// aggregateLine joins the 1m/5m/15m aggregates for a metric.
func aggregateLine(samples []ResourceSample, now time.Time, pick func(ResourceAverages) string) string {
	avgs := AveragesFor(samples, now)
	parts := make([]string, 0, len(avgs))
	for _, a := range avgs {
		parts = append(parts, pick(a))
	}
	return strings.Join(parts, "  ")
}

// sparkWidth computes the sparkline width for a panel of the given width.
func sparkWidth(width int) int {
	w := width - 58
	if w < 12 {
		w = 12
	}
	if w > 48 {
		w = 48
	}
	return w
}

// renderContainerResourceHistory renders the CPU/MEM/NET sparklines plus the
// 1m/5m/15m aggregates for the selected container (Details tab). It is kept to
// four lines so the Details tab layout does not grow.
func (m *Model) renderContainerResourceHistory(width int) string {
	samples := m.containerHistory.Samples()
	if len(samples) == 0 {
		return m.styles.TableHeader.Render("RESOURCE HISTORY:") + " " +
			m.styles.MutedText.Render("collecting samples…")
	}
	now := time.Now()
	sw := sparkWidth(width)
	last := samples[len(samples)-1]

	rates := netRateSeries(samples)
	netSeries, peak := normalizeSeries(rates)
	lastRate := 0.0
	if len(rates) > 0 {
		lastRate = rates[len(rates)-1]
	}

	head := fmt.Sprintf("RESOURCE HISTORY (3s samples · %d pts", len(samples))
	if peak > 0 {
		head += " · net peak " + formatRate(peak)
	}
	head += "):"

	row := func(label, spark, value, aggregates string) string {
		return fmt.Sprintf("  %s %s %s   %s",
			m.styles.FieldKey.Render(label), spark,
			m.styles.FieldValue.Render(value),
			m.styles.MutedText.Render(aggregates))
	}

	return strings.Join([]string{
		m.styles.TableHeader.Render(head),
		row("CPU", m.sparkline(cpuSeries(samples), sw), fmt.Sprintf("%6.1f%%", last.CPU),
			aggregateLine(samples, now, func(a ResourceAverages) string { return formatAvgPct(a, a.CPU) })),
		row("MEM", m.sparkline(memSeries(samples), sw), fmt.Sprintf("%6.1f%%", last.Mem),
			aggregateLine(samples, now, func(a ResourceAverages) string { return formatAvgPct(a, a.Mem) })),
		row("NET", m.sparkline(netSeries, sw), fmt.Sprintf("%9s", formatRate(lastRate)),
			aggregateLine(samples, now, formatAvgRate)),
	}, "\n")
}

// renderResourceHistoryPanel renders the host + aggregate-container dashboard
// block shown in the System and Diagnostics sections (four lines).
func (m *Model) renderResourceHistoryPanel(width int) string {
	samples := m.resourceHistory.Samples()
	if len(samples) == 0 {
		return m.styles.TableHeader.Render("RESOURCE HISTORY (host & containers)") + " " +
			m.styles.MutedText.Render("collecting samples…")
	}
	now := time.Now()
	sw := sparkWidth(width)
	last := samples[len(samples)-1]

	row := func(label string, series []float64, current float64, pick func(ResourceAverages) string) string {
		return fmt.Sprintf("  %s %s %s   %s",
			m.styles.FieldKey.Render(label),
			m.sparkline(series, sw),
			m.styles.FieldValue.Render(fmt.Sprintf("%6.1f%%", current)),
			m.styles.MutedText.Render(aggregateLine(samples, now, pick)))
	}

	rates := netRateSeries(samples)
	netSeries, _ := normalizeSeries(rates)
	lastRate := 0.0
	if len(rates) > 0 {
		lastRate = rates[len(rates)-1]
	}

	return strings.Join([]string{
		m.styles.TableHeader.Render(fmt.Sprintf("RESOURCE HISTORY (host & containers · %d/%d samples)",
			len(samples), m.resourceHistory.Cap())),
		row("Host CPU", cpuSeries(samples), last.CPU, func(a ResourceAverages) string { return formatAvgPct(a, a.CPU) }),
		row("Host MEM", memSeries(samples), last.Mem, func(a ResourceAverages) string { return formatAvgPct(a, a.Mem) }),
		fmt.Sprintf("  %s %s %s   %s",
			m.styles.FieldKey.Render("Host NET"),
			m.sparkline(netSeries, sw),
			m.styles.FieldValue.Render(fmt.Sprintf("%9s", formatRate(lastRate))),
			m.styles.MutedText.Render(aggregateLine(samples, now, formatAvgRate))),
		fmt.Sprintf("  %s %s %s   %s %s %s",
			m.styles.FieldKey.Render("Cont CPU"),
			m.sparkline(dockerCPUSeries(samples), sw/2),
			m.styles.FieldValue.Render(fmt.Sprintf("%6.1f%%", last.DockerCPU)),
			m.styles.FieldKey.Render("Cont MEM"),
			m.sparkline(dockerMemSeries(samples), sw/2),
			m.styles.FieldValue.Render(fmt.Sprintf("%6.1f%%", last.DockerMem))),
	}, "\n")
}

// ---------------------------------------------------------------------------
// 2.5 Diagnostic report saving
// ---------------------------------------------------------------------------

// defaultReportFileName is the pre-filled name of the saved report.
func defaultReportFileName(now time.Time) string {
	return fmt.Sprintf("dockerman-diagnostic-%s.txt", now.Format("20060102-150405"))
}

// openSaveReportPrompt asks for the path the diagnostic report is written to,
// reusing the existing save-to-file form.
func (m *Model) openSaveReportPrompt() tea.Cmd {
	if strings.TrimSpace(m.diagnosticReport.Body) == "" {
		return m.setStatus("Generate a diagnostic report first ([r] in Diagnostics)")
	}
	m.saveLogForm = SaveLogForm{
		Directory: userHomeDir(),
		FileName:  defaultReportFileName(time.Now()),
		Kind:      saveKindReport,
	}
	m.formActiveField = 0
	m.modalInputs = nil
	m.lastModalInit = ModalNone
	m.activeModal = ModalSaveLog
	return nil
}

// generateDiagnosticReportCmd starts a report generation, handing the daemon
// snapshot the model-side extras (event buffer + current resource usage).
func (m *Model) generateDiagnosticReportCmd() tea.Cmd {
	return m.dockerService.GenerateDiagnosticReportCmd(m.events, m.currentResourceSample())
}

// ---------------------------------------------------------------------------
// 2.7 reachability: volume data operations from the orphan-volumes modal
// ---------------------------------------------------------------------------

// orphanVolumeDataAction runs Backup/Restore/Export for the highlighted orphan
// volume, so the data operations are reachable from the orphan review modal and
// not only from the Volumes list.
func (m *Model) orphanVolumeDataAction(key string) tea.Cmd {
	if m.orphanSel < 0 || m.orphanSel >= len(m.orphanVolumes) {
		return m.setStatus("No orphan volume highlighted")
	}
	vol := m.orphanVolumes[m.orphanSel]
	switch key {
	case "B":
		m.confirmData = ConfirmModalData{
			Title:      "Backup Volume",
			Message:    "Archive this volume to ~/<volume>.tar.gz using a transient alpine container.",
			Action:     ActionBackupVolume,
			TargetID:   vol.Name,
			TargetName: vol.Name,
			Risk:       RiskSafe, ShowRisk: true,
			WhatFrees: "Nothing — this only writes a tar.gz copy.",
			WhatKeeps: "The volume and its data are untouched.",
		}
		m.activeModal = ModalConfirm
		return nil
	case "Z":
		m.confirmData = ConfirmModalData{
			Title:       "Restore Volume",
			Message:     "Replace this volume's contents with ~/<volume>.tar.gz.",
			Action:      ActionRestoreVolume,
			TargetID:    vol.Name,
			TargetName:  vol.Name,
			IsDangerous: true,
			Risk:        RiskAggressive, ShowRisk: true,
			WhatFrees: "Everything currently inside the volume is deleted first.",
			WhatKeeps: "Only the data contained in the backup archive.",
		}
		m.activeModal = ModalConfirm
		return nil
	case "X":
		m.activeModal = ModalNone
		path := filepath.Join(userHomeDir(), vol.Name+"-export.tar.gz")
		return tea.Batch(
			m.startOp("Exporting volume "+vol.Name),
			m.dockerService.VolumeExportCmd(vol.Name, path),
		)
	}
	return nil
}
