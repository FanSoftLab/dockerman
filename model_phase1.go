// model_phase1.go — Model helpers introduced by the Phase 1 roadmap
// (storage analyzer rendering, container diagnostics, orphan volumes, image
// detail formatting and the diagnostics actions hub).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ---------------------------------------------------------------------------
// 1.1 Storage analyzer rendering helpers
// ---------------------------------------------------------------------------

// asciiBar renders a fixed-width ASCII meter for value/total.
func asciiBar(value, total int64, width int) string {
	if width < 4 {
		width = 4
	}
	if total <= 0 {
		return "[" + strings.Repeat("·", width) + "]"
	}
	filled := int(float64(value) / float64(total) * float64(width))
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", width-filled) + "]"
}

// renderReclaimableBar draws the "how much of the Docker footprint can be
// reclaimed" meter the roadmap sketches, with a per-category breakdown.
func (m *Model) renderReclaimableBar(width int) string {
	du := m.diskUsage
	dockerTotal := du.LayersSize + du.ImagesSize + du.ContainersSize + du.VolumesSize + du.BuildCacheSize
	reclaimable := du.ImagesReclaimable + du.ContainersReclaimable + du.VolumesReclaimable + du.BuildCacheReclaimable
	if reclaimable == 0 {
		// Fall back to the SDK-derived aggregate when `docker system df` is
		// unavailable (e.g. the CLI is not on PATH).
		reclaimable = du.ReclaimableSpace
	}
	barWidth := width - 40
	if barWidth < 10 {
		barWidth = 10
	}
	if barWidth > 40 {
		barWidth = 40
	}
	pct := 0.0
	if dockerTotal > 0 {
		pct = float64(reclaimable) / float64(dockerTotal) * 100
	}
	line := fmt.Sprintf("%s %s %s",
		m.styles.FieldKey.Render("Reclaimable:"),
		asciiBar(reclaimable, dockerTotal, barWidth),
		m.styles.FieldValue.Render(fmt.Sprintf("%s of %s (%.1f%%)", formatBytes(reclaimable), formatBytes(dockerTotal), pct)),
	)
	return line
}

// renderResourceAlerts renders the threshold-based alert badges (disk, memory,
// Docker storage share and build-cache size).
func (m *Model) renderResourceAlerts() string {
	th := DefaultThresholds()
	du := m.diskUsage
	var badges []string

	add := func(risk RiskLevel, text string) {
		badges = append(badges, riskBadgeText(risk)+" "+text)
	}

	if du.HostTotalBytes > 0 {
		pct := float64(du.HostUsedBytes) / float64(du.HostTotalBytes) * 100
		if pct > th.DiskUsagePct {
			add(RiskAggressive, fmt.Sprintf("Host disk at %.0f%% (threshold %.0f%%)", pct, th.DiskUsagePct))
		}
	}
	if m.systemStats.RAMUsagePct > th.MemUsagePct {
		add(RiskAggressive, fmt.Sprintf("Host memory at %.0f%% (threshold %.0f%%)", m.systemStats.RAMUsagePct, th.MemUsagePct))
	}
	dockerTotal := du.LayersSize + du.ImagesSize + du.ContainersSize + du.VolumesSize + du.BuildCacheSize
	if du.HostTotalBytes > 0 && dockerTotal > 0 {
		pct := float64(dockerTotal) / float64(du.HostTotalBytes) * 100
		if pct > th.DockerStoragePct {
			add(RiskModerate, fmt.Sprintf("Docker storage is %.0f%% of the disk", pct))
		}
	}
	if du.BuildCacheSize > th.BuildCacheBytes {
		add(RiskModerate, fmt.Sprintf("Build cache at %s — [b] cleans it safely", formatBytes(du.BuildCacheSize)))
	}
	orphans := 0
	for _, v := range m.volumes {
		if v.IsOrphan {
			orphans++
		}
	}
	if orphans > 0 {
		add(RiskModerate, fmt.Sprintf("%d orphan volume(s) — [4] then [o] to review", orphans))
	}

	if len(badges) == 0 {
		return m.styles.StatusRunning.Render("No resource alerts")
	}
	return m.styles.TableHeader.Render("RESOURCE ALERTS") + "\n  " + strings.Join(badges, "\n  ")
}

