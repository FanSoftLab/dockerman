// section_keys.go — key routing for every workspace section. Each handler
// translates a shortcut into model mutations plus at most one command; Update
// calls them through handleSectionKeys so per-section behaviour has one home.

package ui

import (
	"context"
	"fmt"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

func (m *Model) composeKeys(key string) (tea.Cmd, bool) {
	if m.selectedIdx >= len(m.compose) {
		return nil, false
	}
	st := m.compose[m.selectedIdx]
	confirm := func(title, msg string, action domain.ActionType, risk domain.RiskLevel, frees, keeps string) (tea.Cmd, bool) {
		m.openConfirm(domain.ConfirmModalData{
			Title: title, Message: msg, Action: action,
			TargetID: st.Name, TargetName: st.Name, ConfigPath: st.ConfigPath,
			IsDangerous: risk == domain.RiskAggressive,
			Risk:        risk, ShowRisk: true,
			WhatFrees: frees, WhatKeeps: keeps,
		})
		return nil, true
	}

	// Resolve selected service name (Services tab or container's compose.service label).
	selectedSvcName := func() string {
		if m.composeTab == domain.ComposeTabServices && m.composeServiceSel >= 0 && m.composeServiceSel < len(st.Services) {
			return st.Services[m.composeServiceSel].Name
		}
		if m.composeTab == domain.ComposeTabContainers && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
			return st.Containers[m.composeContainerSelIdx].Labels["com.docker.compose.service"]
		}
		return ""
	}

	// Service/Container tab specific keys
	if m.composeTab == domain.ComposeTabServices || m.composeTab == domain.ComposeTabContainers {
		switch key {
		case "b":
			if svcName := selectedSvcName(); svcName != "" {
				return m.startTask(opLifecycle, fmt.Sprintf("Building service '%s'", svcName), func(ctx context.Context) tea.Cmd {
					return m.dockerService.ComposeServiceBuildCmd(ctx, st.Name, st.ConfigPath, svcName)
				}), true
			}
		case "B":
			if svcName := selectedSvcName(); svcName != "" {
				return m.startTask(opLifecycle, fmt.Sprintf("Rebuilding service '%s'", svcName), func(ctx context.Context) tea.Cmd {
					return m.dockerService.ComposeServiceRebuildCmd(ctx, st.Name, st.ConfigPath, svcName)
				}), true
			}
		case "t":
			// Stop selected service (Services) or container (Containers)
			if m.composeTab == domain.ComposeTabServices {
				if svcName := selectedSvcName(); svcName != "" {
					return m.startOp(opLifecycle, fmt.Sprintf("Stopping service '%s'", svcName), m.dockerService.ComposeServiceStopCmd(st.Name, st.ConfigPath, svcName)), true
				}
			}
			if m.composeTab == domain.ComposeTabContainers && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
				c := st.Containers[m.composeContainerSelIdx]
				return m.startOp(opLifecycle, fmt.Sprintf("Stopping container '%s'", c.Name), m.dockerService.StopContainerCmd(c.ID)), true
			}
		case "u":
			// Start selected service or container
			if m.composeTab == domain.ComposeTabServices {
				if svcName := selectedSvcName(); svcName != "" {
					return m.startOp(opLifecycle, fmt.Sprintf("Starting service '%s'", svcName), m.dockerService.ComposeServiceStartCmd(st.Name, st.ConfigPath, svcName)), true
				}
			}
			if m.composeTab == domain.ComposeTabContainers && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
				c := st.Containers[m.composeContainerSelIdx]
				return m.startOp(opLifecycle, fmt.Sprintf("Starting container '%s'", c.Name), m.dockerService.StartContainerCmd(c.ID)), true
			}
		case "r":
			// Restart selected service or container
			if m.composeTab == domain.ComposeTabServices {
				if svcName := selectedSvcName(); svcName != "" {
					return m.startOp(opLifecycle, fmt.Sprintf("Restarting service '%s'", svcName), m.dockerService.ComposeServiceRestartCmd(st.Name, st.ConfigPath, svcName)), true
				}
			}
			if m.composeTab == domain.ComposeTabContainers && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
				c := st.Containers[m.composeContainerSelIdx]
				return m.startOp(opLifecycle, fmt.Sprintf("Restarting container '%s'", c.Name), m.dockerService.RestartContainerCmd(c.ID)), true
			}
		case "R":
			// Force-rebuild selected service / container's service
			if svcName := selectedSvcName(); svcName != "" {
				label := svcName
				if m.composeTab == domain.ComposeTabContainers && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
					label = st.Containers[m.composeContainerSelIdx].Name
				}
				return m.startTask(opLifecycle, fmt.Sprintf("Rebuilding '%s' (service '%s')", label, svcName), func(ctx context.Context) tea.Cmd {
					return m.dockerService.ComposeServiceRebuildCmd(ctx, st.Name, st.ConfigPath, svcName)
				}), true
			}
		case "s":
			// Stop on Services/Containers (mirrors common TUI shortcut); Scale stays on other tabs.
			if m.composeTab == domain.ComposeTabServices {
				if svcName := selectedSvcName(); svcName != "" {
					return m.startOp(opLifecycle, fmt.Sprintf("Stopping service '%s'", svcName), m.dockerService.ComposeServiceStopCmd(st.Name, st.ConfigPath, svcName)), true
				}
			}
			if m.composeTab == domain.ComposeTabContainers && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
				c := st.Containers[m.composeContainerSelIdx]
				return m.startOp(opLifecycle, fmt.Sprintf("Stopping container '%s'", c.Name), m.dockerService.StopContainerCmd(c.ID)), true
			}
		}
	}

	// Images / Volumes tab: mirror main-section remove is already in update.go [d].
	// Backup volume when on Volumes tab with a selection.
	if m.composeTab == domain.ComposeTabVolumes && key == "B" {
		volName := m.composeSelectedVolumeName()
		if volName != "" {
			m.openConfirm(domain.ConfirmModalData{
				Title:      "Backup Volume",
				Message:    "Archive this volume to ~/<volume>.tar.gz using a transient alpine container.",
				Action:     domain.ActionBackupVolume,
				TargetID:   volName,
				TargetName: volName,
				Risk:       domain.RiskSafe, ShowRisk: true,
				WhatFrees: "Nothing — this only writes a tar.gz copy.",
				WhatKeeps: "The volume and its data are untouched.",
			})
			return nil, true
		}
	}

	switch key {
	case "v":
		stack := st
		m.composeServiceView = &stack
		m.composeServiceSel = 0
		m.activeModal = domain.ModalComposeService
		return nil, true
	case "d":
		// [d] Down is stack-level (Details/Config/Logs/Services). On Containers/
		// Images/Volumes tabs the same key means Remove and is handled later
		// by the main key switch — leave those unhandled here.
		if m.composeTab == domain.ComposeTabContainers ||
			m.composeTab == domain.ComposeTabImages ||
			m.composeTab == domain.ComposeTabVolumes {
			return nil, false
		}
		return confirm("Stop Compose Stack", "Run `compose down` for this stack (containers removed, volumes kept).",
			domain.ActionComposeDown, domain.RiskAggressive,
			"Running containers of this stack are stopped and removed.",
			"Named volumes and images defined by the stack.")
	case "w":
		return confirm("Recreate Compose Stack", "Run `compose down` followed by `compose up -d`.",
			domain.ActionComposeRecreate, domain.RiskAggressive,
			"Containers are removed and re-created; unnamed data is lost.",
			"Named volumes and images defined by the stack.")
	case "p":
		return confirm("Pull Compose Images", "Run `compose pull` for every service.",
			domain.ActionComposePull, domain.RiskSafe,
			"Nothing — only newer image layers are downloaded.",
			"All running containers and volumes.")
	case "b":
		return confirm("Build Compose Stack", "Run `compose build` for every service with a build context.",
			domain.ActionComposeBuild, domain.RiskSafe,
			"Nothing — images are rebuilt.",
			"Running containers keep their current image until re-created.")
	case "U":
		return confirm("Update Compose Stack", "Run `compose pull` then `compose up -d` to roll out newer images.",
			domain.ActionComposeUpdate, domain.RiskModerate,
			"Old containers are replaced by ones based on the new images.",
			"Named volumes and their data.")
	case "W":
		if op := m.watchOf(st.Name); op != nil {
			return m.cancelOp(op), true
		}
		return confirm("Compose Watch", "Run `compose watch` until you stop it with W. It starts the services first.",
			domain.ActionComposeWatch, domain.RiskSafe,
			"Nothing — watch only rebuilds/syncs on file changes.",
			"Everything.")
	case "C", "i":
		// View compose config file in modal (Configuration tab or global shortcut).
		if m.composeTab == domain.ComposeTabConfig || key == "C" || key == "i" {
			if cmd := m.openSelectedComposeConfig(); cmd != nil {
				return cmd, true
			}
			return nil, true
		}
	}
	return nil, false
}

