// model.go
package ui
import "dockerman/internal/docker"
import "dockerman/internal/domain"

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"regexp"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
)

// userHomeDir returns the current user's home directory, falling back to "."
// when it cannot be determined (used as the default for file-manager and
// save/download paths so relative paths and "~" resolve sensibly).
func userHomeDir() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return "."
}

type TickMsg time.Time

// ListTickMsg drives the slower container-list refresh (every ~10s), separate
// from the 3s stats heartbeat, to avoid hammering the Docker API.
type ListTickMsg time.Time

// ScheduledCleanupTickMsg fires on a long interval to run policies whose
// Scheduled flag is enabled (after explicit enable).
type ScheduledCleanupTickMsg time.Time

// Progress animation is now driven by bubbles/spinner (spinner.TickMsg) instead
// of a hand-rolled OpTickMsg.

type Model struct {
	dockerService *docker.DockerService
	styles        Styles
	tableView     *TableView
	modalView     *ModalView

	termWidth  int
	termHeight int

	NavigationState
	ContainerState
	ImageState
	VolumeState
	NetworkState
	ComposeState
	LogState
	FileMgrState
	ModalState
	SystemState
	EventsState
	DiagnosticsState
	NetConnState
	EnvState
	PrefsState

	err error
}

func NewModel() *Model {
	styles := DefaultStyles()
	ds, err := docker.DefaultDockerService()

	logsVp := viewport.New(80, 20)
	inspectVp := viewport.New(80, 20)

	m := &Model{
		dockerService: ds,
		styles:        styles,
		tableView:     NewTableView(styles),
		modalView:     NewModalView(styles),

		NavigationState: NavigationState{
			currentSection: domain.SectionContainers,
			currentFocus:   domain.FocusWorkspace,
			currentTab:     domain.TabDetails,
		},
		LogState: LogState{
			logsViewport: logsVp,
			logFollow:    true,
			logFilter:    domain.DefaultLogFilterState(),
		},
		ContainerState: ContainerState{
			inspectViewport:  inspectVp,
			containerHistory: domain.NewResourceRing(resourceHistoryCap),
		},
		FileMgrState: FileMgrState{
			localPath:          userHomeDir(),
			containerPath:      "/",
			containerFileCache: make(map[string][]domain.FileItem),
			localSelAnchor:     -1,
			containerSelAnchor: -1,
		},
		VolumeState: VolumeState{
			orphanSelected: make(map[int]bool),
		},
		ModalState: ModalState{
			runForm:       domain.RunContainerForm{ImageName: "", ContainerName: "", PortBindings: "8080:80"},
			createNetForm: domain.CreateNetworkForm{Name: "my_network", Driver: "bridge"},
			createVolForm: domain.CreateVolumeForm{Name: "my_volume", Driver: "local"},
			opSpinner:     spinner.New(spinner.WithSpinner(spinner.Dot)),
			opViewport:    viewport.New(80, 20),
		},
		SystemState: SystemState{
			resourceHistory: domain.NewResourceRing(resourceHistoryCap),
		},
		PrefsState: PrefsState{
			sortPrefs: defaultSortPrefs(),
		},

		err: err,
	}
	// Docker resource list, so its entries are built once at startup.
	m.diagnosticActions = m.diagnosticActionsList()

	// The System section also surfaces an intent-based actions hub so the
	// same cleanup/runtime operations are reachable from the control surface.
	m.systemActions = systemActionHub()

	m.loadPrefs()
	if m.thresholds == (domain.ThresholdsConfig{}) {
		m.thresholds = domain.DefaultThresholds()
	}
	if len(m.cleanupPolicies) == 0 {
		m.cleanupPolicies = domain.DefaultCleanupPolicies()
	}
	return m
}

// prefsPath returns the per-user preferences file location, creating the
// containing directory if needed.
func prefsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "dockerman")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return filepath.Join(dir, "prefs.json"), nil
}

// loadPrefs restores the saved sort preferences and last section.
func (m *Model) loadPrefs() {
	path, err := prefsPath()
	if err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var p struct {
		Sort        domain.SortPrefs        `json:"sort"`
		SectionName string                  `json:"sectionName"`
		Thresholds  domain.ThresholdsConfig `json:"thresholds"`
		Policies    []domain.CleanupPolicy  `json:"cleanupPolicies"`
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return
	}
	m.sortPrefs = p.Sort
	// Resolve the saved section by name so reordering Section values (or an
	// older numeric prefs file) cannot land the user on the wrong section.
	m.currentSection = domain.SectionContainers
	for _, nav := range domain.SectionNavOrder() {
		if nav.Sec.String() == p.SectionName {
			m.currentSection = nav.Sec
			break
		}
	}
	if p.Thresholds != (domain.ThresholdsConfig{}) {
		m.thresholds = p.Thresholds
	}
	if len(p.Policies) > 0 {
		m.cleanupPolicies = p.Policies
	}
}

// savePrefs persists the current sort preferences and active section.
func (m *Model) savePrefs() {
	path, err := prefsPath()
	if err != nil {
		return
	}
	p := struct {
		Sort        domain.SortPrefs        `json:"sort"`
		SectionName string                  `json:"sectionName"`
		Thresholds  domain.ThresholdsConfig `json:"thresholds"`
		Policies    []domain.CleanupPolicy  `json:"cleanupPolicies"`
	}{Sort: m.sortPrefs, SectionName: m.currentSection.String(), Thresholds: m.thresholds, Policies: m.cleanupPolicies}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0644)
}

// SavePrefs persists the current sort preferences and active section. It is the
// exported counterpart of savePrefs so the entry point can flush prefs on exit.
func (m *Model) SavePrefs() {
	m.savePrefs()
}

// ResetContainerLimits restores any container resource limits applied during the
// session. It is the exported counterpart used by the entry point on exit.
func (m *Model) ResetContainerLimits() {
	if m.dockerService != nil {
		m.dockerService.ResetLimits()
	}
}

func (m *Model) Init() tea.Cmd {
	if m.err != nil {
		return nil
	}

	// Always start with Containers section
	m.currentSection = domain.SectionContainers

	return tea.Batch(
		m.dockerService.FetchSystemStatsCmd(),
		m.dockerService.FetchContainersCmd(),
		m.dockerService.FetchImagesCmd(),
		m.dockerService.FetchNetworksCmd(),
		m.dockerService.FetchVolumesCmd(),
		m.dockerService.FetchComposeStacksCmd(),
		m.dockerService.FetchDiskUsageCmd(),
		m.dockerService.FetchAllContainerStatsCmd(),
		// The scheduled-cleanup ticker only acts when a policy's Scheduled
		// flag is enabled, so it is safe to always include.
		m.tickEvery(),
		m.listTickEvery(),
		m.scheduledCleanupTick(),
	)
}

// refreshAllData re-fetches every section after a context switch so the UI
// reflects the newly connected Docker daemon. It mirrors Init's initial batch.
func (m *Model) refreshAllData() []tea.Cmd {
	return []tea.Cmd{
		m.dockerService.FetchSystemStatsCmd(),
		m.dockerService.FetchContainersCmd(),
		m.dockerService.FetchImagesCmd(),
		m.dockerService.FetchNetworksCmd(),
		m.dockerService.FetchVolumesCmd(),
		m.dockerService.FetchComposeStacksCmd(),
		m.dockerService.FetchDiskUsageCmd(),
		m.dockerService.FetchAllContainerStatsCmd(),
	}
}

// scheduledCleanupTick returns a command that runs any policies whose
// Scheduled flag is enabled, on a long interval. It is only wired into Init
// when at least one policy is scheduled, and never deletes data without the
// policy having been explicitly enabled (data-loss guarded).
func (m *Model) scheduledCleanupTick() tea.Cmd {
	return tea.Every(60*time.Minute, func(t time.Time) tea.Msg {
		return ScheduledCleanupTickMsg(t)
	})
}

// evaluateAlerts computes the currently-active resource alerts from the
// latest measurements and the (persisted, configurable) thresholds. It is
// debounced by the caller so the status line is not recomputed every tick.
func (m *Model) evaluateAlerts() []domain.ResourceAlert {
	var hostUsedPct, dockerStoragePct float64
	if m.diskUsage.HostTotalBytes > 0 {
		hostUsedPct = 100.0 * float64(m.diskUsage.HostUsedBytes) / float64(m.diskUsage.HostTotalBytes)
	}
	dockerTotal := m.diskUsage.ImagesSize + m.diskUsage.ContainersSize + m.diskUsage.VolumesSize
	if m.diskUsage.HostTotalBytes > 0 {
		dockerStoragePct = 100.0 * float64(dockerTotal) / float64(m.diskUsage.HostTotalBytes)
	}
	return domain.EvaluateThresholds(hostUsedPct, m.systemStats.RAMUsagePct, dockerStoragePct, m.diskUsage.BuildCacheSize, m.thresholds)
}

// alertBanner renders the persistent alert banner shown above the footer when
// thresholds are exceeded. The text is clamped to one terminal line: a wrapped
// banner would shrink the workspace every frame and shift mouse hit-testing.
// computeLayout additionally measures the real footer height, so even a
// wrapped banner can no longer overflow the screen.
func (m *Model) alertBanner() string {
	if len(m.activeAlerts) == 0 {
		return ""
	}
	var parts []string
	for _, a := range m.activeAlerts {
		parts = append(parts, fmt.Sprintf("%s:%s", a.Label, a.Message))
	}
	return m.styles.StatusStopped.Render(truncateString("ALERT: "+strings.Join(parts, "  |  "), m.termWidth-2))
}

func (m *Model) tickEvery() tea.Cmd {
	return tea.Batch(
		tea.Every(3*time.Second, func(t time.Time) tea.Msg {
			return TickMsg(t)
		}),
		tea.Every(5*time.Second, func(t time.Time) tea.Msg {
			return m.dockerService.FetchAllContainerStatsCmd()
		}),
	)
}

func (m *Model) listTickEvery() tea.Cmd {
	return tea.Every(10*time.Second, func(t time.Time) tea.Msg {
		return ListTickMsg(t)
	})
}

// startOp marks a file operation as running, records its label, and returns the
// command that drives the progress indicator (a spinner tick for indeterminate
// single-step operations).
func (m *Model) startOp(label string) tea.Cmd {
	m.opRunning = true
	m.opLabel = label
	m.opTotal = 1
	m.opDone = 0
	return m.opSpinner.Tick
}

// startOperation starts a long-running operation in a modal with scrollable output.
// It sets up the modal, clears the viewport, and returns a batch command that
// starts the operation and the spinner tick.
func (m *Model) startOperation(label string, opCmd tea.Cmd) tea.Cmd {
	m.opRunning = true
	m.opLabel = label
	m.opTotal = 1
	m.opDone = 0
	m.activeModal = domain.ModalOperation
	m.opViewport = viewport.New(m.termWidth-4, m.termHeight-6)
	m.opViewport.SetContent("Starting " + label + "...\n")
	return tea.Batch(opCmd, m.opSpinner.Tick)
}

func (m *Model) activeContainerID() string {
	if c := m.getSelectedContainer(); c != nil {
		return c.ID
	}
	return ""
}

// syncContainerSelection keeps selectedIdx and selectedContainerID aligned.
// When an explicit container is selected (by ID) the index follows it across
// sorts and refreshes; otherwise the ID is (re)derived from the index.
func (m *Model) syncContainerSelection() {
	if m.selectedContainerID != "" {
		for i, c := range m.containers {
			if c.ID == m.selectedContainerID {
				m.selectedIdx = i
				return
			}
		}
		// Selected container is gone (removed/renamed): fall through to
		// derive the ID from the (clamped) index below.
	}
	if len(m.containers) > 0 && m.selectedIdx >= 0 && m.selectedIdx < len(m.containers) {
		m.selectedContainerID = m.containers[m.selectedIdx].ID
	}
}

// refreshSelectedContainerID updates the stable container ID from the current
// index after list navigation. Whenever the active container actually changes we
// drop any file-manager multi-selection, since its index-based sets would now
// point at a different container's file listing.
func (m *Model) refreshSelectedContainerID() {
	prev := m.selectedContainerID
	if m.currentSection == domain.SectionContainers && m.selectedIdx >= 0 && m.selectedIdx < len(m.containers) {
		m.selectedContainerID = m.containers[m.selectedIdx].ID
	}
	if m.selectedContainerID != prev {
		m.clearFileSelections()
		// The resource-history series belongs to one container, so it must not
		// carry over to the newly selected one (2.4).
		m.containerHistory.Reset()
		m.containerHistoryID = m.selectedContainerID
	}
}

// syncSectionSelection records the identity of the selected non-container
// entity so a background list refresh that re-sorts cannot silently move the
// selection onto a different item (which made compose clicks land on the
// wrong stack).
func (m *Model) syncSectionSelection() {
	switch m.currentSection {
	case domain.SectionImages:
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.images) {
			m.selectedImageID = m.images[m.selectedIdx].ID
		}
	case domain.SectionVolumes:
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.volumes) {
			m.selectedVolumeName = m.volumes[m.selectedIdx].Name
		}
	case domain.SectionCompose:
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.compose) {
			m.selectedComposeName = m.compose[m.selectedIdx].Name
		}
	}
}

// restoreSectionSelection re-derives selectedIdx from the recorded identity
// after a list refresh rebuilds or re-sorts the items.
func (m *Model) restoreSectionSelection() {
	switch m.currentSection {
	case domain.SectionImages:
		if m.selectedImageID != "" {
			for i, img := range m.images {
				if img.ID == m.selectedImageID {
					m.selectedIdx = i
					return
				}
			}
		}
	case domain.SectionVolumes:
		if m.selectedVolumeName != "" {
			for i, v := range m.volumes {
				if v.Name == m.selectedVolumeName {
					m.selectedIdx = i
					return
				}
			}
		}
	case domain.SectionCompose:
		if m.selectedComposeName != "" {
			for i, st := range m.compose {
				if st.Name == m.selectedComposeName {
					m.selectedIdx = i
					return
				}
			}
		}
	}
}

// loadSectionEntityCmd reloads the selected entity's active-tab data for the
// current section.
func (m *Model) loadSectionEntityCmd() tea.Cmd {
	switch m.currentSection {
	case domain.SectionContainers:
		return m.loadContainerTabContentCmd()
	case domain.SectionImages:
		return m.loadImageTabContentCmd()
	case domain.SectionVolumes:
		return m.loadVolumeTabContentCmd()
	case domain.SectionCompose:
		return m.loadComposeTabContentCmd()
	}
	return nil
}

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
			if cmd, handled := m.handleWave2Keys(msg.String()); handled {
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
				return m, tea.Batch(cmds...)
			}
		}

		// Phase 1 shortcuts are dispatched first, but only claim (section, tab,
		// key) combinations that the switch below leaves unhandled.
		if m.currentFocus != domain.FocusSidebar {
			if cmd, handled := m.handlePhase1Keys(msg.String()); handled {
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

// formField links a label/placeholder to a string field of a form struct so
// the generic text-input machinery can read and write values without a
// per-modal switch.
type formField struct {
	label       string
	placeholder string
	value       *string
}

func (m *Model) formFields() []formField {
	switch m.activeModal {
	case domain.ModalRunContainer:
		return []formField{
			{"Image Name:*", "e.g. nginx:latest", &m.runForm.ImageName},
			{"Container Name:", "optional", &m.runForm.ContainerName},
			{"Ports (e.g. 8080:80):", "", &m.runForm.PortBindings},
			{"Env Vars (A=1,B=2):", "", &m.runForm.EnvVars},
			{"Volumes (host:cont):", "", &m.runForm.VolumeMount},
		}
	case domain.ModalCreateNetwork:
		return []formField{
			{"Name:*", "my-net", &m.createNetForm.Name},
			{"Driver:", "bridge", &m.createNetForm.Driver},
			{"Subnet:", "172.20.0.0/16", &m.createNetForm.Subnet},
		}
	case domain.ModalCreateVolume:
		return []formField{
			{"Name:*", "my-vol", &m.createVolForm.Name},
			{"Driver:", "local", &m.createVolForm.Driver},
		}
	case domain.ModalLimits:
		return []formField{
			{"CPU Limit (cores):", "1.0", &m.limitsForm.CPUInput},
			{"Memory Limit:", "512M", &m.limitsForm.MemoryInput},
			{"PIDs Limit:", "0 = unlimited", &m.limitsForm.PIDsInput},
			{"Restart Policy:", "no|on-failure|always|unless-stopped", &m.limitsForm.RestartPolicy},
		}
	case domain.ModalSaveLog:
		return []formField{
			{"Directory:*", "~/logs or /abs/path", &m.saveLogForm.Directory},
			{"File Name:*", "container.log", &m.saveLogForm.FileName},
		}
	case domain.ModalPullImage:
		return []formField{
			{"Image Name:*", "nginx:latest", &m.pullImageForm.ImageName},
		}
	case domain.ModalScaleCompose:
		return []formField{
			{"Stack Name:", "", &m.scaleComposeForm.StackName},
			{"Service Name:", "", &m.scaleComposeForm.ServiceName},
			{"Replicas:", "1", &m.scaleComposeForm.Replicas},
		}
	case domain.ModalMoveFile:
		return []formField{
			{"New Name:*", "file.txt", &m.moveFileForm.NewName},
		}
	case domain.ModalCleanup:
		return []formField{
			{"Project Name (compose):", "my-project", &m.cleanupForm.ProjectName},
			{"Reserved Space (buildx):", "5g", &m.cleanupForm.ReservedSpace},
			{"Build Cache Max Age:", "168h", &m.cleanupForm.BuildCacheMaxAge},
			{"Prune Until Filter:", "24h", &m.cleanupForm.Until},
		}
	case domain.ModalRenameContainer:
		return []formField{
			{"New Name:*", "my-container", &m.renameForm.NewName},
		}
	case domain.ModalCommitContainer:
		return []formField{
			{"Repository:*", "myrepo/myimage", &m.commitForm.Repository},
			{"Tag:", "latest", &m.commitForm.Tag},
		}
	case domain.ModalImageTag:
		return []formField{
			{"New Tag (repo:tag):*", "myrepo/app:v2", &m.imageTagForm.Target},
		}
	case domain.ModalImagePush:
		return []formField{
			{"Reference:*", "registry/repo:tag", &m.imagePushForm.Reference},
		}
	case domain.ModalImageSearch:
		return []formField{
			{"Search Term:*", "nginx", &m.imageSearchForm.Term},
		}
	case domain.ModalLogFilter:
		return []formField{
			{"Tail N lines:", "5000", &m.logFilterForm.TailN},
			{"Since (ts or 10m):", "10m", &m.logFilterForm.Since},
			{"Until (ts):", "", &m.logFilterForm.Until},
			{"Level:", "error|warn|info|debug", &m.logFilterForm.Level},
			{"Regex:", "timeout|refused", &m.logFilterForm.Regex},
		}
	case domain.ModalEventsFilter:
		return []formField{
			{"Container:", "name or id", &m.eventsFilterForm.Container},
			{"Image:", "nginx", &m.eventsFilterForm.Image},
			{"Network:", "bridge", &m.eventsFilterForm.Network},
			{"Volume:", "my-vol", &m.eventsFilterForm.Volume},
			{"Service:", "web", &m.eventsFilterForm.Service},
			{"Type:", "container|image|network|volume", &m.eventsFilterForm.Type},
		}
	case domain.ModalDockerfile:
		return []formField{
			{"Dockerfile path:*", "/path/to/Dockerfile", &m.dockerfilePath},
		}
	case domain.ModalAlerts:
		return []formField{
			{"Disk usage % (alert):", "80", &m.alertFields[0]},
			{"Memory usage % (alert):", "85", &m.alertFields[1]},
			{"Docker storage % (alert):", "80", &m.alertFields[2]},
			{"Build cache limit (GB):", "2", &m.alertFields[3]},
		}
	}
	return nil
}

func buildModalInputs(fields []formField) []textinput.Model {
	inputs := make([]textinput.Model, 0, len(fields))
	for _, f := range fields {
		ti := textinput.New()
		ti.SetValue(*f.value)
		ti.Placeholder = f.placeholder
		ti.Width = 50
		inputs = append(inputs, ti)
	}
	if len(inputs) > 0 {
		inputs[0].Focus()
	}
	return inputs
}

func newModalTextArea(content string) textarea.Model {
	ta := textarea.New()
	ta.SetValue(content)
	ta.SetWidth(70)
	ta.SetHeight(18)
	ta.Focus()
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("ctrl+enter"), key.WithKeys("shift+enter"))
	return ta
}

func (m *Model) isTextInputModal() bool {
	switch m.activeModal {
	case domain.ModalRunContainer, domain.ModalCreateNetwork, domain.ModalCreateVolume, domain.ModalLimits,
		domain.ModalSaveLog, domain.ModalPullImage, domain.ModalScaleCompose, domain.ModalMoveFile,
		domain.ModalRenameContainer, domain.ModalCommitContainer, domain.ModalImageTag, domain.ModalImagePush,
		domain.ModalLogFilter, domain.ModalEventsFilter, domain.ModalDockerfile, domain.ModalAlerts:
		return true
	}
	return false
}

func (m *Model) isTextAreaModal() bool {
	return m.activeModal == domain.ModalEditEnv || m.activeModal == domain.ModalEditFile
}

func (m *Model) initModalInputs() {
	m.formActiveField = 0
	m.lastModalInit = m.activeModal
	if fields := m.formFields(); fields != nil {
		m.modalInputs = buildModalInputs(fields)
		m.modalTextArea = textarea.Model{}
		return
	}
	if m.isTextAreaModal() {
		content := ""
		if m.activeModal == domain.ModalEditEnv {
			content = m.editEnvForm.EnvContent
		} else if m.activeModal == domain.ModalEditFile {
			content = m.editFileForm.Content
		}
		m.modalTextArea = newModalTextArea(content)
		m.modalInputs = nil
	}
}

func (m *Model) syncInputsToForm() {
	fields := m.formFields()
	for i := range fields {
		if i < len(m.modalInputs) {
			*fields[i].value = m.modalInputs[i].Value()
		}
	}
}

func (m *Model) handleFormModalKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "tab", "down":
		if len(m.modalInputs) > 0 {
			m.modalInputs[m.formActiveField].Blur()
			m.formActiveField = (m.formActiveField + 1) % len(m.modalInputs)
			m.modalInputs[m.formActiveField].Focus()
		}
		return nil
	case "up":
		if len(m.modalInputs) > 0 {
			m.modalInputs[m.formActiveField].Blur()
			m.formActiveField = (m.formActiveField - 1 + len(m.modalInputs)) % len(m.modalInputs)
			m.modalInputs[m.formActiveField].Focus()
		}
		return nil
	case "enter":
		m.syncInputsToForm()
		return m.submitModal()
	case "esc":
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		return nil
	default:
		if len(m.modalInputs) > 0 {
			var cmd tea.Cmd
			m.modalInputs[m.formActiveField], cmd = m.modalInputs[m.formActiveField].Update(msg)
			m.syncInputsToForm()
			return cmd
		}
		return nil
	}
}