// ---------------------------------------------------------------------------
// 1.2 Container diagnostics rendering
// ---------------------------------------------------------------------------

// renderContainerDiagnostics renders the enriched Details-tab block backed by
// ContainerDetailCmd. It degrades to a hint while the detail is still loading.
func (m *Model) renderContainerDiagnostics(containerID string) string {
	d := m.containerDetail
	if m.containerDetailID == "" || !strings.HasPrefix(containerID, m.containerDetailID) && !strings.HasPrefix(m.containerDetailID, containerID) {
		return m.styles.MutedText.Render("Diagnostics loading… (press [ctrl+r] to refresh)")
	}

	yesNo := func(b bool) string {
		if b {
			return m.styles.StatusWarning.Render("yes")
		}
		return m.styles.FieldValue.Render("no")
	}
	health := d.Healthcheck
	healthStyled := m.styles.FieldValue.Render(orNone(health))
	switch health {
	case "healthy":
		healthStyled = m.styles.StatusRunning.Render(health)
	case "unhealthy":
		healthStyled = m.styles.StatusStopped.Render(health)
	case "starting":
		healthStyled = m.styles.StatusWarning.Render(health)
	}

	var ports []string
	for _, p := range d.OpenPorts {
		if p.PublicPort > 0 {
			ports = append(ports, fmt.Sprintf("%d→%d/%s", p.PublicPort, p.PrivatePort, p.Type))
		} else {
			ports = append(ports, fmt.Sprintf("%d/%s", p.PrivatePort, p.Type))
		}
	}

	pidsLimit := "unlimited"
	if d.PIDsLimit > 0 {
		pidsLimit = fmt.Sprintf("%d", d.PIDsLimit)
	}

	lines := []string{
		m.styles.TableHeader.Render("CONTAINER DIAGNOSTICS: " + orNone(d.Name)),
		fmt.Sprintf("  %s %s   %s %s   %s %s",
			m.styles.FieldKey.Render("Healthcheck:"), healthStyled,
			m.styles.FieldKey.Render("Restarts:"), m.styles.FieldValue.Render(fmt.Sprintf("%d", d.RestartCount)),
			m.styles.FieldKey.Render("Exit code:"), m.styles.FieldValue.Render(fmt.Sprintf("%d", d.ExitCode))),
		fmt.Sprintf("  %s %s   %s %s   %s %s",
			m.styles.FieldKey.Render("OOMKilled:"), yesNo(d.OOMKilled),
			m.styles.FieldKey.Render("Restart policy:"), m.styles.FieldValue.Render(orNone(d.RestartPolicy)),
			m.styles.FieldKey.Render("Runtime:"), m.styles.FieldValue.Render(orNone(d.Runtime))),
		fmt.Sprintf("  %s %s   %s %s   %s %s",
			m.styles.FieldKey.Render("Read-only FS:"), yesNo(d.ReadOnly),
			m.styles.FieldKey.Render("Privileged:"), yesNo(d.Privileged),
			m.styles.FieldKey.Render("PIDs limit:"), m.styles.FieldValue.Render(pidsLimit)),
		fmt.Sprintf("  %s %s   %s %s",
			m.styles.FieldKey.Render("CPU limit:"), m.styles.FieldValue.Render(orNone(d.CPULimit)),
			m.styles.FieldKey.Render("Mem limit:"), m.styles.FieldValue.Render(orNone(d.MemLimit))),
		fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Security opts:"), m.styles.FieldValue.Render(truncateString(orNone(strings.Join(d.SecurityOpt, ", ")), 60))),
		fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Capabilities:"), m.styles.FieldValue.Render(truncateString(orNone(strings.Join(d.Capabilities, ", ")), 60))),
		fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Open ports:"), m.styles.FieldValue.Render(orNone(strings.Join(ports, ", ")))),
	}
	if len(d.Mounts) > 0 {
		lines = append(lines, fmt.Sprintf("  %s", m.styles.FieldKey.Render("Mounts:")))
		for i, mnt := range d.Mounts {
			if i >= 4 {
				lines = append(lines, m.styles.MutedText.Render(fmt.Sprintf("    and %d more", len(d.Mounts)-4)))
				break
			}
			lines = append(lines, m.styles.FieldValue.Render("    "+truncateString(mnt, 100)))
		}
	} else {
		lines = append(lines, fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Mounts:"), m.styles.FieldValue.Render("none")))
	}
	return strings.Join(lines, "\n")
}

// ---------------------------------------------------------------------------
// 1.3 Orphan volumes
// ---------------------------------------------------------------------------

// openOrphanVolumesModal snapshots the current orphan volumes and opens the
// multi-select removal modal.
func (m *Model) openOrphanVolumesModal() {
	m.orphanVolumes = OrphanVolumes(m.volumes)
	m.orphanSelected = map[int]bool{}
	m.orphanSel = 0
	m.activeModal = ModalOrphanVolumes
	if len(m.orphanVolumes) == 0 {
		m.statusNotification = "No orphan volumes — every volume is mounted by a container"
	}
}

// openVolumeBrowse opens the read-only volume browser at the volume root. The
// listing itself decides whether the host mountpoint is readable or a helper
// container has to be used, so this only resets the browser state.
func (m *Model) openVolumeBrowse(name string) tea.Cmd {
	m.volumeBrowseName = name
	m.volumeBrowseSub = ""
	m.volumeBrowseMount = ""
	m.volumeBrowsePath = name + ":/"
	m.volumeBrowseFiles = nil
	m.volumeBrowseNote = "Reading volume contents…"
	m.volumeBrowseHelper = false
	m.volumeBrowseSel = 0
	m.activeModal = ModalVolumeBrowse
	return m.dockerService.VolumeBrowseCmd(name, "")
}

// volumeBrowseSelected returns the highlighted entry of the volume browser.
func (m *Model) volumeBrowseSelected() (FileItem, bool) {
	if m.volumeBrowseSel < 0 || m.volumeBrowseSel >= len(m.volumeBrowseFiles) {
		return FileItem{}, false
	}
	return m.volumeBrowseFiles[m.volumeBrowseSel], true
}

// markedOrphanNames returns the names of the orphan volumes marked in the modal.
func (m *Model) markedOrphanNames() []string {
	var names []string
	for i, v := range m.orphanVolumes {
		if m.orphanSelected[i] {
			names = append(names, v.Name)
		}
	}
	return names
}

// ---------------------------------------------------------------------------
// 1.5 Image detail text formatting (rendered through the inspect viewport)
// ---------------------------------------------------------------------------

func imageHistoryText(rows []ImageHistoryEntry) string {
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
			id, h.Created, h.SizeStr, asciiBarPlain(h.Size, maxSize, 12), strings.TrimSpace(h.CreatedBy))
	}
	return b.String()
}

