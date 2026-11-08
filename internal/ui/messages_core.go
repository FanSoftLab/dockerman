// messages_core.go — handlers for the remaining cross-domain result
// messages (stats, disk usage, list refreshes, inspect, contexts, action
// results, connectivity, diagnostics, diff, env-file), moved verbatim from
// Update's type switch.

package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// handleCoreMessages applies a core message and returns follow-up commands;
// stop reports that the original case exited Update early.
func (m *Model) handleCoreMessages(msg tea.Msg) (stop bool, cmds []tea.Cmd) {
	switch msg := msg.(type) {
	case EnvFileLoadedMsg:
		m.applyEnvFile(msg)

	case docker.FileDiffMsg:
		m.applyFileDiff(msg)

	case docker.ResourceSampleMsg:
		if msg.Err == nil {
			m.recordResourceSample(msg.Sample)
		}

	case docker.DiagnosticReportMsg:
		if msg.Err != nil {
			m.notifyError("Cannot generate report: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.diagnosticReport = msg.Report
			m.statusNotification = "Diagnostic report ready — [i] to view, [s] inside to save"
		}

	case docker.ConnectivityMsg:
		if msg.Err != nil {
			m.notifyError("Cannot run connectivity test: " + msg.Err.Error() + ". Check network and daemon.")
		} else {
			m.connectivityResults = msg.Results
			m.connectivityNetwork = msg.Network
			m.connectivitySource = msg.Source
			m.activeModal = domain.ModalConnectivity
		}

	case copyStepMsg:
		// Continue sequential copy
		return true, []tea.Cmd{m.executeNextCopy(msg.Index)}

	case docker.PullProgressMsg:
		// Layer-progress stream from an image pull: surface the label in the
		// footer op area and keep listening until the stream closes.
		if msg.Label != "" && m.opRunning {
			m.opLabel = msg.Label
		}
		if !msg.Finished && msg.Ch != nil {
			cmds = append(cmds, docker.ListenPullProgressCmd(msg.Ch))
		}

	case docker.ActionResultMsg:
		// Handle Dockerfile/Compose file view operations
		if m.pendingViewOp != "" {
			viewOp := m.pendingViewOp
			m.pendingViewOp = ""
			m.opRunning = false
			m.opTotal = 0
			m.opDone = 0
			if msg.Err != nil {
				m.notifyError("Cannot fetch file: " + msg.Err.Error() + ". Check path and daemon access.")
			} else {
				// Display in inspect modal with save hint
				m.inspectTitle = "Dockerfile"
				if viewOp == "compose" {
					m.inspectTitle = "docker-compose.yml"
				}
				m.inspectContent = msg.Message
				m.inspectViewport.SetContent(msg.Message)
				m.inspectViewport.GotoTop()
				m.activeModal = domain.ModalInspect
				m.statusNotification = "Loaded - press [S] to save"
			}
			return true, cmds
		}

		// Multi-step operations (e.g. Disk Cleanup) report one result per step.
		// Keep the progress bar alive until every step has reported back.
		if m.opRunning && m.opTotal > 1 {
			m.opDone++
			if m.opDone < m.opTotal {
				if msg.Err != nil {
					m.notifyError("Cleanup step failed: " + msg.Err.Error() + ". Check daemon connection.")
				} else {
					m.statusNotification = msg.Message
				}
				// Refresh disk between cleanup steps so Storage numbers move.
				cmds = append(cmds, m.dockerService.FetchDiskUsageCmdForce())
				return true, cmds
			}
		}
		// Any in-flight file operation has now completed; stop the progress
		// animation regardless of success/failure.
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		if msg.Err != nil {
			m.notifyError("Action failed: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			// Operation results were previously footer-only and easy to miss;
			// surface them as an informational toast too.
			m.notifyInfo(msg.Message)
		}
		// Refresh resource lists + disk after prune/cleanup so sidebar counts
		// and Storage stay current. Avoid firing FetchAllContainerStatsCmd
		// immediately: system prune saturates the daemon, and a concurrent
		// stats storm made the UI feel frozen (keys appeared dead) until the
		// daemon recovered. Heavy stats ride the delayed DiskRefreshTickMsg.
		cmds = append(cmds, m.dockerService.FetchContainersCmd())
		cmds = append(cmds, m.dockerService.FetchImagesCmd())
		cmds = append(cmds, m.dockerService.FetchVolumesCmd())
		cmds = append(cmds, m.dockerService.FetchNetworksCmd())
		cmds = append(cmds, m.dockerService.FetchDiskUsageCmdForce())
		// Disk accounting (esp. Build Cache) lags prune by 1–2s; second pass
		// also pulls system stats + container stats once the daemon is quiet.
		cmds = append(cmds, tea.Tick(2*time.Second, func(t time.Time) tea.Msg {
			return DiskRefreshTickMsg(t)
		}))
		if msg.Err == nil {
			if m.currentSection == domain.SectionContainers {
				if m.currentTab == domain.TabFiles {
					// Re-fetch both panes so uploads/downloads/moves/deletes
					// are reflected immediately (the container listing cache is
					// bypassed here).
					cmds = append(cmds, m.refreshFilePanesCmd())
				} else {
					cmds = append(cmds, m.loadContainerTabContentCmd())
				}
			}
		}
		// Do not short-circuit Update: a plain action result must still let the
		// rest of the pipeline run (alerts, counts), per the footer regression
		// test's contract.
		return false, cmds

	// ---- Phase 1 message handlers ----

	case docker.SwarmViewMsg:
		if msg.Err == nil {
			m.inspectTitle = "Swarm Status"
			m.inspectContent = msg.Content
			m.inspectViewport.SetContent(msg.Content)
			m.inspectViewport.GotoTop()
			m.activeModal = domain.ModalInspect
		} else {
			m.notifyError("Cannot inspect swarm: " + msg.Err.Error() + ". Check swarm mode and daemon.")
		}

	case docker.ContextSwitchMsg:
		if msg.OK {
			m.statusNotification = "Switched to context " + msg.Name + "; refreshing data..."
			cmds = append(cmds, m.refreshAllData()...)
		} else {
			m.notifyError("Cannot switch context: " + msg.Err.Error() + ". Check context name and daemon.")
		}

	case docker.DockerContextsMsg:
		if msg.Err == nil {
			m.contexts = msg.Contexts
			if m.activeModal != domain.ModalContexts {
				m.activeModal = domain.ModalContexts
			}
		} else {
			m.notifyError("Cannot load contexts: " + msg.Err.Error() + ". Check daemon connection.")
		}

	case docker.InspectLoadedMsg:
		if msg.Err != nil {
			m.notifyError("Cannot inspect: " + msg.Err.Error() + ". Check target exists and daemon.")
			break
		}
		switch msg.Kind {
		case "compose-config":
			m.composeConfig = msg.Content
			m.composeConfigLoaded = true
		case "compose-logs":
			m.composeLogs = msg.Content
			m.composeLogsLoaded = true
			// Parse log lines for filtering/search
			m.composeLogLines = splitLogLines(msg.Content)
			m.setComposeLogsContent()
		default:
			m.inspectTitle = msg.Title
			m.inspectContent = msg.Content
			m.inspectViewport.SetContent(msg.Content)
			m.inspectViewport.GotoTop()
			m.activeModal = domain.ModalInspect
		}

	case docker.ComposeStacksLoadedMsg:
		if msg.Err != nil {
			m.markListError(domain.SectionCompose, msg.Err.Error())
			m.notifyError("Cannot load compose stacks: " + msg.Err.Error() + ". Check daemon and compose labels.")
		} else {
			m.markListLoaded(domain.SectionCompose)
			m.compose = msg.Stacks
			m.applySort(domain.SectionCompose)
			// selectedIdx is shared; only clamp/restore when on Compose so a
			// background stack refresh cannot move the cursor on another section.
			if m.currentSection == domain.SectionCompose {
				m.clampSelection(len(m.compose))
				m.restoreSectionSelection()
				cmds = append(cmds, m.loadSectionEntityCmd())
			}
			m.updateCounts()
			m.markDirty()
		}

	case docker.VolumesLoadedMsg:
		if msg.Err != nil {
			m.markListError(domain.SectionVolumes, msg.Err.Error())
			m.notifyError("Cannot load volumes: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.markListLoaded(domain.SectionVolumes)
			m.volumes = msg.Volumes
			m.applySort(domain.SectionVolumes)
			// Only touch selectedIdx when the user is on Volumes. Diagnostics
			// (and others) also fetch volumes in the background for orphan
			// counts; clamping here used to jump the Actions-hub selection.
			if m.currentSection == domain.SectionVolumes {
				m.clampSelection(len(m.volumes))
				m.restoreSectionSelection()
				cmds = append(cmds, m.loadSectionEntityCmd())
			} else if m.currentSection == domain.SectionCompose {
				m.clampComposeSubSelection()
			}
			m.updateCounts()
			if m.activeModal == domain.ModalOrphanVolumes {
				// Re-snapshot so the modal's indices stay aligned with the list
				// after volumes were removed or added.
				m.orphanVolumes = docker.OrphanVolumes(m.volumes)
				m.orphanSelected = map[int]bool{}
				if m.orphanSel >= len(m.orphanVolumes) {
					m.orphanSel = 0
				}
			}
			m.markDirty()
		}

	case docker.NetworksLoadedMsg:
		if msg.Err != nil {
			m.markListError(domain.SectionNetworks, msg.Err.Error())
			m.notifyError("Cannot load networks: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.markListLoaded(domain.SectionNetworks)
			m.networks = msg.Networks
			m.applySort(domain.SectionNetworks)
			if m.currentSection == domain.SectionNetworks {
				m.clampSelection(len(m.networks))
				m.restoreSectionSelection()
			}
			m.updateCounts()
			m.markDirty()
		}

	case docker.ImagesLoadedMsg:
		if msg.Err != nil {
			m.markListError(domain.SectionImages, msg.Err.Error())
			m.notifyError("Cannot load images: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.markListLoaded(domain.SectionImages)
			m.images = msg.Images
			m.applySort(domain.SectionImages)
			if m.currentSection == domain.SectionImages {
				m.clampSelection(len(m.images))
				m.restoreSectionSelection()
				cmds = append(cmds, m.loadSectionEntityCmd())
			}
			m.updateCounts()
			m.markDirty()
		}

	case docker.DiskUsageMsg:
		if msg.Err != nil {
			if m.statusNotification == "" {
				m.notifyError("Cannot refresh disk usage: " + msg.Err.Error() + ". Check daemon connection.")
			}
		} else {
			m.diskUsage = msg.DiskUsage
			// Recompute alerts immediately so System badges, Diagnostics
			// Alerts tab, and footer chips drop stale reclaim figures after
			// prune — do not wait for the 10s TickMsg debounce.
			m.activeAlerts = m.evaluateAlerts()
			m.alertsGen++
			m.lastAlertEval = time.Now()
			m.markDirty()
		}

	case docker.SystemStatsMsg:
		if msg.Err != nil {
			m.err = msg.Err
		} else {
			m.systemStats = msg.Stats
			// Sidebar counts are derived from already-loaded slices rather
			// than re-fetched on every stats tick (see FetchSystemStatsCmd).
			m.updateCounts()
			m.markDirty()
		}
	}
	return false, cmds
}