func (m *Model) containerKeys(key string) (tea.Cmd, bool) {
	c := m.getSelectedContainer()
	if c == nil {
		return nil, false
	}
	confirm := func(title, msg string, action domain.ActionType, risk domain.RiskLevel) (tea.Cmd, bool) {
		m.openConfirm(domain.ConfirmModalData{
			Title:       title,
			Message:     msg,
			Action:      action,
			TargetID:    c.ID,
			TargetName:  c.Name,
			IsDangerous: risk == domain.RiskAggressive,
			Risk:        risk,
			ShowRisk:    true,
		})
		return nil, true
	}

	switch key {
	case "p":
		return confirm("Pause Container", "Freeze all processes in this container (state is kept).",
			domain.ActionPauseContainer, domain.RiskSafe)
	case "u":
		return confirm("Unpause Container", "Resume the frozen processes in this container.",
			domain.ActionUnpauseContainer, domain.RiskSafe)
	case "w":
		return confirm("Recreate Container",
			"Stop, remove and re-create this container from its current spec. Anonymous data outside volumes is lost.",
			domain.ActionRecreateContainer, domain.RiskAggressive)
	case "E":
		return confirm("Export Container", "Write the container filesystem to a tar archive in your home directory.",
			domain.ActionExportContainer, domain.RiskSafe)
	case "m":
		m.renameForm = domain.RenameContainerForm{ContainerID: c.ID, OldName: c.Name, NewName: c.Name}
		m.formActiveField = 0
		m.activeModal = domain.ModalRenameContainer
		return nil, true
	case "C":
		m.commitForm = domain.CommitContainerForm{
			ContainerID:   c.ID,
			ContainerName: c.Name,
			Repository:    sanitizeImageRepo(c.Name),
			Tag:           "latest",
		}
		m.formActiveField = 0
		m.activeModal = domain.ModalCommitContainer
		return nil, true
	case "y":
		return m.startOp(opLifecycle, "Cloning container "+c.Name,
			m.dockerService.ContainerCloneCmd(c.ID),
		), true
	case "T":
		// Connectivity test using this container as the probe source; the
		// network is taken from the container's first attachment.
		return m.startOp(opPlain, "Testing connectivity from "+c.Name,
			m.dockerService.NetworkConnectivityCmd(m.primaryNetworkFor(c), c.Name),
		), true
	case "D":
		// View Dockerfile of container's image
		return m.submitOp(&operation{
			label: "Fetching Dockerfile for " + c.Name,
			steps: []tea.Cmd{m.dockerService.GetContainerDockerfileCmd(c.ID)},
			view:  "Dockerfile",
		}), true
	}
	return nil, false
}