func imageLayersText(layers []ImageLayer) string {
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
		fmt.Fprintf(&b, "%3d. %-20s %-10s %s\n", i+1, id, l.SizeStr, asciiBarPlain(l.Size, maxSize, 24))
		if l.CreatedBy != "" {
			fmt.Fprintf(&b, "     %s\n", strings.TrimSpace(l.CreatedBy))
		}
	}
	return b.String()
}

// asciiBarPlain is asciiBar without the surrounding brackets (used in text
// blobs rendered inside the inspect viewport).
func asciiBarPlain(value, total int64, width int) string {
	if total <= 0 || width <= 0 {
		return ""
	}
	filled := int(float64(value) / float64(total) * float64(width))
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func containersUsingText(items []ContainerItem) string {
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

func imageDetailText(d ImageDetail) string {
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

// showInspectText pushes a plain-text blob into the inspect viewport modal,
// reusing the existing scrollable inspect surface.
func (m *Model) showInspectText(title, body string) {
	m.inspectTitle = title
	m.inspectContent = body
	m.inspectViewport.SetContent(body)
	m.inspectViewport.GotoTop()
	m.activeModal = ModalInspect
}

// ---------------------------------------------------------------------------
// Diagnostics: report saving + actions hub execution
// ---------------------------------------------------------------------------

// saveReportToPathCmd writes the generated report to an explicit path (the
// destination chosen in the save prompt).
func (m *Model) saveReportToPathCmd(path string) tea.Cmd {
	body := m.diagnosticReport.Body
	return func() tea.Msg {
		if strings.TrimSpace(body) == "" {
			return ActionResultMsg{Err: fmt.Errorf("no diagnostic report has been generated yet")}
		}
		full := normalizeUserPath(path)
		if dir := filepath.Dir(full); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return ActionResultMsg{Err: fmt.Errorf("failed to save report: %w", err)}
			}
		}
		if err := os.WriteFile(full, []byte(body), 0644); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to save report: %w", err)}
		}
		return ActionResultMsg{Message: "Diagnostic report saved to " + full}
	}
}