func (m *Model) handleTextAreaModalKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "enter", "ctrl+enter":
		return m.submitTextArea()
	}
	var cmd tea.Cmd
	m.modalTextArea, cmd = m.modalTextArea.Update(msg)
	return cmd
}

// focusModalField blurs all inputs and focuses the one at index i. It lazily
// initializes the inputs if the modal was just opened.
func (m *Model) focusModalField(i int) {
	if i < 0 {
		return
	}
	if m.lastModalInit != m.activeModal {
		m.initModalInputs()
	}
	if i >= len(m.modalInputs) {
		return
	}
	for j := range m.modalInputs {
		m.modalInputs[j].Blur()
	}
	m.formActiveField = i
	m.modalInputs[i].Focus()
}

// handleMouseMsg routes mouse input to the appropriate UI region. The
// container/list layout is fixed: terminal row 0 is the app header, row 1 the
// panel borders, row 2 the first content line. For container tabs the content
// starts with the tab bar (row 2) + a blank margin (row 3) + the table header
// (rows 4-5), so data rows begin at terminal row 6. Plain list sections
// (images/networks/volumes/compose) have no tab bar, so their data rows begin
// at row 4.
func (m *Model) handleMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	// Mouse wheel (and any non-left button) is forwarded to the active
	// scrollable viewport so logs / inspect panes can be scrolled with the
	// wheel. This also prevents a stray container selection while scrolling.
	if msg.Button != tea.MouseButtonLeft {
		const wheelStep = 3
		switch {
		case m.activeModal == domain.ModalInspect || m.activeModal == domain.ModalViewFile:
			m.inspectViewport, _ = m.inspectViewport.Update(msg)
		case m.currentSection == domain.SectionContainers && m.currentTab == domain.TabLogs && m.currentFocus == domain.FocusWorkspace:
			m.logsViewport, _ = m.logsViewport.Update(msg)
		case m.currentSection == domain.SectionSystem && m.activeModal == domain.ModalNone:
			// The System workspace scrolls as a whole (it is taller than the screen).
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				m.scrollSystem(-wheelStep)
			case tea.MouseButtonWheelDown:
				m.scrollSystem(wheelStep)
			}
		case m.currentSection == domain.SectionContainers && m.currentTab == domain.TabDiagnostics && m.activeModal == domain.ModalNone:
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				m.scrollNetConn(-wheelStep)
			case tea.MouseButtonWheelDown:
				m.scrollNetConn(wheelStep)
			}
		}
		return m, tea.Batch(cmds...)
	}
	if msg.Action != tea.MouseActionPress {
		return m, tea.Batch(cmds...)
	}

	x, y := msg.X, msg.Y
	layout := m.computeLayout()

	if m.activeModal != domain.ModalNone {
		modalCmd := m.handleModalMouse(x, y)
		return m, tea.Batch(append(cmds, modalCmd)...)
	}

	// Sidebar: each section occupies two terminal rows (item + blank line),
	// starting at terminal row 2. The sidebar box is SidebarWidth-2 wide, so its
	// content spans columns [0, SidebarWidth-2).
	if x < layout.SidebarWidth-2 {
		secIdx := (y - 2) / 2
		if secIdx >= 0 && secIdx <= int(domain.SectionEvents) {
			m.currentSection = domain.Section(secIdx)
			m.currentFocus = domain.FocusSidebar
			m.selectedIdx = 0
			m.systemScroll = 0
			m.clearFileSelections()
			// Mirror the keyboard section switch: leaving Containers/Events
			// tears down the streams those sections own.
			if m.currentSection != domain.SectionContainers {
				m.stopLogStream()
			} else {
				m.syncContainerSelection()
			}
			if m.currentSection != domain.SectionEvents {
				m.stopEventStream()
			}
			cmds = append(cmds, m.refreshCurrentSectionCmd())
		}
		return m, tea.Batch(cmds...)
	}

	wx := x - layout.SidebarWidth // workspace box x (sidebar box is SidebarWidth-2 wide + 2 for border+padding)
	// Workspace box has border(1) + padding(1) = 2 chars before content.
	// Tab bar is rendered at workspace content x=0, so adjust wx by -2.
	contentX := wx - 2
	if contentX < 0 {
		contentX = 0
	}

	if m.currentSection == domain.SectionContainers {
		// Container tabs sit on terminal row 2.
		if y == 2 {
			if cmd := m.sectionTabClick(contentX); cmd != nil {
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}
		switch m.currentTab {
		case domain.TabDetails:
			if idx := m.visibleListIndex(len(m.containers), y, 6, m.selectedIdx); idx >= 0 {
				m.currentFocus = domain.FocusWorkspace
				m.selectedIdx = idx
				m.refreshSelectedContainerID()
				m.clampSelection(len(m.containers))
				cmds = append(cmds, m.loadContainerTabContentCmd())
			}
		case domain.TabTop:
			if idx := m.visibleListIndex(len(m.activeProcesses), y, 6, m.selectedProcIdx); idx >= 0 {
				m.currentFocus = domain.FocusWorkspace
				m.selectedProcIdx = idx
			}
		case domain.TabDiagnostics:
			m.currentFocus = domain.FocusWorkspace
			if idx := m.netConnRowIndex(y); idx >= 0 {
				m.netConnSel = idx
				m.clampNetConnView(len(m.netConnFiltered()))
			}
		case domain.TabFiles:
			paneWidth := (layout.WorkspaceWidth - 4) / 2
			if contentX < paneWidth {
				m.currentFocus = domain.FocusFilePaneLocal
				if idx := m.visibleListIndex(len(m.localFiles), y, 8, m.selectedLocalIdx); idx >= 0 {
					m.selectedLocalIdx = idx
					// Check for double-click on directory
					if m.isDoubleClick(x, y, domain.FocusFilePaneLocal) && idx < len(m.localFiles) && m.localFiles[idx].IsDir {
						f := m.localFiles[idx]
						if f.Name == ".." {
							m.localPath = filepath.Dir(m.localPath)
						} else {
							m.localPath = filepath.Join(m.localPath, f.Name)
						}
						m.selectedLocalIdx = 0
						m.clearFileSelections()
						cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
					}
				}
			} else {
				m.currentFocus = domain.FocusFilePaneContainer
				if idx := m.visibleListIndex(len(m.containerFiles), y, 8, m.selectedContIdx); idx >= 0 {
					m.selectedContIdx = idx
					// Check for double-click on directory
					if m.isDoubleClick(x, y, domain.FocusFilePaneContainer) && idx < len(m.containerFiles) && m.containerFiles[idx].IsDir && len(m.containers) > m.selectedIdx {
						f := m.containerFiles[idx]
						c := m.containers[m.selectedIdx]
						if f.Name == ".." {
							m.containerPath = filepath.Dir(m.containerPath)
						} else {
							m.containerPath = filepath.Join(m.containerPath, f.Name)
						}
						m.selectedContIdx = 0
						m.containerSelection = nil
						cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
					}
				}
			}
		default:
			m.currentFocus = domain.FocusWorkspace
		}
		return m, tea.Batch(cmds...)
	}

	// Tab bars of the other tabbed sections sit on terminal row 2 as well.
	if y == 2 {
		switch m.currentSection {
		case domain.SectionImages, domain.SectionVolumes, domain.SectionCompose:
			if cmd := m.sectionTabClick(contentX); cmd != nil {
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}
	}

	// System: the workspace is a scrolled block, so the last render recorded
	// which terminal row each Actions-hub entry landed on.
	if m.currentSection == domain.SectionSystem {
		m.currentFocus = domain.FocusWorkspace
		if idx, ok := m.systemActionRows[y]; ok {
			m.selectedIdx = idx
			if cmd := m.launchSystemAction(idx); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		return m, tea.Batch(cmds...)
	}

	// Diagnostics renders a dashboard above its actions hub, so the rows the hub
	// landed on are taken from the last render. Events is a live stream and only
	// takes focus.
	if m.currentSection == domain.SectionDiagnostics || m.currentSection == domain.SectionEvents {
		m.currentFocus = domain.FocusWorkspace
		if idx, ok := m.diagnosticActionRows[y]; ok && m.currentSection == domain.SectionDiagnostics {
			m.selectedIdx = idx
			m.diagnosticSel = idx
		}
		return m, tea.Batch(cmds...)
	}

	// Plain list sections: table header occupies rows 2-3, data rows from 4.
	// For tabbed sections (Images/Volumes/Compose), tab bar is row 2, blank row 3,
	// table header row 4, data rows from 5.
	n := 0
	dataTop := 4
	switch m.currentSection {
	case domain.SectionImages:
		n = len(m.images)
		dataTop = 5
	case domain.SectionNetworks:
		n = len(m.networks)
	case domain.SectionVolumes:
		n = len(m.volumes)
		dataTop = 5
	case domain.SectionCompose:
		n = len(m.compose)
		dataTop = 5
	}
	if idx := m.visibleListIndex(n, y, dataTop, m.selectedIdx); idx >= 0 {
		m.currentFocus = domain.FocusWorkspace
		m.selectedIdx = idx
	}
	return m, tea.Batch(cmds...)
}

// visibleListIndex maps a terminal row inside a table to the corresponding
// item index, accounting for the list's current scroll offset. dataTop is the
// terminal row of the first visible data row. It returns -1 when the click is
// above the data area or outside the list bounds.
func (m *Model) visibleListIndex(total, y, dataTop, selectedIdx int) int {
	if total <= 0 || y < dataTop {
		return -1
	}
	maxLines := m.tableView.height - 2
	if maxLines < 1 {
		maxLines = 10
	}
	startIdx := calculateScrollOffset(selectedIdx, total, maxLines)
	idx := startIdx + (y - dataTop)
	if idx < 0 || idx >= total {
		return -1
	}
	return idx
}

// isDoubleClick detects a double-click within 300ms on the same pane and position.
func (m *Model) isDoubleClick(x, y int, pane domain.FocusArea) bool {
	now := time.Now()
	if now.Sub(m.lastClickTime) < 300*time.Millisecond &&
		m.lastClickX == x && m.lastClickY == y && m.lastClickPane == pane {
		m.lastClickTime = time.Time{} // reset to avoid triple-click
		return true
	}
	m.lastClickTime = now
	m.lastClickX = x
	m.lastClickY = y
	m.lastClickPane = pane
	return false
}

// handleTabClick returns the tab whose rendered label contains the
// workspace-content-relative x coordinate, walking tabs left to right with a
// one-column gap to mirror the tab-bar renderer. Generic over the section tab
// type; the caller supplies the label-width probe so hit-testing can never
// drift from what is drawn.
func handleTabClick[T comparable](wx int, tabs []T, active T, width func(T, bool) int) (T, bool) {
	var zero T
	if wx < 0 {
		return zero, false
	}
	pos := 0
	for _, t := range tabs {
		w := width(t, t == active)
		if wx >= pos && wx < pos+w {
			return t, true
		}
		pos += w + 1
	}
	return zero, false
}

// tabWidthFor measures a section tab label with the active/inactive styles.
func (m *Model) tabWidthFor(label string, active bool) int {
	if active {
		return lipgloss.Width(m.styles.TabActive.Render(label))
	}
	return lipgloss.Width(m.styles.TabInactive.Render(label))
}

// sectionTabClick handles a row-2 click for the current tabbed section and
// returns a reload command when the tab changed.
func (m *Model) sectionTabClick(contentX int) tea.Cmd {
	switch m.currentSection {
	case domain.SectionContainers:
		prev := m.currentTab
		if t, ok := handleTabClick(contentX, domain.ContainerTabs(), prev,
			func(t domain.ContainerTab, on bool) int { return m.tabWidthFor(t.String(), on) }); ok {
			m.currentTab = t
			if t != prev {
				m.refreshSelectedContainerID()
				m.clearFileSelections()
				if t == domain.TabFiles {
					m.currentFocus = domain.FocusFilePaneLocal
				} else {
					m.currentFocus = domain.FocusWorkspace
				}
				return m.loadContainerTabContentCmd()
			}
		}
	case domain.SectionImages:
		prev := m.imageTab
		if t, ok := handleTabClick(contentX, domain.ImageTabs(), prev,
			func(t domain.ImageTab, on bool) int { return m.tabWidthFor(t.String(), on) }); ok && t != prev {
			m.imageTab = t
			return m.loadImageTabContentCmd()
		}
	case domain.SectionVolumes:
		prev := m.volumeTab
		if t, ok := handleTabClick(contentX, domain.VolumeTabs(), prev,
			func(t domain.VolumeTab, on bool) int { return m.tabWidthFor(t.String(), on) }); ok && t != prev {
			m.volumeTab = t
			return m.loadVolumeTabContentCmd()
		}
	case domain.SectionCompose:
		prev := m.composeTab
		if t, ok := handleTabClick(contentX, domain.ComposeTabs(), prev,
			func(t domain.ComposeTab, on bool) int { return m.tabWidthFor(t.String(), on) }); ok && t != prev {
			m.composeTab = t
			return m.loadComposeTabContentCmd()
		}
	}
	return nil
}

// handleModalMouse handles clicks inside an open modal. Confirm modals get
// distinct Confirm/Cancel halves; text-input modals focus the clicked field.
func (m *Model) handleModalMouse(x, y int) tea.Cmd {
	switch m.activeModal {
	case domain.ModalConfirm:
		if x < m.termWidth/2 {
			m.confirmData.ActiveButton = 0
			m.activeModal = domain.ModalNone
			return m.executeConfirmAction()
		} else {
			m.confirmData.ActiveButton = 1
			m.activeModal = domain.ModalNone
		}
	case domain.ModalRunContainer, domain.ModalCreateNetwork, domain.ModalCreateVolume, domain.ModalLimits,
		domain.ModalSaveLog, domain.ModalPullImage, domain.ModalScaleCompose, domain.ModalMoveFile:
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		n := len(m.modalInputs)
		if n == 0 {
			return nil
		}
		// The form content is vertically centered. It is composed of: a title
		// line, a blank line, the N field lines, a blank line and the hint
		// line, i.e. N+4 lines total.
		boxTop := (m.termHeight - (n + 4)) / 2
		fieldTop := boxTop + 2
		if y >= fieldTop && y < fieldTop+n {
			m.focusModalField(y - fieldTop)
		}
	case domain.ModalCleanup:
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		n := len(m.modalInputs) // 4 text fields
		if n == 0 {
			return nil
		}
		// Form has: title(1) + blank(1) + 4 text fields + blank(1) + "Options:" label(1) + 5 checkboxes + blank(1) + hint(1) = 15 lines
		boxTop := (m.termHeight - 15) / 2
		fieldTop := boxTop + 2
		// Text fields (0-3)
		if y >= fieldTop && y < fieldTop+n {
			m.focusModalField(y - fieldTop)
		}
		// Checkboxes (4-8) - they start at fieldTop + 4 (text fields) + 1 (blank) + 1 (Options label) = fieldTop + 6
		checkboxTop := fieldTop + 6
		if y >= checkboxTop && y < checkboxTop+5 {
			m.formActiveField = 4 + (y - checkboxTop)
		}
	case domain.ModalEditFile, domain.ModalEditEnv:
		// Focus the textarea so keyboard editing works after a mouse click.
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		m.modalTextArea.Focus()
	}
	return nil
}

// executeConfirmAction performs the action stored in confirmData (mirrors the
// Enter/Confirm path of handleModalKeys for the domain.ModalConfirm case). It is the
// single source of truth for confirm-modal actions: both the keyboard (Enter/y)
// and the mouse (click Confirm) paths route through it so a missing case here
// would break every confirm action.
func (m *Model) executeConfirmAction() tea.Cmd {
	var cmds []tea.Cmd
	switch m.confirmData.Action {
	case domain.ActionRemoveContainer:
		cmds = append(cmds, m.startOp("Removing container "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.RemoveContainerCmd(m.confirmData.TargetID))
	case domain.ActionRemoveImage:
		cmds = append(cmds, m.startOp("Removing image "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.RemoveImageCmd(m.confirmData.TargetID))
	case domain.ActionRemoveVolume:
		// TargetID carries a comma-separated list when the orphan-volumes modal
		// confirmed a multi-selection.
		names := strings.Split(m.confirmData.TargetID, ",")
		cmds = append(cmds, m.startOp("Removing volume "+m.confirmData.TargetName))
		if len(names) > 1 {
			cmds = append(cmds, m.dockerService.RemoveVolumesCmd(names))
		} else {
			cmds = append(cmds, m.dockerService.RemoveVolumeCmd(m.confirmData.TargetID))
		}
	case domain.ActionPruneSystem:
		cmds = append(cmds, m.startOperation("Pruning Docker resources", m.dockerService.PruneSystemCmd()))
	case domain.ActionKillProcess:
		if len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			cmds = append(cmds, m.startOp("Killing process "+m.confirmData.TargetName))
			cmds = append(cmds, m.dockerService.KillContainerProcessCmd(c.ID, m.confirmData.TargetID))
		}
	case domain.ActionOverwriteFile:
		return m.executeOverwriteAction()
	case domain.ActionDeleteSelection:
		cmds = append(cmds, m.startOp("Deleting selection"))
		cmds = append(cmds, m.deletePendingCmd())
		m.pendingDeletes = nil
	case domain.ActionPruneBuildxSourceCache:
		cmds = append(cmds, m.startOperation("Cleaning build cache", m.dockerService.PruneBuildxSourceCacheCmd()))
	case domain.ActionPruneBuildxAll:
		cmds = append(cmds, m.startOperation("Cleaning all build cache", m.dockerService.PruneBuildxAllCmd()))
	case domain.ActionOpenCleanupForm:
		m.openCleanupForm()
	case domain.ActionUpdateImage:
		cmds = append(cmds, m.startOperation("Updating all images", m.dockerService.UpdateAllImagesCmd()))
	case domain.ActionRestartAll:
		cmds = append(cmds, m.startOp("Restarting all containers"))
		cmds = append(cmds, m.dockerService.RestartAllContainersCmd())
	
		case domain.ActionPruneOrphanVolumes:
		cmds = append(cmds, m.startOp("Pruning orphan volumes"))
		cmds = append(cmds, m.dockerService.PruneOrphanVolumesCmd())

	case domain.ActionManageRuntime:
		// Batch the runtime-maintenance commands. The confirm modal already
		// showed the risk + what is preserved, so this reuses the existing
		// commands rather than inventing a new one.
		cmds = append(cmds, m.startOp("Managing runtime (restart all, prune stopped/orphan)"))
		cmds = append(cmds, m.dockerService.RestartAllContainersCmd())
		cmds = append(cmds, m.dockerService.RemoveStoppedContainersCmd())
		cmds = append(cmds, m.dockerService.PruneNetworksCmd())
		cmds = append(cmds, m.dockerService.PruneOrphanVolumesCmd())

	// --- Phase 1 container lifecycle ---
	case domain.ActionPauseContainer:
		cmds = append(cmds, m.startOp("Pausing "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ContainerPauseCmd(m.confirmData.TargetID))
	case domain.ActionUnpauseContainer:
		cmds = append(cmds, m.startOp("Unpausing "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ContainerUnpauseCmd(m.confirmData.TargetID))
	case domain.ActionRecreateContainer:
		cmds = append(cmds, m.startOp("Recreating "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ContainerRecreateCmd(m.confirmData.TargetID))
	case domain.ActionExportContainer:
		path := filepath.Join(userHomeDir(), m.confirmData.TargetName+".tar")
		cmds = append(cmds, m.startOp("Exporting "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ContainerExportCmd(m.confirmData.TargetID, path))

	// --- Phase 1 image lifecycle ---
	
	case domain.ActionRemoveDangling:
		cmds = append(cmds, m.startOp("Removing dangling images"))
		cmds = append(cmds, m.dockerService.RemoveDanglingCmd())
	case domain.ActionRemoveUnused:
		cmds = append(cmds, m.startOp("Removing unused images"))
		cmds = append(cmds, m.dockerService.RemoveUnusedCmd(0))

	// --- Phase 1 volume data operations ---
	case domain.ActionBackupVolume:
		cmds = append(cmds, m.startOp("Backing up volume "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.VolumeBackupCmd(m.confirmData.TargetID, ""))
	case domain.ActionRestoreVolume:
		cmds = append(cmds, m.startOp("Restoring volume "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.VolumeRestoreCmd(m.confirmData.TargetID, ""))

	// --- Phase 1 compose lifecycle ---
	case domain.ActionComposeRecreate:
		cmds = append(cmds, m.startOp("Recreating stack "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ComposeRecreateCmd(m.confirmData.TargetID, m.confirmData.ConfigPath))
	case domain.ActionComposePull:
		cmds = append(cmds, m.startOp("Pulling images for "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ComposePullCmd(m.confirmData.TargetID, m.confirmData.ConfigPath))
	case domain.ActionComposeBuild:
		cmds = append(cmds, m.startOp("Building stack "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ComposeBuildCmd(m.confirmData.TargetID, m.confirmData.ConfigPath))
	case domain.ActionComposeUpdate:
		cmds = append(cmds, m.startOp("Updating stack "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ComposeUpdateCmd(m.confirmData.TargetID, m.confirmData.ConfigPath))
	case domain.ActionComposeWatch:
		cmds = append(cmds, m.startOp("Starting compose watch for "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ComposeWatchCmd(m.confirmData.TargetID, m.confirmData.ConfigPath))
	case domain.ActionRunCleanupPolicy:
		cmds = append(cmds, m.runCleanupPolicyCmd(m.confirmData.TargetID)...)
	}
	return tea.Batch(cmds...)
}

// runCleanupPolicyCmd translates a persisted cleanup policy into the matching
// prune commands. It is only ever invoked AFTER an explicit confirm (the UI
// always shows a dry-run estimate first), so it never deletes silently.
func (m *Model) runCleanupPolicyCmd(id string) []tea.Cmd {
	var cmds []tea.Cmd
	var p *domain.CleanupPolicy
	for i := range m.cleanupPolicies {
		if m.cleanupPolicies[i].ID == id {
			p = &m.cleanupPolicies[i]
			break
		}
	}
	if p == nil {
		return cmds
	}
	if p.HasScope(domain.ScopeSystem) {
		cmds = append(cmds, m.startOp("Running cleanup policy: system prune"))
		cmds = append(cmds, m.dockerService.PruneSystemCmd())
	}
	if p.HasScope(domain.ScopeImages) {
		cmds = append(cmds, m.startOp("Running cleanup policy: prune images"))
		cmds = append(cmds, m.dockerService.RemoveUnusedCmd(0))
	}
	if p.HasScope(domain.ScopeBuildx) {
		cmds = append(cmds, m.startOp("Running cleanup policy: rotate build cache"))
		cmds = append(cmds, m.dockerService.PruneBuildxAllCmd())
	}
	if p.HasScope(domain.ScopeVolumes) {
		cmds = append(cmds, m.startOp("Running cleanup policy: prune orphan volumes"))
		cmds = append(cmds, m.dockerService.PruneOrphanVolumesCmd())
	}
	return cmds
}

// openCleanupForm opens the configurable disk-cleanup modal.
func (m *Model) openCleanupForm() {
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

// executeOverwriteAction performs the file operation after user confirms overwrite.
func (m *Model) executeOverwriteAction() tea.Cmd {
	var cmds []tea.Cmd
	src := m.confirmData.SrcPath
	dst := m.confirmData.DstPath
	isContainer := m.confirmData.IsContainer
	isMove := m.confirmData.IsMove
	containerID := m.confirmData.ContainerID

	if isContainer && containerID != "" && len(m.containers) > m.selectedIdx {
		c := m.containers[m.selectedIdx]
		if isMove {
			cmd := m.dockerService.RenameContainerPathCmd(c.ID, src, filepath.Base(dst))
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Moving %s → %s", filepath.Base(src), filepath.Base(dst))))
			cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
		} else {
			// Copy container -> local or local -> container
			if m.confirmData.IsMove { // This is actually copy for container
				cmd := m.dockerService.DownloadFromContainerCmd(c.ID, src, filepath.Dir(dst))
				cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Copying %s → local", filepath.Base(src))))
			} else {
				cmd := m.dockerService.UploadToContainerCmd(c.ID, src, filepath.Dir(dst))
				cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Copying %s → container", filepath.Base(src))))
			}
		}
	} else {
		// Local file operations
		if isMove {
			cmd := m.dockerService.RenameLocalPathCmd(src, filepath.Base(dst))
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Moving %s → %s", filepath.Base(src), filepath.Base(dst))))
			cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
		} else {
			// For local copy, we'd need a copy command - for now just use rename as move
			cmd := m.dockerService.RenameLocalPathCmd(src, filepath.Base(dst))
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Moving %s → %s", filepath.Base(src), filepath.Base(dst))))
			cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) submitModal() tea.Cmd {
	var cmds []tea.Cmd
	switch m.activeModal {
	case domain.ModalRunContainer:
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		return m.dockerService.RunContainerCmd(m.runForm)
	case domain.ModalCreateNetwork:
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		return m.dockerService.CreateNetworkCmd(m.createNetForm)
	case domain.ModalCreateVolume:
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		return m.dockerService.CreateVolumeCmd(m.createVolForm)
	case domain.ModalLimits:
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		return m.dockerService.UpdateContainerLimitsCmd(m.limitsForm, m.systemStats.TotalMemory)
	case domain.ModalSaveLog:
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		expandedDir := normalizeUserPath(m.saveLogForm.Directory)
		expandedFile := normalizeUserPath(m.saveLogForm.FileName)
		fullPath := filepath.Join(expandedDir, expandedFile)
		// One prompt serves three destinations: container logs, a .env export
		// (2.3) and the diagnostic report (2.5).
		switch m.saveLogForm.Kind {
		case saveKindEnv:
			return WriteEnvFileCmd(fullPath, m.envVarsForSave(m.saveLogForm.ContainerID))
		case saveKindReport:
			return m.saveReportToPathCmd(fullPath)
		}
		return m.dockerService.SaveContainerLogsToFileCmd(m.saveLogForm.ContainerID, fullPath)
	case domain.ModalPullImage:
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		cmds = append(cmds, m.startOp(fmt.Sprintf("Pulling image '%s'", m.pullImageForm.ImageName)))
		cmds = append(cmds, m.dockerService.PullImageCmd(m.pullImageForm))
		return tea.Batch(cmds...)
	case domain.ModalScaleCompose:
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		cmds = append(cmds, m.startOp(fmt.Sprintf("Scaling service '%s' to %s replicas", m.scaleComposeForm.ServiceName, m.scaleComposeForm.Replicas)))
		cmds = append(cmds, m.dockerService.ScaleComposeServiceCmd(m.scaleComposeForm))
		return tea.Batch(cmds...)
	case domain.ModalMoveFile:
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		oldName := filepath.Base(m.moveFileForm.OldPath)
		newName := m.moveFileForm.NewName
		if m.moveFileForm.IsContainer && len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			cmd := m.dockerService.RenameContainerPathCmd(c.ID, m.moveFileForm.OldPath, newName)
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Renaming %s → %s", oldName, newName)))
			cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
		} else {
			// Check if destination file already exists (local move)
			dstPath := normalizeUserPath(filepath.Join(filepath.Dir(m.moveFileForm.OldPath), newName))
			if _, err := os.Stat(dstPath); err == nil {
				// File exists, show overwrite confirmation
				m.confirmData = domain.ConfirmModalData{
					Title:       "File Exists",
					Message:     fmt.Sprintf("File '%s' already exists. Overwrite?", newName),
					Action:      domain.ActionOverwriteFile,
					TargetName:  newName,
					IsDangerous: true,
					SrcPath:     normalizeUserPath(m.moveFileForm.OldPath),
					DstPath:     dstPath,
					IsContainer: false,
					IsMove:      true,
				}
				m.activeModal = domain.ModalConfirm
				return nil
			}
			cmd := m.dockerService.RenameLocalPathCmd(normalizeUserPath(m.moveFileForm.OldPath), newName)
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Moving %s → %s", oldName, newName)))
			cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
		}
		return tea.Batch(cmds...)

	case domain.ModalRenameContainer:
		m.closeFormModal()
		newName := strings.TrimSpace(m.renameForm.NewName)
		if newName == "" || newName == m.renameForm.OldName {
			return nil
		}
		cmds = append(cmds, m.startOp("Renaming container "+m.renameForm.OldName))
		cmds = append(cmds, m.dockerService.ContainerRenameCmd(m.renameForm.ContainerID, newName))
		return tea.Batch(cmds...)

	case domain.ModalCommitContainer:
		m.closeFormModal()
		repo := strings.TrimSpace(m.commitForm.Repository)
		if repo == "" {
			return m.setStatus("Commit cancelled: repository is required")
		}
		cmds = append(cmds, m.startOp("Committing "+m.commitForm.ContainerName))
		cmds = append(cmds, m.dockerService.ContainerCommitCmd(m.commitForm.ContainerID, repo, strings.TrimSpace(m.commitForm.Tag)))
		return tea.Batch(cmds...)

	case domain.ModalImageTag:
		m.closeFormModal()
		target := strings.TrimSpace(m.imageTagForm.Target)
		if target == "" {
			return m.setStatus("Tag cancelled: target is required")
		}
		cmds = append(cmds, m.startOp("Tagging "+m.imageTagForm.SourceTag+" → "+target))
		cmds = append(cmds, m.dockerService.ImageTagCmd(m.imageTagForm.SourceID, target))
		return tea.Batch(cmds...)

	case domain.ModalImagePush:
		m.closeFormModal()
		ref := strings.TrimSpace(m.imagePushForm.Reference)
		if ref == "" {
			return m.setStatus("Push cancelled: reference is required")
		}
		cmds = append(cmds, m.startOp("Pushing "+ref))
		cmds = append(cmds, m.dockerService.ImagePushCmd(ref))
		return tea.Batch(cmds...)

	case domain.ModalLogFilter:
		// Level accepts the /e, /w, /j shorthands from the modal hint.
		level, jsonMode := normalizeLogLevelInput(m.logFilterForm.Level)
		tailChanged := strings.TrimSpace(m.logFilterForm.TailN) != strings.TrimSpace(m.logFilter.TailN)
		sinceChanged := strings.TrimSpace(m.logFilterForm.Since) != strings.TrimSpace(m.logFilter.Since)
		untilChanged := strings.TrimSpace(m.logFilterForm.Until) != strings.TrimSpace(m.logFilter.Until)
		m.logFilter.TailN = strings.TrimSpace(m.logFilterForm.TailN)
		m.logFilter.Since = strings.TrimSpace(m.logFilterForm.Since)
		m.logFilter.Until = strings.TrimSpace(m.logFilterForm.Until)
		m.logFilter.Level = level
		m.logFilter.Regex = strings.TrimSpace(m.logFilterForm.Regex)
		if jsonMode {
			m.logFilter.JSONMode = true
		}
		m.closeFormModal()
		m.setLogsContent()
		if m.logSearchQuery != "" {
			m.recomputeLogSearch()
		}
		// Tail/since/until are daemon-side, so they need a fresh stream.
		if tailChanged || sinceChanged || untilChanged {
			if c := m.restartLogStreamForFilter(); c != nil {
				cmds = append(cmds, c)
			}
		}
		return tea.Batch(cmds...)

	case domain.ModalEventsFilter:
		m.eventFilterOpts = docker.EventsFilterOpts{
			Container: strings.TrimSpace(m.eventsFilterForm.Container),
			Image:     strings.TrimSpace(m.eventsFilterForm.Image),
			Network:   strings.TrimSpace(m.eventsFilterForm.Network),
			Volume:    strings.TrimSpace(m.eventsFilterForm.Volume),
			Service:   strings.TrimSpace(m.eventsFilterForm.Service),
			Type:      strings.TrimSpace(m.eventsFilterForm.Type),
		}
		m.closeFormModal()
		m.events = nil
		m.updateCounts()
		return m.restartEventStream()

	case domain.ModalDockerfile:
		m.closeFormModal()
		path := normalizeUserPath(m.dockerfilePath)
		data, err := os.ReadFile(path)
		if err != nil {
			m.activeModal = domain.ModalInspect
			m.inspectTitle = "Dockerfile Analysis: " + path
			m.inspectContent = "Could not read Dockerfile: " + err.Error()
			return nil
		}
		m.activeModal = domain.ModalInspect
		m.inspectTitle = "Dockerfile Analysis: " + path
		m.inspectContent = docker.FormatDockerfileReport(string(data))
		return nil

	case domain.ModalAlerts:
		m.closeFormModal()
		if v, err := strconv.ParseFloat(strings.TrimSpace(m.alertFields[0]), 64); err == nil {
			m.thresholds.DiskUsagePct = v
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(m.alertFields[1]), 64); err == nil {
			m.thresholds.MemUsagePct = v
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(m.alertFields[2]), 64); err == nil {
			m.thresholds.DockerStoragePct = v
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(m.alertFields[3]), 64); err == nil {
			m.thresholds.BuildCacheBytes = int64(v * 1024 * 1024 * 1024)
		}
		m.savePrefs()
		m.statusNotification = "Alert thresholds updated and saved"
		return nil
	}
	return nil
}

// closeFormModal dismisses the active text-input modal and resets its state.
func (m *Model) closeFormModal() {
	m.activeModal = domain.ModalNone
	m.modalInputs = nil
	m.lastModalInit = domain.ModalNone
	m.formActiveField = 0
}

// normalizeLogLevelInput maps the /e, /w, /j shorthands (and plain level names)
// onto a level threshold plus the JSON-pretty-print toggle.
func normalizeLogLevelInput(in string) (level string, jsonMode bool) {
	switch strings.ToLower(strings.TrimSpace(in)) {
	case "/e", "e", "err", "error":
		return "error", false
	case "/w", "w", "warn", "warning":
		return "warn", false
	case "/j", "j", "json":
		return "", true
	case "i", "info":
		return "info", false
	case "d", "debug":
		return "debug", false
	case "":
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(in)), false
}

// restartEventStream tears down any running events listener and starts a fresh
// one using the current filter selection.
func (m *Model) restartEventStream() tea.Cmd {
	m.stopEventStream()
	m.eventStreamGen++
	gen := m.eventStreamGen
	stop := make(chan struct{})
	m.eventStopCh = stop
	opts := m.buildEventsOptions()
	return m.dockerService.StreamEventsCmd(stop, gen, opts)
}

func (m *Model) submitTextArea() tea.Cmd {
	switch m.activeModal {
	case domain.ModalEditEnv:
		// The value must be read before the textarea is reset, otherwise the
		// saved content is always empty.
		content := m.modalTextArea.Value()
		m.activeModal = domain.ModalNone
		m.modalTextArea = textarea.Model{}
		m.lastModalInit = domain.ModalNone
		if len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			fileName := fmt.Sprintf("%s.env", c.Name)
			if err := os.WriteFile(fileName, []byte(strings.TrimSpace(content)), 0644); err != nil {
				return func() tea.Msg { return docker.ActionResultMsg{Err: fmt.Errorf("failed to save env: %w", err)} }
			}
			return func() tea.Msg { return docker.ActionResultMsg{Message: "Environment saved to " + fileName} }
		}
		return func() tea.Msg { return docker.ActionResultMsg{Message: "No container selected; environment not saved"} }
	case domain.ModalEditFile:
		content := m.modalTextArea.Value()
		m.activeModal = domain.ModalNone
		m.modalTextArea = textarea.Model{}
		m.lastModalInit = domain.ModalNone
		cID := ""
		if m.editFileForm.IsContainer && len(m.containers) > m.selectedIdx {
			cID = m.containers[m.selectedIdx].ID
		}
		cmd := m.dockerService.SaveFileContentCmd(m.editFileForm.FilePath, content, m.editFileForm.IsContainer, cID)
		// A file edited from the volume browser returns to the listing.
		m.returnToVolumeBrowse(domain.ModalEditFile)
		return cmd
	}
	return nil
}

func (m *Model) handleModalKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()

	if key == "esc" {
		// A sub-prompt of the env manager cancels itself first, so Esc does not
		// throw away the whole working set.
		if m.activeModal == domain.ModalEnvManager && m.envManager.Mode != EnvInputNone {
			m.envManager.Mode = EnvInputNone
			m.envManager.Input = ""
			return nil
		}
		prev := m.activeModal
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.modalTextArea = textarea.Model{}
		m.lastModalInit = domain.ModalNone
		m.returnToVolumeBrowse(prev)
		return nil
	}

	if m.isTextInputModal() {
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		return m.handleFormModalKeys(msg)
	}
	if m.isTextAreaModal() {
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		return m.handleTextAreaModalKeys(msg)
	}

	switch m.activeModal {
	case domain.ModalConfirm:
		switch key {
		case "left", "h", "right", "l":
			if m.confirmData.ActiveButton == 0 {
				m.confirmData.ActiveButton = 1
			} else {
				m.confirmData.ActiveButton = 0
			}
		case "n":
			m.confirmData.ActiveButton = 1
			m.activeModal = domain.ModalNone
		case "enter", "y":
			if m.confirmData.ActiveButton == 1 {
				m.activeModal = domain.ModalNone
				return nil
			}
			m.activeModal = domain.ModalNone
			return m.executeConfirmAction()
		}

	case domain.ModalSelectContainer:
		switch key {
		case "up", "k":
			if m.modalContainerSelect > 0 {
				m.modalContainerSelect--
			}
		case "down", "j":
			if m.modalContainerSelect < len(m.containers)-1 {
				m.modalContainerSelect++
			}
		case "enter":
			m.selectedIdx = m.modalContainerSelect
			if m.selectedIdx >= 0 && m.selectedIdx < len(m.containers) {
				m.selectedContainerID = m.containers[m.selectedIdx].ID
			}
			m.activeModal = domain.ModalNone
			return m.loadContainerTabContentCmd()
		}

	case domain.ModalCleanup:
		// Handle ALL navigation for cleanup modal (text fields 0-3 + checkboxes 4-8)
		// This avoids the issue where handleFormModalKeys only cycles through modalInputs (4 fields)
		switch key {
		case "tab", "down":
			if m.formActiveField < 4 && len(m.modalInputs) > 0 {
				m.modalInputs[m.formActiveField].Blur()
			}
			m.formActiveField = (m.formActiveField + 1) % 9
			if m.formActiveField <= 3 {
				m.focusModalField(m.formActiveField)
			}
		case "up":
			if m.formActiveField < 4 && len(m.modalInputs) > 0 {
				m.modalInputs[m.formActiveField].Blur()
			}
			m.formActiveField = (m.formActiveField + 8) % 9
			if m.formActiveField <= 3 {
				m.focusModalField(m.formActiveField)
			}
		case "enter":
			if m.formActiveField <= 3 {
				m.syncInputsToForm()
			}
			return m.executeCleanup()
		case "esc":
			m.activeModal = domain.ModalNone
			m.modalInputs = nil
			m.lastModalInit = domain.ModalNone
			return nil
		case " ":
			if m.formActiveField >= 4 {
				m.toggleCleanupField()
			} else if len(m.modalInputs) > 0 {
				m.updateFormField(&m.cleanupForm.ProjectName, &m.cleanupForm.ReservedSpace, &m.cleanupForm.BuildCacheMaxAge, &m.cleanupForm.Until, nil, " ", false)
			}
		default:
			if len([]rune(key)) == 1 && m.formActiveField <= 3 {
				if len(m.modalInputs) > 0 {
					var cmd tea.Cmd
					m.modalInputs[m.formActiveField], cmd = m.modalInputs[m.formActiveField].Update(msg)
					m.syncInputsToForm()
					return cmd
				}
			}
		}

	case domain.ModalInspect, domain.ModalViewFile:
		if key == "q" || key == "esc" {
			prev := m.activeModal
			m.activeModal = domain.ModalNone
			m.returnToVolumeBrowse(prev)
			return nil
		}
		var vpCmd tea.Cmd
		m.inspectViewport, vpCmd = m.inspectViewport.Update(msg)
		return vpCmd

	case domain.ModalConnectivity:
		if key == "q" || key == "esc" {
			m.activeModal = domain.ModalNone
		}
		return nil

	case domain.ModalDiagnosticReport:
		switch key {
		case "q", "esc":
			m.activeModal = domain.ModalNone
			return nil
		case "s":
			// Ask for the destination path (default ~/dockerman-diagnostic-*.txt)
			// instead of writing silently.
			return m.openSaveReportPrompt()
		case "S":
			// Quick save straight to the default path.
			m.activeModal = domain.ModalNone
			return m.saveDiagnosticReportCmd()
		}
		var vpCmd tea.Cmd
		m.inspectViewport, vpCmd = m.inspectViewport.Update(msg)
		return vpCmd

	case domain.ModalDiff:
		return m.handleDiffKeys(key)

	case domain.ModalEnvManager:
		return m.handleEnvManagerKeys(msg)

	case domain.ModalOrphanVolumes:
		switch key {
		case "up", "k":
			if m.orphanSel > 0 {
				m.orphanSel--
			}
		case "down", "j":
			if m.orphanSel < len(m.orphanVolumes)-1 {
				m.orphanSel++
			}
		case " ":
			if m.orphanSelected == nil {
				m.orphanSelected = map[int]bool{}
			}
			m.orphanSelected[m.orphanSel] = !m.orphanSelected[m.orphanSel]
		case "a":
			if m.orphanSelected == nil {
				m.orphanSelected = map[int]bool{}
			}
			// Toggle the whole set: select all, or clear when already complete.
			allMarked := len(m.orphanSelected) > 0
			for i := range m.orphanVolumes {
				if !m.orphanSelected[i] {
					allMarked = false
					break
				}
			}
			for i := range m.orphanVolumes {
				m.orphanSelected[i] = !allMarked
			}
		case "b":
			// Browse is reachable from the orphan list as well as the Volumes
			// section, so a volume can be inspected before it is removed.
			if m.orphanSel >= 0 && m.orphanSel < len(m.orphanVolumes) {
				return m.openVolumeBrowse(m.orphanVolumes[m.orphanSel].Name)
			}
			m.statusNotification = "No orphan volume selected"
			return nil
		case "B", "Z", "X":
			if cmd := m.orphanVolumeDataAction(key); cmd != nil {
				return cmd
			}
			return nil
		case "r", "enter":
			names := m.markedOrphanNames()
			if len(names) == 0 {
				m.statusNotification = "No orphan volumes selected"
				return nil
			}
			m.activeModal = domain.ModalConfirm
			m.confirmData = domain.ConfirmModalData{
				Title:       "Remove Orphan Volumes",
				Message:     fmt.Sprintf("Remove %d orphan volume(s)? This deletes their data permanently.", len(names)),
				Action:      domain.ActionRemoveVolume,
				TargetID:    strings.Join(names, ","),
				TargetName:  fmt.Sprintf("%d orphan volume(s)", len(names)),
				IsDangerous: true,
				Risk:        domain.RiskAggressive,
				ShowRisk:    true,
				WhatFrees:   "Volumes that no container mounts, and all data inside them.",
				WhatKeeps:   "Every volume still mounted by a container.",
			}
		}
		return nil

	case domain.ModalVolumeBrowse:
		return m.handleVolumeBrowseKeys(key)

	case domain.ModalComposeService:
		switch key {
		case "q", "esc":
			m.activeModal = domain.ModalNone
			m.composeServiceView = nil
		case "up", "k":
			if m.composeServiceSel > 0 {
				m.composeServiceSel--
			}
		case "down", "j":
			if m.composeServiceView != nil && m.composeServiceSel < len(m.composeServiceView.Services)-1 {
				m.composeServiceSel++
			}
		}
		return nil

	case domain.ModalContexts:
		switch key {
		case "q", "esc":
			m.activeModal = domain.ModalNone
		case "up", "k":
			if m.contextSel > 0 {
				m.contextSel--
			}
		case "down", "j":
			if m.contextSel < len(m.contexts)-1 {
				m.contextSel++
			}
		case "r":
			return m.dockerService.ListDockerContextsCmd()
		case "enter":
			if m.contextSel >= 0 && m.contextSel < len(m.contexts) {
				m.activeModal = domain.ModalNone
				m.statusNotification = "Switching to context " + m.contexts[m.contextSel].Name
				return m.dockerService.ConnectContextCmd(m.contexts[m.contextSel].Name)
			}
		}
		return nil

	case domain.ModalCleanupPolicy:
		switch key {
		case "q", "esc":
			m.activeModal = domain.ModalNone
		case "up", "k":
			if m.cleanupPolicySel > 0 {
				m.cleanupPolicySel--
			}
		case "down", "j":
			if m.cleanupPolicySel < len(m.cleanupPolicies)-1 {
				m.cleanupPolicySel++
			}
		case " ":
			if m.cleanupPolicySel >= 0 && m.cleanupPolicySel < len(m.cleanupPolicies) {
				m.cleanupPolicies[m.cleanupPolicySel].Enabled = !m.cleanupPolicies[m.cleanupPolicySel].Enabled
				m.savePrefs()
			}
		case "s":
			if m.cleanupPolicySel >= 0 && m.cleanupPolicySel < len(m.cleanupPolicies) {
				p := &m.cleanupPolicies[m.cleanupPolicySel]
				p.Scheduled = !p.Scheduled
				m.savePrefs()
				if p.Scheduled {
					m.statusNotification = "Scheduled cleanup ENABLED for '" + p.Name + "' (runs automatically)"
				} else {
					m.statusNotification = "Scheduled cleanup disabled for '" + p.Name + "'"
				}
			}
		case "r":
			if m.cleanupPolicySel >= 0 && m.cleanupPolicySel < len(m.cleanupPolicies) {
				p := m.cleanupPolicies[m.cleanupPolicySel]
				est := domain.EstimateCleanupBytes(m.diskUsage, p)
				m.activeModal = domain.ModalConfirm
				m.confirmData = domain.ConfirmModalData{
					Title:       "Run cleanup policy: " + p.Name,
					Message:     fmt.Sprintf("Estimated reclaimable space: %s.\n\nThis will prune resources per the policy. This action cannot be undone.", humanBytes(est)),
					Action:      domain.ActionRunCleanupPolicy,
					TargetID:    p.ID,
					TargetName:  p.Name,
					IsDangerous: true,
					Risk:        domain.RiskAggressive,
					ShowRisk:    true,
					WhatFrees:   "Resources matched by the policy (est. " + humanBytes(est) + ").",
					WhatKeeps:   "Everything else — nothing is removed without this confirm.",
				}
			}
		}
		return nil

	case domain.ModalImageSearch:
		// The search term is a text field, but the results list below it needs
		// its own navigation, so this modal handles keys itself.
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		switch key {
		case "esc":
			m.closeFormModal()
			return nil
		case "up":
			if m.imageSearchSel > 0 {
				m.imageSearchSel--
			}
			return nil
		case "down":
			if m.imageSearchSel < len(m.imageSearchResults)-1 {
				m.imageSearchSel++
			}
			return nil
		case "enter":
			m.syncInputsToForm()
			if len(m.imageSearchResults) > 0 && m.imageSearchSel < len(m.imageSearchResults) {
				// Enter on a result pulls it.
				ref := m.imageSearchResults[m.imageSearchSel].Name
				m.closeFormModal()
				m.imageSearchResults = nil
				return tea.Batch(
					m.startOp("Pulling "+ref),
					m.dockerService.PullImageCmd(domain.PullImageForm{ImageName: ref}),
				)
			}
			term := strings.TrimSpace(m.imageSearchForm.Term)
			if term == "" {
				return nil
			}
			m.imageSearchSel = 0
			return tea.Batch(m.startOp("Searching Docker Hub for "+term), m.dockerService.ImageSearchCmd(term))
		default:
			if len(m.modalInputs) > 0 {
				var cmd tea.Cmd
				m.modalInputs[m.formActiveField], cmd = m.modalInputs[m.formActiveField].Update(msg)
				m.syncInputsToForm()
				return cmd
			}
			return nil
		}

	case domain.ModalEditEnv:
		switch key {
		case "enter":
			// Persist the edited environment variables to a <container>.env file
			// on disk (the in-memory copy is overwritten by the next refresh).
			m.activeModal = domain.ModalNone
			if len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				fileName := fmt.Sprintf("%s.env", c.Name)
				if err := os.WriteFile(fileName, []byte(strings.TrimSpace(m.editEnvForm.EnvContent)), 0644); err != nil {
					return func() tea.Msg {
						return docker.ActionResultMsg{Err: fmt.Errorf("failed to save env: %w", err)}
					}
				}
				return func() tea.Msg {
					return docker.ActionResultMsg{Message: "Environment saved to " + fileName}
				}
			}
			return func() tea.Msg {
				return docker.ActionResultMsg{Message: "No container selected; environment not saved"}
			}
		case "ctrl+enter":
			// Insert newline at cursor position
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos > len(content) {
				m.editEnvForm.CursorPos = len(content)
			}
			before := string(content[:m.editEnvForm.CursorPos])
			after := string(content[m.editEnvForm.CursorPos:])
			m.editEnvForm.EnvContent = before + "\n" + after
			m.editEnvForm.CursorPos++
		case "backspace":
			// Delete character before cursor
			if m.editEnvForm.CursorPos > 0 {
				content := []rune(m.editEnvForm.EnvContent)
				if m.editEnvForm.CursorPos > len(content) {
					m.editEnvForm.CursorPos = len(content)
				}
				before := string(content[:m.editEnvForm.CursorPos-1])
				after := string(content[m.editEnvForm.CursorPos:])
				m.editEnvForm.EnvContent = before + after
				m.editEnvForm.CursorPos--
			}
		case "delete":
			// Delete character at cursor
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos < len(content) {
				before := string(content[:m.editEnvForm.CursorPos])
				after := string(content[m.editEnvForm.CursorPos+1:])
				m.editEnvForm.EnvContent = before + after
			}
		case "left":
			// Move cursor left
			if m.editEnvForm.CursorPos > 0 {
				m.editEnvForm.CursorPos--
			}
		case "right":
			// Move cursor right
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos < len(content) {
				m.editEnvForm.CursorPos++
			}
		case "up":
			// Move cursor up one line
			m.editEnvForm.CursorPos = m.getCursorPosUp(m.editEnvForm.EnvContent, m.editEnvForm.CursorPos)
		case "down":
			// Move cursor down one line
			m.editEnvForm.CursorPos = m.getCursorPosDown(m.editEnvForm.EnvContent, m.editEnvForm.CursorPos)
		case "home":
			// Move cursor to beginning of line
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos > len(content) {
				m.editEnvForm.CursorPos = len(content)
			}
			// Find beginning of current line
			lineStart := m.getLineStart(m.editEnvForm.EnvContent, m.editEnvForm.CursorPos)
			m.editEnvForm.CursorPos = lineStart
		case "end":
			// Move cursor to end of line
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos > len(content) {
				m.editEnvForm.CursorPos = len(content)
			}
			// Find end of current line
			lineEnd := m.getLineEnd(m.editEnvForm.EnvContent, m.editEnvForm.CursorPos)
			m.editEnvForm.CursorPos = lineEnd
		default:
			if len([]rune(key)) == 1 {
				// Insert character at cursor position
				content := []rune(m.editEnvForm.EnvContent)
				if m.editEnvForm.CursorPos > len(content) {
					m.editEnvForm.CursorPos = len(content)
				}
				before := string(content[:m.editEnvForm.CursorPos])
				after := string(content[m.editEnvForm.CursorPos:])
				m.editEnvForm.EnvContent = before + key + after
				m.editEnvForm.CursorPos++
			}
		}

	case domain.ModalEditFile:
		if key == "enter" {
			m.activeModal = domain.ModalNone
			cID := ""
			if m.editFileForm.IsContainer && len(m.containers) > m.selectedIdx {
				cID = m.containers[m.selectedIdx].ID
			}
			return m.dockerService.SaveFileContentCmd(m.editFileForm.FilePath, m.editFileForm.Content, m.editFileForm.IsContainer, cID)
		} else if key == "backspace" {
			if len(m.editFileForm.Content) > 0 {
				m.editFileForm.Content = m.editFileForm.Content[:len(m.editFileForm.Content)-1]
			}
		} else if len([]rune(key)) == 1 {
			m.editFileForm.Content += key
		}

	case domain.ModalMoveFile:
		if key == "enter" {
			m.activeModal = domain.ModalNone
			return m.dockerService.RenameLocalPathCmd(normalizeUserPath(m.moveFileForm.OldPath), m.moveFileForm.NewName)
		} else if key == "backspace" {
			if len(m.moveFileForm.NewName) > 0 {
				m.moveFileForm.NewName = m.moveFileForm.NewName[:len(m.moveFileForm.NewName)-1]
			}
		} else if len([]rune(key)) == 1 {
			m.moveFileForm.NewName += key
		}

	case domain.ModalLimits:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.UpdateContainerLimitsCmd(m.limitsForm, m.systemStats.TotalMemory)
		case "backspace":
			m.updateFormField(&m.limitsForm.CPUInput, &m.limitsForm.MemoryInput, nil, nil, nil, "", true)
		default:
			if len([]rune(key)) == 1 {
				m.updateFormField(&m.limitsForm.CPUInput, &m.limitsForm.MemoryInput, nil, nil, nil, key, false)
			}
		}

	case domain.ModalSaveLog:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = domain.ModalNone
			expandedDir := normalizeUserPath(m.saveLogForm.Directory)
			expandedFileName := normalizeUserPath(m.saveLogForm.FileName)
			fullPath := filepath.Join(expandedDir, expandedFileName)
			return m.dockerService.SaveContainerLogsToFileCmd(m.saveLogForm.ContainerID, fullPath)
		case "backspace":
			m.updateFormField(&m.saveLogForm.Directory, &m.saveLogForm.FileName, nil, nil, nil, "", true)
		default:
			if len([]rune(key)) == 1 {
				m.updateFormField(&m.saveLogForm.Directory, &m.saveLogForm.FileName, nil, nil, nil, key, false)
			}
		}

	case domain.ModalPullImage:
		switch key {
		case "enter":
			m.activeModal = domain.ModalNone
			cmds := []tea.Cmd{
				m.startOp(fmt.Sprintf("Pulling image '%s'", m.pullImageForm.ImageName)),
				m.dockerService.PullImageCmd(m.pullImageForm),
			}
			return tea.Batch(cmds...)
		case "backspace":
			m.updateFormField(&m.pullImageForm.ImageName, nil, nil, nil, nil, "", true)
		default:
			if len([]rune(key)) == 1 {
				m.updateFormField(&m.pullImageForm.ImageName, nil, nil, nil, nil, key, false)
			}
		}

	case domain.ModalScaleCompose:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.ScaleComposeServiceCmd(m.scaleComposeForm)
		case "backspace":
			m.updateFormField(&m.scaleComposeForm.ServiceName, &m.scaleComposeForm.Replicas, nil, nil, nil, "", true)
		default:
			if len([]rune(key)) == 1 {
				m.updateFormField(&m.scaleComposeForm.ServiceName, &m.scaleComposeForm.Replicas, nil, nil, nil, key, false)
			}
		}

	case domain.ModalRunContainer:
		switch key {
		case "tab", "down":
			m.formActiveField = (m.formActiveField + 1) % 5
		case "up":
			m.formActiveField = (m.formActiveField + 4) % 5
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.RunContainerCmd(m.runForm)
		case "backspace":
			m.updateFormField(&m.runForm.ImageName, &m.runForm.ContainerName, &m.runForm.PortBindings, &m.runForm.EnvVars, &m.runForm.VolumeMount, "", true)
		default:
			char := key
			if key == "space" {
				char = " "
			}
			if len([]rune(char)) == 1 {
				m.updateFormField(&m.runForm.ImageName, &m.runForm.ContainerName, &m.runForm.PortBindings, &m.runForm.EnvVars, &m.runForm.VolumeMount, char, false)
			}
		}

	case domain.ModalCreateNetwork:
		switch key {
		case "tab", "down":
			m.formActiveField = (m.formActiveField + 1) % 3
		case "up":
			m.formActiveField = (m.formActiveField + 2) % 3
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.CreateNetworkCmd(m.createNetForm)
		case "backspace":
			m.updateFormField(&m.createNetForm.Name, &m.createNetForm.Driver, &m.createNetForm.Subnet, nil, nil, "", true)
		default:
			char := key
			if key == "space" {
				char = " "
			}
			if len([]rune(char)) == 1 {
				m.updateFormField(&m.createNetForm.Name, &m.createNetForm.Driver, &m.createNetForm.Subnet, nil, nil, char, false)
			}
		}

	case domain.ModalCreateVolume:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.CreateVolumeCmd(m.createVolForm)
		case "backspace":
			m.updateFormField(&m.createVolForm.Name, &m.createVolForm.Driver, nil, nil, nil, "", true)
		default:
			char := key
			if key == "space" {
				char = " "
			}
			if len([]rune(char)) == 1 {
				m.updateFormField(&m.createVolForm.Name, &m.createVolForm.Driver, nil, nil, nil, char, false)
			}
		}
	}

	return nil
}

func (m *Model) updateFormField(f1, f2, f3, f4, f5 *string, char string, backspace bool) {
	var target *string
	switch m.formActiveField {
	case 0:
		target = f1
	case 1:
		target = f2
	case 2:
		target = f3
	case 3:
		target = f4
	case 4:
		target = f5
	}

	if target == nil {
		return
	}

	if backspace {
		runes := []rune(*target)
		if len(runes) > 0 {
			*target = string(runes[:len(runes)-1])
		}
	} else {
		*target += char
	}
}

func (m *Model) toggleCleanupField() {
	switch m.formActiveField {
	case 4:
		m.cleanupForm.RunBuildxReserve = !m.cleanupForm.RunBuildxReserve
	case 5:
		m.cleanupForm.RunBuildxUntil = !m.cleanupForm.RunBuildxUntil
	case 6:
		m.cleanupForm.RunSystemPrune = !m.cleanupForm.RunSystemPrune
	case 7:
		m.cleanupForm.RunContainersPrune = !m.cleanupForm.RunContainersPrune
	case 8:
		m.cleanupForm.RunComposeDown = !m.cleanupForm.RunComposeDown
	}
}

func (m *Model) executeCleanup() tea.Cmd {
	m.activeModal = domain.ModalNone
	f := m.cleanupForm
	var cmds []tea.Cmd

	if f.RunBuildxReserve {
		cmds = append(cmds, m.dockerService.BuildxPruneReserveCmd(f.ReservedSpace))
	}
	if f.RunBuildxUntil {
		cmds = append(cmds, m.dockerService.BuildxPruneUntilCmd(f.BuildCacheMaxAge))
	}
	if f.RunSystemPrune {
		cmds = append(cmds, m.dockerService.SystemPruneUntilCmd(f.Until))
	}
	if f.RunContainersPrune {
		cmds = append(cmds, m.dockerService.ContainersPruneUntilCmd(f.Until))
	}
	if f.RunComposeDown {
		cmds = append(cmds, m.dockerService.ComposeDownPruneCmd(f.ProjectName, f.Until))
	}

	if len(cmds) == 0 {
		m.opTotal = 0
		m.opDone = 0
		return func() tea.Msg {
			return docker.ActionResultMsg{Message: "No cleanup tasks selected"}
		}
	}

	// Drive a single progress indicator across all selected cleanup steps.
	m.opRunning = true
	m.opLabel = "Disk Cleanup"
	m.opTotal = len(cmds)
	m.opDone = 0
	return tea.Batch(append([]tea.Cmd{m.opSpinner.Tick}, cmds...)...)
}

func (m *Model) refreshCurrentSectionCmd() tea.Cmd {
	// Entering a tabbed workspace always starts on its first tab so the view
	// is predictable; compose payloads refetch on tab entry.
	switch m.currentSection {
	case domain.SectionImages:
		m.imageTab = domain.ImageTabDetails
	case domain.SectionVolumes:
		m.volumeTab = domain.VolumeTabDetails
	case domain.SectionCompose:
		m.composeTab = domain.ComposeTabDetails
		m.composeConfigLoaded = false
		m.composeLogsLoaded = false
	}
	switch m.currentSection {
	case domain.SectionContainers:
		return m.dockerService.FetchContainersCmd()
	case domain.SectionImages:
		return m.dockerService.FetchImagesCmd()
	case domain.SectionNetworks:
		return m.dockerService.FetchNetworksCmd()
	case domain.SectionVolumes:
		return m.dockerService.FetchVolumesCmd()
	case domain.SectionCompose:
		return m.dockerService.FetchComposeStacksCmd()
	case domain.SectionSystem:
		return m.dockerService.FetchDiskUsageCmd()
	case domain.SectionDiagnostics:
		// The diagnostic report is generated on demand ([r]/[g]) because it
		// enumerates every object; entering the section only refreshes the cheap
		// dashboard inputs.
		return tea.Batch(
			m.dockerService.FetchSystemStatsCmd(),
			m.dockerService.FetchDiskUsageCmd(),
			m.dockerService.FetchAllContainerStatsCmd(),
			m.dockerService.ResourceSampleCmd(),
		)
	case domain.SectionEvents:
		if m.eventStreamCh != nil {
			// Already streaming: a generic refresh must not tear the live
			// listener down and lose in-flight events.
			return nil
		}
		return m.restartEventStream()
	}
	return nil
}

// getSelectedContainer safely returns the currently selected container,
// or nil if no container is selected or the index is out of bounds.
func (m *Model) getSelectedContainer() *domain.ContainerItem {
	if len(m.containers) == 0 {
		return nil
	}
	idx := m.containerIndexBySelection()
	if idx < 0 || idx >= len(m.containers) {
		return nil
	}
	return &m.containers[idx]
}

// containerIndexBySelection resolves the container acting as the current
// selection. It prefers the stable selectedContainerID so the choice does not
// drift after a refresh or re-sort, falling back to the raw index.
func (m *Model) containerIndexBySelection() int {
	if m.selectedContainerID != "" {
		for i, c := range m.containers {
			if c.ID == m.selectedContainerID {
				return i
			}
		}
	}
	return m.selectedIdx
}

// containerFileCacheKey builds the cache key for a container directory listing.
func containerFileCacheKey(containerID, path string) string {
	return containerID + "\x00" + path
}

func (m *Model) loadContainerTabContentCmd() tea.Cmd {
	return m.loadContainerTabContent(false)
}

// loadContainerTabContent loads the content for the active container tab. When
// force is false and a container directory listing is already cached for the
// current (containerID, path), it is served from cache to avoid a redundant
// `ls` exec round-trip (e.g. when toggling back to a previously viewed
// container). force=true (ctrl+r) always re-fetches.
func (m *Model) loadContainerTabContent(force bool) tea.Cmd {
	idx := m.containerIndexBySelection()
	if len(m.containers) == 0 || idx >= len(m.containers) {
		return nil
	}
	c := m.containers[idx]

	if m.currentSection != domain.SectionContainers {
		return nil
	}
	// Only stop an active log stream when we are switching away from Logs;
	// other tabs should still be loaded below.
	if m.currentTab != domain.TabLogs {
		m.stopLogStream()
	}

	switch m.currentTab {
	case domain.TabDetails:
		// The Details tab shows the basic container info plus real-time stats;
		// the deep inspection lives on the Diagnostics tab.
		return m.dockerService.FetchContainerStatsCmd(c.ID)
	case domain.TabDiagnostics:
		// Switching container resets the socket list so a filter from the
		// previous container cannot silently hide every row.
		if m.containerDetailID != c.ID {
			m.resetNetConnView()
		}
		return m.dockerService.ContainerDetailCmd(c.ID)
	case domain.TabLogs:
		return m.startLogStream(c.ID, c.Name)
	case domain.TabTop:
		return m.dockerService.FetchContainerTopCmd(c.ID)
	case domain.TabFiles:
		var cmds []tea.Cmd
		if !force {
			if cached, ok := m.containerFileCache[containerFileCacheKey(c.ID, m.containerPath)]; ok {
				m.containerFiles = cached
				if len(m.localFiles) == 0 {
					cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
				}
				return tea.Batch(cmds...)
			}
		}
		// The container listing depends on the selected container + path, so it
		// must be refreshed here. The local pane is host-side and only changes
		// on local navigation (which already re-fetches it), so avoid scanning
		// the host filesystem on every container selection / tab switch.
		cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
		if len(m.localFiles) == 0 {
			cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
		}
		return tea.Batch(cmds...)
	case domain.TabEnv:
		return m.dockerService.FetchContainerEnvCmd(c.ID)
	}
	return nil
}

// stopLogStream closes the active log stream's stop channel (if any), which
// signals the reader goroutine to cancel its Docker request and exit.
func (m *Model) stopLogStream() {
	m.logMu.Lock()
	ch := m.logStopCh
	m.logStopCh = nil
	m.logMu.Unlock()

	if ch != nil {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
}

func (m *Model) startLogStream(id, name string) tea.Cmd {
	m.stopLogStream()
	m.logGen++
	m.logInitialLoad = true
	gen := m.logGen
	stop := make(chan struct{})
	m.logMu.Lock()
	m.logStopCh = stop
	m.logMu.Unlock()
	return m.dockerService.StreamContainerLogsCmd(id, name, stop, gen, m.logFilter)
}

// refreshLogView rebuilds the filtered/formatted projection of the raw log
// buffer. Level and regex filtering, plus JSON pretty-printing, are applied
// client-side so they can be toggled without re-fetching from the daemon.
func (m *Model) refreshLogView() {
	re := docker.CompileLogRegex(m.logFilter.Regex)
	level := m.logFilter.Level
	view := make([]string, 0, len(m.logLines))
	dim := make([]bool, 0, len(m.logLines))
	for _, line := range m.logLines {
		if !docker.LogLineMatchesFilter(line, level, re) {
			if !m.logFilter.DimNonMatch {
				continue
			}
			// Dim-non-match keeps surrounding context visible instead of
			// dropping it entirely.
			view = append(view, line)
			dim = append(dim, true)
			continue
		}
		if m.logFilter.JSONMode {
			line = docker.PrettyJSONLine(line)
		}
		view = append(view, line)
		dim = append(dim, false)
	}
	m.logView = view
	m.logViewDim = dim
	m.logFilter.RatePerSec = docker.ComputeLogRate(m.logLines)
	if m.logCursorLine >= len(m.logView) {
		m.logCursorLine = len(m.logView) - 1
	}
	if m.logCursorLine < 0 {
		m.logCursorLine = 0
	}
}

// logFilterSummary renders the active advanced-log controls for the status line.
func (m *Model) logFilterSummary() string {
	var parts []string
	if m.logFilter.Paused {
		parts = append(parts, "PAUSED")
	}
	if m.logFilter.Level != "" {
		parts = append(parts, "level>="+m.logFilter.Level)
	}
	if m.logFilter.Regex != "" {
		parts = append(parts, "re:"+m.logFilter.Regex)
	}
	if m.logFilter.JSONMode {
		parts = append(parts, "json")
	}
	if m.logFilter.DimNonMatch {
		parts = append(parts, "dim")
	}
	if !m.logFilter.Timestamps {
		parts = append(parts, "no-ts")
	}
	if m.logFilter.Since != "" {
		parts = append(parts, "since="+m.logFilter.Since)
	}
	if m.logFilter.Until != "" {
		parts = append(parts, "until="+m.logFilter.Until)
	}
	if m.logAllMode {
		parts = append(parts, "ALL CONTAINERS")
	}
	if len(parts) == 0 {
		return ""
	}
	return " | " + strings.Join(parts, " ")
}

// restartLogStreamForFilter re-opens the log stream so daemon-side controls
// (timestamps, tail, since/until) take effect, or re-fetches the aggregated
// all-containers buffer when that view is active.
func (m *Model) restartLogStreamForFilter() tea.Cmd {
	if m.logAllMode {
		m.stopLogStream()
		return m.dockerService.FetchAllContainersLogsCmd(m.logFilter)
	}
	c := m.getSelectedContainer()
	if c == nil {
		return nil
	}
	return m.startLogStream(c.ID, c.Name)
}

// setLogsContent re-renders the gutter + colorized log lines into the viewport
// and jumps to the bottom when following (unless initial load).
func (m *Model) setLogsContent() {
	m.refreshLogView()
	content := m.renderLogLines()
	m.logsViewport.SetContent(content)
	m.activeLogs = content
	if m.logFollow && !m.logInitialLoad {
		m.logsViewport.GotoBottom()
	}
}

// setStatus sets a temporary status notification message.
func (m *Model) setStatus(msg string) tea.Cmd {
	return func() tea.Msg {
		m.statusNotification = msg
		return nil
	}
}

// isTextFile reports whether a file is likely to have a plain-text
// representation that can be shown/edited in the editor. Binary types (images,
// video, archives, executables, etc.) are rejected so the user gets a clear
// "type not supported" message instead of garbage in the editor.
func isTextFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".txt", ".md", ".markdown", ".go", ".py", ".js", ".ts", ".tsx", ".jsx",
		".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg", ".env",
		".log", ".csv", ".tsv", ".xml", ".html", ".htm", ".css", ".scss",
		".sql", ".c", ".h", ".cpp", ".hpp", ".cc", ".rs", ".java", ".kt",
		".rb", ".php", ".pl", ".lua", ".sh", ".bash", ".zsh", ".ps1", ".bat",
		".gitignore", ".dockerignore", ".editorconfig", ".makefile", "":
		return true
	}
	if base := filepath.Base(name); base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") || base == "Makefile" || base == "LICENSE" || base == "README" || base == "COPYING" {
		return true
	}
	return false
}

// clearFileSelections resets the multi-selection state for both panes.
func (m *Model) clearFileSelections() {
	m.localSelection = nil
	m.containerSelection = nil
	m.localSelAnchor = -1
	m.containerSelAnchor = -1
}

// setRange marks every index in [from,to] (clamped) as selected in the given map.
func setRange(sel *map[int]bool, from, to, n int) {
	if *sel == nil {
		*sel = map[int]bool{}
	}
	if from < 0 {
		from = 0
	}
	if to < 0 {
		to = 0
	}
	if from > to {
		from, to = to, from
	}
	for i := from; i <= to && i < n; i++ {
		(*sel)[i] = true
	}
}

// selectedOrCurrent returns the indices to act on: the multi-selection set when
// non-empty, otherwise a single-element slice with the current index.
func selectedOrCurrent(sel map[int]bool, current, n int) []int {
	if len(sel) == 0 {
		if current >= 0 && current < n {
			return []int{current}
		}
		return nil
	}
	idxs := make([]int, 0, len(sel))
	for i := 0; i < n; i++ {
		if sel[i] {
			idxs = append(idxs, i)
		}
	}
	sort.Ints(idxs)
	return idxs
}

// deletePendingCmd builds a batched command that deletes every path stored in
// m.pendingDeletes (local or container paths, based on m.pendingDeleteCont).
func (m *Model) deletePendingCmd() tea.Cmd {
	var cmds []tea.Cmd
	if m.pendingDeleteCont {
		for _, p := range m.pendingDeletes {
			parts := strings.SplitN(p, ":", 2)
			if len(parts) == 2 {
				cmds = append(cmds, m.dockerService.DeleteContainerPathCmd(parts[0], parts[1]))
			}
		}
	} else {
		for _, p := range m.pendingDeletes {
			cmds = append(cmds, m.dockerService.DeleteLocalPathCmd(p))
		}
	}
	cmds = append(cmds, m.startOp(fmt.Sprintf("Deleting %d item(s)", len(m.pendingDeletes))))
	return tea.Batch(cmds...)
}

// refreshFilePanesCmd re-fetches both the container and local directory listings
// for the file manager, so panes reflect the result of an upload/download/
// move/delete operation.
func (m *Model) refreshFilePanesCmd() tea.Cmd {
	var cmds []tea.Cmd
	if len(m.containers) > m.selectedIdx {
		c := m.containers[m.selectedIdx]
		cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
	}
	cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
	return tea.Batch(cmds...)
}

// renderStepBar draws a simple, display-safe determinate bar for multi-step
// operations using ASCII characters (no multi-byte glyphs) so it never distorts
// the terminal layout when the footer truncates it to width.
func (m *Model) renderStepBar() string {
	const width = 16
	total := m.opTotal
	if total <= 0 {
		total = 1
	}
	filled := width * m.opDone / total
	if filled > width {
		filled = width
	}
	return m.styles.Progress.Render("[" + strings.Repeat("#", filled) + strings.Repeat("-", width-filled) + "]")
}

func (m *Model) renderLogLines() string {
	var b strings.Builder
	// Build a set of matched line indices so every search hit is highlighted as a
	// whole line (number + text), with the active match using a brighter style.
	matched := make(map[int]bool)
	curMatch := -1
	if m.logSearchQuery != "" && len(m.logSearchMatches) > 0 {
		for _, idx := range m.logSearchMatches {
			matched[idx] = true
		}
		curMatch = m.logSearchMatches[m.logSearchIdx]
	}
	for i, line := range m.logView {
		gutter := fmt.Sprintf("%5d ", i+1)
		if i < len(m.logViewDim) && m.logViewDim[i] {
			// Non-matching context line: dim the whole row so matches pop.
			b.WriteString(m.styles.MutedText.Render(gutter + line))
			b.WriteString("\n")
			continue
		}
		full := gutter + colorizeLogLine(line, m.styles)
		switch {
		case i == curMatch:
			// Active match: brightest highlight.
			b.WriteString(m.styles.LogSearchHit.Render(full))
		case matched[i]:
			// Any other search match: whole-line highlight so it stands out.
			b.WriteString(m.styles.LogSearchHit.Render(full))
		case i == m.logCursorLine:
			b.WriteString(m.styles.LogCursor.Render(full))
		default:
			b.WriteString(m.styles.LogGutter.Render(gutter))
			if m.logSearchQuery != "" {
				b.WriteString(m.renderLogLineWithSearch(line, m.logSearchQuery))
			} else {
				b.WriteString(colorizeLogLine(line, m.styles))
			}
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// logLineRow returns the cumulative number of wrapped viewport rows above the
// given logical line index. The gutter (gutterW chars) is rendered once per
// logical line and the whole "gutter + text" string is wrapped by the viewport
// at its own width, so the row count is ceil((gutterW + textWidth) / vpWidth).
func (m *Model) logLineRow(lineIdx int) int {
	vw := m.logsViewport.Width
	if vw < 1 {
		vw = 1
	}
	row := 0
	for i := 0; i < lineIdx && i < len(m.logView); i++ {
		total := gutterW + lipgloss.Width(m.logView[i])
		rows := (total + vw - 1) / vw
		if rows < 1 {
			rows = 1
		}
		row += rows
	}
	return row
}

func (m *Model) gotoLogLine(n int) {
	if n < 1 || n > len(m.logView) {
		return
	}
	height := m.logsViewport.Height
	if height < 1 {
		height = 1
	}
	target := m.logLineRow(n - 1)
	maxRow := m.logLineRow(len(m.logView))
	// Center the target line vertically for easier reading.
	target -= height / 2
	if target > maxRow-height {
		target = maxRow - height
	}
	if target < 0 {
		target = 0
	}
	m.logsViewport.YOffset = target
}

// recomputeLogSearch rebuilds the list of matching line indices for the active
// query over the current log buffer, clamping the active match index. The
// viewport is left untouched so streaming updates don't yank the user's scroll.
func (m *Model) recomputeLogSearch() {
	if m.logSearchQuery == "" {
		m.logSearchMatches = nil
		return
	}
	q := m.logSearchQuery
	m.logSearchMatches = nil
	for i, line := range m.logView {
		if strings.Contains(strings.ToLower(line), q) {
			m.logSearchMatches = append(m.logSearchMatches, i)
		}
	}
	if m.logSearchIdx >= len(m.logSearchMatches) {
		m.logSearchIdx = 0
	}
}

// runLogSearch commits the typed query, recomputes matches and jumps to the
// first one (if any), turning off follow mode.
func (m *Model) runLogSearch() {
	m.logSearchQuery = strings.ToLower(m.logSearchInput)
	m.logSearchIdx = 0
	m.recomputeLogSearch()
	if len(m.logSearchMatches) > 0 {
		m.logFollow = false
		m.gotoLogLine(m.logSearchMatches[0] + 1)
	}
}

// nextLogSearch moves to the next (dir=+1) or previous (dir=-1) match and jumps.
func (m *Model) nextLogSearch(dir int) {
	if len(m.logSearchMatches) == 0 {
		return
	}
	m.logSearchIdx += dir
	if m.logSearchIdx < 0 {
		m.logSearchIdx = len(m.logSearchMatches) - 1
	}
	if m.logSearchIdx >= len(m.logSearchMatches) {
		m.logSearchIdx = 0
	}
	m.logFollow = false
	m.gotoLogLine(m.logSearchMatches[m.logSearchIdx] + 1)
}

// renderLogLineWithSearch colorizes a log line for severity and wraps every
// case-insensitive occurrence of query in the search-highlight style.
func (m *Model) renderLogLineWithSearch(line, query string) string {
	lower := strings.ToLower(line)
	ql := len(query)
	if ql == 0 {
		return colorizeLogLine(line, m.styles)
	}
	var b strings.Builder
	start := 0
	for {
		idx := strings.Index(lower[start:], query)
		if idx < 0 {
			b.WriteString(colorizeLogLine(line[start:], m.styles))
			break
		}
		abs := start + idx
		if idx > 0 {
			b.WriteString(colorizeLogLine(line[start:abs], m.styles))
		}
		b.WriteString(m.styles.LogSearchHit.Render(line[abs : abs+ql]))
		start = abs + ql
	}
	return b.String()
}

func listenLogStream(ch <-chan docker.LogChunkMsg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return docker.LogStreamEndedMsg{}
		}
		return msg
	}
}

const gutterW = 6

func (m *Model) triggerInspectForSelected() tea.Cmd {
	switch m.currentSection {
	case domain.SectionContainers:
		if len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			return m.dockerService.InspectObjectCmd("Container: "+c.Name, "container", c.ID)
		}
	case domain.SectionImages:
		if len(m.images) > m.selectedIdx {
			img := m.images[m.selectedIdx]
			return m.dockerService.InspectObjectCmd("Image: "+img.Tag, "image", img.ID)
		}
	case domain.SectionNetworks:
		if len(m.networks) > m.selectedIdx {
			net := m.networks[m.selectedIdx]
			return m.dockerService.InspectObjectCmd("Network: "+net.Name, "network", net.ID)
		}
	case domain.SectionVolumes:
		if len(m.volumes) > m.selectedIdx {
			vol := m.volumes[m.selectedIdx]
			return m.dockerService.InspectObjectCmd("Volume: "+vol.Name, "volume", vol.Name)
		}
	case domain.SectionCompose:
		if len(m.compose) > m.selectedIdx {
			st := m.compose[m.selectedIdx]
			return m.dockerService.ComposeInspectCmd(st.Name, st.ConfigPath)
		}
	}
	return nil
}

func (m *Model) getCurrentSectionListLength() int {
	switch m.currentSection {
	case domain.SectionContainers:
		return len(m.containers)
	case domain.SectionImages:
		return len(m.images)
	case domain.SectionNetworks:
		return len(m.networks)
	case domain.SectionVolumes:
		return len(m.volumes)
	case domain.SectionCompose:
		return len(m.compose)
	case domain.SectionSystem:
		return len(m.systemActions)
	case domain.SectionDiagnostics:
		return len(m.diagnosticActions)
	case domain.SectionEvents:
		return len(m.events)
	}
	return 0
}

func (m *Model) clampSelection(length int) {
	if length == 0 {
		m.selectedIdx = 0
		return
	}
	if m.selectedIdx >= length {
		m.selectedIdx = length - 1
	}
}

// updateCounts derives the sidebar counters from the slices already loaded
// into the model. This avoids re-querying the Docker API on every 3s stats
// tick just to recompute the numbers.
func (m *Model) updateCounts() {
	m.counts = domain.SidebarCounts{
		Containers:  len(m.containers),
		Images:      len(m.images),
		Networks:    len(m.networks),
		Volumes:     len(m.volumes),
		Compose:     len(m.compose),
		System:      0,
		Diagnostics: len(m.diagnosticActions),
		Events:      len(m.events),
	}
}

// applySort reorders the slice for the given section according to its saved
// domain.SortState. Sorting on load (rather than letting the API order drift) keeps
// the highlight stable across refreshes.
func (m *Model) applySort(sec domain.Section) {
	switch sec {
	case domain.SectionContainers:
		m.sortContainers()
	case domain.SectionImages:
		m.sortImages()
	case domain.SectionNetworks:
		m.sortNetworks()
	case domain.SectionVolumes:
		m.sortVolumes()
	case domain.SectionCompose:
		m.sortCompose()
	case domain.SectionSystem:
		// No list to sort.
	}
}

func (m *Model) toggleSortDir(sec domain.Section) {
	switch sec {
	case domain.SectionContainers:
		m.sortPrefs.Containers.Asc = !m.sortPrefs.Containers.Asc
		m.sortContainers()
	case domain.SectionImages:
		m.sortPrefs.Images.Asc = !m.sortPrefs.Images.Asc
		m.sortImages()
	case domain.SectionNetworks:
		m.sortPrefs.Networks.Asc = !m.sortPrefs.Networks.Asc
		m.sortNetworks()
	case domain.SectionVolumes:
		m.sortPrefs.Volumes.Asc = !m.sortPrefs.Volumes.Asc
		m.sortVolumes()
	case domain.SectionCompose:
		m.sortPrefs.Compose.Asc = !m.sortPrefs.Compose.Asc
		m.sortCompose()
	}
}

// tableColumnNames provides human-readable names for each sort column, aligned
// by index with the table renderers.
var tableColumnNames = map[domain.Section][]string{
	domain.SectionContainers: {"ID", "Name", "Image", "State", "Ports", "IP"},
	domain.SectionImages:     {"ID", "Tag", "Size", "Created"},
	domain.SectionNetworks:   {"ID", "Name", "Driver", "Scope", "Subnet", "Gateway"},
	domain.SectionVolumes:    {"Name", "Driver", "Size", "Used By", "Mount"},
	domain.SectionCompose:    {"Name", "Running"},
}

// sortStateFor returns a pointer to the domain.SortState for the given section, or nil
// if the section is not sortable.
func (m *Model) sortStateFor(sec domain.Section) *domain.SortState {
	switch sec {
	case domain.SectionContainers:
		return &m.sortPrefs.Containers
	case domain.SectionImages:
		return &m.sortPrefs.Images
	case domain.SectionNetworks:
		return &m.sortPrefs.Networks
	case domain.SectionVolumes:
		return &m.sortPrefs.Volumes
	case domain.SectionCompose:
		return &m.sortPrefs.Compose
	}
	return nil
}

func strLess(a, b string, asc bool) bool {
	if asc {
		return a < b
	}
	return a > b
}

func (m *Model) sortContainers() {
	st := m.sortPrefs.Containers
	sort.SliceStable(m.containers, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 0:
			a, b = m.containers[i].ID, m.containers[j].ID
		case 2:
			a, b = m.containers[i].Image, m.containers[j].Image
		case 3:
			a, b = m.containers[i].State, m.containers[j].State
		case 4:
			a, b = m.containers[i].Ports, m.containers[j].Ports
		case 5:
			a, b = m.containers[i].IPAddress, m.containers[j].IPAddress
		default:
			a, b = m.containers[i].Name, m.containers[j].Name
		}
		return strLess(a, b, st.Asc)
	})
}

func (m *Model) sortImages() {
	st := m.sortPrefs.Images
	sort.SliceStable(m.images, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 0:
			a, b = m.images[i].ID, m.images[j].ID
		case 2:
			a, b = m.images[i].Size, m.images[j].Size
		case 3:
			a, b = m.images[i].CreatedAt, m.images[j].CreatedAt
		default:
			a, b = m.images[i].Tag, m.images[j].Tag
		}
		return strLess(a, b, st.Asc)
	})
}

func (m *Model) sortNetworks() {
	st := m.sortPrefs.Networks
	sort.SliceStable(m.networks, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 0:
			a, b = m.networks[i].ID, m.networks[j].ID
		case 2:
			a, b = m.networks[i].Driver, m.networks[j].Driver
		case 3:
			a, b = m.networks[i].Scope, m.networks[j].Scope
		case 4:
			a, b = m.networks[i].Subnet, m.networks[j].Subnet
		case 5:
			a, b = m.networks[i].Gateway, m.networks[j].Gateway
		default:
			a, b = m.networks[i].Name, m.networks[j].Name
		}
		return strLess(a, b, st.Asc)
	})
}

func (m *Model) sortVolumes() {
	st := m.sortPrefs.Volumes
	sort.SliceStable(m.volumes, func(i, j int) bool {
		// Column 2 is SIZE, which must sort numerically rather than
		// lexicographically ("9 MB" < "10 MB").
		if st.Column == 2 {
			if st.Asc {
				return m.volumes[i].UsageBytes < m.volumes[j].UsageBytes
			}
			return m.volumes[i].UsageBytes > m.volumes[j].UsageBytes
		}
		var a, b string
		switch st.Column {
		case 1:
			a, b = m.volumes[i].Driver, m.volumes[j].Driver
		case 3:
			a, b = volumeUsedByLabel(m.volumes[i]), volumeUsedByLabel(m.volumes[j])
		case 4:
			a, b = m.volumes[i].MountPoint, m.volumes[j].MountPoint
		default:
			a, b = m.volumes[i].Name, m.volumes[j].Name
		}
		return strLess(a, b, st.Asc)
	})
}

func (m *Model) sortCompose() {
	st := m.sortPrefs.Compose
	sort.SliceStable(m.compose, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 1:
			a, b = fmt.Sprintf("%d", m.compose[i].RunningCount), fmt.Sprintf("%d", m.compose[j].RunningCount)
		default:
			a, b = m.compose[i].Name, m.compose[j].Name
		}
		return strLess(a, b, st.Asc)
	})
}

