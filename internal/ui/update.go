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
		// Degraded (no daemon at startup): every docker-backed command is
		// unreachable, but the user must still be able to quit — swallowing
		// KeyMsg here would freeze the app with no way out.
		if k, ok := msg.(tea.KeyMsg); ok {
			switch k.String() {
			case "q", "ctrl+c", "esc":
				return m, tea.Quit
			case "ctrl+k":
				// The palette is pure UI, so it still works without a daemon.
				m.togglePalette()
				return m, nil
			case "?":
				m.openHelp()
				return m, nil
			}
		}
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
			case domain.SectionImages, domain.SectionNetworks:
				// Image listing (manifest sizes) and network listing are
				// moderately heavy API calls, so they ride the slower 10s
				// ListTickMsg like containers/volumes/compose instead of the
				// 3s stats heartbeat.
			default:
				cmds = append(cmds, m.refreshCurrentSectionCmd())
			}
		}
		// Debounced resource-alert evaluation (3.4): recompute at most every
		// 10s so the banner does not churn on every 3s tick.
		if time.Since(m.lastAlertEval) >= 10*time.Second {
			m.lastAlertEval = time.Now()
			m.activeAlerts = m.evaluateAlerts()
			m.alertsGen++
			m.markDirty()
		}

		cmds = append(cmds, m.tickEvery())

	case AllStatsTickMsg:
		// The 5s aggregate stats sweep honours the same guard as the 3s
		// heartbeat: no daemon work while a modal is open, and it is only
		// meaningful on sections that display aggregate usage.
		if m.dockerService != nil && m.activeModal == domain.ModalNone {
			switch m.currentSection {
			case domain.SectionContainers, domain.SectionSystem, domain.SectionDiagnostics:
				cmds = append(cmds, m.dockerService.FetchAllContainerStatsCmd())
			}
		}

	case ScheduledCleanupTickMsg:
		// Run any policies explicitly marked Scheduled. This only deletes data
		// for policies the user enabled via the cleanup-policy modal, never
		// silently.
		for _, p := range m.cleanupPolicies {
			if p.Scheduled {
				cmds = append(cmds, m.runCleanupPolicyCmd(p.ID)...)
			}
		}

	case DiskRefreshTickMsg:
		// One-shot follow-up after prune/cleanup: re-read disk + host stats so
		// Storage analyzer and System overview pick up freed space. Also pull
		// container stats here (deferred from ActionResultMsg) so a heavy
		// system prune is not immediately followed by another daemon flood.
		// The forced disk fetch drops the CLI df cache so the freed space is
		// not masked by the TTL.
		if m.dockerService != nil {
			cmds = append(cmds, m.dockerService.FetchDiskUsageCmdForce())
			cmds = append(cmds, m.dockerService.FetchSystemStatsCmd())
			cmds = append(cmds, m.dockerService.FetchAllContainerStatsCmd())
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
				// Keep Alerts / Storage / Observations in sync after ops on
				// other tabs: disk breakdown, host stats, volumes (orphans),
				// and container list (stopped counts).
				cmds = append(cmds, m.dockerService.FetchDiskUsageCmd())
				cmds = append(cmds, m.dockerService.FetchSystemStatsCmd())
				cmds = append(cmds, m.dockerService.FetchVolumesCmd())
				cmds = append(cmds, m.dockerService.FetchContainersCmd())
				cmds = append(cmds, m.dockerService.FetchAllContainerStatsCmd())
			case domain.SectionImages:
				cmds = append(cmds, m.dockerService.FetchImagesCmd())
			case domain.SectionNetworks:
				cmds = append(cmds, m.dockerService.FetchNetworksCmd())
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
			// Force footer rebuild so the new spinner frame is painted.
			m.footerCache = ""
			cmds = append(cmds, cmd)
		}

	case toastTickMsg:
		// Drop expired toasts. Re-schedule the next prune tick whenever any
		// toast remains so the queue keeps draining after the TTL elapses.
		m.pruneExpiredToasts(time.Time(msg))
		if len(m.queue) > 0 {
			cmds = append(cmds, m.everyToastTick())
		}

	case docker.ContainerEnvLoadedMsg,
		docker.ContainersLoadedMsg,
		docker.ContainerStatsLoadedMsg,
		docker.AllContainerStatsLoadedMsg,
		docker.ContainersStatsLoadedMsg,
		docker.ContainerTopLoadedMsg,
		docker.ContainerDetailMsg,
		docker.ContainerActionMsg:
		cmds = append(cmds, m.handleContainerMessages(msg)...)
	case docker.SystemStatsMsg,
		docker.DiskUsageMsg,
		docker.ImagesLoadedMsg,
		docker.NetworksLoadedMsg,
		docker.VolumesLoadedMsg,
		docker.ComposeStacksLoadedMsg,
		docker.InspectLoadedMsg,
		docker.DockerContextsMsg,
		docker.ContextSwitchMsg,
		docker.SwarmViewMsg,
		docker.ActionResultMsg,
		docker.ConnectivityMsg,
		docker.DiagnosticReportMsg,
		docker.ResourceSampleMsg,
		docker.FileDiffMsg,
		EnvFileLoadedMsg:
		if stop, c := m.handleCoreMessages(msg); stop {
			return m, tea.Batch(append(cmds, c...)...)
		} else if len(c) > 0 {
			cmds = append(cmds, c...)
		}
	case docker.ContainerLogsLoadedMsg,
		docker.AllContainerLogsMsg,
		docker.LogStreamStartedMsg,
		docker.LogChunkMsg,
		docker.LogStreamEndedMsg,
		logRenderTickMsg:
		if stop, c := m.handleLogMessages(msg); stop {
			return m, tea.Batch(append(cmds, c...)...)
		} else if len(c) > 0 {
			cmds = append(cmds, c...)
		}
	case docker.LocalFilesLoadedMsg,
		docker.VolumeBrowseMsg,
		docker.ContainerFilesLoadedMsg,
		docker.FileContentLoadedMsg:
		cmds = append(cmds, m.handleFileBrowserMessages(msg)...)
	case docker.ImageHistoryMsg,
		docker.ImageLayersMsg,
		docker.ContainersUsingImageMsg,
		docker.ImageTagMsg,
		docker.ImagePushMsg,
		docker.ImageSearchMsg,
		docker.ImageUpdateMsg,
		docker.ImageRemoveMsg,
		docker.ImageDetailMsg,
		docker.ImageCompareMsg:
		cmds = append(cmds, m.handleImageMessages(msg)...)
	case docker.VolumeBackupMsg,
		docker.VolumeRestoreMsg,
		docker.VolumeExportMsg:
		cmds = append(cmds, m.handleVolumeTransferMessages(msg)...)
	case docker.EventsStreamStartedMsg,
		docker.EventsStreamChunkMsg,
		docker.EventsStreamEndedMsg:
		cmds = append(cmds, m.handleEventsMessages(msg)...)

	case tea.KeyMsg:
		// User keybinds (prefs.json "keybinds"): a rebound physical key is
		// translated to its canonical built-in so the whole dispatch below
		// sees the standard binding. Text-capture contexts (modals, palette,
		// search prompts) opt out so typing is never remapped.
		if canon, ok := m.remapKeyMsg(msg); ok {
			msg = canon
		}
		if m.activeModal != domain.ModalNone {
			cmd := m.handleModalKeys(msg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}

		// Command palette (Ctrl+K). While open, every key belongs to the
		// palette. It never opens over a modal, so it cannot trap the modal's
		// keyboard.
		if m.palette.open {
			return m.handlePaletteKey(msg)
		}
		if msg.String() == "ctrl+k" {
			if m.activeModal == domain.ModalNone {
				m.togglePalette()
			}
			return m, nil
		}
		if msg.String() == "?" {
			// Context-sensitive cheatsheet for the current section/tab.
			if m.activeModal == domain.ModalNone {
				m.openHelp()
			}
			return m, nil
		}

		// In-section quick-find ('/'): while active and focus is on the
		// workspace, capture typing into the filter query. List sections only
		// (TabDetails / Networks / Compose), so it never fights the log search
		// or diagnostics search which own '/' on their own tabs.
		if m.currentFocus == domain.FocusWorkspace && m.listFilterActiveNow() {
			switch msg.String() {
			case "esc":
				m.clearListFilter()
				return m, nil
			case "enter", "tab":
				// Keep the query; just stop capturing so other keys work.
				if _, a := m.listFilterState(); a != nil {
					*a = false
				}
				return m, nil
			case "backspace":
				m.backspaceListFilterQuery()
				return m, nil
			case "ctrl+u":
				m.clearListFilterQuery()
				return m, nil
			}
			// A bracketed paste arrives as one KeyMsg with the whole clipboard;
			// accept every printable rune instead of only single-rune keys.
			for _, r := range msg.Runes {
				if r >= 32 && r != 127 {
					m.appendListFilterQuery(string(r))
				}
			}
			if len(msg.Runes) > 0 {
				return m, nil
			}
		}

		// The Volumes Files tab owns the keyboard for file navigation:
		// moving the cursor is local, only descending hits the daemon.
		if m.volumeFilesActive() && m.currentFocus != domain.FocusSidebar {
			switch msg.String() {
			case "up", "k", "down", "j", "pgup", "pgdown", "home", "end",
				"enter", "backspace", "left", "right", "v", "e", "c", "d", "ctrl+r":
				if cmd := m.handleVolumeFilesKeys(msg.String()); cmd != nil {
					cmds = append(cmds, cmd)
				}
				return m, tea.Batch(cmds...)
			}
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
					for _, r := range msg.Runes {
						if r >= '0' && r <= '9' {
							m.logGotoInput += string(r)
						}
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
					for _, r := range msg.Runes {
						if r >= 32 && r != 127 {
							m.logSearchInput += string(r)
						}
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
					m.markDirty()
				}
			case "down", "j":
				if m.logCursorLine < len(m.logView)-1 {
					m.logCursorLine++
					m.logFollow = false
					m.markDirty()
				}
			case "home":
				m.logCursorLine = 0
				m.logFollow = false
				m.logsViewport.GotoTop()
				m.markDirty()
			case "end", "G":
				// G is the vim alias of End: cursor to the last log line and
				// jump the viewport to the bottom without re-enabling follow.
				if len(m.logView) > 0 {
					m.logCursorLine = len(m.logView) - 1
				} else {
					m.logCursorLine = 0
				}
				m.logFollow = false
				m.logsViewport.GotoBottom()
				m.markDirty()
			case "f":
				m.logFollow = !m.logFollow
				if m.logFollow {
					m.logsViewport.GotoBottom()
				}
				m.markDirty()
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
				m.markDirty()
				return m, tea.Batch(cmds...)
			case "N":
				m.nextLogSearch(-1)
				m.markDirty()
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
				m.markDirty()
				return m, tea.Batch(cmds...)
			case "C":
				m.logLines = nil
				m.logCursorLine = 0
				m.logSearchMatches = nil
				m.logSearchIdx = 0
				m.setLogsContent()
				m.markDirty()
				return m, tea.Batch(cmds...)
			case "J":
				m.logFilter.JSONMode = !m.logFilter.JSONMode
				m.setLogsContent()
				m.markDirty()
				return m, tea.Batch(cmds...)
			case "D":
				m.logFilter.DimNonMatch = !m.logFilter.DimNonMatch
				m.setLogsContent()
				m.markDirty()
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

			// The Logs tab owns the navigation keys: after the cursor moved and
			// the viewport scrolled, they must not fall through to the global
			// switch below, where the same keys move the container list and
			// switch the active container. Keys the tab does not own (d/e/s/t/R
			// and friends) still fall through to the global shortcuts.
			switch msg.String() {
			case "up", "k", "down", "j", "home", "end", "pgup", "pgdown", "ctrl+u", "ctrl+d", "G":
				return m, tea.Batch(cmds...)
			}
		}

		// Compose Logs tab key handling (mirrors container logs)
		if m.currentSection == domain.SectionCompose && m.composeTab == domain.ComposeTabLogs && m.currentFocus == domain.FocusWorkspace {
			if cmd, handled := m.handleComposeLogKeys(msg); handled {
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
				return m, tea.Batch(cmds...)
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

		// Section shortcuts (Diagnostics hub keys, image/volume actions, …).
		// Diagnostics must respond even when focus is still on the sidebar —
		// otherwise [p]/[b]/… look broken until the user presses Tab.
		if m.currentFocus != domain.FocusSidebar || m.currentSection == domain.SectionDiagnostics {
			if cmd, handled := m.handleSectionKeys(msg.String()); handled {
				if m.currentFocus == domain.FocusSidebar {
					m.currentFocus = domain.FocusWorkspace
				}
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
				return m, tea.Batch(cmds...)
			}
		}

		switch msg.String() {
		case "/":
			// Toggle in-section fuzzy quick-find on list sections only.
			if m.currentFocus == domain.FocusWorkspace && m.listFilterable() {
				m.toggleListFilter()
				return m, nil
			}

		case "z":
			if m.currentFocus == domain.FocusWorkspace {
				// Warn when the split cannot render usefully: the workspace
				// reverts to the plain list (see splitDetailActive) rather
				// than clipping every column.
				if m.splitDetail == false && m.termWidth-(m.termWidth/3)-2 < splitMinWorkspaceWidth {
					m.notifyWarn(fmt.Sprintf("Workspace too narrow for split: need %d columns. Resize terminal and press z again.", splitMinWorkspaceWidth))
					return m, nil
				}
				m.splitDetail = !m.splitDetail
				if m.splitDetail {
					m.notifyInfo("Split view enabled")
				} else {
					m.notifyInfo("Split view disabled")
				}
			}

		case ".":
			// Expand / collapse the workspace action bar (primary vs full).
			if m.activeModal == domain.ModalNone {
				m.actionBarExpanded = !m.actionBarExpanded
				if m.actionBarExpanded {
					m.notifyInfo("Action bar expanded: full keys shown")
				} else {
					m.notifyInfo("Action bar compact: primary keys only")
				}
			}

		case "q", "ctrl+c":
			return m, tea.Quit

		case "tab":
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
				if m.currentFocus == domain.FocusFilePaneLocal {
					m.currentFocus = domain.FocusFilePaneContainer
				} else {
					m.currentFocus = domain.FocusFilePaneLocal
				}
				m.markDirty()
			} else if m.currentSection == domain.SectionCompose && m.currentFocus == domain.FocusWorkspace && m.composeHasSubList() {
				// Toggle focus between upper stack table and lower tab list.
				m.composeSubListFocus = !m.composeSubListFocus
				m.markDirty()
			} else {
				if m.currentFocus == domain.FocusSidebar {
					m.currentFocus = domain.FocusWorkspace
				} else {
					m.currentFocus = domain.FocusSidebar
				}
				m.markDirty()
			}

		case "1", "2", "3", "4", "5", "6", "7", "8":
			if len(msg.Runes) > 0 {
				idx := int(msg.Runes[0] - '1')
				nav := domain.SectionNavOrder()
				if idx >= 0 && idx < len(nav) {
					m.switchSection(nav[idx].Sec)
					m.currentFocus = domain.FocusWorkspace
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
					m.markDirty()
					cmds = append(cmds, m.loadContainerTabContentCmd())
				}
			case domain.SectionImages:
				if tabs := domain.ImageTabs(); tabIdx < len(tabs) {
					m.imageTab = tabs[tabIdx]
					m.markDirty()
					cmds = append(cmds, m.loadImageTabContentCmd())
				}
			case domain.SectionVolumes:
				if tabs := domain.VolumeTabs(); tabIdx < len(tabs) {
					m.volumeTab = tabs[tabIdx]
					m.markDirty()
					cmds = append(cmds, m.loadVolumeTabContentCmd())
				}
			case domain.SectionCompose:
				if tabs := domain.ComposeTabs(); tabIdx < len(tabs) {
					m.composeTab = tabs[tabIdx]
					m.resetComposeSubSelection()
					m.markDirty()
					cmds = append(cmds, m.loadComposeTabContentCmd())
				}
			case domain.SectionDiagnostics:
				if tabs := domain.DiagnosticTabs(); tabIdx < len(tabs) {
					m.diagnosticTab = tabs[tabIdx]
					m.diagnosticScroll = 0
				}
			}

		case "o":
			if m.currentSection == domain.SectionContainers && len(m.containers) > 0 {
				m.modalContainerSelect = m.selectedIdx
				m.activeModal = domain.ModalSelectContainer
			}

		case "up", "k":
			if m.currentSection == domain.SectionSystem && m.currentFocus != domain.FocusSidebar {
				// The System workspace is taller than the screen: arrows and
				// j/k both scroll it (the Actions hub lives in Diagnostics).
				m.scrollSystem(-1)
			} else if m.currentSection == domain.SectionDiagnostics && m.currentFocus != domain.FocusSidebar && m.diagnosticTab != domain.DiagTabHub {
				// Alerts / History / Storage: j/k scrolls the body window.
				m.scrollDiagnostics(-1)
			} else if m.currentFocus == domain.FocusSidebar {
				if prev := m.sectionInNavOrder(-1); prev != m.currentSection {
					m.switchSection(prev)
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
			} else if m.currentSection == domain.SectionCompose && m.currentFocus != domain.FocusSidebar {
				if cmd := m.composeListMove(-1); cmd != nil {
					cmds = append(cmds, cmd)
				}
			} else {
				if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabTop {
					if m.selectedProcIdx > 0 {
						m.selectedProcIdx--
					}
				} else if cmd := m.moveListSelection(-1); cmd != nil {
					cmds = append(cmds, cmd)
				}
			}

		case "down", "j":
			if m.currentSection == domain.SectionSystem && m.currentFocus != domain.FocusSidebar {
				m.scrollSystem(1)
			} else if m.currentSection == domain.SectionDiagnostics && m.currentFocus != domain.FocusSidebar && m.diagnosticTab != domain.DiagTabHub {
				m.scrollDiagnostics(1)
			} else if m.currentFocus == domain.FocusSidebar {
				if next := m.sectionInNavOrder(1); next != m.currentSection {
					m.switchSection(next)
					cmds = append(cmds, m.refreshCurrentSectionCmd())
				}
			} else if m.currentSection == domain.SectionCompose && m.currentFocus != domain.FocusSidebar {
				if cmd := m.composeListMove(1); cmd != nil {
					cmds = append(cmds, cmd)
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
				} else if cmd := m.moveListSelection(1); cmd != nil {
					cmds = append(cmds, cmd)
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
			} else if m.currentSection == domain.SectionDiagnostics && m.currentFocus != domain.FocusSidebar {
				switch msg.String() {
				case "home":
					m.scrollDiagnosticsTo(0)
				case "end":
					m.scrollDiagnosticsTo(m.diagnosticLineCount)
				case "pgup":
					m.scrollDiagnostics(-m.diagnosticVisibleRows)
				case "pgdown":
					m.scrollDiagnostics(m.diagnosticVisibleRows)
				}
			} else if m.currentSection == domain.SectionCompose && m.currentFocus != domain.FocusSidebar {
				page := m.termHeight / 3
				if page < 5 {
					page = 5
				}
				var delta int
				switch msg.String() {
				case "home":
					delta = -1 << 20
				case "end":
					delta = 1 << 20
				case "pgup":
					delta = -page
				case "pgdown":
					delta = page
				}
				if cmd := m.composeListMove(delta); cmd != nil {
					cmds = append(cmds, cmd)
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
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabTop && m.currentFocus != domain.FocusSidebar {
				// The Top tab owns paging like it owns the arrows: page and
				// jump the process cursor instead of falling through to the
				// container list (which switched the active container).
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
				m.selectedProcIdx = move(m.selectedProcIdx, len(m.activeProcesses))
			} else if m.currentFocus != domain.FocusSidebar {
				// Plain entity lists (Containers/Images/Volumes/Networks):
				// page and jump keys move the cursor with the same clamping
				// and selection-sync as up/down. Previously only System,
				// Diagnostics, Compose and Files supported paging.
				page := m.termHeight / 3
				if page < 5 {
					page = 5
				}
				var delta int
				switch msg.String() {
				case "home":
					delta = -1 << 20
				case "end":
					delta = 1 << 20
				case "pgup":
					delta = -page
				case "pgdown":
					delta = page
				}
				if cmd := m.moveListSelection(delta); cmd != nil {
					cmds = append(cmds, cmd)
				}
			}

		case "g", "G", "ctrl+u", "ctrl+d":
			// Jump navigation: g/G go to the top/bottom (vim-style), ctrl+u/
			// ctrl+d page by half a screen. Sections whose keys already claim
			// g/G (log goto prompts, the Diagnostics report) never reach this
			// branch. Panes with their own cursor or scroll route these keys
			// exactly like the arrows: letting them fall through to
			// moveListSelection either switched the selected container (Top)
			// or moved a hidden cursor (System, Diagnostics body, Compose
			// sub-lists).
			if m.currentFocus == domain.FocusSidebar {
				break
			}
			var delta int
			switch msg.String() {
			case "g", "ctrl+u":
				delta = -1 << 20
			case "G", "ctrl+d":
				delta = 1 << 20
			}
			if delta == 0 {
				break
			}
			halfPage := m.termHeight / 6
			if halfPage < 3 {
				halfPage = 3
			}
			switch {
			case m.currentSection == domain.SectionContainers && m.currentTab == domain.TabTop:
				// The Top tab owns the jump keys like it owns up/down: they
				// move the process cursor, never the container list.
				n := len(m.activeProcesses)
				switch msg.String() {
				case "g":
					m.selectedProcIdx = 0
				case "G":
					if n > 0 {
						m.selectedProcIdx = n - 1
					}
				case "ctrl+u":
					m.selectedProcIdx -= halfPage
					if m.selectedProcIdx < 0 {
						m.selectedProcIdx = 0
					}
				case "ctrl+d":
					m.selectedProcIdx += halfPage
					if n > 0 && m.selectedProcIdx > n-1 {
						m.selectedProcIdx = n - 1
					}
				}
			case m.currentSection == domain.SectionSystem:
				// The System workspace scrolls; the section list is empty, so
				// the plain-list fall-through left these keys dead.
				switch msg.String() {
				case "g":
					m.scrollSystemTo(0)
				case "G":
					m.scrollSystemTo(m.systemLineCount)
				case "ctrl+u":
					m.scrollSystem(-halfPage)
				case "ctrl+d":
					m.scrollSystem(halfPage)
				}
			case m.currentSection == domain.SectionDiagnostics && m.diagnosticTab != domain.DiagTabHub:
				// Alerts/History/Storage: scroll the body window. (The plain
				// [g] report shortcut is claimed by handleSectionKeys before
				// this branch, so only G/ctrl+u/ctrl+d land here in practice.)
				page := m.diagnosticVisibleRows / 2
				if page < 1 {
					page = 1
				}
				switch msg.String() {
				case "g":
					m.scrollDiagnosticsTo(0)
				case "G":
					m.scrollDiagnosticsTo(m.diagnosticLineCount)
				case "ctrl+u":
					m.scrollDiagnostics(-page)
				case "ctrl+d":
					m.scrollDiagnostics(page)
				}
			case m.currentSection == domain.SectionCompose:
				// Respect composeSubListFocus like the arrows and PgUp/PgDn do
				// instead of always moving the stack table.
				if msg.String() == "ctrl+u" || msg.String() == "ctrl+d" {
					delta = halfPage
				}
				if cmd := m.composeListMove(delta); cmd != nil {
					cmds = append(cmds, cmd)
				}
			default:
				// Plain entity lists (Containers/Images/Volumes/Networks/
				// Events/Diagnostics hub): g/G jump, ctrl+u/d half-page.
				if msg.String() == "ctrl+u" || msg.String() == "ctrl+d" {
					delta = halfPage
				}
				if cmd := m.moveListSelection(delta); cmd != nil {
					cmds = append(cmds, cmd)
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
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles {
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
				// Enter matches the documented "[Enter] Run": open the Run
				// Container form (the heavy vulnerability scan moved to [v],
				// see imageKeys), instead of surprising the user with a
				// network-dependent scan on the primary activation key.
				img := m.images[m.selectedIdx]
				m.runForm = domain.RunContainerForm{ImageName: img.Tag, ContainerName: "", PortBindings: "8080:80"}
				m.formActiveField = 0
				m.activeModal = domain.ModalRunContainer
			} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.selectedCompose()
				if st != nil {
					switch m.composeTab {
					case domain.ComposeTabConfig:
						if cmd := m.openSelectedComposeConfig(); cmd != nil {
							cmds = append(cmds, cmd)
						}
					case domain.ComposeTabContainers:
						if m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
							c := st.Containers[m.composeContainerSelIdx]
							// Navigate to Containers section and select this container
							m.switchSection(domain.SectionContainers)
							m.currentFocus = domain.FocusWorkspace
							// Find and select the container in the containers list
							for i, cont := range m.containers {
								if cont.ID == c.ID || cont.Name == c.Name {
									m.selectedIdx = i
									m.selectedContainerID = c.ID
									break
								}
							}
							cmds = append(cmds, m.refreshCurrentSectionCmd())
						}
					case domain.ComposeTabImages:
						imgs := m.composeStackImages(st)
						if m.composeImageSelIdx >= 0 && m.composeImageSelIdx < len(imgs) {
							img := imgs[m.composeImageSelIdx]
							m.switchSection(domain.SectionImages)
							m.currentFocus = domain.FocusWorkspace
							for i, g := range m.images {
								if g.ID == img.ID || g.Tag == img.Tag {
									m.selectedIdx = i
									m.selectedImageID = g.ID
									break
								}
							}
							cmds = append(cmds, m.refreshCurrentSectionCmd())
						}
					case domain.ComposeTabVolumes:
						vols := m.composeStackVolumes(st)
						if m.composeVolumeSelIdx >= 0 && m.composeVolumeSelIdx < len(vols) {
							volName := vols[m.composeVolumeSelIdx].Name
							m.switchSection(domain.SectionVolumes)
							m.currentFocus = domain.FocusWorkspace
							for i, vol := range m.volumes {
								if vol.Name == volName {
									m.selectedIdx = i
									m.selectedVolumeName = vol.Name
									break
								}
							}
							cmds = append(cmds, m.refreshCurrentSectionCmd())
						}
					default:
						cmds = append(cmds, m.dockerService.ComposeInspectCmd(st.Name, st.ConfigPath))
					}
				}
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
				if !docker.SupportsDockerContexts() {
					m.statusNotification = docker.UnsupportedMsg("contexts")
					break
				}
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
				if !docker.SupportsSwarm() {
					m.statusNotification = docker.UnsupportedMsg("swarm")
				} else {
					m.statusNotification = "Loading swarm status..."
					cmds = append(cmds, m.dockerService.SwarmInspectCmd())
				}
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

		case "d":
			// TabFiles: Diff local ↔ container
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles && len(m.containers) > m.selectedIdx {
				localName, containerName, ok := docker.PairDiffTargets(m.localFiles, m.containerFiles, m.selectedLocalIdx, m.selectedContIdx, m.currentFocus)
				if !ok {
					m.statusNotification = "Select a file in both panes to diff"
				} else {
					localPath := filepath.Join(m.localPath, localName)
					containerPath := filepath.Join(m.containerPath, containerName)
					m.diffData = docker.FileDiffData{
						LeftPath:   localPath,
						RightPath:  containerPath,
						LeftLabel:  "Local: " + localName,
						RightLabel: "Container: " + containerName,
					}
					m.activeModal = domain.ModalDiff
				}
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabLogs && len(m.containers) > m.selectedIdx {
				// TabLogs: Save container logs
				c := m.containers[m.selectedIdx]
				m.saveLogForm = domain.SaveLogForm{
					ContainerID: c.ID,
					Directory:   userHomeDir(),
					FileName:    fmt.Sprintf("%s.log", c.Name),
				}
				m.formActiveField = 0
				m.activeModal = domain.ModalSaveLog
			} else if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				// Container removal (other tabs)
				c := m.containers[m.selectedIdx]
				m.openConfirm(domain.ConfirmModalData{
					Title:       "Confirm Container Removal",
					Message:     "Are you sure you want to forcibly remove this container?",
					Action:      domain.ActionRemoveContainer,
					TargetID:    c.ID,
					TargetName:  c.Name,
					IsDangerous: true,
				})
			} else if m.currentSection == domain.SectionImages && len(m.images) > m.selectedIdx {
				// Image removal
				img := m.images[m.selectedIdx]
				m.openConfirm(domain.ConfirmModalData{
					Title:       "Confirm Image Removal",
					Message:     "Are you sure you want to forcibly remove this image?",
					Action:      domain.ActionRemoveImage,
					TargetID:    img.ID,
					TargetName:  img.Tag,
					IsDangerous: true,
				})
			} else if m.currentSection == domain.SectionVolumes && len(m.volumes) > m.selectedIdx {
				// Volume removal
				vol := m.volumes[m.selectedIdx]
				m.openConfirm(domain.ConfirmModalData{
					Title:       "Confirm Volume Removal",
					Message:     "Are you sure you want to forcibly remove this volume?",
					Action:      domain.ActionRemoveVolume,
					TargetID:    vol.Name,
					TargetName:  vol.Name,
					IsDangerous: true,
				})
			} else if m.currentSection == domain.SectionCompose && m.composeTab == domain.ComposeTabContainers {
				// Compose container removal
				st := m.selectedCompose()
				if st != nil && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
					c := st.Containers[m.composeContainerSelIdx]
					m.openConfirm(domain.ConfirmModalData{
						Title:       "Confirm Container Removal",
						Message:     "Are you sure you want to forcibly remove this container?",
						Action:      domain.ActionRemoveContainer,
						TargetID:    c.ID,
						TargetName:  c.Name,
						IsDangerous: true,
					})
				}
			} else if m.currentSection == domain.SectionCompose && m.composeTab == domain.ComposeTabImages {
				// Compose image removal
				st := m.selectedCompose()
				if st != nil {
					imgs := m.composeStackImages(st)
					if m.composeImageSelIdx >= 0 && m.composeImageSelIdx < len(imgs) {
						img := imgs[m.composeImageSelIdx]
						targetID := img.ID
						if targetID == "" || targetID == "—" {
							targetID = img.Tag
						}
						m.openConfirm(domain.ConfirmModalData{
							Title:       "Confirm Image Removal",
							Message:     "Are you sure you want to forcibly remove this image?",
							Action:      domain.ActionRemoveImage,
							TargetID:    targetID,
							TargetName:  img.Tag,
							IsDangerous: true,
						})
					}
				}
			} else if m.currentSection == domain.SectionCompose && m.composeTab == domain.ComposeTabVolumes {
				// Compose volume removal
				st := m.selectedCompose()
				if st != nil {
					vols := m.composeStackVolumes(st)
					if m.composeVolumeSelIdx >= 0 && m.composeVolumeSelIdx < len(vols) {
						volName := vols[m.composeVolumeSelIdx].Name
						m.openConfirm(domain.ConfirmModalData{
							Title:       "Confirm Volume Removal",
							Message:     "Are you sure you want to forcibly remove this volume?",
							Action:      domain.ActionRemoveVolume,
							TargetID:    volName,
							TargetName:  volName,
							IsDangerous: true,
						})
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
						m.openConfirm(domain.ConfirmModalData{
							Title:       "Confirm Delete Container Path",
							Message:     fmt.Sprintf("Delete %d item(s): %s?", len(paths), strings.Join(display, ", ")),
							Action:      domain.ActionDeleteSelection,
							TargetName:  strings.Join(display, ", "),
							IsDangerous: true,
						})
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
						m.openConfirm(domain.ConfirmModalData{
							Title:       "Confirm Delete Local Path",
							Message:     fmt.Sprintf("Delete %d item(s): %s?", len(paths), strings.Join(display, ", ")),
							Action:      domain.ActionDeleteSelection,
							TargetName:  strings.Join(display, ", "),
							IsDangerous: true,
						})
					}
				}
				m.clearFileSelections()
			} else if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabTop && len(m.activeProcesses) > m.selectedProcIdx {
				proc := m.activeProcesses[m.selectedProcIdx]
				m.openConfirm(domain.ConfirmModalData{
					Title:       "Kill Process",
					Message:     fmt.Sprintf("Are you sure you want to kill process PID %s (%s)?", proc.PID, proc.Command),
					Action:      domain.ActionKillProcess,
					TargetID:    proc.PID,
					TargetName:  proc.Command,
					IsDangerous: true,
				})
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
			} else if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				// On the Env tab [e] opens the env manager (handleContainerToolKeys
				// runs first); the raw editor is the env manager's [t] hand-off,
				// so there is deliberately no direct ModalEditEnv branch here.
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
			} else if m.currentSection == domain.SectionCompose && m.composeTab == domain.ComposeTabContainers {
				st := m.selectedCompose()
				if st != nil && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
					c := st.Containers[m.composeContainerSelIdx]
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
				}
			} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.dockerService.ComposeLogsCmd(st.Name, st.ConfigPath))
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
			} else if m.currentSection == domain.SectionCompose && m.composeTab == domain.ComposeTabContainers {
				st := m.selectedCompose()
				if st != nil && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
					c := st.Containers[m.composeContainerSelIdx]
					cmds = append(cmds, m.startOp(fmt.Sprintf("Stopping container '%s'", c.Name)))
					cmds = append(cmds, m.dockerService.StopContainerCmd(c.ID))
				}
			}

		case "R":
			if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Restarting container '%s'", c.Name)))
				cmds = append(cmds, m.dockerService.RestartContainerCmd(c.ID))
			} else if m.currentSection == domain.SectionCompose && m.composeTab == domain.ComposeTabContainers {
				st := m.selectedCompose()
				if st != nil && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
					c := st.Containers[m.composeContainerSelIdx]
					cmds = append(cmds, m.startOp(fmt.Sprintf("Restarting container '%s'", c.Name)))
					cmds = append(cmds, m.dockerService.RestartContainerCmd(c.ID))
				}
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
			} else if m.currentSection == domain.SectionSystem || m.currentSection == domain.SectionDiagnostics {
				m.openConfirm(domain.ConfirmModalData{
					Title:        "Prune Docker",
					Message:      "Removes stopped containers, unused networks, and unused/dangling images. Volumes (data) are kept.",
					Action:       domain.ActionPruneSystem,
					TargetID:     "system",
					TargetName:   "Docker resources",
					IsDangerous:  false,
					Risk:         domain.RiskSafe,
					ShowRisk:     true,
					WhatFrees:    "Stopped containers, unused networks, and unused/dangling images.",
					WhatKeeps:    "Volumes (your data), running containers, and images still in use.",
					ActiveButton: 0,
				})
			}

		case "b":
			if m.currentSection == domain.SectionSystem {
				if !docker.SupportsBuildx() {
					m.statusNotification = docker.UnsupportedMsg("buildx")
					break
				}
				m.openConfirm(domain.ConfirmModalData{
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
				})
			}

		case "B":
			if m.currentSection == domain.SectionSystem {
				if !docker.SupportsBuildx() {
					m.statusNotification = docker.UnsupportedMsg("buildx")
					break
				}
				m.openConfirm(domain.ConfirmModalData{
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
				})
			}

		case "i":
			cmd := m.triggerInspectForSelected()
			if cmd != nil {
				cmds = append(cmds, cmd)
			}

		case "r":
			// Reverse the sort direction of the current list.
			if m.currentSection == domain.SectionDiagnostics {
				// Diagnostics has no sortable list; [r] generates the report.
				cmds = append(cmds, m.startOp("Generating diagnostic report"))
				cmds = append(cmds, m.generateDiagnosticReportCmd())
			} else if m.sortStateFor(m.currentSection) != nil {
				m.toggleSortDir(m.currentSection)
				m.clampSelection(m.getCurrentSectionListLength())
			}

		case "S":
			// Cycle the sort column on list sections (Containers, Images, …).
			// Direction is unchanged; press [r] to flip Asc/Desc.
			if m.sortStateFor(m.currentSection) != nil {
				m.cycleSortColumn(m.currentSection)
				m.clampSelection(m.getCurrentSectionListLength())
			}

		case "c":
			// On the file manager the same key copies the selected item(s) in the
			// active direction (container→local when the container pane is
			// focused, local→container otherwise). A non-empty multi-selection
			// set is copied in full; otherwise only the current item is copied.
			if m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				var cmd tea.Cmd
				if m.currentFocus == domain.FocusFilePaneContainer {
					idxs := selectedOrCurrent(m.containerSelection, m.selectedContIdx, len(m.containerFiles))
					cmd = m.prepareCopyOperations(c, idxs, m.containerFiles, m.containerPath, m.localPath, true)
				} else {
					idxs := selectedOrCurrent(m.localSelection, m.selectedLocalIdx, len(m.localFiles))
					cmd = m.prepareCopyOperations(c, idxs, m.localFiles, m.localPath, m.containerPath, false)
				}
				m.clearFileSelections()
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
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