// saveDiagnosticReportCmd writes the generated report to the default location
// (~/dockerman-diagnostic-<timestamp>.txt).
func (m *Model) saveDiagnosticReportCmd() tea.Cmd {
	return m.saveReportToPathCmd(filepath.Join(userHomeDir(), defaultReportFileName(time.Now())))
}

// runDiagnosticAction launches the currently highlighted entry of the actions
// hub. Destructive entries go through the confirm modal with risk/frees/keeps
// copy so the user always sees what an action does before it runs.
func (m *Model) runDiagnosticAction(a DiagnosticAction) tea.Cmd {
	switch a.Kind {
	case ActionOpenCleanupForm:
		m.openCleanupForm()
		return nil
	case ActionGenerateReport:
		return tea.Batch(m.startOp("Generating diagnostic report"), m.generateDiagnosticReportCmd())
	}

	frees, keeps := diagnosticActionCopy(a.Kind, m.diskUsage)
	m.confirmData = ConfirmModalData{
		Title:       a.Label,
		Message:     a.Desc,
		Action:      a.Kind,
		TargetID:    a.Key,
		TargetName:  a.Label,
		IsDangerous: a.Risk == RiskAggressive,
		Risk:        a.Risk,
		ShowRisk:    true,
		WhatFrees:   frees,
		WhatKeeps:   keeps,
	}
	m.activeModal = ModalConfirm
	return nil
}

// diagnosticActionCopy returns the user-facing frees/keeps one-liners for an
// actions-hub entry, including an estimated freed size where it is known.
func diagnosticActionCopy(kind ActionType, du DiskUsageInfo) (frees, keeps string) {
	switch kind {
	case ActionPruneSystem:
		return fmt.Sprintf("Stopped containers, unused networks and unused images (~%s reclaimable).", formatBytes(du.ImagesReclaimable+du.ContainersReclaimable)),
			"Volumes (your data), running containers and images still in use."
	case ActionPruneBuildxSourceCache:
		return fmt.Sprintf("Build artifacts (~%s of build cache).", formatBytes(du.BuildCacheReclaimable)),
			"Source cache (git, local context) — rebuilds stay fast."
	case ActionPruneBuildxAll:
		return fmt.Sprintf("ALL build cache (~%s), including the source cache.", formatBytes(du.BuildCacheSize)),
			"Nothing — git/local sources may need re-downloading."
	case ActionUpdateAllImages:
		return "Nothing is deleted; every image repository is re-pulled.", "All existing containers and volumes."
	case ActionRestartAll:
		return "Nothing is deleted; every running container is restarted.", "All data; expect a short downtime per service."
	case ActionRemoveStopped:
		return fmt.Sprintf("All stopped containers (~%s reclaimable).", formatBytes(du.ContainersReclaimable)),
			"Running containers, images and volumes."
	case ActionPruneNetworks:
		return "Networks that no container is attached to.", "Networks in use and all container data."
	case ActionPruneOrphanVolumes:
		return fmt.Sprintf("Volumes no container mounts (~%s reclaimable) and their data.", formatBytes(du.VolumesReclaimable)),
			"Every volume still mounted by a container."
	}
	return "", ""
}