// Helper functions for cursor positioning in domain.EditEnvForm
func (m *Model) getLineStart(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	// Convert to runes to handle Unicode correctly
	runes := []rune(text)
	if pos > len(runes) {
		pos = len(runes)
	}
	// Find start of current line (after last newline or start of string)
	for i := pos - 1; i >= 0; i-- {
		if runes[i] == '\n' {
			return i + 1
		}
	}
	return 0
}

func (m *Model) getLineEnd(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	// Convert to runes to handle Unicode correctly
	runes := []rune(text)
	if pos > len(runes) {
		pos = len(runes)
	}
	// Find end of current line (before next newline or end of string)
	for i := pos; i < len(runes); i++ {
		if runes[i] == '\n' {
			return i
		}
	}
	return len(runes)
}

func (m *Model) getCursorPosUp(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	// Convert to runes to handle Unicode correctly
	runes := []rune(text)
	if pos > len(runes) {
		pos = len(runes)
	}
	// Get current line start
	lineStart := m.getLineStart(text, pos)
	// Get previous line start
	if lineStart == 0 {
		return 0 // Already at first line
	}
	// Find start of previous line
	prevLineStart := m.getLineStart(text, lineStart-1)
	// Calculate column position in current line
	column := pos - lineStart
	// Return position in previous line at same column, or end of previous line if shorter
	prevLineEnd := m.getLineEnd(text, prevLineStart)
	targetPos := prevLineStart + column
	if targetPos > prevLineEnd {
		return prevLineEnd
	}
	return targetPos
}