func (m *Model) diagnosticsKeys(key string) (tea.Cmd, bool) {
	// Enter = default (no filters). Alt+Enter / ctrl+o = options form.
	if key == "enter" {
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.diagnosticActions) {
			return m.runDiagnosticAction(m.diagnosticActions[m.selectedIdx]), true
		}
		return nil, true
	}
	if key == "alt+enter" || key == "ctrl+o" {
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.diagnosticActions) {
			return m.runDiagnosticActionOptions(m.diagnosticActions[m.selectedIdx]), true
		}
		return nil, true
	}
	if key == "i" && m.diagnosticReport.Body != "" {
		m.activeModal = domain.ModalDiagnosticReport
		return nil, true
	}
	// Plain letter = defaults. Alt+letter = optional filters form.
	for _, a := range m.diagnosticActions {
		if a.Key == key {
			return m.runDiagnosticAction(a), true
		}
		if key == "alt+"+a.Key {
			return m.runDiagnosticActionOptions(a), true
		}
	}
	return nil, false
}

func (m *Model) eventsKeys(key string) (tea.Cmd, bool) {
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
		m.eventsFilterForm = domain.EventsFilterForm{
			Container: m.eventFilterOpts.Container,
			Image:     m.eventFilterOpts.Image,
			Network:   m.eventFilterOpts.Network,
			Volume:    m.eventFilterOpts.Volume,
			Service:   m.eventFilterOpts.Service,
			Type:      m.eventFilterOpts.Type,
		}
		m.formActiveField = 0
		m.activeModal = domain.ModalEventsFilter
		return nil, true
	}
	return nil, false
}