// ---------------------------------------------------------------------------
// Phase 1 key routing
// ---------------------------------------------------------------------------

// handlePhase1Keys routes the keys introduced by the Phase 1 roadmap. It only
// claims (section, tab, key) combinations that the pre-existing switch leaves
// unhandled, so no existing shortcut changes behaviour. The bool reports
// whether the key was consumed.
func (m *Model) handlePhase1Keys(key string) (tea.Cmd, bool) {
	switch m.currentSection {
	case SectionContainers:
		if m.currentTab == TabFiles {
			return nil, false
		}
		return m.phase1ContainerKeys(key)
	case SectionImages:
		return m.phase1ImageKeys(key)
	case SectionNetworks:
		return m.phase1NetworkKeys(key)
	case SectionVolumes:
		return m.phase1VolumeKeys(key)
	case SectionCompose:
		return m.phase1ComposeKeys(key)
	case SectionDiagnostics:
		return m.phase1DiagnosticsKeys(key)
	case SectionEvents:
		return m.phase1EventsKeys(key)
	}
	return nil, false
}

func (m *Model) phase1ContainerKeys(key string) (tea.Cmd, bool) {
	c := m.getSelectedContainer()
	if c == nil {
		return nil, false
	}
	confirm := func(title, msg string, action ActionType, risk RiskLevel) (tea.Cmd, bool) {
		m.confirmData = ConfirmModalData{
			Title:       title,
			Message:     msg,
			Action:      action,
			TargetID:    c.ID,
			TargetName:  c.Name,
			IsDangerous: risk == RiskAggressive,
			Risk:        risk,
			ShowRisk:    true,
		}
		m.activeModal = ModalConfirm
		return nil, true
	}

	switch key {
	case "p":
		return confirm("Pause Container", "Freeze all processes in this container (state is kept).",
			ActionPauseContainer, RiskSafe)
	case "u":
		return confirm("Unpause Container", "Resume the frozen processes in this container.",
			ActionUnpauseContainer, RiskSafe)
	case "w":
		return confirm("Recreate Container",
			"Stop, remove and re-create this container from its current spec. Anonymous data outside volumes is lost.",
			ActionRecreateContainer, RiskAggressive)
	case "E":
		return confirm("Export Container", "Write the container filesystem to a tar archive in your home directory.",
			ActionExportContainer, RiskSafe)
	case "m":
		m.renameForm = RenameContainerForm{ContainerID: c.ID, OldName: c.Name, NewName: c.Name}
		m.formActiveField = 0
		m.activeModal = ModalRenameContainer
		return nil, true
	case "C":
		m.commitForm = CommitContainerForm{
			ContainerID:   c.ID,
			ContainerName: c.Name,
			Repository:    sanitizeImageRepo(c.Name),
			Tag:           "latest",
		}
		m.formActiveField = 0
		m.activeModal = ModalCommitContainer
		return nil, true
	case "y":
		return tea.Batch(
			m.startOp("Cloning container "+c.Name),
			m.dockerService.ContainerCloneCmd(c.ID),
		), true
	case "T":
		// Connectivity test using this container as the probe source; the
		// network is taken from the container's first attachment.
		return tea.Batch(
			m.startOp("Testing connectivity from "+c.Name),
			m.dockerService.NetworkConnectivityCmd(m.primaryNetworkFor(c), c.Name),
		), true
	}
	return nil, false
}