func (m *Model) getCursorPosDown(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	// Convert to runes to handle Unicode correctly
	runes := []rune(text)
	if pos > len(runes) {
		pos = len(runes)
	}
	// Get current line start
	lineStart := m.getLineStart(text, pos)
	// Get current line end
	lineEnd := m.getLineEnd(text, lineStart)
	// Calculate column position in current line
	column := pos - lineStart
	// Find start of next line
	nextLineStart := lineEnd + 1
	if nextLineStart >= len(runes) {
		return len(runes) // Already at last line
	}
	// Find end of next line
	nextLineEnd := m.getLineEnd(text, nextLineStart)
	// Return position in next line at same column, or end of next line if shorter
	targetPos := nextLineStart + column
	if targetPos > nextLineEnd {
		return nextLineEnd
	}
	return targetPos
}

func (m *Model) View() string {
	if m.err != nil {
		return fmt.Sprintf("\n  Error: %v\n\n  Press q to exit.\n", m.err)
	}

	headerView := m.renderHeader()
	sidebarView := m.renderSidebar()
	workspaceView := m.renderWorkspace()
	footerView := m.renderFooter()

	mainContent := lipgloss.JoinHorizontal(lipgloss.Top, sidebarView, workspaceView)
	layout := lipgloss.JoinVertical(lipgloss.Left, headerView, mainContent, footerView)

	if m.activeModal != domain.ModalNone {
		switch m.activeModal {
		case domain.ModalConfirm:
			return m.modalView.RenderConfirm(m.confirmData, m.termWidth, m.termHeight)
		case domain.ModalRunContainer:
			return m.modalView.RenderRunContainer(m.runForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalCreateNetwork:
			return m.modalView.RenderCreateNetwork(m.createNetForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalCreateVolume:
			return m.modalView.RenderCreateVolume(m.createVolForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalInspect:
			return m.modalView.RenderInspect(m.inspectTitle, m.inspectViewport, m.termWidth, m.termHeight)
		case domain.ModalLimits:
			return m.modalView.RenderLimits(m.limitsForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalSaveLog:
			return m.modalView.RenderSaveLog(m.saveLogForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalPullImage:
			return m.modalView.RenderPullImage(m.pullImageForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalDockerfile:
			return m.modalView.RenderDockerfilePrompt(m.dockerfilePath, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalAlerts:
			return m.modalView.RenderAlerts(m.alertFields, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalOperation:
			return m.modalView.RenderOperation(m.opLabel, m.opViewport, m.termWidth, m.termHeight)
		case domain.ModalScaleCompose:
			return m.modalView.RenderScaleCompose(m.scaleComposeForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalEditFile:
			return m.modalView.RenderEditFile(m.editFileForm, m.modalTextArea, m.termWidth, m.termHeight)
		case domain.ModalViewFile:
			return m.modalView.RenderViewFile(m.viewFileModal, m.inspectViewport, m.termWidth, m.termHeight)
		case domain.ModalMoveFile:
			return m.modalView.RenderMoveFile(m.moveFileForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalEditEnv:
			return m.modalView.RenderEditEnv(m.editEnvForm, m.modalTextArea, m.termWidth, m.termHeight)
		case domain.ModalSelectContainer:
			return m.modalView.RenderSelectContainer(m.containers, m.modalContainerSelect, m.termWidth, m.termHeight)
		case domain.ModalCleanup:
			return m.modalView.RenderCleanup(m.cleanupForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)

		case domain.ModalRenameContainer:
			return m.modalView.RenderRenameContainer(m.renameForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalCommitContainer:
			return m.modalView.RenderCommitContainer(m.commitForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalImageTag:
			return m.modalView.RenderImageTag(m.imageTagForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalImagePush:
			return m.modalView.RenderImagePush(m.imagePushForm, m.modalInputs, m.termWidth, m.termHeight)
		case domain.ModalImageSearch:
			return m.modalView.RenderImageSearch(m.imageSearchForm, m.modalInputs, m.imageSearchResults, m.imageSearchSel, m.termWidth, m.termHeight)
		case domain.ModalConnectivity:
			return m.modalView.RenderConnectivity(m.connectivityNetwork, m.connectivitySource, m.connectivityResults, m.termWidth, m.termHeight)
		case domain.ModalOrphanVolumes:
			return m.modalView.RenderOrphanVolumes(m.orphanVolumes, m.orphanSel, m.orphanSelected, m.termWidth, m.termHeight)
		case domain.ModalVolumeBrowse:
			return m.modalView.RenderVolumeBrowse(VolumeBrowseView{
				Name:     m.volumeBrowseName,
				Path:     m.volumeBrowsePath,
				Mode:     m.volumeBrowseModeLabel(),
				Note:     m.volumeBrowseNote,
				Hint:     m.volumeBrowseHint(),
				Files:    m.volumeBrowseFiles,
				Selected: m.volumeBrowseSel,
			}, m.termWidth, m.termHeight)
		case domain.ModalComposeService:
			if m.composeServiceView != nil {
				return m.modalView.RenderComposeService(*m.composeServiceView, m.composeServiceSel, m.termWidth, m.termHeight)
			}
		case domain.ModalLogFilter:
			return m.modalView.RenderLogFilter(m.logFilterForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)
		case domain.ModalEventsFilter:
			return m.modalView.RenderEventsFilter(m.eventsFilterForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)
		case domain.ModalDiagnosticReport:
			return m.modalView.RenderDiagnosticReport(m.diagnosticReport, m.inspectViewport, m.termWidth, m.termHeight)

		case domain.ModalDiff:
			return m.modalView.RenderDiff(m.diffData, m.termWidth, m.termHeight)
		case domain.ModalEnvManager:
			return m.modalView.RenderEnvManager(m.envManager, m.termWidth, m.termHeight)

		case domain.ModalContexts:
			return m.modalView.RenderContexts(m.contexts, m.contextSel, m.termWidth, m.termHeight)
		case domain.ModalCleanupPolicy:
			return m.modalView.RenderCleanupPolicy(m.cleanupPolicies, m.cleanupPolicySel, m.diskUsage, m.termWidth, m.termHeight)
		}
	}

	return layout
}

func (m *Model) renderHeader() string {
	connStatus := m.styles.StatusRunning.Render("● Connected")
	if !m.systemStats.Connected {
		connStatus = m.styles.StatusStopped.Render("○ Disconnected")
	}

	active := ""
	if m.currentSection == domain.SectionContainers && len(m.containers) > 0 {
		idx := m.containerIndexBySelection()
		if idx >= 0 && idx < len(m.containers) {
			active = m.styles.AccentText.Render("  |  Active: " + m.containers[idx].Name)
		}
	}

	title := m.styles.Header.Width(m.termWidth - 2).Render(fmt.Sprintf("DOCKERMAN 1.0  |  Host: %s  |  Engine: %s  |  %s%s",
		m.systemStats.HostName, m.systemStats.EngineVer, connStatus, active))

	return title
}

func (m *Model) renderSidebar() string {
	layout := m.computeLayout()
	sidebarWidth := layout.SidebarWidth
	mainHeight := layout.MainHeight

	var items []string
	for i, sec := range domain.SectionNavOrder() {
		label := fmt.Sprintf("[%d] %s", i+1, sec.Label)
		if sec.Sec != domain.SectionSystem {
			label = fmt.Sprintf("%-13s (%d)", label, m.countsFor(sec.Sec))
		}
		if sec.Sec == m.currentSection {
			items = append(items, m.styles.SidebarActive.Render("> "+label))
		} else {
			items = append(items, m.styles.SidebarItem.Render("  "+label))
		}
	}

	style := m.styles.Sidebar
	if m.currentFocus == domain.FocusSidebar {
		style = m.styles.SidebarFocused
	}

	return style.Width(sidebarWidth - 2).Height(mainHeight - 2).Render(strings.Join(items, "\n\n"))
}

// countsFor returns the sidebar count for a section, or 0 for System (which is
// not a countable entity list).
func (m *Model) countsFor(sec domain.Section) int {
	switch sec {
	case domain.SectionContainers:
		return m.counts.Containers
	case domain.SectionImages:
		return m.counts.Images
	case domain.SectionVolumes:
		return m.counts.Volumes
	case domain.SectionNetworks:
		return m.counts.Networks
	case domain.SectionCompose:
		return m.counts.Compose
	case domain.SectionDiagnostics:
		return m.counts.Diagnostics
	case domain.SectionEvents:
		return m.counts.Events
	default:
		return 0
	}
}

func (m *Model) renderWorkspace() string {
	layout := m.computeLayout()
	wsWidth := layout.WorkspaceWidth
	mainHeight := layout.MainHeight

	// Set tableView dimensions so tables stretch to fill workspace width.
	m.tableView.SetDimensions(wsWidth, mainHeight-2)

	// The context menu is measured at the real content width before the body is
	// rendered: sections that size themselves (System's scroll window, the
	// Diagnostics socket list) need to know how many rows the chrome costs, and
	// a wrapped hint line would otherwise push content off screen.
	contextMenu := m.workspaceContextMenu()
	m.workspaceChromeRows = lipgloss.Height(lipgloss.NewStyle().Width(wsWidth).Render(contextMenu)) + 1

	body := m.workspaceBody()

	style := m.styles.Workspace
	if m.currentFocus == domain.FocusWorkspace || m.currentFocus == domain.FocusFilePaneLocal || m.currentFocus == domain.FocusFilePaneContainer {
		style = m.styles.WorkspaceFocused
	}

	fullWorkspace := lipgloss.JoinVertical(lipgloss.Left, body, "", contextMenu)
	return style.Width(wsWidth + 2).Height(mainHeight - 2).Render(fullWorkspace)
}

// workspaceContentRows is the number of terminal rows the current section may
// draw into, i.e. the workspace box minus its border and the context menu.
func (m *Model) workspaceContentRows() int {
	chrome := m.workspaceChromeRows
	if chrome <= 0 {
		chrome = 3
	}
	rows := m.computeLayout().MainHeight - 2 - chrome
	if rows < 5 {
		rows = 5
	}
	return rows
}

// workspaceContextMenu returns the action hints for the current section/tab.
func (m *Model) workspaceContextMenu() string {
	switch m.currentSection {
	case domain.SectionContainers:
		return m.renderContainerContextMenu()
	case domain.SectionImages:
		return m.styles.MutedText.Render(
			"Actions: [i] Inspect | [D] Detail | [h] History | [l] Layers | [c] Containers | [u] Update | [t] Tag\n" +
				"         [p] Pull | [P] Push | [S] Search | [s] Save | [d] Remove | [X] Dangling | [Z] Unused | [Enter] Run\n" +
				"         Tabs: [alt+1] Details  [alt+2] History  [alt+3] Containers")
	case domain.SectionNetworks:
		return m.styles.MutedText.Render("Actions: [c] Create | [d] Remove | [i] Inspect | [t] Connectivity Test")
	case domain.SectionVolumes:
		return m.styles.MutedText.Render(
			"Actions: [c] Create | [d] Remove | [i] Inspect | [o] Orphan Volumes | [b] Browse files\n" +
				"         [B] Backup | [Z] Restore | [X] Export\n" +
				"         Tabs: [alt+1] Details  [alt+2] Files")
	case domain.SectionCompose:
		return m.styles.MutedText.Render(
			"Actions: [Enter] Inspect | [v] Services | [u] Up | [d] Down | [R] Restart | [s] Scale | [l] Logs\n" +
				"         [w] Recreate | [p] Pull | [b] Build | [U] Update | [W] Watch\n" +
				"         Tabs: [alt+1..7] Details Config Logs Services Containers Images Volumes")
	case domain.SectionSystem:
		return m.systemContextMenu()
	case domain.SectionDiagnostics:
		return m.styles.MutedText.Render("Actions: [up/down] Select | [Enter] Run | [r/g] Generate Report | [i] View Report")
	case domain.SectionEvents:
		return m.styles.MutedText.Render("Actions: [space] Pause/Resume | [c] Clear | [f] Filter")
	}
	return ""
}

// workspaceBody renders the body of the current section.
func (m *Model) workspaceBody() string {
	switch m.currentSection {
	case domain.SectionContainers:
		return m.renderContainersSection()
	case domain.SectionImages:
		return m.renderImagesSection()
	case domain.SectionNetworks:
		return m.tableView.RenderNetworks(m.networks, m.selectedIdx)
	case domain.SectionVolumes:
		return m.renderVolumesSection()
	case domain.SectionCompose:
		return m.renderComposeSection()
	case domain.SectionSystem:
		return m.renderSystemSection()
	case domain.SectionDiagnostics:
		return m.renderDiagnosticsSection()
	case domain.SectionEvents:
		return m.renderEventsSection()
	}
	return ""
}

func (m *Model) renderContainerContextMenu() string {
	switch m.currentTab {
	case domain.TabDetails:
		return m.styles.MutedText.Render(
			"Actions: [o] Select | [c] Run | [s] Start | [t] Stop | [R] Restart | [p] Pause | [u] Unpause | [e] Shell\n" +
				"         [l] Limits/Policy | [m] Rename | [C] Commit | [y] Clone | [w] Recreate | [E] Export | [T] Connectivity | [d] Remove | [i] Inspect")
	case domain.TabLogs:
		return m.styles.MutedText.Render(
			"Actions: [o] Select | [f] Follow | [g] Goto | [/] Search | [n/N] Next/Prev | [d] Save | [F] Filter\n" +
				"         [p] Pause | [C] Clear | [J] JSON | [T] Timestamps | [D] Dim non-match | [A] All containers")
	case domain.TabTop:
		return m.styles.MutedText.Render("Actions: [o] Select Container | [x] Kill Process | [↑/↓] Select Process")
	case domain.TabFiles:
		return m.styles.MutedText.Render(
			"Actions: [o] Select Container | [Tab] Switch Pane | [Enter] Open | [Space] Select | [c] Copy | [v] View | [e] Edit\n" +
				"         [m] Move/Rename | [x] Delete | [D] Diff local ↔ container")
	case domain.TabEnv:
		return m.styles.MutedText.Render("Actions: [o] Select Container | [e] Env Manager | [h] Show/hide secrets | [s] Export .env")
	case domain.TabDiagnostics:
		return m.styles.MutedText.Render(
			"Actions: [o] Select Container | [ctrl+r] Refresh | [↑/↓ PgUp/PgDn Home/End] Sockets | [/] Search\n" +
				"         [n/N] Jump | [f] Filter (state:listen port:5432 addr:172.17) | [s] State | [esc] Clear")
	default:
		return ""
	}
}

func (m *Model) renderContainersSection() string {
	layout := m.computeLayout()
	wsWidth := layout.WorkspaceWidth
	mainHeight := layout.MainHeight

	tabs := domain.ContainerTabs()
	var tabRenders []string

	for _, t := range tabs {
		if t == m.currentTab {
			tabRenders = append(tabRenders, m.styles.TabActive.Render(t.String()))
		} else {
			tabRenders = append(tabRenders, m.styles.TabInactive.Render(t.String()))
		}
	}

	tabBar := m.styles.TabBar.Width(wsWidth).Render(strings.Join(tabRenders, " "))

	var content string
	switch m.currentTab {
	case domain.TabDetails:
		tableContent := m.tableView.RenderContainers(m.containers, m.selectedIdx)
		statsContent := ""
		divider := ""
		if len(m.containers) > m.selectedIdx {
			st := m.activeStats
			memMB := float64(st.MemoryUsage) / (1024 * 1024)
			limitMB := float64(st.MemoryLimit) / (1024 * 1024)
			memPct := 0.0
			if limitMB > 0 {
				memPct = (memMB / limitMB) * 100
			}
			rxMB := float64(st.NetworkRx) / (1024 * 1024)
			txMB := float64(st.NetworkTx) / (1024 * 1024)

			sel := m.containers[m.selectedIdx]
			cid := sel.ID
			if len(cid) > 12 {
				cid = cid[:12]
			}
			stateStyle := m.styles.StatusStopped
			if sel.State == "running" {
				stateStyle = m.styles.StatusRunning
			} else if sel.State == "restarting" || sel.State == "paused" {
				stateStyle = m.styles.StatusWarning
			}
			divider = m.blockDivider(wsWidth)

			selectedBlock := []string{
				m.styles.AccentText.Render(fmt.Sprintf("● SELECTED: %s (%s)", sel.Name, cid)),
			}
			containerBlock := []string{
				m.styles.TableHeader.Render(fmt.Sprintf("CONTAINER (%s):", sel.Name)),
				fmt.Sprintf("  %s %s   %s %s", m.styles.FieldKey.Render("State:"), stateStyle.Render(sel.State), m.styles.FieldKey.Render("Status:"), m.styles.FieldValue.Render(truncateString(sel.Status, 40))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Image:"), m.styles.FieldValue.Render(truncateString(sel.Image, 40))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Created:"), m.styles.FieldValue.Render(sel.CreatedAt)),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Ports:"), m.styles.FieldValue.Render(truncateString(sel.Ports, 40))),
			}
			statsBlock := []string{
				m.styles.TableHeader.Render(fmt.Sprintf("REAL-TIME STATS (%s):", sel.Name)),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("CPU Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", st.CPUPercent))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Memory Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f MB / %.2f MB (%.2f%%)", memMB, limitMB, memPct))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Network I/O:"), m.styles.FieldValue.Render(fmt.Sprintf("Rx %.2f MB / Tx %.2f MB", rxMB, txMB))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Block I/O:"), m.styles.FieldValue.Render(fmt.Sprintf("Read %d B / Write %d B", st.BlockRead, st.BlockWrite))),
			}

			var sb strings.Builder
			sb.WriteString(strings.Join(selectedBlock, "\n"))
			sb.WriteString("\n")
			sb.WriteString(divider)
			sb.WriteString("\n")
			sb.WriteString(strings.Join(containerBlock, "\n"))
			sb.WriteString("\n")
			sb.WriteString(divider)
			sb.WriteString("\n")
			sb.WriteString(strings.Join(statsBlock, "\n"))
			sb.WriteString("\n")
			sb.WriteString(divider)
			sb.WriteString("\n")
			sb.WriteString(m.renderContainerResourceHistory(wsWidth))
			sb.WriteString("\n")
			sb.WriteString(m.styles.MutedText.Render(
				"Deep inspection (health, limits, security, mounts, sockets) lives on the [Diagnostics] tab — [alt+6]"))
			statsContent = sb.String()
		}
		content = lipgloss.JoinVertical(lipgloss.Left, tableContent, "", divider, statsContent)

	case domain.TabLogs:
		if len(m.logLines) > 0 || m.logAllMode {
			follow := m.styles.MutedText.Render("follow:off")
			if m.logFollow {
				follow = m.styles.StatusRunning.Render("follow:on")
			}
			status := fmt.Sprintf("%s | lines:%d/%d | %.1f/s%s",
				follow, len(m.logView), len(m.logLines), m.logFilter.RatePerSec, m.logFilterSummary())
			if m.logGotoMode {
				status = fmt.Sprintf("GOTO LINE: %s", m.logGotoInput)
			} else if m.logSearchMode {
				status = fmt.Sprintf("SEARCH: %s", m.logSearchInput)
			} else if m.logSearchQuery != "" {
				total := len(m.logSearchMatches)
				cur := 0
				if total > 0 {
					cur = m.logSearchIdx + 1
				}
				status = fmt.Sprintf("match %d/%d | /%s  (n/N to move)", cur, total, m.logSearchQuery)
			}
			content = m.styles.LogsBox.Render(
				lipgloss.JoinVertical(lipgloss.Left, m.logsViewport.View(), m.styles.MutedText.Render(status)),
			)
		} else {
			content = m.styles.MutedText.Render("Select a container to view logs...")
		}

	case domain.TabTop:
		content = m.tableView.RenderProcesses(m.activeProcesses, m.selectedProcIdx)

	case domain.TabFiles:
		localStyle := m.styles.InactivePane
		if m.currentFocus == domain.FocusFilePaneLocal {
			localStyle = m.styles.ActivePane
		}
		contStyle := m.styles.InactivePane
		if m.currentFocus == domain.FocusFilePaneContainer {
			contStyle = m.styles.ActivePane
		}

		// Each pane has a border (1) + padding (1) on each side = 4 chars
		// horizontal overhead. Truncate the path labels to the available inner
		// width so a long path cannot wrap and break the two-pane layout.
		paneWidth := (wsWidth - 4) / 2
		if paneWidth < 20 {
			paneWidth = 20
		}
		innerWidth := paneWidth - 4
		if innerWidth < 16 {
			innerWidth = 16
		}

		pathMax := innerWidth - len("Local Path: ") - 1
		if pathMax < 6 {
			pathMax = 6
		}
		localPath := truncateString(m.localPath, pathMax)
		contPath := truncateString(m.containerPath, pathMax)

		maxLines := mainHeight - 13
		if maxLines < 5 {
			maxLines = 5
		}

		localPane := localStyle.Width(paneWidth).Render(fmt.Sprintf("%s %s\n%s", m.styles.FieldKey.Render("Local Path:"), m.styles.FieldValue.Render(localPath), m.tableView.RenderFiles(m.localFiles, m.selectedLocalIdx, m.localSelection, innerWidth, maxLines)))
		containerPane := contStyle.Width(paneWidth).Render(fmt.Sprintf("%s %s\n%s", m.styles.FieldKey.Render("Container Path:"), m.styles.FieldValue.Render(contPath), m.tableView.RenderFiles(m.containerFiles, m.selectedContIdx, m.containerSelection, innerWidth, maxLines)))
		content = lipgloss.JoinHorizontal(lipgloss.Top, localPane, containerPane)

	case domain.TabDiagnostics:
		sel := m.getSelectedContainer()
		if sel == nil {
			content = m.styles.MutedText.Render("Select a container to inspect it ([o] to choose one).")
			break
		}
		diagBlock := m.renderContainerDiagnostics(sel.ID)
		div := m.blockDivider(wsWidth)
		// Budget: the workspace content area (already excluding the context
		// menu) minus the tab bar with its bottom margin, the diagnostics block
		// and the divider.
		avail := m.workspaceContentRows() - 2 - lipgloss.Height(diagBlock) - 1
		if avail < 6 {
			avail = 6
		}
		panel := m.renderNetConnPanel(wsWidth, avail)
		// Row bookkeeping for the mouse hit test: the tab bar and its margin,
		// the diagnostics block, the divider and the panel's own header rows.
		m.netConnDataTop = workspaceFirstRow + 2 + lipgloss.Height(diagBlock) + 1 + m.netConnPanelHeaderRows
		content = lipgloss.JoinVertical(lipgloss.Left, diagBlock, div, panel)
		// On a very short terminal the fixed diagnostics block alone can exceed
		// the workspace: clip it rather than pushing the context menu off screen.
		content = clipToRows(content, m.workspaceContentRows()-2,
			m.styles.MutedText.Render("... window too short to show everything - enlarge it or use [alt+1] Details"))

	case domain.TabEnv:
		if len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			content = fmt.Sprintf("%s %s\n\n", m.styles.FieldKey.Render("ENVIRONMENT VARIABLES FOR"), m.styles.FieldValue.Render(c.Name))
			maskState := "secrets masked — [h] to reveal"
			if m.envReveal {
				maskState = "secrets revealed — [h] to mask"
			}
			content += m.styles.MutedText.Render(maskState) + "\n\n"
			if len(c.Env) == 0 {
				content += m.styles.MutedText.Render("No environment variables found.")
			} else {
				for _, envVar := range c.Env {
					parts := strings.SplitN(envVar, "=", 2)
					if len(parts) == 2 {
						// Secret-looking values are masked until the user reveals
						// them (2.3).
						content += fmt.Sprintf("%s=%s\n",
							m.styles.FieldKey.Render(parts[0]),
							m.styles.FieldValue.Render(RenderEnvValue(parts[0], parts[1], m.envReveal)))
					} else {
						content += fmt.Sprintf("%s\n", m.styles.CleanText.Render(envVar))
					}
				}
			}
		} else {
			content = "No container selected."
		}
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, content)
}

// clipToRows truncates a rendered block to at most rows terminal lines,
// replacing the last visible line with note when anything was cut.
func clipToRows(content string, rows int, note string) string {
	if rows < 2 {
		return content
	}
	lines := strings.Split(content, "\n")
	if len(lines) <= rows {
		return content
	}
	lines = append(lines[:rows-1], note)
	return strings.Join(lines, "\n")
}

// appendRenderedLines appends rendered blocks to dst as individual terminal
// lines. lipgloss styles can add rows (borders, margins), so anything that is
// counted for scrolling or mouse hit-testing must be flattened first.
func appendRenderedLines(dst []string, blocks ...string) []string {
	for _, b := range blocks {
		dst = append(dst, strings.Split(b, "\n")...)
	}
	return dst
}

// blockDivider renders the horizontal rule used to separate blocks inside a
// workspace. Every section uses it so the panels line up visually.
func (m *Model) blockDivider(width int) string {
	return m.styles.MutedText.Render(strings.Repeat("─", max(20, width-6)))
}

// systemBodyLines builds the full System workspace content as individual
// lines, plus the hub-index -> line-offset map used for scrolling and mouse
// hit-testing. Nothing is dropped here: renderSystemSection decides which
// slice of these lines is visible.
func (m *Model) systemBodyLines(width int) ([]string, map[int]int) {
	hostLoad := fmt.Sprintf(
		"%s %s\n%s %s",
		m.styles.FieldKey.Render("Host CPU Load:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%%", m.systemStats.CPUUsagePct)),
		m.styles.FieldKey.Render("Host Memory:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% of %d MB", m.systemStats.RAMUsagePct, m.systemStats.TotalMemory/(1024*1024))),
	)

	// Aggregate container stats
	containerLoad := ""
	if m.allContainerRunning > 0 {
		memPct := 0.0
		if m.allContainerMemLimit > 0 {
			memPct = float64(m.allContainerMemUsage) / float64(m.allContainerMemLimit) * 100
		}
		hostCPUPct := m.systemStats.CPUUsagePct
		containerCPUPctOfHost := 0.0
		if hostCPUPct > 0 {
			containerCPUPctOfHost = (m.allContainerCPU / hostCPUPct) * 100
		}

		containerLoad = fmt.Sprintf(
			"%s %s\n%s %s\n%s %s\n%s %s",
			m.styles.FieldKey.Render("Containers (running):"), m.styles.FieldValue.Render(fmt.Sprintf("%d", m.allContainerRunning)),
			m.styles.FieldKey.Render("Total Container CPU:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% (%.1f%% of host)", m.allContainerCPU, containerCPUPctOfHost)),
			m.styles.FieldKey.Render("Total Container Memory:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% (%d MB / %d MB)", memPct, m.allContainerMemUsage/(1024*1024), m.allContainerMemLimit/(1024*1024))),
			m.styles.FieldKey.Render("Container CPU % of Total:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%%", containerCPUPctOfHost)),
		)
	} else {
		containerLoad = m.styles.MutedText.Render("No running containers")
	}

	// Host disk usage
	diskUsage := m.diskUsage
	hostTotalGB := float64(diskUsage.HostTotalBytes) / (1024 * 1024 * 1024)
	hostUsedGB := float64(diskUsage.HostUsedBytes) / (1024 * 1024 * 1024)
	hostFreeGB := float64(diskUsage.HostFreeBytes) / (1024 * 1024 * 1024)
	hostUsedPct := 0.0
	if diskUsage.HostTotalBytes > 0 {
		hostUsedPct = float64(diskUsage.HostUsedBytes) / float64(diskUsage.HostTotalBytes) * 100
	}

	// Total Docker disk usage
	dockerTotalMB := (diskUsage.LayersSize + diskUsage.ImagesSize + diskUsage.ContainersSize + diskUsage.VolumesSize) / (1024 * 1024)
	dockerTotalGB := float64(dockerTotalMB) / 1024
	dockerPctOfHost := 0.0
	if diskUsage.HostTotalBytes > 0 {
		dockerPctOfHost = float64(diskUsage.LayersSize+diskUsage.ImagesSize+diskUsage.ContainersSize+diskUsage.VolumesSize) / float64(diskUsage.HostTotalBytes) * 100
	}

	diskLines := []string{
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Host Disk Total:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f GB", hostTotalGB))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Host Disk Used:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f GB (%.1f%%)", hostUsedGB, hostUsedPct))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Host Disk Free:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f GB", hostFreeGB))),
		"",
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Docker Total Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB (%.2f GB, %.1f%% of host)", dockerTotalMB, dockerTotalGB, dockerPctOfHost))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Layers:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.LayersSize/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Images:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.ImagesSize/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Containers:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.ContainersSize/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Volumes:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.VolumesSize/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Reclaimable Space:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.ReclaimableSpace/(1024*1024)))),
		"",
		m.styles.TableHeader.Render("STORAGE ANALYZER (per-category)"),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Images:")+":", m.styles.FieldValue.Render(fmt.Sprintf("size %d MB | reclaimable %d MB", diskUsage.ImagesSize/(1024*1024), diskUsage.ImagesReclaimable/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Containers:")+":", m.styles.FieldValue.Render(fmt.Sprintf("size %d MB | reclaimable %d MB", diskUsage.ContainersSize/(1024*1024), diskUsage.ContainersReclaimable/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Volumes:")+":", m.styles.FieldValue.Render(fmt.Sprintf("size %d MB | reclaimable %d MB", diskUsage.VolumesSize/(1024*1024), diskUsage.VolumesReclaimable/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Build Cache:")+":", m.styles.FieldValue.Render(fmt.Sprintf("size %d MB | reclaimable %d MB", diskUsage.BuildCacheSize/(1024*1024), diskUsage.BuildCacheReclaimable/(1024*1024)))),
		"",
		m.styles.TableHeader.Render("DAEMON INFO"),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Storage Driver:"), m.styles.FieldValue.Render(m.systemStats.StorageDriver)),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Docker Root:"), m.styles.FieldValue.Render(m.systemStats.DockerRootDir)),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Cgroup Version:"), m.styles.FieldValue.Render(m.systemStats.CgroupVersion)),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Architecture:"), m.styles.FieldValue.Render(m.systemStats.Architecture)),
	}

	if width <= 0 {
		width = 80
	}
	div := m.blockDivider(width)

	var lines []string
	block := func(header string, body string) {
		if header != "" {
			lines = appendRenderedLines(lines, m.styles.TableHeader.Render(header))
		}
		lines = appendRenderedLines(lines, body, div, "")
	}

	block("HOST LOAD", hostLoad)
	block("CONTAINER LOAD", containerLoad)
	block("", m.renderResourceHistoryPanel(width)) // the panel renders its own header
	block("DISK USAGE", strings.Join(diskLines, "\n")+"\n"+m.renderReclaimableBar(width))
	block("", m.renderResourceAlerts())

	hubLines, hubRows := m.actionsHubLines(width)
	offset := len(lines)
	lines = append(lines, hubLines...) // already flattened by actionsHubLines
	rowOf := make(map[int]int, len(hubRows))
	for idx, off := range hubRows {
		rowOf[idx] = offset + off
	}
	return lines, rowOf
}

