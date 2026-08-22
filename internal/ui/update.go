// update.go — the Bubble Tea update loop: one place that turns every incoming
// message (data loads, ticks, key presses) into model mutations and commands.
package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.dockerService == nil {
		return m, nil
	}

	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.termWidth = msg.Width
		m.termHeight = msg.Height

		layout := m.computeLayout()
		wsWidth := layout.WorkspaceWidth
		mainHeight := layout.MainHeight

		m.tableView.SetDimensions(wsWidth-2, mainHeight-6)
		m.logsViewport.Width = wsWidth - 4
		m.logsViewport.Height = mainHeight - 8

		m.inspectViewport.Width = msg.Width - 12
		m.inspectViewport.Height = msg.Height - 10

	case tea.MouseMsg:
		return m.handleMouseMsg(msg)

	case TickMsg:
		// Keep the heartbeat alive, but pause background data fetching while a
		// modal is open so the UI doesn't perform redundant API work.
		if m.dockerService != nil && m.activeModal == domain.ModalNone {
			cmds = append(cmds, m.dockerService.FetchSystemStatsCmd())
			switch m.currentSection {
			case domain.SectionContainers:
				// Container list is refreshed on its own slower timer. On the 3s
				// tick we only refresh live stats/top; logs, env and files are
				// loaded on selection/tab change to avoid viewport jumps.
				if id := m.activeContainerID(); id != "" {
					if m.currentTab == domain.TabDetails {
						cmds = append(cmds, m.dockerService.FetchContainerStatsCmd(id))
					} else if m.currentTab == domain.TabTop {
						cmds = append(cmds, m.dockerService.FetchContainerTopCmd(id))
					}
				}
				// The host sample feeds the resource-history sparklines (2.4).
				cmds = append(cmds, m.dockerService.ResourceSampleCmd())
			case domain.SectionSystem:
				// Disk usage is relatively expensive, so it is refreshed on the
				// slower 10s timer (ListTickMsg) and on section entry instead of
				// on every 3s stats tick. Only the cheap host sample runs here,
				// so the resource-history dashboard keeps moving (2.4).
				cmds = append(cmds, m.dockerService.ResourceSampleCmd())
			case domain.SectionVolumes, domain.SectionCompose:
				// Volume sizes (host `du` per mountpoint) and compose-file
				// scanning + YAML parsing are both expensive, so these lists also
				// move to the slower 10s timer.
			case domain.SectionEvents:
				// The event list is fed by a live stream; re-fetching here would
				// tear the stream down and re-open it every three seconds.
			case domain.SectionDiagnostics:
				// Only the cheap resource sample runs on the fast tick so the
				// sparklines animate; the report is generated on demand.
				cmds = append(cmds, m.dockerService.ResourceSampleCmd())
			default:
				cmds = append(cmds, m.refreshCurrentSectionCmd())
			}
		}
		// Debounced resource-alert evaluation (3.4): recompute at most every
		// 10s so the banner does not churn on every 3s tick.
		if time.Since(m.lastAlertEval) >= 10*time.Second {
			m.lastAlertEval = time.Now()
			m.activeAlerts = m.evaluateAlerts()
		}

		cmds = append(cmds, m.tickEvery())

	case ScheduledCleanupTickMsg:
		// Run any policies explicitly marked Scheduled. This only deletes data
		// for policies the user enabled via the cleanup-policy modal, never
		// silently.
		for _, p := range m.cleanupPolicies {
			if p.Scheduled {
				cmds = append(cmds, m.runCleanupPolicyCmd(p.ID)...)
			}
		}

	case ListTickMsg:
		// Slower cadence: refresh the (potentially expensive) container list
		// and the system disk-usage snapshot.
		if m.dockerService != nil && m.activeModal == domain.ModalNone {
			switch m.currentSection {
			case domain.SectionContainers:
				cmds = append(cmds, m.dockerService.FetchContainersCmd())
				// The Diagnostics tab inspects the container and reads its
				// socket table, which is too expensive for the 3s heartbeat.
				if m.currentTab == domain.TabDiagnostics {
					if id := m.activeContainerID(); id != "" {
						cmds = append(cmds, m.dockerService.ContainerDetailCmd(id))
					}
				}
			case domain.SectionSystem:
				cmds = append(cmds, m.dockerService.FetchDiskUsageCmd())
			case domain.SectionVolumes:
				cmds = append(cmds, m.dockerService.FetchVolumesCmd())
			case domain.SectionCompose:
				cmds = append(cmds, m.dockerService.FetchComposeStacksCmd())
			case domain.SectionDiagnostics:
				cmds = append(cmds, m.dockerService.FetchDiskUsageCmd())
				cmds = append(cmds, m.dockerService.FetchAllContainerStatsCmd())
			}
		}
		cmds = append(cmds, m.listTickEvery())

	case spinner.TickMsg:
		// Advance the spinner only while an operation is in flight; once it
		// finishes the operation's completion handler clears opRunning so the
		// tick is no longer rescheduled.
		if m.opRunning {
			var cmd tea.Cmd
			m.opSpinner, cmd = m.opSpinner.Update(msg)
			cmds = append(cmds, cmd)
		}

	case docker.ContainerEnvLoadedMsg:
		if msg.Err == nil {
			for i := range m.containers {
				if m.containers[i].ID == msg.ContainerID {
					m.containers[i].Env = msg.Env
					break
				}
			}
			m.envManagerEnvLoaded(msg.ContainerID, msg.Env)
		}

	case docker.SystemStatsMsg:
		if msg.Err != nil {
			m.err = msg.Err
		} else {
			m.systemStats = msg.Stats
			// Sidebar counts are derived from already-loaded slices rather
			// than re-fetched on every stats tick (see FetchSystemStatsCmd).
			m.updateCounts()
		}

	case docker.DiskUsageMsg:
		if msg.Err == nil {
			m.diskUsage = msg.DiskUsage
		}

	case docker.ContainersLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading containers: " + msg.Err.Error()
		} else {
			// Preserve already-loaded per-container details (e.g. Env) that are
			// not part of the lightweight list payload, keyed by container ID,
			// so a refresh doesn't wipe data the user is currently viewing.
			oldEnv := make(map[string][]string, len(m.containers))
			for _, c := range m.containers {
				oldEnv[c.ID] = c.Env
			}
			m.containers = msg.Containers
			for i := range m.containers {
				if env, ok := oldEnv[m.containers[i].ID]; ok {
					m.containers[i].Env = env
				}
			}
			m.applySort(domain.SectionContainers)
			m.syncContainerSelection()
			m.clampSelection(len(m.containers))
			m.updateCounts()
		}

	case docker.ImagesLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading images: " + msg.Err.Error()
		} else {
			m.images = msg.Images
			m.applySort(domain.SectionImages)
			m.clampSelection(len(m.images))
			m.restoreSectionSelection()
			cmds = append(cmds, m.loadSectionEntityCmd())
			m.updateCounts()
		}

	case docker.NetworksLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading networks: " + msg.Err.Error()
		} else {
			m.networks = msg.Networks
			m.applySort(domain.SectionNetworks)
			m.clampSelection(len(m.networks))
			m.updateCounts()
		}

	case docker.VolumesLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading volumes: " + msg.Err.Error()
		} else {
			m.volumes = msg.Volumes
			m.applySort(domain.SectionVolumes)
			m.clampSelection(len(m.volumes))
			m.restoreSectionSelection()
			cmds = append(cmds, m.loadSectionEntityCmd())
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
		}

	case docker.ComposeStacksLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading compose stacks: " + msg.Err.Error()
		} else {
			m.compose = msg.Stacks
			m.applySort(domain.SectionCompose)
			m.clampSelection(len(m.compose))
			m.restoreSectionSelection()
			cmds = append(cmds, m.loadSectionEntityCmd())
			m.updateCounts()
		}

	case docker.ContainerLogsLoadedMsg:
		if msg.Err == nil {
			m.activeLogs = msg.Logs
			m.logLines = splitLogLines(msg.Logs)
			m.setLogsContent()
		}

	case docker.AllContainerLogsMsg:
		if msg.Err != nil {
			m.statusNotification = "All-container logs failed: " + msg.Err.Error()
		} else {
			m.logLines = msg.Lines
			m.logCursorLine = 0
			m.setLogsContent()
			if m.logSearchQuery != "" {
				m.recomputeLogSearch()
			}
		}

	case docker.LogStreamStartedMsg:
		m.logStreamCh = msg.Ch
		m.logStreamContainer = msg.ContainerID
		m.logGen = msg.Gen
		m.logLines = nil
		m.activeLogs = ""
		m.setLogsContent()
		cmds = append(cmds, listenLogStream(msg.Ch))

	case docker.LogChunkMsg:
		if msg.Gen != m.logGen {
			return m, tea.Batch(cmds...)
		}
		if msg.Err != nil {
			m.statusNotification = "Log stream error: " + msg.Err.Error()
			return m, tea.Batch(cmds...)
		}
		m.logLines = append(m.logLines, msg.Lines...)
		if len(m.logLines) > 5000 {
			m.logLines = m.logLines[len(m.logLines)-5000:]
		}
		if m.logFilter.Paused {
			// Paused freezes the visible buffer while the stream keeps
			// accumulating, so resuming shows everything that arrived.
			cmds = append(cmds, listenLogStream(m.logStreamCh))
			return m, tea.Batch(cmds...)
		}
		m.refreshLogView()
		if m.logSearchQuery != "" {
			m.recomputeLogSearch()
		}
		// During initial load, don't auto-scroll to avoid flickering.
		// After first chunk, enable follow if it was set.
		wasInitialLoad := m.logInitialLoad
		m.logInitialLoad = false
		m.setLogsContent()
		if wasInitialLoad && m.logFollow {
			m.logsViewport.GotoBottom()
		}
		cmds = append(cmds, listenLogStream(m.logStreamCh))

	case docker.LogStreamEndedMsg:
		if msg.Gen == m.logGen {
			m.logStreamCh = nil
		}

	case docker.ContainerStatsLoadedMsg:
		if msg.Err == nil {
			m.activeStats = msg.Stats
			m.recordContainerSample(msg.ContainerID, msg.Stats)
		}

	case docker.AllContainerStatsLoadedMsg:
		if msg.Err == nil {
			m.allContainerCPU = msg.TotalCPUPercent
			m.allContainerMemUsage = msg.TotalMemoryUsage
			m.allContainerMemLimit = msg.TotalMemoryLimit
			m.allContainerRunning = msg.RunningCount
		}

	case docker.ContainersStatsLoadedMsg:
		if msg.Err == nil {
			m.composeContainerStats = msg.Stats
		}

	case docker.ContainerTopLoadedMsg:
		if msg.Err == nil {
			m.activeProcesses = msg.Processes
			if m.selectedProcIdx >= len(m.activeProcesses) {
				m.selectedProcIdx = len(m.activeProcesses) - 1
			}
			if m.selectedProcIdx < 0 {
				m.selectedProcIdx = 0
			}
		}

	case docker.LocalFilesLoadedMsg:
		if msg.Err == nil {
			m.localPath = msg.Path
			m.localFiles = msg.Files
		} else {
			m.statusNotification = "Cannot list directory: " + msg.Err.Error()
		}

	case docker.VolumeBrowseMsg:
		// The browser stays open on failure and explains why, instead of
		// disappearing without a trace.
		if msg.Err != nil {
			m.volumeBrowseFiles = nil
			m.volumeBrowseNote = msg.Err.Error()
			m.statusNotification = "Volume browse failed: " + msg.Err.Error()
		} else {
			m.volumeBrowseName = msg.VolumeName
			m.volumeBrowseMount = msg.MountPoint
			m.volumeBrowseSub = msg.Sub
			m.volumeBrowsePath = msg.DisplayPath
			m.volumeBrowseFiles = msg.Files
			m.volumeBrowseHelper = msg.ViaHelper
			m.volumeBrowseNote = msg.Note
			if m.volumeBrowseSel >= len(msg.Files) {
				m.volumeBrowseSel = 0
			}
			if msg.ViaHelper {
				m.statusNotification = "Volume " + msg.VolumeName + ": read-only listing via helper container"
			}
		}

	case docker.ContainerFilesLoadedMsg:
		if msg.Err == nil {
			m.containerPath = msg.Path
			m.containerFiles = msg.Files
			if msg.ContainerID != "" {
				m.containerFileCache[containerFileCacheKey(msg.ContainerID, msg.Path)] = msg.Files
			}
		}

	case docker.FileContentLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error reading file: " + msg.Err.Error()
			if m.volumeBrowseReturn {
				m.volumeBrowseReturn = false
				m.activeModal = domain.ModalVolumeBrowse
			}
		} else {
			if m.activeModal == domain.ModalEditFile {
				m.editFileForm.Content = msg.Content
				if m.lastModalInit == domain.ModalEditFile {
					m.modalTextArea.SetValue(msg.Content)
				}
			} else {
				m.viewFileModal = domain.ViewFileModal{
					FilePath: msg.FilePath,
					Content:  msg.Content,
				}
				m.inspectViewport.SetContent(msg.Content)
				m.inspectViewport.GotoTop()
				m.activeModal = domain.ModalViewFile
			}
		}

	case docker.InspectLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Inspect failed: " + msg.Err.Error()
			break
		}
		switch msg.Kind {
		case "compose-config":
			m.composeConfig = msg.Content
			m.composeConfigLoaded = true
		case "compose-logs":
			m.composeLogs = msg.Content
			m.composeLogsLoaded = true
		default:
			m.inspectTitle = msg.Title
			m.inspectContent = msg.Content
			m.inspectViewport.SetContent(msg.Content)
			m.inspectViewport.GotoTop()
			m.activeModal = domain.ModalInspect
		}

	case docker.DockerContextsMsg:
		if msg.Err == nil {
			m.contexts = msg.Contexts
			if m.activeModal != domain.ModalContexts {
				m.activeModal = domain.ModalContexts
			}
		} else {
			m.statusNotification = "Contexts failed: " + msg.Err.Error()
		}

	case docker.ContextSwitchMsg:
		if msg.OK {
			m.statusNotification = "Switched to context " + msg.Name + "; refreshing data..."
			cmds = append(cmds, m.refreshAllData()...)
		} else {
			m.statusNotification = "Context switch failed: " + msg.Err.Error()
		}

	case docker.SwarmViewMsg:
		if msg.Err == nil {
			m.inspectTitle = "Swarm Status"
			m.inspectContent = msg.Content
			m.inspectViewport.SetContent(msg.Content)
			m.inspectViewport.GotoTop()
			m.activeModal = domain.ModalInspect
		} else {
			m.statusNotification = "Swarm inspect failed: " + msg.Err.Error()
		}

	case docker.ActionResultMsg:
		// Multi-step operations (e.g. Disk Cleanup) report one result per step.
		// Keep the progress bar alive until every step has reported back.
		if m.opRunning && m.opTotal > 1 {
			m.opDone++
			if m.opDone < m.opTotal {
				if msg.Err != nil {
					m.statusNotification = "Step failed: " + msg.Err.Error()
					m.opViewport.SetContent(m.opViewport.View() + "\nError: " + msg.Err.Error())
				} else {
					m.statusNotification = msg.Message
					m.opViewport.SetContent(m.opViewport.View() + "\n" + msg.Message)
				}
				return m, tea.Batch(cmds...)
			}
		}
		// Any in-flight file operation has now completed; stop the progress
		// animation regardless of success/failure.
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		if msg.Err != nil {
			m.opViewport.SetContent(m.opViewport.View() + "\nError: " + msg.Err.Error())
			m.statusNotification = "Action failed: " + msg.Err.Error()
		} else {
			m.opViewport.SetContent(m.opViewport.View() + "\n" + msg.Message + "\n\nDone!")
			m.statusNotification = msg.Message
			cmds = append(cmds, m.refreshCurrentSectionCmd())
			// Also refresh system stats and disk usage after cleanup/prune operations
			// since they affect the System section data
			cmds = append(cmds, m.dockerService.FetchSystemStatsCmd())
			cmds = append(cmds, m.dockerService.FetchDiskUsageCmd())
			cmds = append(cmds, m.dockerService.FetchAllContainerStatsCmd())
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

	// ---- Phase 1 message handlers ----
	case docker.ContainerDetailMsg:
		if msg.Err == nil {
			m.containerDetail = msg.Detail
			m.containerDetailID = msg.Detail.ID
		}

	case docker.ImageHistoryMsg:
		if msg.Err != nil {
			m.statusNotification = "History failed: " + msg.Err.Error()
		} else {
			if m.imageHistoryCache == nil {
				m.imageHistoryCache = map[string][]domain.ImageHistoryEntry{}
			}
			m.imageHistoryCache[msg.ImageID] = msg.History
			if msg.Silent {
				m.imageHistory = msg.History
				break
			}
			m.statusNotification = fmt.Sprintf("Loaded %d history rows", len(msg.History))
			m.showInspectText("Image History: "+msg.ImageID, imageHistoryText(msg.History))
		}

	case docker.ImageLayersMsg:
		if msg.Err != nil {
			m.statusNotification = "Layers failed: " + msg.Err.Error()
		} else {
			if m.imageLayersCache == nil {
				m.imageLayersCache = map[string][]domain.ImageLayer{}
			}
			m.imageLayersCache[msg.ImageID] = msg.Layers
			m.statusNotification = fmt.Sprintf("Loaded %d layers", len(msg.Layers))
			m.showInspectText("Image Layers: "+msg.ImageID, imageLayersText(msg.Layers))
		}

	case docker.ContainersUsingImageMsg:
		if msg.Err != nil {
			m.statusNotification = "Containers-using failed: " + msg.Err.Error()
		} else {
			if m.containersUsingCache == nil {
				m.containersUsingCache = map[string][]domain.ContainerItem{}
			}
			m.containersUsingCache[msg.ImageID] = msg.Items
			m.imageContainers = msg.Items
			if msg.Silent {
				break
			}
			m.statusNotification = fmt.Sprintf("%d containers using image", len(msg.Items))
			m.showInspectText("Containers using "+msg.ImageID, containersUsingText(msg.Items))
		}

	case docker.ImageTagMsg:
		if msg.Err != nil {
			m.statusNotification = "Tag failed: " + msg.Err.Error()
		} else {
			m.statusNotification = "Image tagged"
			cmds = append(cmds, m.dockerService.FetchImagesCmd())
		}

	case docker.ImagePushMsg:
		if msg.Err != nil {
			m.statusNotification = "Push failed: " + msg.Err.Error()
		} else {
			m.statusNotification = "Push complete"
		}

	case docker.ImageSearchMsg:
		if msg.Err != nil {
			m.statusNotification = "Search failed: " + msg.Err.Error()
		} else {
			m.statusNotification = fmt.Sprintf("Found %d results", len(msg.Results))
			m.imageSearchResults = msg.Results
			m.imageSearchSel = 0
			// Keep the modal open so a result can be selected and pulled.
			m.activeModal = domain.ModalImageSearch
		}

	case docker.ImageUpdateMsg:
		if msg.Err != nil {
			m.statusNotification = "Update failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Message
			cmds = append(cmds, m.dockerService.FetchImagesCmd())
		}

	case docker.ImageRemoveMsg:
		if msg.Err != nil {
			m.statusNotification = "Image cleanup failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Message
			cmds = append(cmds, m.dockerService.FetchImagesCmd())
		}

	case docker.ImageDetailMsg:
		if msg.Err != nil {
			m.statusNotification = "Image detail failed: " + msg.Err.Error()
		} else {
			if m.imageDetailCache == nil {
				m.imageDetailCache = map[string]domain.ImageDetail{}
			}
			m.imageDetailCache[msg.Detail.ID] = msg.Detail
			if msg.Silent {
				m.imageDetail = msg.Detail
				break
			}
			m.showInspectText("Image: "+orNone(msg.Detail.Tag), imageDetailText(msg.Detail))
		}

	case docker.ImageCompareMsg:
		if msg.Err != nil {
			m.statusNotification = "Compare failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Summary
		}

	case docker.ConnectivityMsg:
		if msg.Err != nil {
			m.statusNotification = "Connectivity failed: " + msg.Err.Error()
		} else {
			m.connectivityResults = msg.Results
			m.connectivityNetwork = msg.Network
			m.connectivitySource = msg.Source
			m.activeModal = domain.ModalConnectivity
		}

	case docker.VolumeBackupMsg:
		if msg.Err != nil {
			m.statusNotification = "Backup failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Output
		}
	case docker.VolumeRestoreMsg:
		if msg.Err != nil {
			m.statusNotification = "Restore failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Output
		}
	case docker.VolumeExportMsg:
		if msg.Err != nil {
			m.statusNotification = "Export failed: " + msg.Err.Error()
		} else {
			m.statusNotification = "Exported to " + msg.FilePath
		}

	case docker.ContainerActionMsg:
		if msg.Err != nil {
			m.statusNotification = fmt.Sprintf("%s failed: %s", msg.Action, msg.Err.Error())
		} else {
			m.statusNotification = msg.Message
		}
		cmds = append(cmds, m.refreshCurrentSectionCmd())

	case docker.DiagnosticReportMsg:
		if msg.Err != nil {
			m.statusNotification = "Report failed: " + msg.Err.Error()
		} else {
			m.diagnosticReport = msg.Report
			m.statusNotification = "Diagnostic report ready — [i] to view, [s] inside to save"
		}

	case docker.ResourceSampleMsg:
		if msg.Err == nil {
			m.recordResourceSample(msg.Sample)
		}

	case docker.FileDiffMsg:
		m.applyFileDiff(msg)

	case EnvFileLoadedMsg:
		m.applyEnvFile(msg)

	case docker.EventsStreamStartedMsg:
		// Arm the listener here (rather than from a separate message) so there is
		// no race between the stream opening and the first read.
		if msg.Gen == m.eventStreamGen {
			m.eventStreamCh = msg.Ch
			cmds = append(cmds, m.dockerService.ReadEventsStreamCmd(msg.Ch, msg.Gen))
		}

	case docker.EventsStreamChunkMsg:
		if msg.Gen == m.eventStreamGen {
			if msg.Err != nil {
				m.statusNotification = "Events error: " + msg.Err.Error()
			} else if !m.eventPaused {
				m.events = append(m.events, msg.Events...)
				if len(m.events) > eventBufferCap {
					m.events = m.events[len(m.events)-eventBufferCap:]
				}
				m.updateCounts()
			}
			if m.eventStreamCh != nil {
				cmds = append(cmds, m.dockerService.ReadEventsStreamCmd(m.eventStreamCh, msg.Gen))
			}
		}

	case docker.EventsStreamEndedMsg:
		if msg.Gen == m.eventStreamGen {
			m.eventStreamCh = nil
		}

	case tea.KeyMsg:
		if m.activeModal != domain.ModalNone {
			cmd := m.handleModalKeys(msg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}

		if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabLogs && m.currentFocus == domain.FocusWorkspace {
			// Goto-line prompt takes over the keyboard entirely.
			if m.logGotoMode {
				switch msg.String() {
				case "enter":
					if n, err := strconv.Atoi(m.logGotoInput); err == nil {
						m.gotoLogLine(n)
						m.logFollow = false
					}
					m.logGotoMode = false
					m.logGotoInput = ""
				case "esc":
					m.logGotoMode = false
					m.logGotoInput = ""
				case "backspace":
					if len(m.logGotoInput) > 0 {
						m.logGotoInput = m.logGotoInput[:len(m.logGotoInput)-1]
					}
				default:
					if len(msg.Runes) == 1 && msg.Runes[0] >= '0' && msg.Runes[0] <= '9' {
						m.logGotoInput += string(msg.Runes[0])
					}
				}
				return m, tea.Batch(cmds...)
			}

			// Search prompt also takes over the keyboard entirely.
			if m.logSearchMode {
				switch msg.String() {
				case "enter":
					m.runLogSearch()
					m.logSearchMode = false
					m.logSearchInput = ""
				case "esc":
					m.logSearchMode = false
					m.logSearchInput = ""
				case "backspace":
					if len(m.logSearchInput) > 0 {
						m.logSearchInput = m.logSearchInput[:len(m.logSearchInput)-1]
					}
				default:
					if len(msg.Runes) == 1 && msg.Runes[0] >= 32 && msg.Runes[0] != 127 {
						m.logSearchInput += string(msg.Runes[0])
					}
				}
				return m, tea.Batch(cmds...)
			}
			// Esc clears an active search; other keys keep the highlight
			// (and the cursor) so next/prev navigation stays usable.
			if m.logSearchQuery != "" && msg.String() == "esc" {
				m.logSearchQuery = ""
				m.logSearchMatches = nil
				m.logSearchIdx = 0
				m.logCursorLine = 0
				return m, nil
			}

			switch msg.String() {
			case "up", "k":
				if m.logCursorLine > 0 {
					m.logCursorLine--
					m.logFollow = false
				}
			case "down", "j":
				if m.logCursorLine < len(m.logView)-1 {
					m.logCursorLine++
					m.logFollow = false
				}
			case "home":
				m.logCursorLine = 0
				m.logFollow = false
				m.logsViewport.GotoTop()
			case "end":
				if len(m.logView) > 0 {
					m.logCursorLine = len(m.logView) - 1
				} else {
					m.logCursorLine = 0
				}
				m.logFollow = false
				m.logsViewport.GotoBottom()
			case "f":
				m.logFollow = !m.logFollow
				if m.logFollow {
					m.logsViewport.GotoBottom()
				}
				return m, tea.Batch(cmds...)
			case "g":
				m.logGotoMode = true
				m.logGotoInput = ""
				return m, tea.Batch(cmds...)
			case "/":
				m.logSearchMode = true
				m.logSearchInput = ""
				return m, tea.Batch(cmds...)
			case "n":
				m.nextLogSearch(1)
				return m, tea.Batch(cmds...)
			case "N":
				m.nextLogSearch(-1)
				return m, tea.Batch(cmds...)

			// --- Phase 1 advanced log controls ---
			case "F":
				// Filter modal: level threshold, regex, tail N, since/until.
				m.logFilterForm = domain.LogFilterForm{
					TailN: m.logFilter.TailN,
					Since: m.logFilter.Since,
					Until: m.logFilter.Until,
					Level: m.logFilter.Level,
					Regex: m.logFilter.Regex,
				}
				m.formActiveField = 0
				m.activeModal = domain.ModalLogFilter
				return m, tea.Batch(cmds...)
			case "p":
				m.logFilter.Paused = !m.logFilter.Paused
				if m.logFilter.Paused {
					m.logFollow = false
					m.statusNotification = "Logs paused (buffer still filling)"
				} else {
					m.statusNotification = "Logs resumed"
					m.setLogsContent()
				}
				return m, tea.Batch(cmds...)
			case "C":
				m.logLines = nil
				m.logCursorLine = 0
				m.logSearchMatches = nil
				m.logSearchIdx = 0
				m.setLogsContent()
				return m, tea.Batch(cmds...)
			case "J":
				m.logFilter.JSONMode = !m.logFilter.JSONMode
				m.setLogsContent()
				return m, tea.Batch(cmds...)
			case "D":
				m.logFilter.DimNonMatch = !m.logFilter.DimNonMatch
				m.setLogsContent()
				return m, tea.Batch(cmds...)
			case "T":
				// Timestamps are a daemon-side option, so the stream restarts.
				m.logFilter.Timestamps = !m.logFilter.Timestamps
				if c := m.restartLogStreamForFilter(); c != nil {
					cmds = append(cmds, c)
				}
				return m, tea.Batch(cmds...)
			case "A":
				m.logAllMode = !m.logAllMode
				m.logLines = nil
				m.logCursorLine = 0
				if m.logAllMode {
					m.statusNotification = "Aggregating logs from all running containers"
				} else {
					m.statusNotification = "Single-container logs"
				}
				if c := m.restartLogStreamForFilter(); c != nil {
					cmds = append(cmds, c)
				}
				return m, tea.Batch(cmds...)
			}

			var vpCmd tea.Cmd
			m.logsViewport, vpCmd = m.logsViewport.Update(msg)
			if vpCmd != nil {
				cmds = append(cmds, vpCmd)
			}
		}

		// The container Diagnostics tab owns the socket-list keys (navigation,
		// filter prompt, search prompt) while it is focused. Keys it does not
		// claim fall through to the global shortcuts below.
		if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabDiagnostics && m.currentFocus != domain.FocusSidebar {
			if cmd, handled := m.handleNetConnKeys(msg); handled {
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
				return m, tea.Batch(cmds...)
			}
		}

		// Wave 2 shortcuts are dispatched before the Phase 1 ones; both only
		// claim (section, tab, key) combinations the switch below leaves
		// unhandled.
		if m.currentFocus != domain.FocusSidebar {
			if cmd, handled := m.handleContainerToolKeys(msg.String()); handled {
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
				return m, tea.Batch(cmds...)
			}
		}

		// Phase 1 shortcuts are dispatched first, but only claim (section, tab,
		// key) combinations that the switch below leaves unhandled.
		if m.currentFocus != domain.FocusSidebar {
			if cmd, handled := m.handleSectionKeys(msg.String()); handled {
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
				return m, tea.Batch(cmds...)
			}
		}

		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit

		case "tab":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneLocal {
					m.currentFocus = domain.FocusFilePaneContainer
				} else {
					m.currentFocus = domain.FocusFilePaneLocal
				}
			} else {
				if m.currentFocus == domain.FocusSidebar {
					m.currentFocus = domain.FocusWorkspace
				} else {
					m.currentFocus = domain.FocusSidebar
				}
			}

		case "1", "2", "3", "4", "5", "6", "7", "8":
			if len(msg.Runes) > 0 {
				idx := int(msg.Runes[0] - '1')
				if idx >= 0 && idx <= 7 {
					m.currentSection = domain.Section(idx)
					m.selectedIdx = 0
					m.systemScroll = 0
					m.currentFocus = domain.FocusWorkspace
					m.clearFileSelections()
					if m.currentSection != domain.SectionContainers {
						m.stopLogStream()
					} else {
						m.syncContainerSelection()
					}
					if m.currentSection != domain.SectionEvents {
						// Mirror the log-stream lifecycle: leaving the section
						// cancels the listener so no goroutine is left behind.
						m.stopEventStream()
					}
					cmds = append(cmds, m.refreshCurrentSectionCmd())
				}
			}

		case "alt+1", "alt+2", "alt+3", "alt+4", "alt+5", "alt+6", "alt+7":
			strKey := msg.String()
			if len(strKey) == 0 {
				break
			}
			tabIdx := int(strKey[len(strKey)-1] - '1')
			if tabIdx < 0 {
				break
			}
			switch m.currentSection {
			case domain.SectionContainers:
				if tabs := domain.ContainerTabs(); tabIdx < len(tabs) {
					m.currentTab = tabs[tabIdx]
					m.clearFileSelections()
					if m.currentTab == domain.TabFiles {
						m.currentFocus = domain.FocusFilePaneLocal
					} else {
						m.currentFocus = domain.FocusWorkspace
					}
					cmds = append(cmds, m.loadContainerTabContentCmd())
				}
			case domain.SectionImages:
				if tabs := domain.ImageTabs(); tabIdx < len(tabs) {
					m.imageTab = tabs[tabIdx]
					cmds = append(cmds, m.loadImageTabContentCmd())
				}
			case domain.SectionVolumes:
				if tabs := domain.VolumeTabs(); tabIdx < len(tabs) {
					m.volumeTab = tabs[tabIdx]
					cmds = append(cmds, m.loadVolumeTabContentCmd())
				}
			case domain.SectionCompose:
				if tabs := domain.ComposeTabs(); tabIdx < len(tabs) {
					m.composeTab = tabs[tabIdx]
					cmds = append(cmds, m.loadComposeTabContentCmd())
				}
			}

		case "o":
			if m.currentSection == domain.SectionContainers && len(m.containers) > 0 {
				m.modalContainerSelect = m.selectedIdx
				m.activeModal = domain.ModalSelectContainer
			}

		case "up", "k":
			if m.currentSection == domain.SectionSystem && m.currentFocus != domain.FocusSidebar {
				// The System workspace is taller than the screen: arrows scroll
				// it, while j/k keep moving the Actions hub selection.
				if msg.String() == "k" {
					m.moveSystemHubSelection(-1)
				} else {
					m.scrollSystem(-1)
				}
			} else if m.currentFocus == domain.FocusSidebar {
				if m.currentSection > domain.SectionContainers {
					m.currentSection--
					m.selectedIdx = 0
					if m.currentSection != domain.SectionEvents {
						m.stopEventStream()
					}
					cmds = append(cmds, m.refreshCurrentSectionCmd())
				}
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				// On the file manager, arrows always navigate the active file
				// pane (container when it is focused, otherwise local), even if
				// the overall focus is the workspace.
				if m.currentFocus == domain.FocusFilePaneContainer {
					if m.selectedContIdx > 0 {
						m.selectedContIdx--
					}
				} else if m.selectedLocalIdx > 0 {
					m.selectedLocalIdx--
				}
			} else if m.currentFocus == domain.FocusFilePaneLocal {
				if m.selectedLocalIdx > 0 {
					m.selectedLocalIdx--
				}
			} else if m.currentFocus == domain.FocusFilePaneContainer {
				if m.selectedContIdx > 0 {
					m.selectedContIdx--
				}
			} else {
				if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabTop {
					if m.selectedProcIdx > 0 {
						m.selectedProcIdx--
					}
				} else if m.selectedIdx > 0 {
					m.selectedIdx--
					m.refreshSelectedContainerID()
					m.syncSectionSelection()
					cmds = append(cmds, m.loadSectionEntityCmd())
				}
			}

		case "down", "j":
			if m.currentSection == domain.SectionSystem && m.currentFocus != domain.FocusSidebar {
				if msg.String() == "j" {
					m.moveSystemHubSelection(1)
				} else {
					m.scrollSystem(1)
				}
			} else if m.currentFocus == domain.FocusSidebar {
				if m.currentSection < domain.SectionEvents {
					m.currentSection++
					m.selectedIdx = 0
					if m.currentSection != domain.SectionEvents {
						m.stopEventStream()
					}
					cmds = append(cmds, m.refreshCurrentSectionCmd())
				}
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneContainer {
					if m.selectedContIdx < len(m.containerFiles)-1 {
						m.selectedContIdx++
					}
				} else if m.selectedLocalIdx < len(m.localFiles)-1 {
					m.selectedLocalIdx++
				}
			} else if m.currentFocus == domain.FocusFilePaneLocal {
				if m.selectedLocalIdx < len(m.localFiles)-1 {
					m.selectedLocalIdx++
				}
			} else if m.currentFocus == domain.FocusFilePaneContainer {
				if m.selectedContIdx < len(m.containerFiles)-1 {
					m.selectedContIdx++
				}
			} else {
				if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabTop {
					if m.selectedProcIdx < len(m.activeProcesses)-1 {
						m.selectedProcIdx++
					}
				} else {
					maxLen := m.getCurrentSectionListLength()
					if m.selectedIdx < maxLen-1 {
						m.selectedIdx++
						m.refreshSelectedContainerID()
						m.syncSectionSelection()
						cmds = append(cmds, m.loadSectionEntityCmd())
					}
				}
			}

		case "shift+up", "shift+k":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneContainer {
					if m.containerSelAnchor < 0 {
						m.containerSelAnchor = m.selectedContIdx
					}
					if m.selectedContIdx > 0 {
						m.selectedContIdx--
					}
					setRange(&m.containerSelection, m.containerSelAnchor, m.selectedContIdx, len(m.containerFiles))
				} else {
					if m.localSelAnchor < 0 {
						m.localSelAnchor = m.selectedLocalIdx
					}
					if m.selectedLocalIdx > 0 {
						m.selectedLocalIdx--
					}
					setRange(&m.localSelection, m.localSelAnchor, m.selectedLocalIdx, len(m.localFiles))
				}
			}

		case "shift+down", "shift+j":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneContainer {
					if m.containerSelAnchor < 0 {
						m.containerSelAnchor = m.selectedContIdx
					}
					if m.selectedContIdx < len(m.containerFiles)-1 {
						m.selectedContIdx++
					}
					setRange(&m.containerSelection, m.containerSelAnchor, m.selectedContIdx, len(m.containerFiles))
				} else {
					if m.localSelAnchor < 0 {
						m.localSelAnchor = m.selectedLocalIdx
					}
					if m.selectedLocalIdx < len(m.localFiles)-1 {
						m.selectedLocalIdx++
					}
					setRange(&m.localSelection, m.localSelAnchor, m.selectedLocalIdx, len(m.localFiles))
				}
			}

		case "home", "end", "pgup", "pgdown":
			if m.currentSection == domain.SectionSystem && m.currentFocus != domain.FocusSidebar {
				switch msg.String() {
				case "home":
					m.scrollSystemTo(0)
				case "end":
					m.scrollSystemTo(m.systemLineCount)
				case "pgup":
					m.scrollSystem(-m.systemScrollRows())
				case "pgdown":
					m.scrollSystem(m.systemScrollRows())
				}
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				page := m.termHeight / 3
				if page < 5 {
					page = 5
				}
				move := func(cur, n int) int {
					switch msg.String() {
					case "home":
						return 0
					case "end":
						if n > 0 {
							return n - 1
						}
						return cur
					case "pgup":
						cur -= page
						if cur < 0 {
							cur = 0
						}
						return cur
					case "pgdown":
						cur += page
						if cur > n-1 {
							cur = n - 1
						}
						return cur
					}
					return cur
				}
				if m.currentFocus == domain.FocusFilePaneContainer {
					m.selectedContIdx = move(m.selectedContIdx, len(m.containerFiles))
				} else {
					m.selectedLocalIdx = move(m.selectedLocalIdx, len(m.localFiles))
				}
			}

		case " ":
			// Toggle multi-selection of the item under the active file pane.
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx {
					idx := m.selectedContIdx
					if m.containerSelection == nil {
						m.containerSelection = map[int]bool{}
					}
					m.containerSelection[idx] = !m.containerSelection[idx]
				} else if len(m.localFiles) > m.selectedLocalIdx {
					idx := m.selectedLocalIdx
					if m.localSelection == nil {
						m.localSelection = map[int]bool{}
					}
					m.localSelection[idx] = !m.localSelection[idx]
				}
			}

		case "enter":
			if m.currentSection == domain.SectionSystem && len(m.systemActions) > m.selectedIdx {
				cmd := m.launchSystemAction(m.selectedIdx)
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					if f.IsDir {
						m.localPath = filepath.Join(m.localPath, f.Name)
						m.selectedLocalIdx = 0
						m.clearFileSelections()
						cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
					}
				} else if m.currentFocus == domain.FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx {
					f := m.containerFiles[m.selectedContIdx]
					if f.IsDir {
						if f.Name == ".." {
							m.containerPath = filepath.Dir(m.containerPath)
						} else {
							m.containerPath = filepath.Join(m.containerPath, f.Name)
						}
						m.selectedContIdx = 0
						m.containerSelection = nil
						if len(m.containers) > m.selectedIdx {
							c := m.containers[m.selectedIdx]
							cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
						}
					}
				}
			} else if m.currentSection == domain.SectionImages && len(m.images) > m.selectedIdx {
				img := m.images[m.selectedIdx]
				m.statusNotification = "Scanning " + img.Tag + " for vulnerabilities..."
				cmds = append(cmds, m.dockerService.RunVulnScanCmd(img.Tag))
			} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.dockerService.ComposeInspectCmd(st.Name, st.ConfigPath))
			}

		case "V":
			if m.currentSection == domain.SectionImages && len(m.images) > m.selectedIdx {
				img := m.images[m.selectedIdx]
				m.runForm = domain.RunContainerForm{ImageName: img.Tag, ContainerName: "", PortBindings: "8080:80"}
				m.formActiveField = 0
				m.activeModal = domain.ModalRunContainer
			}

		case "a":
			if m.currentSection == domain.SectionImages && len(m.images) > m.selectedIdx {
				m.dockerfilePath = ""
				m.formActiveField = 0
				m.activeModal = domain.ModalDockerfile
			} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				if st.ConfigPath == "" {
					m.statusNotification = "No compose file path known for this stack"
				} else {
					data, err := os.ReadFile(normalizeUserPath(st.ConfigPath))
					if err != nil {
						m.activeModal = domain.ModalInspect
						m.inspectTitle = "Compose Analysis: " + st.Name
						m.inspectContent = "Could not read compose file: " + err.Error()
					} else {
						m.activeModal = domain.ModalInspect
						m.inspectTitle = "Compose Analysis: " + st.Name
						m.inspectContent = docker.FormatComposeReport(string(data))
					}
				}
			}

		case "A":
			if m.currentSection == domain.SectionSystem {
				m.alertFields = [4]string{
					fmt.Sprintf("%.0f", m.thresholds.DiskUsagePct),
					fmt.Sprintf("%.0f", m.thresholds.MemUsagePct),
					fmt.Sprintf("%.0f", m.thresholds.DockerStoragePct),
					fmt.Sprintf("%.0f", float64(m.thresholds.BuildCacheBytes)/(1024*1024*1024)),
				}
				m.formActiveField = 0
				m.activeModal = domain.ModalAlerts
			}

		case "C":
			if m.currentSection == domain.SectionSystem {
				m.contextSel = 0
				m.activeModal = domain.ModalContexts
				cmds = append(cmds, m.dockerService.ListDockerContextsCmd())
			}

		case "P":
			if m.currentSection == domain.SectionSystem {
				if len(m.cleanupPolicies) == 0 {
					m.cleanupPolicies = domain.DefaultCleanupPolicies()
				}
				m.cleanupPolicySel = 0
				m.activeModal = domain.ModalCleanupPolicy
			}

		case "w":
			if m.currentSection == domain.SectionDiagnostics {
				m.statusNotification = "Loading swarm status..."
				cmds = append(cmds, m.dockerService.SwarmInspectCmd())
			}

		case "u":
			if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Starting compose stack '%s'", st.Name)))
				cmds = append(cmds, m.dockerService.ComposeUpCmd(st.Name, st.ConfigPath))
			}

		case "v":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					if !f.IsDir {
						if !isTextFile(f.Name) {
							m.statusNotification = "Viewing not supported for binary file: " + f.Name
						} else {
							cmds = append(cmds, m.dockerService.ReadFileContentCmd(filepath.Join(m.localPath, f.Name), false, ""))
						}
					}
				} else if m.currentFocus == domain.FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
					f := m.containerFiles[m.selectedContIdx]
					if !f.IsDir {
						if !isTextFile(f.Name) {
							m.statusNotification = "Viewing not supported for binary file: " + f.Name
						} else {
							c := m.containers[m.selectedIdx]
							cmds = append(cmds, m.dockerService.ReadFileContentCmd(filepath.Join(m.containerPath, f.Name), true, c.ID))
						}
					}
				}
			}

		case "m":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					m.moveFileForm = domain.MoveFileForm{
						OldPath:     filepath.Join(m.localPath, f.Name),
						NewName:     f.Name,
						IsContainer: false,
					}
					m.activeModal = domain.ModalMoveFile
				} else if m.currentFocus == domain.FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
					f := m.containerFiles[m.selectedContIdx]
					m.moveFileForm = domain.MoveFileForm{
						OldPath:     filepath.Join(m.containerPath, f.Name),
						NewName:     f.Name,
						IsContainer: true,
					}
					m.activeModal = domain.ModalMoveFile
				}
			}

		case "x":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles && len(m.containers) > m.selectedIdx {
				if m.currentFocus == domain.FocusFilePaneContainer && (len(m.containerSelection) > 0 || len(m.containerFiles) > m.selectedContIdx) {
					idxs := selectedOrCurrent(m.containerSelection, m.selectedContIdx, len(m.containerFiles))
					var paths []string
					var display []string
					for _, idx := range idxs {
						if idx >= 0 && idx < len(m.containerFiles) {
							paths = append(paths, m.containers[m.selectedIdx].ID+":"+filepath.Join(m.containerPath, m.containerFiles[idx].Name))
							display = append(display, m.containerFiles[idx].Name)
						}
					}
					if len(paths) > 0 {
						m.pendingDeletes = paths
						m.pendingDeleteCont = true
						m.confirmData = domain.ConfirmModalData{
							Title:       "Confirm Delete Container Path",
							Message:     fmt.Sprintf("Delete %d item(s): %s?", len(paths), strings.Join(display, ", ")),
							Action:      domain.ActionDeleteSelection,
							TargetName:  strings.Join(display, ", "),
							IsDangerous: true,
						}
						m.activeModal = domain.ModalConfirm
					}
				} else if len(m.localSelection) > 0 || len(m.localFiles) > m.selectedLocalIdx {
					idxs := selectedOrCurrent(m.localSelection, m.selectedLocalIdx, len(m.localFiles))
					var paths []string
					var display []string
					for _, idx := range idxs {
						if idx >= 0 && idx < len(m.localFiles) {
							paths = append(paths, filepath.Join(m.localPath, m.localFiles[idx].Name))
							display = append(display, m.localFiles[idx].Name)
						}
					}
					if len(paths) > 0 {
						m.pendingDeletes = paths
						m.pendingDeleteCont = false
						m.confirmData = domain.ConfirmModalData{
							Title:       "Confirm Delete Local Path",
							Message:     fmt.Sprintf("Delete %d item(s): %s?", len(paths), strings.Join(display, ", ")),
							Action:      domain.ActionDeleteSelection,
							TargetName:  strings.Join(display, ", "),
							IsDangerous: true,
						}
						m.activeModal = domain.ModalConfirm
					}
				}
				m.clearFileSelections()
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabTop && len(m.activeProcesses) > m.selectedProcIdx {
				proc := m.activeProcesses[m.selectedProcIdx]
				m.confirmData = domain.ConfirmModalData{
					Title:       "Kill Process",
					Message:     fmt.Sprintf("Are you sure you want to kill process PID %s (%s)?", proc.PID, proc.Command),
					Action:      domain.ActionKillProcess,
					TargetID:    proc.PID,
					TargetName:  proc.Command,
					IsDangerous: true,
				}
				m.activeModal = domain.ModalConfirm
			}

		case "ctrl+r":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				cmds = append(cmds, m.loadContainerTabContent(true))
			}

		case "e":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					if !f.IsDir {
						if !isTextFile(f.Name) {
							m.statusNotification = "Editing not supported for binary file: " + f.Name
						} else {
							m.editFileForm = domain.EditFileForm{
								FilePath:    filepath.Join(m.localPath, f.Name),
								IsContainer: false,
							}
							m.activeModal = domain.ModalEditFile
							cmds = append(cmds, m.dockerService.ReadFileContentCmd(m.editFileForm.FilePath, false, ""))
						}
					}
				} else if m.currentFocus == domain.FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
					f := m.containerFiles[m.selectedContIdx]
					if !f.IsDir {
						if !isTextFile(f.Name) {
							m.statusNotification = "Viewing/editing not supported for binary file: " + f.Name
						} else {
							c := m.containers[m.selectedIdx]
							m.editFileForm = domain.EditFileForm{
								FilePath:    filepath.Join(m.containerPath, f.Name),
								IsContainer: true,
							}
							m.activeModal = domain.ModalEditFile
							cmds = append(cmds, m.dockerService.ReadFileContentCmd(m.editFileForm.FilePath, true, c.ID))
						}
					}
				}
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabEnv && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.editEnvForm = domain.EditEnvForm{
					ContainerID: c.ID,
					EnvContent:  strings.Join(c.Env, "\n"),
					CursorPos:   0,
				}
				m.activeModal = domain.ModalEditEnv
			} else if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.dockerService.ExecContainerTTYCmd(c.ID))
			}

		case "l":
			if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.limitsForm = domain.LimitsForm{
					ContainerID:   c.ID,
					ContainerName: c.Name,
					CPUInput:      "1.0",
					MemoryInput:   "512MB",
					PIDsInput:     "",
					RestartPolicy: "",
				}
				m.formActiveField = 0
				m.activeModal = domain.ModalLimits
			} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.dockerService.ComposeLogsCmd(st.Name, st.ConfigPath))
			}

		case "d":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabLogs && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.saveLogForm = domain.SaveLogForm{
					ContainerID: c.ID,
					Directory:   userHomeDir(),
					FileName:    fmt.Sprintf("%s.log", c.Name),
				}
				m.formActiveField = 0
				m.activeModal = domain.ModalSaveLog
			} else if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.confirmData = domain.ConfirmModalData{
					Title:       "Confirm Container Removal",
					Message:     "Are you sure you want to forcibly remove this container?",
					Action:      domain.ActionRemoveContainer,
					TargetID:    c.ID,
					TargetName:  c.Name,
					IsDangerous: true,
				}
				m.activeModal = domain.ModalConfirm
			} else if m.currentSection == domain.SectionImages && len(m.images) > m.selectedIdx {
				img := m.images[m.selectedIdx]
				m.confirmData = domain.ConfirmModalData{
					Title:       "Confirm Image Removal",
					Message:     "Are you sure you want to forcibly remove this image?",
					Action:      domain.ActionRemoveImage,
					TargetID:    img.ID,
					TargetName:  img.Tag,
					IsDangerous: true,
				}
				m.activeModal = domain.ModalConfirm
			} else if m.currentSection == domain.SectionVolumes && len(m.volumes) > m.selectedIdx {
				vol := m.volumes[m.selectedIdx]
				m.confirmData = domain.ConfirmModalData{
					Title:       "Confirm Volume Removal",
					Message:     "Are you sure you want to forcibly remove this volume?",
					Action:      domain.ActionRemoveVolume,
					TargetID:    vol.Name,
					TargetName:  vol.Name,
					IsDangerous: true,
				}
				m.activeModal = domain.ModalConfirm
			} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Stopping compose stack '%s'", st.Name)))
				cmds = append(cmds, m.dockerService.ComposeDownCmd(st.Name, st.ConfigPath))
			}

		case "s":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabEnv && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.saveLogForm = domain.SaveLogForm{
					ContainerID: c.ID,
					Directory:   userHomeDir(),
					FileName:    fmt.Sprintf("%s.env", c.Name),
					Kind:        saveKindEnv,
				}
				m.formActiveField = 0
				m.activeModal = domain.ModalSaveLog
			} else if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Starting container '%s'", c.Name)))
				cmds = append(cmds, m.dockerService.StartContainerCmd(c.ID))
			} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				m.scaleComposeForm = domain.ScaleComposeForm{
					StackName:   st.Name,
					ServiceName: "app",
					Replicas:    "3",
				}
				m.formActiveField = 0
				m.activeModal = domain.ModalScaleCompose
			} else if m.currentSection == domain.SectionImages && len(m.images) > m.selectedIdx {
				img := m.images[m.selectedIdx]
				safe := strings.NewReplacer("/", "_", ":", "_", " ", "_").Replace(img.Tag)
				fileName := normalizeUserPath(filepath.Join(".", safe+".tar"))
				cmds = append(cmds, m.startOp(fmt.Sprintf("Saving image '%s' to %s", img.Tag, fileName)))
				cmds = append(cmds, m.dockerService.SaveImageCmd(img.ID, fileName))
			}

		case "t":
			if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Stopping container '%s'", c.Name)))
				cmds = append(cmds, m.dockerService.StopContainerCmd(c.ID))
			}

		case "R":
			if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Restarting container '%s'", c.Name)))
				cmds = append(cmds, m.dockerService.RestartContainerCmd(c.ID))
			} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Restarting compose stack '%s'", st.Name)))
				cmds = append(cmds, m.dockerService.ComposeRestartCmd(st.Name, st.ConfigPath))
			}

		case "p":
			if m.currentSection == domain.SectionImages {
				m.pullImageForm = domain.PullImageForm{ImageName: "alpine:latest"}
				m.formActiveField = 0
				m.activeModal = domain.ModalPullImage
			} else if m.currentSection == domain.SectionSystem {
				m.confirmData = domain.ConfirmModalData{
					Title:       "Prune Docker",
					Message:     "Removes stopped containers, unused networks, and images not used for 24+ hours. Your volumes (data) are kept.",
					Action:      domain.ActionPruneSystem,
					TargetID:    "system",
					TargetName:  "Docker resources",
					IsDangerous: false,
					Risk:        domain.RiskSafe,
					ShowRisk:    true,
					WhatFrees:   "Stopped containers, unused networks, and images unused for 24+ hours.",
					WhatKeeps:   "Volumes (your data), running containers, and images still in use.",
				}
				m.activeModal = domain.ModalConfirm
			}

		case "b":
			if m.currentSection == domain.SectionSystem {
				m.confirmData = domain.ConfirmModalData{
					Title:       "Clean Build Cache",
					Message:     "Removes build artifacts while keeping the source cache so rebuilds stay fast.",
					Action:      domain.ActionPruneBuildxSourceCache,
					TargetID:    "buildx-source",
					TargetName:  "Build cache",
					IsDangerous: false,
					Risk:        domain.RiskSafe,
					ShowRisk:    true,
					WhatFrees:   "Build artifacts (exec cache).",
					WhatKeeps:   "Source cache (git, local context) — rebuilds stay fast.",
				}
				m.activeModal = domain.ModalConfirm
			}

		case "B":
			if m.currentSection == domain.SectionSystem {
				m.confirmData = domain.ConfirmModalData{
					Title:       "Clean ALL Build Cache",
					Message:     "Removes ALL build cache, including the source cache. Sources may need to be re-downloaded afterwards.",
					Action:      domain.ActionPruneBuildxAll,
					TargetID:    "buildx-all",
					TargetName:  "All build cache",
					IsDangerous: true,
					Risk:        domain.RiskAggressive,
					ShowRisk:    true,
					WhatFrees:   "ALL build cache, including the source cache.",
					WhatKeeps:   "Nothing — git/local sources may need re-downloading.",
				}
				m.activeModal = domain.ModalConfirm
			}

		case "i":
			cmd := m.triggerInspectForSelected()
			if cmd != nil {
				cmds = append(cmds, cmd)
			}

		case "r":
			// Reverse the sort direction of the current list (or toggle via a
			// column header click with the mouse — see hitTest).
			if m.currentSection == domain.SectionDiagnostics {
				// Diagnostics has no sortable list; [r] generates the report.
				cmds = append(cmds, m.startOp("Generating diagnostic report"))
				cmds = append(cmds, m.generateDiagnosticReportCmd())
			} else if m.sortStateFor(m.currentSection) != nil {
				m.toggleSortDir(m.currentSection)
				m.clampSelection(m.getCurrentSectionListLength())
			}

		case "c":
			// On the file manager the same key copies the selected item(s) in the
			// active direction (container→local when the container pane is
			// focused, local→container otherwise). A non-empty multi-selection
			// set is copied in full; otherwise only the current item is copied.
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				if m.currentFocus == domain.FocusFilePaneContainer {
					idxs := selectedOrCurrent(m.containerSelection, m.selectedContIdx, len(m.containerFiles))
					any := false
					// Check first file for local overwrite conflict
					for _, idx := range idxs {
						if idx < 0 || idx >= len(m.containerFiles) {
							continue
						}
						f := m.containerFiles[idx]
						if f.IsDir {
							continue // container→local dir copy is unsupported
						}
						cPath := filepath.Join(m.containerPath, f.Name)
						localDst := filepath.Join(m.localPath, f.Name)
						// Check if local file exists
						if _, err := os.Stat(localDst); err == nil {
							// File exists, show overwrite confirmation
							m.confirmData = domain.ConfirmModalData{
								Title:       "File Exists",
								Message:     fmt.Sprintf("File '%s' already exists in local directory. Overwrite?", f.Name),
								Action:      domain.ActionOverwriteFile,
								TargetName:  f.Name,
								IsDangerous: true,
								SrcPath:     cPath,
								DstPath:     localDst,
								IsContainer: true,
								ContainerID: c.ID,
								IsMove:      false,
							}
							m.activeModal = domain.ModalConfirm
							return m, tea.Batch(cmds...)
						}
						cmds = append(cmds, m.dockerService.DownloadFromContainerCmd(c.ID, cPath, m.localPath))
						any = true
						break // Only copy first file for now, rest will follow after confirmation
					}
					if any && m.activeModal == domain.ModalNone {
						cmds = append(cmds, m.startOp("Copying selected → local"))
					}
				} else {
					idxs := selectedOrCurrent(m.localSelection, m.selectedLocalIdx, len(m.localFiles))
					any := false
					for _, idx := range idxs {
						if idx < 0 || idx >= len(m.localFiles) {
							continue
						}
						f := m.localFiles[idx]
						if f.IsDir {
							continue // local→container dir copy is unsupported
						}
						localSrc := filepath.Join(m.localPath, f.Name)
						// Note: Container file existence check requires async docker exec,
						// so we skip it for now and let Docker overwrite.
						cmds = append(cmds, m.dockerService.UploadToContainerCmd(c.ID, localSrc, m.containerPath))
						any = true
						break // Only copy first file for now
					}
					if any && m.activeModal == domain.ModalNone {
						cmds = append(cmds, m.startOp("Copying selected → container"))
					}
				}
				m.clearFileSelections()
				break
			}
			m.formActiveField = 0
			if m.currentSection == domain.SectionContainers {
				m.activeModal = domain.ModalRunContainer
			} else if m.currentSection == domain.SectionNetworks {
				m.activeModal = domain.ModalCreateNetwork
			} else if m.currentSection == domain.SectionVolumes {
				m.activeModal = domain.ModalCreateVolume
			} else if m.currentSection == domain.SectionSystem {
				m.cleanupForm = domain.CleanupForm{
					ReservedSpace:      "5g",
					BuildCacheMaxAge:   "168h",
					Until:              "24h",
					RunBuildxReserve:   true,
					RunBuildxUntil:     true,
					RunSystemPrune:     true,
					RunContainersPrune: true,
					RunComposeDown:     false,
				}
				m.activeModal = domain.ModalCleanup
			}
		}
	}

	return m, tea.Batch(cmds...)
}