func (m *Model) phase1ImageKeys(key string) (tea.Cmd, bool) {
	var img *ImageItem
	if m.selectedIdx >= 0 && m.selectedIdx < len(m.images) {
		img = &m.images[m.selectedIdx]
	}

	switch key {
	case "S":
		m.imageSearchForm = ImageSearchForm{}
		m.imageSearchResults = nil
		m.imageSearchSel = 0
		m.formActiveField = 0
		m.activeModal = ModalImageSearch
		return nil, true
	case "X":
		m.confirmData = ConfirmModalData{
			Title: "Remove Dangling Images", Message: "Remove all untagged (dangling) image layers.",
			Action: ActionRemoveDangling, TargetID: "dangling", TargetName: "Dangling images",
			Risk: RiskSafe, ShowRisk: true,
			WhatFrees: "Untagged intermediate layers left behind by builds.",
			WhatKeeps: "Every tagged image and all containers.",
		}
		m.activeModal = ModalConfirm
		return nil, true
	case "Z":
		m.confirmData = ConfirmModalData{
			Title: "Remove Unused Images", Message: "Remove every image not used by a container.",
			Action: ActionRemoveUnused, TargetID: "unused", TargetName: "Unused images",
			IsDangerous: true, Risk: RiskModerate, ShowRisk: true,
			WhatFrees: "Images no container references (they can be pulled again).",
			WhatKeeps: "Images used by existing containers, and all volumes.",
		}
		m.activeModal = ModalConfirm
		return nil, true
	}

	if img == nil {
		return nil, false
	}
	switch key {
	case "h":
		return m.dockerService.ImageHistoryCmd(img.ID), true
	case "l":
		return m.dockerService.ImageLayersCmd(img.ID), true
	case "c":
		return m.dockerService.ContainersUsingImageCmd(img.ID), true
	case "D":
		return m.dockerService.ImageDetailCmd(img.ID, img.Tag), true
	case "t":
		m.imageTagForm = ImageTagForm{SourceID: img.ID, SourceTag: img.Tag, Target: img.Tag}
		m.formActiveField = 0
		m.activeModal = ModalImageTag
		return nil, true
	case "P":
		m.imagePushForm = ImagePushForm{Reference: img.Tag}
		m.formActiveField = 0
		m.activeModal = ModalImagePush
		return nil, true
	case "u":
		m.confirmData = ConfirmModalData{
			Title: "Update Image", Message: "Re-pull this image's repository to get the latest build.",
			Action: ActionUpdateImage, TargetID: img.ID, TargetName: img.Tag,
			Risk: RiskSafe, ShowRisk: true,
			WhatFrees: "Nothing is deleted; a newer layer set is downloaded.",
			WhatKeeps: "Running containers keep using the image they started from.",
		}
		m.activeModal = ModalConfirm
		return nil, true
	}
	return nil, false
}

func (m *Model) phase1NetworkKeys(key string) (tea.Cmd, bool) {
	if key != "t" || m.selectedIdx >= len(m.networks) {
		return nil, false
	}
	net := m.networks[m.selectedIdx]
	// The source container is auto-selected from the network's members.
	return tea.Batch(
		m.startOp("Testing connectivity on "+net.Name),
		m.dockerService.NetworkConnectivityCmd(net.Name, ""),
	), true
}

func (m *Model) phase1VolumeKeys(key string) (tea.Cmd, bool) {
	if key == "o" {
		m.openOrphanVolumesModal()
		return nil, true
	}
	if m.selectedIdx >= len(m.volumes) {
		return nil, false
	}
	vol := m.volumes[m.selectedIdx]
	switch key {
	case "b":
		return m.openVolumeBrowse(vol.Name), true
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
		return nil, true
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
		return nil, true
	case "X":
		path := filepath.Join(userHomeDir(), vol.Name+"-export.tar.gz")
		return tea.Batch(
			m.startOp("Exporting volume "+vol.Name),
			m.dockerService.VolumeExportCmd(vol.Name, path),
		), true
	}
	return nil, false
}