// workspaceFirstRow is the terminal row where workspace content starts (the
// header occupies row 0 and the workspace border row 1).
const workspaceFirstRow = 2

// systemTitleHeight measures the sticky System title. The table-header style
// draws a rule underneath, so it is taller than one line; measuring it keeps the
// scroll budget and the click rows in step with the style.
func (m *Model) systemTitleHeight() int {
	return lipgloss.Height(m.styles.TableHeader.Render("SYSTEM"))
}

// systemFirstContentRow is the terminal row of the first scrollable System line.
func (m *Model) systemFirstContentRow() int {
	return workspaceFirstRow + m.systemTitleHeight()
}

// systemScrollRows is the number of System lines that fit on screen, i.e. the
// workspace content height minus the sticky title, the blank separator and the
// section's context menu.
func (m *Model) systemScrollRows() int {
	rows := m.workspaceContentRows() - m.systemTitleHeight()
	if rows < 5 {
		rows = 5
	}
	return rows
}

// clampSystemScroll keeps the offset inside the content.
func (m *Model) clampSystemScroll() {
	maxScroll := m.systemLineCount - m.systemVisibleRows
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.systemScroll > maxScroll {
		m.systemScroll = maxScroll
	}
	if m.systemScroll < 0 {
		m.systemScroll = 0
	}
}