func (m *Model) imageKeys(key string) (tea.Cmd, bool) {
	var img *domain.ImageItem
	if m.selectedIdx >= 0 && m.selectedIdx < len(m.images) {
		img = &m.images[m.selectedIdx]
	}

	switch key {
	case "F":
		// Docker Hub search lives on F; S is reserved for the global sort
		// cycling so the advertised [S] Sort col stays reachable here.
		m.imageSearchForm = domain.ImageSearchForm{}
		m.imageSearchResults = nil
		m.imageSearchSel = 0
		m.formActiveField = 0
		m.activeModal = domain.ModalImageSearch
		return nil, true
	case "X":
		m.openConfirm(domain.ConfirmModalData{
			Title: "Remove Dangling Images", Message: "Remove all untagged (dangling) image layers.",
			Action: domain.ActionRemoveDangling, TargetID: "dangling", TargetName: "Dangling images",
			Risk: domain.RiskSafe, ShowRisk: true,
			WhatFrees: "Untagged intermediate layers left behind by builds.",
			WhatKeeps: "Every tagged image and all containers.",
		})
		return nil, true
	case "Z":
		m.openConfirm(domain.ConfirmModalData{
			Title: "Remove Unused Images", Message: "Remove every image not used by a container.",
			Action: domain.ActionRemoveUnused, TargetID: "unused", TargetName: "Unused images",
			IsDangerous: true, Risk: domain.RiskModerate, ShowRisk: true,
			WhatFrees: "Images no container references (they can be pulled again).",
			WhatKeeps: "Images used by existing containers, and all volumes.",
		})
		return nil, true
	}

	// Tab shortcuts must work even while the image list is still loading:
	// they navigate the workspace and never need an image object. When the
	// list arrives, ImagesLoadedMsg triggers loadSectionEntityCmd which
	// fetches the content for whichever tab is active by then.
	switch key {
	case "h":
		m.imageTab = domain.ImageTabHistory
		return nil, true
	case "c":
		m.imageTab = domain.ImageTabContainers
		return nil, true
	case "D":
		// On Details/History the key views the image's Dockerfile (matching
		// the container twin); from other tabs it jumps to Details first.
		// The old unconditional tab-switch made the Dockerfile viewer
		// unreachable from the keyboard.
		if (m.imageTab == domain.ImageTabDetails || m.imageTab == domain.ImageTabHistory) && img != nil {
			return m.submitOp(&operation{
				label: "Fetching Dockerfile for " + img.Tag,
				steps: []tea.Cmd{m.dockerService.GetImageDockerfileCmd(img.ID)},
				view:  "Dockerfile",
			}), true
		}
		if m.imageTab != domain.ImageTabDetails {
			m.imageTab = domain.ImageTabDetails
			return nil, true
		}
	}

	if img == nil {
		return nil, false
	}
	switch key {
	case "l":
		return m.dockerService.ImageLayersCmd(img.ID), true
	case "t":
		m.imageTagForm = domain.ImageTagForm{SourceID: img.ID, SourceTag: img.Tag, Target: img.Tag}
		m.formActiveField = 0
		m.activeModal = domain.ModalImageTag
		return nil, true
	case "P":
		m.imagePushForm = domain.ImagePushForm{Reference: img.Tag}
		m.formActiveField = 0
		m.activeModal = domain.ModalImagePush
		return nil, true
	case "u":
		m.openConfirm(domain.ConfirmModalData{
			Title: "Update Image", Message: "Re-pull this image's repository to get the latest build.",
			Action: domain.ActionUpdateImage, TargetID: img.ID, TargetName: img.Tag,
			Risk: domain.RiskSafe, ShowRisk: true,
			WhatFrees: "Nothing is deleted; a newer layer set is downloaded.",
			WhatKeeps: "Running containers keep using the image they started from.",
		})
		return nil, true
	case "v":
		// Dedicated vulnerability scan (Enter is reserved for Run). Runs
		// trivy/grype when one of them is installed.
		return m.startTask(opPlain, "Scanning "+img.Tag+" for vulnerabilities", func(ctx context.Context) tea.Cmd {
			return m.dockerService.RunVulnScanCmd(ctx, img.Tag)
		}), true
	}
	// (The "D" key is fully handled by the earlier tab-switch case, which
	// doubles as the Dockerfile viewer on Details/History.)
	return nil, false
}