func (m *Model) phase1ComposeKeys(key string) (tea.Cmd, bool) {
	if m.selectedIdx >= len(m.compose) {
		return nil, false
	}
	st := m.compose[m.selectedIdx]
	confirm := func(title, msg string, action ActionType, risk RiskLevel, frees, keeps string) (tea.Cmd, bool) {
		m.confirmData = ConfirmModalData{
			Title: title, Message: msg, Action: action,
			TargetID: st.Name, TargetName: st.Name, ConfigPath: st.ConfigPath,
			IsDangerous: risk == RiskAggressive,
			Risk:        risk, ShowRisk: true,
			WhatFrees: frees, WhatKeeps: keeps,
		}
		m.activeModal = ModalConfirm
		return nil, true
	}
	switch key {
	case "v":
		stack := st
		m.composeServiceView = &stack
		m.composeServiceSel = 0
		m.activeModal = ModalComposeService
		return nil, true
	case "w":
		return confirm("Recreate Compose Stack", "Run `compose down` followed by `compose up -d`.",
			ActionComposeRecreate, RiskAggressive,
			"Containers are removed and re-created; unnamed data is lost.",
			"Named volumes and images defined by the stack.")
	case "p":
		return confirm("Pull Compose Images", "Run `compose pull` for every service.",
			ActionComposePull, RiskSafe,
			"Nothing — only newer image layers are downloaded.",
			"All running containers and volumes.")
	case "b":
		return confirm("Build Compose Stack", "Run `compose build` for every service with a build context.",
			ActionComposeBuild, RiskSafe,
			"Nothing — images are rebuilt.",
			"Running containers keep their current image until re-created.")
	case "U":
		return confirm("Update Compose Stack", "Run `compose pull` then `compose up -d` to roll out newer images.",
			ActionComposeUpdate, RiskModerate,
			"Old containers are replaced by ones based on the new images.",
			"Named volumes and their data.")
	case "W":
		return confirm("Compose Watch", "Start `compose watch` and capture its first output.",
			ActionComposeWatch, RiskSafe,
			"Nothing — watch only rebuilds/syncs on file changes.",
			"Everything.")
	}
	return nil, false
}

func (m *Model) phase1DiagnosticsKeys(key string) (tea.Cmd, bool) {
	if key == "enter" {
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.diagnosticActions) {
			return m.runDiagnosticAction(m.diagnosticActions[m.selectedIdx]), true
		}
		return nil, true
	}
	if key == "i" && m.diagnosticReport.Body != "" {
		m.activeModal = ModalDiagnosticReport
		return nil, true
	}
	// Every hub entry keeps its own letter as a quick-access shortcut.
	for _, a := range m.diagnosticActions {
		if a.Key == key {
			return m.runDiagnosticAction(a), true
		}
	}
	return nil, false
}

func (m *Model) phase1EventsKeys(key string) (tea.Cmd, bool) {
	switch key {
	case " ":
		m.eventPaused = !m.eventPaused
		if m.eventPaused {
			m.statusNotification = "Event stream paused"
		} else {
			m.statusNotification = "Event stream resumed"
		}
		return nil, true
	case "c":
		m.events = nil
		m.selectedIdx = 0
		m.updateCounts()
		return nil, true
	case "f":
		m.eventsFilterForm = EventsFilterForm{
			Container: m.eventFilterOpts.Container,
			Image:     m.eventFilterOpts.Image,
			Network:   m.eventFilterOpts.Network,
			Volume:    m.eventFilterOpts.Volume,
			Service:   m.eventFilterOpts.Service,
			Type:      m.eventFilterOpts.Type,
		}
		m.formActiveField = 0
		m.activeModal = ModalEventsFilter
		return nil, true
	}
	return nil, false
}

// primaryNetworkFor picks the network to probe when a connectivity test is
// launched from a container. It prefers a user-defined network over "bridge",
// because container-name DNS only works on user-defined networks.
func (m *Model) primaryNetworkFor(c *ContainerItem) string {
	for _, n := range m.networks {
		if n.Name == "bridge" || n.Name == "host" || n.Name == "none" {
			continue
		}
		return n.Name
	}
	return "bridge"
}

// sanitizeImageRepo turns a container name into a valid lowercase image
// repository name for the commit prompt.
func sanitizeImageRepo(name string) string {
	name = strings.ToLower(strings.TrimPrefix(name, "/"))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-._")
	if out == "" {
		out = "committed-image"
	}
	return out
}

// riskBadgeText renders a colored risk badge without needing a ModalView, so
// section bodies can show the same safety signal as the confirm modal.
func riskBadgeText(risk RiskLevel) string {
	return lipgloss.NewStyle().Foreground(riskColor(risk)).Render(risk.Badge())
}