// scrollSystem moves the System workspace by delta lines (negative scrolls up).
func (m *Model) scrollSystem(delta int) {
	m.systemScroll += delta
	m.systemVisibleRows = m.systemScrollRows()
	m.clampSystemScroll()
}

// scrollSystemTo jumps to an absolute offset ("home"/"end").
func (m *Model) scrollSystemTo(offset int) {
	m.systemScroll = offset
	m.systemVisibleRows = m.systemScrollRows()
	m.clampSystemScroll()
}

// moveSystemHubSelection moves the Actions hub cursor and asks the next render
// to scroll the selected row into view.
func (m *Model) moveSystemHubSelection(delta int) {
	if len(m.systemActions) == 0 {
		return
	}
	m.selectedIdx += delta
	if m.selectedIdx < 0 {
		m.selectedIdx = 0
	}
	if m.selectedIdx > len(m.systemActions)-1 {
		m.selectedIdx = len(m.systemActions) - 1
	}
	m.systemFollowHub = true
}

// systemContextMenu returns the System section hints. renderWorkspace shows it
// and systemScrollRows measures it, so the scroll budget can never disagree
// with what is actually drawn.
func (m *Model) systemContextMenu() string {
	return m.styles.MutedText.Render(
		"Actions:\n" +
			"  [j/k] select action   [Enter]/click launch   [up/down PgUp/PgDn Home/End] or wheel scroll\n" +
			"  [c] Disk Cleanup (Moderate)        [p] Prune Docker (Safe) - keeps volumes\n" +
			"  [b] Clean Build Cache (Safe)       [B] Clean ALL Build Cache (Aggressive)",
	)
}