func (m *Model) networkKeys(key string) (tea.Cmd, bool) {
	if key != "t" || m.selectedIdx >= len(m.networks) {
		return nil, false
	}
	net := m.networks[m.selectedIdx]
	// The source container is auto-selected from the network's members.
	return m.startOp(opPlain, "Testing connectivity on "+net.Name,
		m.dockerService.NetworkConnectivityCmd(net.Name, ""),
	), true
}

func (m *Model) volumeKeys(key string) (tea.Cmd, bool) {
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
		// The Files workspace tab replaced the old browse modal; the shortcut
		// just navigates to it now.
		m.volumeTab = domain.VolumeTabFiles
		return m.loadVolumeTabContentCmd(), true
	case "B":
		m.openConfirm(domain.ConfirmModalData{
			Title:      "Backup Volume",
			Message:    "Archive this volume to ~/<volume>.tar.gz using a transient alpine container.",
			Action:     domain.ActionBackupVolume,
			TargetID:   vol.Name,
			TargetName: vol.Name,
			Risk:       domain.RiskSafe, ShowRisk: true,
			WhatFrees: "Nothing — this only writes a tar.gz copy.",
			WhatKeeps: "The volume and its data are untouched.",
		})
		return nil, true
	case "Z":
		m.openConfirm(domain.ConfirmModalData{
			Title:       "Restore Volume",
			Message:     "Replace this volume's contents with ~/<volume>.tar.gz.",
			Action:      domain.ActionRestoreVolume,
			TargetID:    vol.Name,
			TargetName:  vol.Name,
			IsDangerous: true,
			Risk:        domain.RiskAggressive, ShowRisk: true,
			WhatFrees: "Everything currently inside the volume is deleted first.",
			WhatKeeps: "Only the data contained in the backup archive.",
		})
		return nil, true
	case "X":
		path := filepath.Join(userHomeDir(), vol.Name+"-export.tar.gz")
		return m.startTask(opLifecycle, "Exporting volume "+vol.Name, func(ctx context.Context) tea.Cmd {
			return m.dockerService.VolumeExportCmd(ctx, vol.Name, path)
		}), true
	}
	return nil, false
}

func (m *Model) handleSectionKeys(key string) (tea.Cmd, bool) {
	switch m.currentSection {
	case domain.SectionContainers:
		if m.currentTab == domain.TabFiles {
			return nil, false
		}
		return m.containerKeys(key)
	case domain.SectionImages:
		return m.imageKeys(key)
	case domain.SectionNetworks:
		return m.networkKeys(key)
	case domain.SectionVolumes:
		return m.volumeKeys(key)
	case domain.SectionCompose:
		return m.composeKeys(key)
	case domain.SectionDiagnostics:
		return m.diagnosticsKeys(key)
	case domain.SectionEvents:
		return m.eventsKeys(key)
	}
	return nil, false
}