// renderSystemSection renders the visible slice of the System workspace and
// records where each Actions-hub row landed so clicks can hit it.
func (m *Model) renderSystemSection() string {
	width := m.tableView.width
	if width <= 0 {
		width = 80
	}

	lines, hubRows := m.systemBodyLines(width)
	m.systemLineCount = len(lines)
	m.systemVisibleRows = m.systemScrollRows()

	// Keep the highlighted hub entry on screen after a j/k move.
	if m.systemFollowHub {
		m.systemFollowHub = false
		if off, ok := hubRows[m.selectedIdx]; ok {
			if off < m.systemScroll {
				m.systemScroll = off
			}
			if off >= m.systemScroll+m.systemVisibleRows {
				m.systemScroll = off - m.systemVisibleRows + 1
			}
		}
	}
	m.clampSystemScroll()

	start := m.systemScroll
	end := start + m.systemVisibleRows
	if end > len(lines) {
		end = len(lines)
	}
	if start > end {
		start = end
	}

	m.systemActionRows = make(map[int]int, len(hubRows))
	for idx, off := range hubRows {
		if off >= start && off < end {
			m.systemActionRows[m.systemFirstContentRow()+(off-start)] = idx
		}
	}

	title := fmt.Sprintf("SYSTEM RESOURCE & DISK USAGE OVERVIEW  (lines %d-%d of %d)", start+1, end, len(lines))
	if end < len(lines) {
		title += "  [more below]"
	}
	if start > 0 {
		title += "  [more above]"
	}
	return m.styles.TableHeader.Render(title) + "\n" + strings.Join(lines[start:end], "\n")
}

func (m *Model) sortIndicator() string {
	st := m.sortStateFor(m.currentSection)
	if st == nil {
		return ""
	}
	names := tableColumnNames[m.currentSection]
	colName := "?"
	if st.Column >= 0 && st.Column < len(names) {
		colName = names[st.Column]
	}
	dir := "↓"
	if st.Asc {
		dir = "↑"
	}
	return fmt.Sprintf(" | Sort: %s %s", colName, dir)
}

func (m *Model) renderFooter() string {
	if m.opRunning {
		var indicator string
		if m.opTotal > 1 {
			indicator = m.renderStepBar()
		} else {
			indicator = m.opSpinner.View()
		}
		line := fmt.Sprintf("%s %s", indicator, m.opLabel)
		if m.opTotal > 1 {
			line += fmt.Sprintf(" (step %d/%d)", m.opDone+1, m.opTotal)
		}
		return m.styles.Footer.Width(m.termWidth - 2).Render(line)
	}

	status := m.statusNotification
	if status == "" {
		status = "Ready"
	}

	shortcuts := "[Tab] Focus | [1-8] domain.Section | [Alt+1..6] Tabs | [q] Quit"
	footer := m.styles.Footer.Width(m.termWidth - 2).Render(fmt.Sprintf("%s%s | Status: %s", shortcuts, m.sortIndicator(), status))
	if banner := m.alertBanner(); banner != "" {
		return banner + "\n" + footer
	}
	return footer
}

// buildEventsOptions converts the current event filter selections into a
// docker events filter set.
func (m *Model) buildEventsOptions() types.EventsOptions {
	args := filters.NewArgs()
	f := m.eventFilterOpts
	if f.Container != "" {
		args.Add("container", f.Container)
	}
	if f.Image != "" {
		args.Add("image", f.Image)
	}
	if f.Network != "" {
		args.Add("network", f.Network)
	}
	if f.Volume != "" {
		args.Add("volume", f.Volume)
	}
	if f.Service != "" {
		args.Add("service", f.Service)
	}
	if f.Type != "" {
		args.Add("type", f.Type)
	}
	return types.EventsOptions{Filters: args}
}


func (m *Model) stopEventStream() {
	if m.eventStopCh != nil {
		close(m.eventStopCh)
		m.eventStopCh = nil
	}
	m.eventStreamCh = nil
}

func (m *Model) renderResourceHistoryPanel(width int) string {
	samples := m.resourceHistory.Samples()
	if len(samples) == 0 {
		return m.styles.TableHeader.Render("RESOURCE HISTORY (host & containers)") + " " +
			m.styles.MutedText.Render("collecting samples…")
	}
	now := time.Now()
	sw := sparkWidth(width)
	last := samples[len(samples)-1]

	row := func(label string, series []float64, current float64, pick func(domain.ResourceAverages) string) string {
		return fmt.Sprintf("  %s %s %s   %s",
			m.styles.FieldKey.Render(label),
			m.sparkline(series, sw),
			m.styles.FieldValue.Render(fmt.Sprintf("%6.1f%%", current)),
			m.styles.MutedText.Render(aggregateLine(samples, now, pick)))
	}

	rates := domain.NetRateSeries(samples)
	netSeries, _ := domain.NormalizeSeries(rates)
	lastRate := 0.0
	if len(rates) > 0 {
		lastRate = rates[len(rates)-1]
	}

	return strings.Join([]string{
		m.styles.TableHeader.Render(fmt.Sprintf("RESOURCE HISTORY (host & containers · %d/%d samples)",
			len(samples), m.resourceHistory.Cap())),
		row("Host CPU", cpuSeries(samples), last.CPU, func(a domain.ResourceAverages) string { return formatAvgPct(a, a.CPU) }),
		row("Host MEM", memSeries(samples), last.Mem, func(a domain.ResourceAverages) string { return formatAvgPct(a, a.Mem) }),
		fmt.Sprintf("  %s %s %s   %s",
			m.styles.FieldKey.Render("Host NET"),
			m.sparkline(netSeries, sw),
			m.styles.FieldValue.Render(fmt.Sprintf("%9s", domain.FormatRate(lastRate))),
			m.styles.MutedText.Render(aggregateLine(samples, now, formatAvgRate))),
		fmt.Sprintf("  %s %s %s   %s %s %s",
			m.styles.FieldKey.Render("Cont CPU"),
			m.sparkline(domain.DockerCPUSeries(samples), sw/2),
			m.styles.FieldValue.Render(fmt.Sprintf("%6.1f%%", last.DockerCPU)),
			m.styles.FieldKey.Render("Cont MEM"),
			m.sparkline(domain.DockerMemSeries(samples), sw/2),
			m.styles.FieldValue.Render(fmt.Sprintf("%6.1f%%", last.DockerMem))),
	}, "\n")
}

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

func (m *Model) renderResourceAlerts() string {
	th := domain.DefaultThresholds()
	du := m.diskUsage
	var badges []string

	add := func(risk domain.RiskLevel, text string) {
		badges = append(badges, riskBadgeText(risk)+" "+text)
	}

	if du.HostTotalBytes > 0 {
		pct := float64(du.HostUsedBytes) / float64(du.HostTotalBytes) * 100
		if pct > th.DiskUsagePct {
			add(domain.RiskAggressive, fmt.Sprintf("Host disk at %.0f%% (threshold %.0f%%)", pct, th.DiskUsagePct))
		}
	}
	if m.systemStats.RAMUsagePct > th.MemUsagePct {
		add(domain.RiskAggressive, fmt.Sprintf("Host memory at %.0f%% (threshold %.0f%%)", m.systemStats.RAMUsagePct, th.MemUsagePct))
	}
	dockerTotal := du.LayersSize + du.ImagesSize + du.ContainersSize + du.VolumesSize + du.BuildCacheSize
	if du.HostTotalBytes > 0 && dockerTotal > 0 {
		pct := float64(dockerTotal) / float64(du.HostTotalBytes) * 100
		if pct > th.DockerStoragePct {
			add(domain.RiskModerate, fmt.Sprintf("Docker storage is %.0f%% of the disk", pct))
		}
	}
	if du.BuildCacheSize > th.BuildCacheBytes {
		add(domain.RiskModerate, fmt.Sprintf("Build cache at %s — [b] cleans it safely", formatBytes(du.BuildCacheSize)))
	}
	orphans := 0
	for _, v := range m.volumes {
		if v.IsOrphan {
			orphans++
		}
	}
	if orphans > 0 {
		add(domain.RiskModerate, fmt.Sprintf("%d orphan volume(s) — [4] then [o] to review", orphans))
	}

	if len(badges) == 0 {
		return m.styles.StatusRunning.Render("No resource alerts")
	}
	return m.styles.TableHeader.Render("RESOURCE ALERTS") + "\n  " + strings.Join(badges, "\n  ")
}


func (m *Model) recordContainerSample(containerID string, st domain.ContainerRealtimeStats) {
	if containerID == "" {
		return
	}
	if m.containerHistoryID != containerID {
		m.containerHistory.Reset()
		m.containerHistoryID = containerID
	}
	m.containerHistory.Add(domain.ContainerSampleFrom(st, time.Now()))
}

func (m *Model) recordResourceSample(s domain.ResourceSample) {
	s.DockerCPU = m.allContainerCPU
	if m.allContainerMemLimit > 0 {
		s.DockerMem = float64(m.allContainerMemUsage) / float64(m.allContainerMemLimit) * 100
	}
	if s.Time.IsZero() {
		s.Time = time.Now()
	}
	m.resourceHistory.Add(s)
}

func (m *Model) currentResourceSample() domain.ResourceSample {
	if s, ok := m.resourceHistory.Last(); ok {
		return s
	}
	s := domain.ResourceSample{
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

func (m *Model) applyFileDiff(msg docker.FileDiffMsg) {
	m.diffData.Loading = false
	if msg.Err != nil {
		m.diffData.Err = msg.Err.Error()
		m.statusNotification = "Diff failed: " + msg.Err.Error()
		return
	}
	m.diffData.Err = ""
	m.diffData.Result = docker.ComputeLineDiff(docker.SplitDiffLines(msg.Local), docker.SplitDiffLines(msg.Container))
	m.diffData.Offset = 0
	m.statusNotification = "Diff " + filepath.Base(msg.LocalPath) + ": " + m.diffData.Result.Summary()
}

func (m *Model) envManagerEnvLoaded(containerID string, env []string) {
	if m.activeModal != domain.ModalEnvManager || m.envManager.ContainerID != containerID {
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

func (m *Model) generateDiagnosticReportCmd() tea.Cmd {
	return m.dockerService.GenerateDiagnosticReportCmd(m.events, m.currentResourceSample())
}

func (m *Model) handleDiffKeys(key string) tea.Cmd {
	switch key {
	case "q", "esc":
		m.activeModal = domain.ModalNone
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
		m.activeModal = domain.ModalNone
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
		m.editEnvForm = EnvEditFormFromVars(s.ContainerID, strings.Join(envVarsToStrings(s.Vars), "\n"))
		m.activeModal = domain.ModalEditEnv
	}
	return nil
}

func (m *Model) handleWave2Keys(key string) (tea.Cmd, bool) {
	if m.currentSection != domain.SectionContainers {
		return nil, false
	}
	switch m.currentTab {
	case domain.TabFiles:
		if key == "D" {
			return m.openFileDiff(), true
		}
	case domain.TabEnv:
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

func (m *Model) openEnvManager() tea.Cmd {
	c := m.getSelectedContainer()
	if c == nil {
		return m.setStatus("No container selected")
	}
	m.envManager = NewEnvManagerState(c.ID, c.Name, c.Env)
	m.envManager.Reveal = m.envReveal
	m.activeModal = domain.ModalEnvManager
	if len(c.Env) == 0 {
		return m.dockerService.FetchContainerEnvCmd(c.ID)
	}
	return nil
}

func (m *Model) openFileDiff() tea.Cmd {
	c := m.getSelectedContainer()
	if c == nil {
		return m.setStatus("Diff needs a selected container")
	}
	localName, containerName, ok := docker.PairDiffTargets(m.localFiles, m.containerFiles, m.selectedLocalIdx, m.selectedContIdx, m.currentFocus)
	if !ok {
		return m.setStatus("Diff needs a file in both panes (same name, or one selected per pane)")
	}
	localPath := filepath.Join(m.localPath, localName)
	containerPath := filepath.Join(m.containerPath, containerName)
	m.diffData = docker.FileDiffData{
		LeftLabel:  "local " + localPath,
		RightLabel: c.Name + " " + containerPath,
		LeftPath:   localPath,
		RightPath:  containerPath,
		Loading:    true,
	}
	m.activeModal = domain.ModalDiff
	return m.dockerService.FileDiffCmd(localPath, containerPath, c.ID)
}

func (m *Model) openSaveReportPrompt() tea.Cmd {
	if strings.TrimSpace(m.diagnosticReport.Body) == "" {
		return m.setStatus("Generate a diagnostic report first ([r] in Diagnostics)")
	}
	m.saveLogForm = domain.SaveLogForm{
		Directory: userHomeDir(),
		FileName:  defaultReportFileName(time.Now()),
		Kind:      saveKindReport,
	}
	m.formActiveField = 0
	m.modalInputs = nil
	m.lastModalInit = domain.ModalNone
	m.activeModal = domain.ModalSaveLog
	return nil
}

func (m *Model) orphanVolumeDataAction(key string) tea.Cmd {
	if m.orphanSel < 0 || m.orphanSel >= len(m.orphanVolumes) {
		return m.setStatus("No orphan volume highlighted")
	}
	vol := m.orphanVolumes[m.orphanSel]
	switch key {
	case "B":
		m.confirmData = domain.ConfirmModalData{
			Title:      "Backup Volume",
			Message:    "Archive this volume to ~/<volume>.tar.gz using a transient alpine container.",
			Action:     domain.ActionBackupVolume,
			TargetID:   vol.Name,
			TargetName: vol.Name,
			Risk:       domain.RiskSafe, ShowRisk: true,
			WhatFrees: "Nothing — this only writes a tar.gz copy.",
			WhatKeeps: "The volume and its data are untouched.",
		}
		m.activeModal = domain.ModalConfirm
		return nil
	case "Z":
		m.confirmData = domain.ConfirmModalData{
			Title:       "Restore Volume",
			Message:     "Replace this volume's contents with ~/<volume>.tar.gz.",
			Action:      domain.ActionRestoreVolume,
			TargetID:    vol.Name,
			TargetName:  vol.Name,
			IsDangerous: true,
			Risk:        domain.RiskAggressive, ShowRisk: true,
			WhatFrees: "Everything currently inside the volume is deleted first.",
			WhatKeeps: "Only the data contained in the backup archive.",
		}
		m.activeModal = domain.ModalConfirm
		return nil
	case "X":
		m.activeModal = domain.ModalNone
		path := filepath.Join(userHomeDir(), vol.Name+"-export.tar.gz")
		return tea.Batch(
			m.startOp("Exporting volume "+vol.Name),
			m.dockerService.VolumeExportCmd(vol.Name, path),
		)
	}
	return nil
}

func (m *Model) renderContainerResourceHistory(width int) string {
	samples := m.containerHistory.Samples()
	if len(samples) == 0 {
		return m.styles.TableHeader.Render("RESOURCE HISTORY:") + " " +
			m.styles.MutedText.Render("collecting samples…")
	}
	now := time.Now()
	sw := sparkWidth(width)
	last := samples[len(samples)-1]

	rates := domain.NetRateSeries(samples)
	netSeries, peak := domain.NormalizeSeries(rates)
	lastRate := 0.0
	if len(rates) > 0 {
		lastRate = rates[len(rates)-1]
	}

	head := fmt.Sprintf("RESOURCE HISTORY (3s samples · %d pts", len(samples))
	if peak > 0 {
		head += " · net peak " + domain.FormatRate(peak)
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
			aggregateLine(samples, now, func(a domain.ResourceAverages) string { return formatAvgPct(a, a.CPU) })),
		row("MEM", m.sparkline(memSeries(samples), sw), fmt.Sprintf("%6.1f%%", last.Mem),
			aggregateLine(samples, now, func(a domain.ResourceAverages) string { return formatAvgPct(a, a.Mem) })),
		row("NET", m.sparkline(netSeries, sw), fmt.Sprintf("%9s", domain.FormatRate(lastRate)),
			aggregateLine(samples, now, formatAvgRate)),
	}, "\n")
}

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

func (m *Model) runDiagnosticAction(a domain.DiagnosticAction) tea.Cmd {
	if a.Navigate != nil {
		m.currentSection = *a.Navigate
		m.selectedIdx = 0
		m.currentFocus = domain.FocusWorkspace
		m.clearFileSelections()
		return m.refreshCurrentSectionCmd()
	}
	switch a.Kind {
	case domain.ActionOpenCleanupForm:
		m.openCleanupForm()
		return nil
	case domain.ActionGenerateReport:
		return tea.Batch(m.startOp("Generating diagnostic report"), m.generateDiagnosticReportCmd())
	}

	frees, keeps := diagnosticActionCopy(a.Kind, m.diskUsage)
	m.confirmData = domain.ConfirmModalData{
		Title:       a.Label,
		Message:     a.Desc,
		Action:      a.Kind,
		TargetID:    a.Key,
		TargetName:  a.Label,
		IsDangerous: a.Risk == domain.RiskAggressive,
		Risk:        a.Risk,
		ShowRisk:    true,
		WhatFrees:   frees,
		WhatKeeps:   keeps,
	}
	m.activeModal = domain.ModalConfirm
	return nil
}

func (m *Model) saveDiagnosticReportCmd() tea.Cmd {
	return m.saveReportToPathCmd(filepath.Join(userHomeDir(), defaultReportFileName(time.Now())))
}

func (m *Model) saveReportToPathCmd(path string) tea.Cmd {
	body := m.diagnosticReport.Body
	return func() tea.Msg {
		if strings.TrimSpace(body) == "" {
			return docker.ActionResultMsg{Err: fmt.Errorf("no diagnostic report has been generated yet")}
		}
		full := normalizeUserPath(path)
		if dir := filepath.Dir(full); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return docker.ActionResultMsg{Err: fmt.Errorf("failed to save report: %w", err)}
			}
		}
		if err := os.WriteFile(full, []byte(body), 0644); err != nil {
			return docker.ActionResultMsg{Err: fmt.Errorf("failed to save report: %w", err)}
		}
		return docker.ActionResultMsg{Message: "Diagnostic report saved to " + full}
	}
}

func (m *Model) showInspectText(title, body string) {
	m.inspectTitle = title
	m.inspectContent = body
	m.inspectViewport.SetContent(body)
	m.inspectViewport.GotoTop()
	m.activeModal = domain.ModalInspect
}

func (m *Model) volumeBrowseSelected() (domain.FileItem, bool) {
	if m.volumeBrowseSel < 0 || m.volumeBrowseSel >= len(m.volumeBrowseFiles) {
		return domain.FileItem{}, false
	}
	return m.volumeBrowseFiles[m.volumeBrowseSel], true
}

func (m *Model) markedOrphanNames() []string {
	var names []string
	for i, v := range m.orphanVolumes {
		if m.orphanSelected[i] {
			names = append(names, v.Name)
		}
	}
	return names
}

func (m *Model) openOrphanVolumesModal() {
	m.orphanVolumes = docker.OrphanVolumes(m.volumes)
	m.orphanSelected = map[int]bool{}
	m.orphanSel = 0
	m.activeModal = domain.ModalOrphanVolumes
	if len(m.orphanVolumes) == 0 {
		m.statusNotification = "No orphan volumes — every volume is mounted by a container"
	}
}

func (m *Model) openVolumeBrowse(name string) tea.Cmd {
	m.volumeBrowseName = name
	m.volumeBrowseSub = ""
	m.volumeBrowseMount = ""
	m.volumeBrowsePath = name + ":/"
	m.volumeBrowseFiles = nil
	m.volumeBrowseNote = "Reading volume contents…"
	m.volumeBrowseHelper = false
	m.volumeBrowseSel = 0
	m.activeModal = domain.ModalVolumeBrowse
	return m.dockerService.VolumeBrowseCmd(name, "")
}

func (m *Model) composeKeys(key string) (tea.Cmd, bool) {
	if m.selectedIdx >= len(m.compose) {
		return nil, false
	}
	st := m.compose[m.selectedIdx]
	confirm := func(title, msg string, action domain.ActionType, risk domain.RiskLevel, frees, keeps string) (tea.Cmd, bool) {
		m.confirmData = domain.ConfirmModalData{
			Title: title, Message: msg, Action: action,
			TargetID: st.Name, TargetName: st.Name, ConfigPath: st.ConfigPath,
			IsDangerous: risk == domain.RiskAggressive,
			Risk:        risk, ShowRisk: true,
			WhatFrees: frees, WhatKeeps: keeps,
		}
		m.activeModal = domain.ModalConfirm
		return nil, true
	}
	switch key {
	case "v":
		stack := st
		m.composeServiceView = &stack
		m.composeServiceSel = 0
		m.activeModal = domain.ModalComposeService
		return nil, true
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
		return confirm("Compose Watch", "Start `compose watch` and capture its first output.",
			domain.ActionComposeWatch, domain.RiskSafe,
			"Nothing — watch only rebuilds/syncs on file changes.",
			"Everything.")
	}
	return nil, false
}

func (m *Model) containerKeys(key string) (tea.Cmd, bool) {
	c := m.getSelectedContainer()
	if c == nil {
		return nil, false
	}
	confirm := func(title, msg string, action domain.ActionType, risk domain.RiskLevel) (tea.Cmd, bool) {
		m.confirmData = domain.ConfirmModalData{
			Title:       title,
			Message:     msg,
			Action:      action,
			TargetID:    c.ID,
			TargetName:  c.Name,
			IsDangerous: risk == domain.RiskAggressive,
			Risk:        risk,
			ShowRisk:    true,
		}
		m.activeModal = domain.ModalConfirm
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

func (m *Model) diagnosticsKeys(key string) (tea.Cmd, bool) {
	if key == "enter" {
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.diagnosticActions) {
			return m.runDiagnosticAction(m.diagnosticActions[m.selectedIdx]), true
		}
		return nil, true
	}
	if key == "i" && m.diagnosticReport.Body != "" {
		m.activeModal = domain.ModalDiagnosticReport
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
	case "S":
		m.imageSearchForm = domain.ImageSearchForm{}
		m.imageSearchResults = nil
		m.imageSearchSel = 0
		m.formActiveField = 0
		m.activeModal = domain.ModalImageSearch
		return nil, true
	case "X":
		m.confirmData = domain.ConfirmModalData{
			Title: "Remove Dangling Images", Message: "Remove all untagged (dangling) image layers.",
			Action: domain.ActionRemoveDangling, TargetID: "dangling", TargetName: "Dangling images",
			Risk: domain.RiskSafe, ShowRisk: true,
			WhatFrees: "Untagged intermediate layers left behind by builds.",
			WhatKeeps: "Every tagged image and all containers.",
		}
		m.activeModal = domain.ModalConfirm
		return nil, true
	case "Z":
		m.confirmData = domain.ConfirmModalData{
			Title: "Remove Unused Images", Message: "Remove every image not used by a container.",
			Action: domain.ActionRemoveUnused, TargetID: "unused", TargetName: "Unused images",
			IsDangerous: true, Risk: domain.RiskModerate, ShowRisk: true,
			WhatFrees: "Images no container references (they can be pulled again).",
			WhatKeeps: "Images used by existing containers, and all volumes.",
		}
		m.activeModal = domain.ModalConfirm
		return nil, true
	}

	if img == nil {
		return nil, false
	}
	switch key {
	case "h":
		return m.dockerService.ImageHistoryCmd(img.ID, false), true
	case "l":
		return m.dockerService.ImageLayersCmd(img.ID), true
	case "c":
		return m.dockerService.ContainersUsingImageCmd(img.ID, false), true
	case "D":
		return m.dockerService.ImageDetailCmd(img.ID, img.Tag, false), true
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
		m.confirmData = domain.ConfirmModalData{
			Title: "Update Image", Message: "Re-pull this image's repository to get the latest build.",
			Action: domain.ActionUpdateImage, TargetID: img.ID, TargetName: img.Tag,
			Risk: domain.RiskSafe, ShowRisk: true,
			WhatFrees: "Nothing is deleted; a newer layer set is downloaded.",
			WhatKeeps: "Running containers keep using the image they started from.",
		}
		m.activeModal = domain.ModalConfirm
		return nil, true
	}
	return nil, false
}

func (m *Model) networkKeys(key string) (tea.Cmd, bool) {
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
		return m.openVolumeBrowse(vol.Name), true
	case "B":
		m.confirmData = domain.ConfirmModalData{
			Title:      "Backup Volume",
			Message:    "Archive this volume to ~/<volume>.tar.gz using a transient alpine container.",
			Action:     domain.ActionBackupVolume,
			TargetID:   vol.Name,
			TargetName: vol.Name,
			Risk:       domain.RiskSafe, ShowRisk: true,
			WhatFrees: "Nothing — this only writes a tar.gz copy.",
			WhatKeeps: "The volume and its data are untouched.",
		}
		m.activeModal = domain.ModalConfirm
		return nil, true
	case "Z":
		m.confirmData = domain.ConfirmModalData{
			Title:       "Restore Volume",
			Message:     "Replace this volume's contents with ~/<volume>.tar.gz.",
			Action:      domain.ActionRestoreVolume,
			TargetID:    vol.Name,
			TargetName:  vol.Name,
			IsDangerous: true,
			Risk:        domain.RiskAggressive, ShowRisk: true,
			WhatFrees: "Everything currently inside the volume is deleted first.",
			WhatKeeps: "Only the data contained in the backup archive.",
		}
		m.activeModal = domain.ModalConfirm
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

func (m *Model) primaryNetworkFor(c *domain.ContainerItem) string {
	for _, n := range m.networks {
		if n.Name == "bridge" || n.Name == "host" || n.Name == "none" {
			continue
		}
		return n.Name
	}
	return "bridge"
}

func (m *Model) Shutdown() {
	m.savePrefs()
	if m.dockerService != nil {
		m.dockerService.ResetLimits()
	}
}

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

func (m *Model) handlePhase1Keys(key string) (tea.Cmd, bool) {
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

func imageHistoryText(rows []domain.ImageHistoryEntry) string {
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
			id, h.Created, h.SizeStr, asciiBar(h.Size, maxSize, 12), strings.TrimSpace(h.CreatedBy))
	}
	return b.String()
}

func imageLayersText(layers []domain.ImageLayer) string {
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
		fmt.Fprintf(&b, "%3d. %-20s %-10s %s\n", i+1, id, l.SizeStr, asciiBar(l.Size, maxSize, 24))
		if l.CreatedBy != "" {
			fmt.Fprintf(&b, "     %s\n", strings.TrimSpace(l.CreatedBy))
		}
	}
	return b.String()
}

func containersUsingText(items []domain.ContainerItem) string {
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

func imageDetailText(d domain.ImageDetail) string {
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


const (
	saveKindLogs   = ""
	saveKindEnv    = "env"
	saveKindReport = "report"
)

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

func riskBadgeText(risk domain.RiskLevel) string {
	return lipgloss.NewStyle().Foreground(riskColor(risk)).Render(risk.Badge())
}





















func sparkWidth(width int) int {
	sw := width - 58
	if sw < 12 {
		sw = 12
	}
	if sw > 60 {
		sw = 60
	}
	return sw
}


func formatAvgPct(a domain.ResourceAverages, value float64) string {
	if value == 0 {
		return "avg: n/a"
	}
	return fmt.Sprintf("avg: %.1f%%", value)
}

func formatAvgRate(a domain.ResourceAverages) string {
	return fmt.Sprintf("avg: %s", formatBytes(int64(a.NetRate+a.NetRate)))
}

func defaultReportFileName(now time.Time) string {
	return fmt.Sprintf("dockerman-report-%s.txt", now.Format("20060102-150405"))
}

func EnvEditFormFromVars(containerID string, vars string) domain.EditEnvForm {
	return domain.EditEnvForm{
		ContainerID: containerID,
		EnvContent:  vars,
	}
}

func aggregateLine(samples []domain.ResourceSample, now time.Time, pick func(domain.ResourceAverages) string) string {
	if len(samples) < 2 {
		return ""
	}
	avg := domain.AverageOver(samples, time.Minute, time.Now())
	return "  " + pick(avg)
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

func sanitizeImageRepo(name string) string {
	// Remove tag and digest
	if i := strings.Index(name, ":"); i >= 0 {
		name = name[:i]
	}
	if i := strings.Index(name, "@"); i >= 0 {
		name = name[:i]
	}
	// Normalize for use as filename/repo
	name = strings.ToLower(name)
	// Replace spaces with dashes, but keep underscores
	name = strings.ReplaceAll(name, " ", "-")
	// Remove special characters except alphanumeric, dash, dot
	name = regexp.MustCompile(`[^a-z0-9._-]`).ReplaceAllString(name, "")
	if name == "" {
		return "committed-image"
	}
	return name
}


// ---- helpers ----


func envVarsToStrings(vars []EnvVar) []string {
	out := make([]string, len(vars))
	for i, v := range vars {
		out[i] = v.Key + "=" + v.Value
	}
	return out
}
