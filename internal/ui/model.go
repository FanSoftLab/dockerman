// Package ui is dockerman's terminal interface: a Bubble Tea model whose
// Update turns messages into state changes and whose View renders the whole
// frame (sidebar, workspace tabs, footer). Rendering is split by concern —
// update.go drives the loop, messages_*.go handle per-domain payloads,
// section_keys.go routes shortcuts, modal_* covers dialogs.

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
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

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

// AllStatsTickMsg drives the 5s aggregate container-stats sweep. It is a
// distinct message so the TickMsg handler can apply the same modal/section
// guards to it as to the 3s heartbeat (a stats storm while a modal is open
// made the UI feel frozen; see messages_core.go).
type AllStatsTickMsg time.Time

// ScheduledCleanupTickMsg fires on a long interval to run policies whose
// Scheduled flag is enabled (after explicit enable).
type ScheduledCleanupTickMsg time.Time

// DiskRefreshTickMsg is a one-shot delayed disk/stats refresh after prune
// actions. Docker's `system df` / build-cache accounting can lag a second or
// two behind the prune command, so an immediate refresh alone often shows
// stale reclaimable numbers on Diagnostics and System.
type DiskRefreshTickMsg time.Time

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
	ToastState
	palette PaletteState

	err error

	// footerCache memoizes the rendered footer. computeLayout runs on every
	// sizing decision (sidebar, workspace, sections — 10 call sites) and each
	// call used to re-render the full-width footer; profiling showed those
	// ANSI width scans dominate a frame. Keyed by every input renderFooter
	// reads so equality guarantees an identical string.
	footerCache  string
	footerCacheK footerCacheKey
	alertsGen    int

	// detailCache memoizes the rendered container detail block. It is
	// invalidated when the selected container changes, real-time stats
	// update, or a new resource-history sample arrives.
	detailCache  string
	detailCacheK detailCacheKey

	// sparklineCache memoizes the rendered resource-history sparklines.
	// Keyed by the sample count and the last sample's values so a new
	// 3-second tick triggers a rebuild.
	sparklineCache  string
	sparklineCacheK sparklineCacheKey

	// sidebarCache memoizes the rendered sidebar. Invalidated when section
	// selection, counts, or focus changes.
	sidebarCache  string
	sidebarCacheK sidebarCacheKey

	// headerCache memoizes the rendered header. Invalidated when connection
	// status, active container, or host/engine info changes.
	headerCache  string
	headerCacheK headerCacheKey

	// logMatchedCache is a reusable slice for tracking search-matched lines in
	// renderLogLines, avoiding map allocation per frame.
	logMatchedCache []bool

	// frameCache holds the fully composed frame string. When frameCacheValid is
	// true, View() returns this immediately without re-composing components.
	// Invalidated by markDirty() whenever state changes that affects rendering.
	frameCache     string
	frameCacheValid bool
}

// logLineFormatCache holds pre-computed line number strings for fast log rendering.
// Initialized once at startup to avoid fmt.Sprintf per log line.
var logLineFormatCache []string

func init() {
	const maxLines = 100000
	logLineFormatCache = make([]string, maxLines)
	for i := 1; i < maxLines; i++ {
		logLineFormatCache[i] = fmt.Sprintf("%5d│ ", i)
	}
}

// NewModel constructs the root application model. It initializes all embedded
// state structs, creates the Docker service, and sets up viewports for logs
// and inspect. If the Docker daemon is unreachable, it returns a degraded
// model that still renders and handles keys safely (q/Ctrl+C/Esc quit).
func NewModel() *Model {
	styles := DefaultStyles()
	ds, err := docker.DefaultDockerService()
	if err != nil {
		// No daemon reachable at startup: build the model anyway with err set
		// so Init() is a no-op and Update()'s nil-service guard keeps every
		// keypress safe, instead of nil-dereferencing on the first command.
		m := &Model{
			styles:    styles,
			tableView: NewTableView(styles),
			modalView: NewModalView(styles),
			err:       err,
		}
		return m
	}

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
			runForm:           domain.RunContainerForm{ImageName: "", ContainerName: "", PortBindings: "8080:80"},
			createNetForm:     domain.CreateNetworkForm{Name: "my_network", Driver: "bridge"},
			createVolForm:     domain.CreateVolumeForm{Name: "my_volume", Driver: "local"},
			opSpinner:         newOpSpinner(),
			actionBarExpanded: true, // full action bar by default; '.' collapses
		},
		ComposeState: ComposeState{
			composeLogFollow:       true,
			composeLogFilter:       domain.DefaultLogFilterState(),
			composeContainerSelIdx: -1,
			composeImageSelIdx:     -1,
			composeVolumeSelIdx:    -1,
		},
		SystemState: SystemState{
			resourceHistory:   domain.NewResourceRing(resourceHistoryCap),
			workspaceViewport: viewport.New(80, 20),
		},
		PrefsState: PrefsState{
			sortPrefs: defaultSortPrefs(),
		},

		err: err,
	}
	// Docker resource list, so its entries are built once at startup.
	m.diagnosticActions = m.diagnosticActionsList()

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
		SplitDetail bool                    `json:"splitDetail"`
		Keybinds    domain.Keybinds         `json:"keybinds"`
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
	m.splitDetail = p.SplitDetail
	if len(p.Keybinds) > 0 {
		m.keybinds = p.Keybinds
		m.rebuildKeyAliases()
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
		SplitDetail bool                    `json:"splitDetail"`
		Keybinds    domain.Keybinds         `json:"keybinds"`
	}{Sort: m.sortPrefs, SectionName: m.currentSection.String(), Thresholds: m.thresholds, Policies: m.cleanupPolicies, SplitDetail: m.splitDetail, Keybinds: m.keybinds}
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
		m.everyToastTick(),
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
	dockerTotal := m.diskUsage.ImagesSize + m.diskUsage.ContainersSize + m.diskUsage.VolumesSize + m.diskUsage.BuildCacheSize
	if m.diskUsage.HostTotalBytes > 0 && dockerTotal > 0 {
		dockerStoragePct = 100.0 * float64(dockerTotal) / float64(m.diskUsage.HostTotalBytes)
	}
	// Threshold compares against reclaimable build cache so alerts clear after
	// [p]/[b] once diskUsage refreshes (in-use cache alone is not an alert).
	return domain.EvaluateThresholds(hostUsedPct, m.systemStats.RAMUsagePct, dockerStoragePct, m.diskUsage.BuildCacheReclaimable, m.thresholds)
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
		// Message already includes the subject; avoid "Build cache:Build cache …".
		msg := a.Message
		if msg == "" {
			msg = a.Label
		}
		parts = append(parts, msg)
	}
	text := "⚠ ALERT  " + strings.Join(parts, "  ·  ")
	return m.styles.AlertBanner.Width(m.termWidth).Render(truncateString(text, m.termWidth-2))
}

func (m *Model) tickEvery() tea.Cmd {
	return tea.Batch(
		tea.Every(3*time.Second, func(t time.Time) tea.Msg {
			return TickMsg(t)
		}),
		tea.Every(5*time.Second, func(t time.Time) tea.Msg {
			return AllStatsTickMsg(t)
		}),
	)
}

func (m *Model) listTickEvery() tea.Cmd {
	return tea.Every(10*time.Second, func(t time.Time) tea.Msg {
		return ListTickMsg(t)
	})
}

// newOpSpinner builds the shared indeterminate progress spinner with the app
// accent colour so the footer animation is visible on the dark background.
func newOpSpinner() spinner.Model {
	s := spinner.New(spinner.WithSpinner(spinner.Points))
	s.Style = lipgloss.NewStyle().Foreground(ColorAccent)
	return s
}

// startOp marks a file operation as running, records its label, and returns the
// command that drives the progress indicator (a spinner tick). Always starts
// the spinner so both single-step and multi-step ops animate continuously.
func (m *Model) startOp(label string) tea.Cmd {
	m.opRunning = true
	m.opLabel = label
	m.opTotal = 1
	m.opDone = 0
	// Reset spinner so a fresh sequence begins for each operation.
	m.opSpinner = newOpSpinner()
	return m.opSpinner.Tick
}

// startOpSteps is like startOp but for multi-step batches (copy, cleanup, …).
// total is the number of steps; the footer shows a determinate bar plus spinner.
func (m *Model) startOpSteps(label string, total int) tea.Cmd {
	cmd := m.startOp(label)
	if total < 1 {
		total = 1
	}
	m.opTotal = total
	m.opDone = 0
	return cmd
}

// startOperation runs a long-running operation behind the inline progress
// indicator only: no modal, no raw command output. The footer progress bar
// (spinner or step bar) communicates that work is in flight, and the status
// line carries the completion summary.
func (m *Model) startOperation(label string, opCmd tea.Cmd) tea.Cmd {
	start := m.startOp(label)
	return tea.Batch(opCmd, start)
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
	case domain.SectionNetworks:
		if m.selectedIdx >= 0 && m.selectedIdx < len(m.networks) {
			m.selectedNetworkID = m.networks[m.selectedIdx].ID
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
	case domain.SectionNetworks:
		if m.selectedNetworkID != "" {
			for i, n := range m.networks {
				if n.ID == m.selectedNetworkID {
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
			{"Until filter (optional, e.g. 24h):", "leave empty = all ages", &m.cleanupForm.Until},
			{"Build cache max age (optional):", "leave empty = all ages", &m.cleanupForm.BuildCacheMaxAge},
			{"Label filter (optional, key=value):", "e.g. project=api", &m.cleanupForm.LabelFilter},
			{"Reserved space (buildx):", "5g", &m.cleanupForm.ReservedSpace},
			{"Compose project name:", "my-project", &m.cleanupForm.ProjectName},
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
	ta.CharLimit = 0 // unlimited
	ta.ShowLineNumbers = true
	ta.Focus()
	// Enter inserts a newline (default). Save is Ctrl+S / Ctrl+Enter.
	ta.KeyMap.InsertNewline = key.NewBinding(
		key.WithKeys("enter", "shift+enter"),
	)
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

// switchSection changes the active section and runs the shared bookkeeping
// every entry point (number keys, sidebar arrows, sidebar clicks) needs:
// reset the selection, start tabbed workspaces on their first tab and tear
// down the per-section streams. The caller sets focus and issues
// refreshCurrentSectionCmd itself.
func (m *Model) switchSection(sec domain.Section) {
	m.currentSection = sec
	m.selectedIdx = 0
	m.systemScroll = 0
	m.clearFileSelections()
	// Each list section owns its own quick-find filter; leaving a section
	// drops its filter so re-entering starts clean.
	m.ContainerState.listFilterQuery, m.ContainerState.listFilterActive = "", false
	m.ImageState.listFilterQuery, m.ImageState.listFilterActive = "", false
	m.VolumeState.listFilterQuery, m.VolumeState.listFilterActive = "", false
	m.NetworkState.listFilterQuery, m.NetworkState.listFilterActive = "", false
	m.ComposeState.listFilterQuery, m.ComposeState.listFilterActive = "", false
	// Entering a tabbed workspace always starts on its first tab so the view
	// is predictable; compose payloads refetch on tab entry. This must happen
	// ONLY on section entry — periodic refreshes must keep the active tab.
	m.imageTab = domain.ImageTabDetails
	m.volumeTab = domain.VolumeTabDetails
	m.composeTab = domain.ComposeTabDetails
	m.composeConfigLoaded = false
	m.composeLogsLoaded = false
	if m.currentSection != domain.SectionContainers {
		m.stopLogStream()
	} else {
		m.syncContainerSelection()
	}
	if m.currentSection != domain.SectionEvents {
		m.stopEventStream()
	}
	m.markDirty()
}

// currentTabIndex returns the 0-based index of the active tab in the current
// section, and the number of tabs. ok is false when the section has no tabs.
func (m *Model) currentTabIndex() (idx, count int, ok bool) {
	switch m.currentSection {
	case domain.SectionContainers:
		tabs := domain.ContainerTabs()
		for i, t := range tabs {
			if t == m.currentTab {
				return i, len(tabs), true
			}
		}
		return 0, len(tabs), len(tabs) > 0
	case domain.SectionImages:
		tabs := domain.ImageTabs()
		for i, t := range tabs {
			if t == m.imageTab {
				return i, len(tabs), true
			}
		}
		return 0, len(tabs), len(tabs) > 0
	case domain.SectionVolumes:
		tabs := domain.VolumeTabs()
		for i, t := range tabs {
			if t == m.volumeTab {
				return i, len(tabs), true
			}
		}
		return 0, len(tabs), len(tabs) > 0
	case domain.SectionCompose:
		tabs := domain.ComposeTabs()
		for i, t := range tabs {
			if t == m.composeTab {
				return i, len(tabs), true
			}
		}
		return 0, len(tabs), len(tabs) > 0
	case domain.SectionDiagnostics:
		tabs := domain.DiagnosticTabs()
		for i, t := range tabs {
			if t == m.diagnosticTab {
				return i, len(tabs), true
			}
		}
		return 0, len(tabs), len(tabs) > 0
	default:
		return 0, 0, false
	}
}

// switchTabByIndex switches to the tab at 0-based index within the current
// section. Returns a command to load tab content when needed. No-op when the
// index is out of range for the section.
func (m *Model) switchTabByIndex(tabIdx int) tea.Cmd {
	if tabIdx < 0 {
		return nil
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
			return m.loadContainerTabContentCmd()
		}
	case domain.SectionImages:
		if tabs := domain.ImageTabs(); tabIdx < len(tabs) {
			m.imageTab = tabs[tabIdx]
			m.markDirty()
			return m.loadImageTabContentCmd()
		}
	case domain.SectionVolumes:
		if tabs := domain.VolumeTabs(); tabIdx < len(tabs) {
			m.volumeTab = tabs[tabIdx]
			m.markDirty()
			return m.loadVolumeTabContentCmd()
		}
	case domain.SectionCompose:
		if tabs := domain.ComposeTabs(); tabIdx < len(tabs) {
			m.composeTab = tabs[tabIdx]
			m.resetComposeSubSelection()
			m.markDirty()
			return m.loadComposeTabContentCmd()
		}
	case domain.SectionDiagnostics:
		if tabs := domain.DiagnosticTabs(); tabIdx < len(tabs) {
			m.diagnosticTab = tabs[tabIdx]
			m.diagnosticScroll = 0
			m.markDirty()
		}
	}
	return nil
}

// switchTabByDelta moves by delta tabs within the current section (wraps).
// "[" → delta -1, "]" → delta +1. No-op when the section has no tab bar.
func (m *Model) switchTabByDelta(delta int) tea.Cmd {
	idx, count, ok := m.currentTabIndex()
	if !ok || count == 0 {
		return nil
	}
	next := (idx + delta) % count
	if next < 0 {
		next += count
	}
	return m.switchTabByIndex(next)
}

// sectionInNavOrder returns the section `delta` positions away from the
// current one in the sidebar's display order (SectionNavOrder), or the
// current section when it would move past either end.
func (m *Model) sectionInNavOrder(delta int) domain.Section {
	nav := domain.SectionNavOrder()
	for i, e := range nav {
		if e.Sec == m.currentSection {
			j := i + delta
			if j >= 0 && j < len(nav) {
				return nav[j].Sec
			}
			return m.currentSection
		}
	}
	return m.currentSection
}

func (m *Model) handleMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	// Mouse wheel (and any non-left button) is forwarded to the active
	// scrollable viewport so logs / inspect panes can be scrolled with the
	// wheel. This also prevents a stray container selection while scrolling.
	if msg.Button != tea.MouseButtonLeft {
		const wheelStep = 3
		switch {
		case m.activeModal == domain.ModalInspect || m.activeModal == domain.ModalViewFile || m.activeModal == domain.ModalHelp:
			m.inspectViewport, _ = m.inspectViewport.Update(msg)
		case m.currentSection == domain.SectionContainers && m.currentTab == domain.TabLogs:
			m.currentFocus = domain.FocusWorkspace
			m.logsViewport, _ = m.logsViewport.Update(msg)
		case m.currentSection == domain.SectionCompose && m.composeTab == domain.ComposeTabLogs:
			m.currentFocus = domain.FocusWorkspace
			m.composeInspectViewport, _ = m.composeInspectViewport.Update(msg)
		case m.currentSection == domain.SectionDiagnostics && m.activeModal == domain.ModalNone:
			m.currentFocus = domain.FocusWorkspace
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				m.scrollDiagnostics(-wheelStep)
			case tea.MouseButtonWheelDown:
				m.scrollDiagnostics(wheelStep)
			}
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
		case m.activeModal == domain.ModalNone && m.currentSection == domain.SectionCompose && m.composeHasSubList():
			// Wheel navigates the focused list (stack or sub-list).
			m.currentFocus = domain.FocusWorkspace
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				if cmd := m.composeListMove(-1); cmd != nil {
					cmds = append(cmds, cmd)
				}
			case tea.MouseButtonWheelDown:
				if cmd := m.composeListMove(1); cmd != nil {
					cmds = append(cmds, cmd)
				}
			}
		case m.activeModal == domain.ModalNone && m.sectionHasSelectableList():
			// Plain list sections: wheel moves the selection (and focuses the
			// workspace) even when the sidebar still has keyboard focus.
			// Previously required FocusWorkspace, so a leftover sidebar focus
			// made the wheel do nothing while a decorative scrollbar was shown.
			m.currentFocus = domain.FocusWorkspace
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				cmds = append(cmds, m.wheelMoveSelection(-wheelStep)...)
			case tea.MouseButtonWheelDown:
				cmds = append(cmds, m.wheelMoveSelection(wheelStep)...)
			}
		case m.volumeFilesActive():
			// Volumes → Files tab: wheel navigates the volume file list.
			m.currentFocus = domain.FocusWorkspace
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				cmds = append(cmds, m.handleVolumeFilesKeys("up"))
			case tea.MouseButtonWheelDown:
				cmds = append(cmds, m.handleVolumeFilesKeys("down"))
			}
		case m.activeModal == domain.ModalNone && m.currentSection == domain.SectionContainers && m.currentTab == domain.TabFiles:
			// Containers → Files dual-pane: wheel moves the focused pane's cursor.
			// Must run BEFORE the general workspaceViewport case, otherwise the
			// outer viewport swallows the wheel and the file lists stay still.
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				if m.currentFocus == domain.FocusFilePaneContainer {
					if m.selectedContIdx > 0 {
						m.selectedContIdx--
					}
				} else {
					// Local pane (or workspace focus defaults to local)
					if m.currentFocus != domain.FocusFilePaneLocal {
						m.currentFocus = domain.FocusFilePaneLocal
					}
					if m.selectedLocalIdx > 0 {
						m.selectedLocalIdx--
					}
				}
			case tea.MouseButtonWheelDown:
				if m.currentFocus == domain.FocusFilePaneContainer {
					if m.selectedContIdx < len(m.containerFiles)-1 {
						m.selectedContIdx++
					}
				} else {
					if m.currentFocus != domain.FocusFilePaneLocal {
						m.currentFocus = domain.FocusFilePaneLocal
					}
					if m.selectedLocalIdx < len(m.localFiles)-1 {
						m.selectedLocalIdx++
					}
				}
			}
		case m.activeModal == domain.ModalNone && m.currentFocus == domain.FocusWorkspace:
			// General workspace scrolling via viewport (tabs + content).
			m.workspaceViewport, _ = m.workspaceViewport.Update(msg)
		}
		return m, tea.Batch(cmds...)
	}
	if msg.Action != tea.MouseActionPress {
		return m, tea.Batch(cmds...)
	}

	x, y := msg.X, msg.Y

	// A click on a visible toast card dismisses it; the click never falls
	// through to the UI underneath (the toast overlays it).
	if idx := m.toastHitAt(x, y); idx >= 0 {
		m.dismissToast(idx)
		return m, nil
	}

	layout := m.computeLayout()

	if m.activeModal != domain.ModalNone {
		modalCmd := m.handleModalMouse(x, y)
		return m, tea.Batch(append(cmds, modalCmd)...)
	}

	// While the palette is open the pointer has no hit-testing of its own:
	// swallow clicks so they cannot fall through onto the UI underneath.
	if m.palette.open {
		return m, tea.Batch(cmds...)
	}

	// Sidebar: each section occupies two terminal rows (item + blank line),
	// starting at the workspace top row. The sidebar box is SidebarWidth-2 wide,
	// so its content spans columns [0, SidebarWidth-2).
	if x < layout.SidebarWidth-2 {
		secIdx := (y - m.workspaceTopRow()) / 2
		nav := domain.SectionNavOrder()
		if secIdx >= 0 && secIdx < len(nav) {
			m.currentFocus = domain.FocusSidebar
			m.switchSection(nav[secIdx].Sec)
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

	// In the opt-in split layout, the list pane only occupies the left
	// ListPaneWidth columns; clicks in the right (detail) pane must not select a
	// list row. The tab bar (row 2) is full width, so it stays clickable.
	if m.splitDetailActive() && y > m.workspaceTopRow() && contentX >= layout.ListPaneWidth {
		m.currentFocus = domain.FocusWorkspace
		return m, tea.Batch(cmds...)
	}

	if m.currentSection == domain.SectionContainers {
		// Container tabs sit on terminal row 2.
		if y == m.workspaceTopRow() {
			if cmd := m.sectionTabClick(contentX); cmd != nil {
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}
		switch m.currentTab {
		case domain.TabDetails:
			if idx := m.visibleListIndex(len(m.containers), y, m.workspaceTopRow()+4, m.selectedIdx); idx >= 0 {
				m.currentFocus = domain.FocusWorkspace
				m.selectedIdx = idx
				m.refreshSelectedContainerID()
				m.clampSelection(len(m.containers))
				cmds = append(cmds, m.loadContainerTabContentCmd())
			}
		case domain.TabTop:
			if idx := m.visibleListIndex(len(m.activeProcesses), y, m.workspaceTopRow()+4, m.selectedProcIdx); idx >= 0 {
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
				if idx := m.visibleListIndex(len(m.localFiles), y, m.workspaceTopRow()+6, m.selectedLocalIdx); idx >= 0 {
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
				if idx := m.visibleListIndex(len(m.containerFiles), y, m.workspaceTopRow()+6, m.selectedContIdx); idx >= 0 {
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
	if y == m.workspaceTopRow() {
		switch m.currentSection {
		case domain.SectionImages, domain.SectionVolumes, domain.SectionCompose, domain.SectionDiagnostics:
			if cmd := m.sectionTabClick(contentX); cmd != nil {
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}
	}

	// Compose section mouse handling — hit-test against the rendered frame so
	// layout chrome (header, borders, banners, hints) cannot shift the target.
	if m.currentSection == domain.SectionCompose && y > m.workspaceTopRow() {
		m.currentFocus = domain.FocusWorkspace

		if m.composeHasSubList() {
			if m.hitComposeBanner(y) {
				m.composeSubListFocus = false
				return m, tea.Batch(cmds...)
			}
			if idx := m.hitComposeListRow(y); idx >= 0 {
				m.composeSubListFocus = true
				switch m.composeTab {
				case domain.ComposeTabConfig:
					m.composeConfigSel = idx
				case domain.ComposeTabServices:
					m.composeServiceSel = idx
				case domain.ComposeTabContainers:
					m.composeContainerSelIdx = idx
				case domain.ComposeTabImages:
					m.composeImageSelIdx = idx
				case domain.ComposeTabVolumes:
					m.composeVolumeSelIdx = idx
				}
			}
			return m, tea.Batch(cmds...)
		}

		// Details / Logs: click a stack row in the full table.
		if idx := m.hitComposeStackRow(y); idx >= 0 {
			m.selectedIdx = idx
			m.clampSelection(len(m.compose))
			if len(m.compose) > m.selectedIdx {
				m.selectedComposeName = m.compose[m.selectedIdx].Name
			}
			m.resetComposeSubSelection()
			cmds = append(cmds, m.loadComposeTabContentCmd())
		}
		return m, tea.Batch(cmds...)
	}

	// System is a scrolled overview without clickable rows; a click only
	// focuses the workspace.
	if m.currentSection == domain.SectionSystem {
		m.currentFocus = domain.FocusWorkspace
		return m, tea.Batch(cmds...)
	}

	// Diagnostics body is windowed (diagnosticScroll). Hub action rows are
	// keyed by absolute body line; convert terminal y → body line first.
	// Events is a live stream and only takes focus.
	if m.currentSection == domain.SectionDiagnostics || m.currentSection == domain.SectionEvents {
		m.currentFocus = domain.FocusWorkspace
		if m.currentSection == domain.SectionDiagnostics && m.diagnosticActionRows != nil {
			bodyLine := m.diagnosticScroll + (y - m.diagnosticBodyTop)
			if idx, ok := m.diagnosticActionRows[bodyLine]; ok {
				m.selectedIdx = idx
				m.diagnosticSel = idx
			}
		}
		return m, tea.Batch(cmds...)
	}

	// Plain list sections: table header occupies rows 2-3, data rows from 4.
	// For tabbed sections (Images/Volumes/Compose), the tab bar is row 2,
	// blanks are rows 3-4, table header row 5, divider row 6, data from 7.
	n := 0
	dataTop := 4
	switch m.currentSection {
	case domain.SectionImages:
		// The entity list is only rendered on the Details tab.
		if m.imageTab == domain.ImageTabDetails {
			n = len(m.images)
			dataTop = 7
		}
	case domain.SectionNetworks:
		n = len(m.networks)
	case domain.SectionVolumes:
		if m.volumeTab == domain.VolumeTabDetails {
			n = len(m.volumes)
			dataTop = 7
		}
	case domain.SectionCompose:
		n = len(m.compose)
		dataTop = 7
	}
	if idx := m.visibleListIndex(n, y, dataTop, m.selectedIdx); idx >= 0 {
		m.currentFocus = domain.FocusWorkspace
		m.selectedIdx = idx
		m.afterListSelectionChange()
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

// visibleListIndexWithMax is like visibleListIndex but uses an explicit
// maxLines window (needed for compose sub-lists that are shorter than the
// main table height).
func (m *Model) visibleListIndexWithMax(total, y, dataTop, selectedIdx, maxLines int) int {
	if total <= 0 || y < dataTop {
		return -1
	}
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

// splitDetailActive reports whether the master-detail panes should render for
// the current section/tab. Off unless the user opts in via prefs, and below
// the splitMinWorkspaceWidth floor it is suppressed: each pane would fall to
// its ~20-column floor and every table column would collapse, so the layout
// degrades to horizontally clipped text. The workspace reverts to the plain
// full-width list until the terminal is wide enough again.
func (m *Model) splitDetailActive() bool {
	if !m.splitDetail {
		return false
	}
	if m.termWidth-(m.termWidth/3)-2 < splitMinWorkspaceWidth {
		return false
	}
	switch m.currentSection {
	case domain.SectionContainers:
		return m.currentTab == domain.TabDetails
	case domain.SectionImages:
		return m.imageTab == domain.ImageTabDetails
	case domain.SectionVolumes:
		return m.volumeTab == domain.VolumeTabDetails
	case domain.SectionNetworks, domain.SectionCompose:
		return true
	}
	return false
}

// splitMinWorkspaceWidth is the narrowest workspace on which the 45/55
// master-detail split still fits the container table's column budget.
// Below it every column collapses to its 6-col minimum and rows clip, which
// made the feature look broken on 80-column terminals.
const splitMinWorkspaceWidth = 90

// sectionHasSelectableList reports whether the current section shows a plain
// entity list whose selection can be moved (used by mouse-wheel scrolling).
func (m *Model) sectionHasSelectableList() bool {
	switch m.currentSection {
	case domain.SectionImages:
		return m.imageTab == domain.ImageTabDetails
	case domain.SectionNetworks:
		return true
	case domain.SectionVolumes:
		return m.volumeTab == domain.VolumeTabDetails
	case domain.SectionCompose:
		return true
	case domain.SectionContainers:
		return m.currentTab == domain.TabDetails
	default:
		return false
	}
}

// sectionManagesOwnScroll reports whether the current workspace body is already
// windowed by the section itself (table scroll-offset, System systemScroll,
// volume Files cursor, Diagnostics socket list, etc.). In that case the
// workspaceViewport must stay at YOffset=0; any leftover offset from a previous
// tall pane makes the content appear empty and blocks both keyboard and wheel.
func (m *Model) sectionManagesOwnScroll() bool {
	if m.sectionHasSelectableList() {
		return true
	}
	switch m.currentSection {
	case domain.SectionSystem:
		return true
	case domain.SectionDiagnostics:
		return true
	case domain.SectionEvents:
		return true
	case domain.SectionVolumes:
		return m.volumeFilesActive()
	case domain.SectionContainers:
		// Details (list) already covered; Files / Top window themselves;
		// Logs owns scroll via logsViewport (not the outer workspace viewport).
		return m.currentTab == domain.TabFiles || m.currentTab == domain.TabTop || m.currentTab == domain.TabLogs
	case domain.SectionImages:
		return m.imageTab != domain.ImageTabDetails // History / Containers tabs
	case domain.SectionCompose:
		switch m.composeTab {
		case domain.ComposeTabLogs:
			return true // scroll owned by composeInspectViewport
		case domain.ComposeTabDetails, domain.ComposeTabConfig:
			return false // tall content uses outer workspace viewport
		default:
			return true // Containers/Images/Volumes/Services lists
		}
	}
	return false
}

// wheelMoveSelection moves the list selection by delta positions, mirroring
// the arrow-key path (including selection sync and tab-content reload), and
// returns any follow-up commands. It honours the active quick-find filter.
func (m *Model) wheelMoveSelection(delta int) []tea.Cmd {
	if cmd := m.moveListSelection(delta); cmd != nil {
		return []tea.Cmd{cmd}
	}
	return nil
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
				m.markDirty()
				return m.loadContainerTabContentCmd()
			}
		}
	case domain.SectionImages:
		prev := m.imageTab
		if t, ok := handleTabClick(contentX, domain.ImageTabs(), prev,
			func(t domain.ImageTab, on bool) int { return m.tabWidthFor(t.String(), on) }); ok && t != prev {
			m.imageTab = t
			m.markDirty()
			return m.loadImageTabContentCmd()
		}
	case domain.SectionVolumes:
		prev := m.volumeTab
		if t, ok := handleTabClick(contentX, domain.VolumeTabs(), prev,
			func(t domain.VolumeTab, on bool) int { return m.tabWidthFor(t.String(), on) }); ok && t != prev {
			m.volumeTab = t
			m.markDirty()
			return m.loadVolumeTabContentCmd()
		}
	case domain.SectionDiagnostics:
		prev := m.diagnosticTab
		if t, ok := handleTabClick(contentX, domain.DiagnosticTabs(), prev,
			func(t domain.DiagnosticTab, on bool) int { return m.tabWidthFor(t.String(), on) }); ok && t != prev {
			m.diagnosticTab = t
			m.diagnosticScroll = 0
			m.markDirty()
		}
	case domain.SectionCompose:
		prev := m.composeTab
		if t, ok := handleTabClick(contentX, domain.ComposeTabs(), prev,
			func(t domain.ComposeTab, on bool) int { return m.tabWidthFor(t.String(), on) }); ok && t != prev {
			m.composeTab = t
			m.resetComposeSubSelection()
			m.markDirty()
			return m.loadComposeTabContentCmd()
		}
	}
	return nil
}

// confirmModalGeometry renders the current confirm dialog and derives the
// screen-space geometry needed for mouse hit-testing: the centered box
// (mirroring composeModal's centering math) and the display-x ranges of the
// Confirm and Cancel buttons. btnY is -1 when the button row cannot be
// located, which must be treated as "no button is clickable". Locating the
// buttons in the rendered output keeps hit-testing in sync with any future
// layout change instead of duplicating the layout math.
func (m *Model) confirmModalGeometry() (left, top, w, h, btnY, confirmX0, confirmX1, cancelX0, cancelX1 int) {
	modal := m.modalView.RenderConfirm(m.confirmData, m.termWidth, m.termHeight)
	mw := lipgloss.Width(modal)
	mh := lipgloss.Height(modal)
	if mw > m.termWidth {
		mw = m.termWidth
	}
	if mh > m.termHeight {
		mh = m.termHeight
	}
	left = (m.termWidth - mw) / 2
	top = (m.termHeight - mh) / 2
	if left < 0 {
		left = 0
	}
	if top < 0 {
		top = 0
	}

	btnY = -1
	// A rendered button is border(1)+pad(2)+text+pad(2)+border(1): the label
	// word starts 3 display columns into the button's own rect, and the rect
	// extends 3 columns past the word.
	const btnWordOffset = 3
	lines := strings.Split(plainVisible(modal), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		plain := lines[i]
		c := strings.Index(plain, "Confirm")
		nc := strings.Index(plain, "Cancel")
		// The hints line also mentions Confirm/Cancel but always around "|"
		// separators, so excluding "|" pins the button row itself.
		if c >= 0 && nc > c && !strings.Contains(plain, "|") {
			btnY = top + i
			confirmX0 = left + c - btnWordOffset
			confirmX1 = confirmX0 + len(" Confirm ") + 4
			cancelX0 = left + nc - btnWordOffset
			cancelX1 = cancelX0 + len(" Cancel") + 4
			break
		}
	}
	return left, top, mw, mh, btnY, confirmX0, confirmX1, cancelX0, cancelX1
}

// handleModalMouse handles clicks inside an open modal. Confirm modals are
// hit-tested against the rendered button rectangles (a click on the dimmed
// backdrop cancels, never confirms); text-input modals focus the clicked field.
func (m *Model) handleModalMouse(x, y int) tea.Cmd {
	switch m.activeModal {
	case domain.ModalConfirm:
		l, t, w, h, btnY, c0, c1, n0, n1 := m.confirmModalGeometry()
		switch {
		case y < t || y >= t+h || x < l || x >= l+w:
			// Click on the dimmed backdrop: dismiss as Cancel. A stray click
			// must never confirm an irreversible action.
			m.activeModal = domain.ModalNone
		case y == btnY && x >= c0 && x < c1:
			m.confirmData.ActiveButton = 0
			m.activeModal = domain.ModalNone
			return m.executeConfirmAction()
		case y == btnY && x >= n0 && x < n1:
			m.confirmData.ActiveButton = 1
			m.activeModal = domain.ModalNone
		}
		// Any other click inside the box (title, body, separator) is ignored.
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
	case domain.ActionOverwriteBatch:
		return m.executeCopyBatch()
	case domain.ActionDeleteSelection:
		cmds = append(cmds, m.startOp("Deleting selection"))
		cmds = append(cmds, m.deletePendingCmd())
		m.pendingDeletes = nil
	case domain.ActionPruneBuildxSourceCache:
		// builder prune works on Docker Engine even when the buildx plugin
		// binary is missing; only Podman is unsupported.
		if docker.IsPodman() {
			m.statusNotification = docker.UnsupportedMsg("buildx")
			return nil
		}
		cmds = append(cmds, m.startOperation("Cleaning build cache", m.dockerService.PruneBuildxSourceCacheCmd()))
	case domain.ActionPruneBuildxAll:
		if docker.IsPodman() {
			m.statusNotification = docker.UnsupportedMsg("buildx")
			return nil
		}
		cmds = append(cmds, m.startOperation("Cleaning all build cache", m.dockerService.PruneBuildxAllCmd()))
	case domain.ActionOpenCleanupForm:
		m.openCleanupForm()
	case domain.ActionUpdateImage:
		// Single-image re-pull (Images section [u]). TargetID is the image ID.
		cmds = append(cmds, m.startOp("Updating image "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ImageUpdateCmd(m.confirmData.TargetID))
	case domain.ActionUpdateAllImages:
		cmds = append(cmds, m.startOperation("Updating all images", m.dockerService.UpdateAllImagesCmd()))
	case domain.ActionRestartAll:
		cmds = append(cmds, m.startOperation("Restarting all containers", m.dockerService.RestartAllContainersCmd()))
	case domain.ActionRemoveStopped:
		cmds = append(cmds, m.startOperation("Removing stopped containers", m.dockerService.RemoveStoppedContainersCmd()))
	case domain.ActionPruneNetworks:
		cmds = append(cmds, m.startOperation("Pruning unused networks", m.dockerService.PruneNetworksCmd()))
	case domain.ActionPruneOrphanVolumes:
		cmds = append(cmds, m.startOperation("Pruning orphan volumes", m.dockerService.PruneOrphanVolumesCmd()))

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
	case domain.ActionComposeDown:
		cmds = append(cmds, m.startOp("Stopping compose stack "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.ComposeDownCmd(m.confirmData.TargetID, m.confirmData.ConfigPath))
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

// openCleanupForm opens the disk-cleanup modal with optional filters empty
// (no age/label restriction) and the common safe scopes pre-selected.
func (m *Model) openCleanupForm() {
	m.openCleanupFormPreset("default")
}

// openCleanupFormPreset configures the modal for an Actions Hub shortcut.
// Filters stay empty unless the user fills them in.
func (m *Model) openCleanupFormPreset(preset string) {
	f := domain.CleanupForm{
		ReservedSpace: "5g",
		// Until / BuildCacheMaxAge / LabelFilter intentionally empty = optional
	}
	switch preset {
	case "system", "prune", "p":
		f.RunSystemPrune = true
		f.RunContainersPrune = true
		f.RunImagesPrune = true
		f.RunNetworksPrune = true
	case "buildx", "b":
		if docker.SupportsBuildx() {
			f.RunBuildxUntil = true
		}
	case "buildx-all", "B":
		if docker.SupportsBuildx() {
			f.RunBuildxUntil = true
			f.RunBuildxReserve = true
		}
	case "containers", "C":
		f.RunContainersPrune = true
	case "volumes", "v":
		f.RunVolumesPrune = true
	case "networks", "l":
		f.RunNetworksPrune = true
	case "images":
		f.RunImagesPrune = true
	default:
		f.RunSystemPrune = true
		f.RunContainersPrune = true
		f.RunImagesPrune = true
		f.RunNetworksPrune = true
		if docker.SupportsBuildx() {
			f.RunBuildxUntil = true
		}
	}
	m.cleanupForm = f
	m.activeModal = domain.ModalCleanup
	m.formActiveField = 0
	m.lastModalInit = domain.ModalNone // force re-init inputs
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
				m.openConfirm(domain.ConfirmModalData{
					Title:       "File Exists",
					Message:     fmt.Sprintf("File '%s' already exists. Overwrite?", newName),
					Action:      domain.ActionOverwriteFile,
					TargetName:  newName,
					IsDangerous: true,
					SrcPath:     normalizeUserPath(m.moveFileForm.OldPath),
					DstPath:     dstPath,
					IsContainer: false,
					IsMove:      true,
				})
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
		m.notify(domain.ToastSuccess, "Alert thresholds updated and saved")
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

// isTextInputMsg reports whether msg carries insertable text for a hand-rolled
// input: typed runes or a bracketed paste, which arrives as ONE KeyMsg holding
// the whole clipboard with Paste=true. Control keys return false.
func isTextInputMsg(msg tea.KeyMsg) bool {
	if msg.Type != tea.KeyRunes || len(msg.Runes) == 0 {
		return false
	}
	for _, r := range msg.Runes {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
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
	// Text fields occupy 0..4; checkboxes start at 5.
	// Buildx scopes are omitted when the engine has no buildx (Podman).
	switch m.formActiveField {
	case 5:
		m.cleanupForm.RunSystemPrune = !m.cleanupForm.RunSystemPrune
	case 6:
		m.cleanupForm.RunContainersPrune = !m.cleanupForm.RunContainersPrune
	case 7:
		m.cleanupForm.RunImagesPrune = !m.cleanupForm.RunImagesPrune
	case 8:
		m.cleanupForm.DanglingOnly = !m.cleanupForm.DanglingOnly
	case 9:
		m.cleanupForm.RunNetworksPrune = !m.cleanupForm.RunNetworksPrune
	case 10:
		m.cleanupForm.RunVolumesPrune = !m.cleanupForm.RunVolumesPrune
	case 11:
		if docker.SupportsBuildx() {
			m.cleanupForm.RunBuildxUntil = !m.cleanupForm.RunBuildxUntil
		} else {
			m.cleanupForm.RunComposeDown = !m.cleanupForm.RunComposeDown
		}
	case 12:
		if docker.SupportsBuildx() {
			m.cleanupForm.RunBuildxReserve = !m.cleanupForm.RunBuildxReserve
		}
	case 13:
		m.cleanupForm.RunComposeDown = !m.cleanupForm.RunComposeDown
	}
}

// cleanupCheckboxCount is the number of toggleable options after the text fields.
const cleanupCheckboxCount = 9
const cleanupTextFieldCount = 5
const cleanupFieldTotal = cleanupTextFieldCount + cleanupCheckboxCount // 14

func (m *Model) executeCleanup() tea.Cmd {
	m.activeModal = domain.ModalNone
	f := m.cleanupForm
	var cmds []tea.Cmd

	if f.RunSystemPrune {
		cmds = append(cmds, m.dockerService.SystemPruneUntilCmd(f.Until))
	}
	if f.RunContainersPrune {
		cmds = append(cmds, m.dockerService.ContainersPruneUntilCmd(f.Until))
	}
	if f.RunImagesPrune {
		cmds = append(cmds, m.dockerService.ImagesPruneCmd(f.Until, f.LabelFilter, f.DanglingOnly))
	}
	if f.RunNetworksPrune {
		cmds = append(cmds, m.dockerService.NetworksPruneCmd())
	}
	if f.RunVolumesPrune {
		cmds = append(cmds, m.dockerService.VolumesPruneCmd())
	}
	if f.RunBuildxUntil {
		if docker.SupportsBuildx() {
			cmds = append(cmds, m.dockerService.BuildxPruneUntilCmd(f.BuildCacheMaxAge))
		} else {
			m.statusNotification = docker.UnsupportedMsg("buildx")
		}
	}
	if f.RunBuildxReserve {
		if docker.SupportsBuildx() {
			cmds = append(cmds, m.dockerService.BuildxPruneReserveCmd(f.ReservedSpace))
		} else if m.statusNotification == "" {
			m.statusNotification = docker.UnsupportedMsg("buildx")
		}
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

	m.opRunning = true
	m.opLabel = "Disk Cleanup"
	m.opTotal = len(cmds)
	m.opDone = 0
	return tea.Batch(append([]tea.Cmd{m.opSpinner.Tick}, cmds...)...)
}

func (m *Model) refreshCurrentSectionCmd() tea.Cmd {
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
		// enumerates every object; entering the section refreshes the dashboard
		// inputs used by Alerts / Storage / Observations (including volume and
		// container lists for orphan/stopped breakdowns).
		return tea.Batch(
			m.dockerService.FetchSystemStatsCmd(),
			m.dockerService.FetchDiskUsageCmd(),
			m.dockerService.FetchVolumesCmd(),
			m.dockerService.FetchContainersCmd(),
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
	m.logViewGen++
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

// logRenderKey collects every input renderLogLines reads so cache equality
// implies an identical styled string. viewGen covers logView/logViewDim and
// search-match rebuilds; the rest are values the renderer reads directly.
type logRenderKey struct {
	viewGen  int
	stream   int
	nLines   int
	first    string
	last     string
	cursor   int
	query    string
	nMatches int
	matchIdx int
	curMatch int
	dimLast  bool
}

// renderLogLinesCached memoizes the styled log view. Rendering styles every
// buffered line (up to logBufferCap), so calling it from View() on every
// frame — any keypress, tick or spinner frame — restyled the whole buffer
// for a viewport that shows ~40 rows. All mutations of the projection or
// search state bump the generation (refreshLogView/recomputeLogSearch) or
// are part of the key, so equality implies an identical string.
func (m *Model) renderLogLinesCached() string {
	key := logRenderKey{
		viewGen:  m.logViewGen,
		stream:   m.logGen,
		nLines:   len(m.logView),
		cursor:   m.logCursorLine,
		query:    m.logSearchQuery,
		matchIdx: m.logSearchIdx,
		nMatches: len(m.logSearchMatches),
	}
	if n := len(m.logView); n > 0 {
		key.first = m.logView[0]
		key.last = m.logView[n-1]
	}
	if len(m.logViewDim) == len(m.logView) && len(m.logViewDim) > 0 {
		key.dimLast = m.logViewDim[len(m.logViewDim)-1]
	}
	if len(m.logSearchMatches) > 0 {
		idx := m.logSearchIdx
		if idx >= len(m.logSearchMatches) {
			idx = len(m.logSearchMatches) - 1
		}
		key.curMatch = m.logSearchMatches[idx]
	}
	if m.logRenderCacheK == key && m.logRenderCache != "" {
		return m.logRenderCache
	}
	m.logRenderCache = m.renderLogLines()
	m.logRenderCacheK = key
	return m.logRenderCache
}

// setLogsContent re-renders the gutter + colorized log lines into the viewport
// and jumps to the bottom when following (unless initial load).
func (m *Model) setLogsContent() {
	m.refreshLogView()
	content := m.renderLogLinesCached()
	m.logsViewport.SetContent(content)
	m.activeLogs = content
	m.logSetWidth = m.logsViewport.Width
	if m.logFollow && !m.logInitialLoad {
		m.logsViewport.GotoBottom()
	}
}

// setStatus sets a temporary status notification message.
func (m *Model) setStatus(msg string) tea.Cmd {
	return func() tea.Msg {
		m.notify(domain.ToastInfo, msg)
		return nil
	}
}

// isTextFile reports whether a file is likely to have a plain-text
// representation that can be shown/edited. Policy: allow everything except
// known binary formats. Dotfiles without a conventional extension
// (.profile, .bash_history, .viminfo, …) therefore open as text.
func isTextFile(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	// Compound archive / package suffixes checked before the simple ext.
	for _, suffix := range []string{
		".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst", ".tar.lz4",
		".cpio.gz", ".cpio.bz2", ".cpio.xz",
		".proto.bin",
	} {
		if strings.HasSuffix(base, suffix) {
			return false
		}
	}

	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	// Images (svg is text XML — allowed elsewhere; keep raster/binary out)
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".bmp", ".tiff", ".tif",
		".heic", ".heif", ".raw", ".psd", ".ai", ".eps":
		return false
	// Audio / video
	case ".mp3", ".mp4", ".m4a", ".m4v", ".aac", ".ogg", ".oga", ".opus",
		".wav", ".flac", ".wma", ".aiff", ".ape",
		".avi", ".mkv", ".mov", ".webm", ".wmv", ".flv", ".mpeg", ".mpg", ".3gp":
		return false
	// Archives / compressed
	case ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".zst", ".lz", ".lz4", ".lzo",
		".7z", ".rar", ".cab", ".iso", ".dmg", ".pkg", ".deb", ".rpm", ".apk",
		".jar", ".war", ".ear":
		return false
	// Native binaries / objects
	case ".exe", ".dll", ".so", ".dylib", ".o", ".a", ".lib", ".bin", ".elf",
		".class", ".pyc", ".pyo", ".wasm", ".com", ".msi", ".sys", ".ko":
		return false
	// Fonts
	case ".woff", ".woff2", ".ttf", ".otf", ".eot", ".fon", ".pfb":
		return false
	// Office / documents that are binary containers
	case ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx",
		".odt", ".ods", ".odp", ".rtf", ".pages", ".numbers", ".key":
		return false
	// Data / DB / serialized blobs
	case ".sqlite", ".sqlite3", ".db", ".mdb", ".accdb",
		".parquet", ".orc", ".avro", ".feather", ".arrow",
		".pkl", ".pickle", ".joblib", ".npy", ".npz",
		".msgpack", ".cbor", ".bson",
		".fit", ".grib", ".hdf5", ".h5":
		return false
	// Disk / firmware images
	case ".img", ".vmdk", ".qcow2", ".vdi", ".vhd", ".vhdx", ".ova", ".ovf":
		return false
	}

	// Everything else — including no-extension names, .profile, .bash_history,
	// .bashrc, .viminfo, .env*, source code, configs, logs — is treated as text.
	return true
}

// isBinaryContent reports whether a byte sample looks non-textual (NUL bytes
// or a high ratio of non-printable control characters). Used as a safety net
// after a file is loaded so a mis-named binary is not dumped into the editor.
func isBinaryContent(sample string) bool {
	if sample == "" {
		return false
	}
	// Cap the sample so huge files do not cost a full scan.
	n := len(sample)
	if n > 8192 {
		n = 8192
	}
	nonPrint := 0
	for i := 0; i < n; i++ {
		c := sample[i]
		if c == 0 {
			return true // NUL is a strong binary signal
		}
		// Allow common text controls: tab, LF, CR, form-feed.
		if c < 0x09 || (c > 0x0d && c < 0x20) {
			nonPrint++
		}
	}
	// More than ~30% awkward controls → treat as binary.
	return nonPrint*10 > n*3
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

// prepareCopyOperations collects all selected files, checks for overwrite
// conflicts, and either starts the copy batch or shows a batch confirmation.
// Returns a command to execute the copy batch (or nil if no items to copy).
func (m *Model) prepareCopyOperations(c domain.ContainerItem, idxs []int, files []domain.FileItem, srcBase, dstBase string, containerToLocal bool) tea.Cmd {
	var items []pendingCopyItem
	conflictCount := 0

	for _, idx := range idxs {
		if idx < 0 || idx >= len(files) {
			continue
		}
		f := files[idx]

		var srcPath, dstPath string
		isDir := f.IsDir

		if containerToLocal {
			srcPath = filepath.Join(srcBase, f.Name)
			dstPath = filepath.Join(dstBase, f.Name)
			// Check if local file/directory exists
			if _, err := os.Stat(dstPath); err == nil {
				conflictCount++
				items = append(items, pendingCopyItem{
					srcPath:     srcPath,
					dstPath:     dstPath,
					fileName:    f.Name,
					hasConflict: true,
					isDir:       isDir,
				})
			} else {
				items = append(items, pendingCopyItem{
					srcPath:     srcPath,
					dstPath:     dstPath,
					fileName:    f.Name,
					hasConflict: false,
					isDir:       isDir,
				})
			}
		} else {
			// Local to container - we can't easily check container file existence
			// without async exec, so we assume no conflict and let Docker overwrite
			srcPath = filepath.Join(srcBase, f.Name)
			dstPath = filepath.Join(dstBase, f.Name)
			items = append(items, pendingCopyItem{
				srcPath:     srcPath,
				dstPath:     dstPath,
				fileName:    f.Name,
				hasConflict: false,
				isDir:       isDir,
			})
		}
	}

	if len(items) == 0 {
		m.statusNotification = "No items to copy"
		return nil
	}

	m.pendingCopies = items
	m.pendingCopyCont = containerToLocal

	if conflictCount > 0 {
		// Show batch overwrite confirmation
		m.showBatchOverwriteConfirm(containerToLocal, conflictCount, len(items))
		return nil // Wait for user confirmation
	}

	// No conflicts, execute immediately
	return m.executeCopyBatch()
}

// openConfirm displays a confirmation dialog and applies the safety default:
// destructive prompts (IsDangerous or any risk above Safe) open focused on
// Cancel, so a reflexive Enter cannot execute an irreversible action. Safe
// prompts keep the Confirm default for one-keystroke convenience. Callers that
// explicitly set ActiveButton keep their choice.
func (m *Model) openConfirm(data domain.ConfirmModalData) {
	if data.ActiveButton == 0 && (data.IsDangerous || data.Risk != domain.RiskSafe) {
		data.ActiveButton = 1
	}
	m.confirmData = data
	m.activeModal = domain.ModalConfirm
}

// showBatchOverwriteConfirm displays a confirmation dialog for batch overwrite.
func (m *Model) showBatchOverwriteConfirm(containerToLocal bool, conflicts, total int) {
	dir := "local"
	if containerToLocal {
		dir = "container"
	}
	m.openConfirm(domain.ConfirmModalData{
		Title:       "Confirm Batch Copy",
		Message:     fmt.Sprintf("%d of %d file(s) already exist in %s directory. Overwrite all?", conflicts, total, dir),
		Action:      domain.ActionOverwriteBatch,
		TargetName:  fmt.Sprintf("%d files", total),
		IsDangerous: true,
		ShowRisk:    true,
		Risk:        domain.RiskModerate,
		WhatFrees:   "Existing files will be replaced",
		WhatKeeps:   "Non-conflicting files copied normally",
	})
}

// executeCopyBatch runs all pending copy operations sequentially and refreshes panes.
func (m *Model) executeCopyBatch() tea.Cmd {
	if len(m.pendingCopies) == 0 {
		return nil
	}

	// Start the sequential copy process
	return m.executeNextCopy(0)
}

// executeNextCopy runs the next copy operation in the queue.
func (m *Model) executeNextCopy(index int) tea.Cmd {
	if index >= len(m.pendingCopies) {
		// All done - refresh panes
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		m.pendingCopies = nil
		return tea.Batch(
			m.refreshFilePanesCmd(),
			m.setStatus(fmt.Sprintf("Copied %d item(s)", index)),
		)
	}

	item := m.pendingCopies[index]
	c := m.containers[m.selectedIdx]

	// Update progress
	m.opDone = index
	m.opLabel = fmt.Sprintf("Copying %s (%d/%d)", item.fileName, index+1, len(m.pendingCopies))

	var cmd tea.Cmd
	if m.pendingCopyCont {
		// Container → local
		if item.isDir {
			cmd = m.dockerService.DownloadDirectoryFromContainerCmd(c.ID, item.srcPath, filepath.Dir(item.dstPath))
		} else {
			cmd = m.dockerService.DownloadFromContainerCmd(c.ID, item.srcPath, filepath.Dir(item.dstPath))
		}
	} else {
		// Local → container
		if item.isDir {
			cmd = m.dockerService.UploadDirectoryToContainerCmd(c.ID, item.srcPath, filepath.Dir(item.dstPath))
		} else {
			cmd = m.dockerService.UploadToContainerCmd(c.ID, item.srcPath, filepath.Dir(item.dstPath))
		}
	}

	// Chain the next copy after this one completes
	return tea.Batch(cmd, func() tea.Msg {
		return copyStepMsg{Index: index + 1}
	})
}

type copyStepMsg struct {
	Index int
}

// renderStepBar draws a simple, display-safe determinate bar for multi-step
// operations using ASCII characters (no multi-byte glyphs) so it never distorts
// the terminal layout when the footer truncates it to width.
func (m *Model) renderStepBar() string {
	const width = 20
	total := m.opTotal
	if total <= 0 {
		total = 1
	}
	done := m.opDone
	if done < 0 {
		done = 0
	}
	if done > total {
		done = total
	}
	// Progress reflects completed steps; the in-flight step is shown as a
	// half-filled cell so the bar advances as work starts, not only when it ends.
	filled := width * done / total
	partial := false
	if done < total {
		next := width * (done + 1) / total
		if next > filled {
			partial = true
		}
	}
	if filled > width {
		filled = width
	}
	pct := 0
	if total > 0 {
		pct = 100 * done / total
	}
	fill := m.styles.ProgressFill.Render(strings.Repeat("█", filled))
	rest := width - filled
	var mid string
	if partial && rest > 0 {
		mid = m.styles.Progress.Render("▓")
		rest--
	}
	track := m.styles.ProgressTrack.Render(strings.Repeat("░", rest))
	return fmt.Sprintf("%s%s%s %s", fill, mid, track, m.styles.Progress.Render(fmt.Sprintf("%3d%%", pct)))
}

// logRowPlain returns the unstyled gutter + text of logical line i, used as
// the base for whole-row highlights (cursor, search hit, dim).
func (m *Model) logRowPlain(i int) string {
	// Use pre-computed line number format for common case (up to 99999) to avoid
	// fmt.Sprintf allocation per call.
	lineNum := i + 1
	if lineNum < len(logLineFormatCache) {
		return logLineFormatCache[lineNum] + m.logView[i]
	}
	return fmt.Sprintf("%5d│ %s", lineNum, m.logView[i])
}

// ensureLogRowsCache rebuilds the per-line styled rows (gutter + plain text,
// dim context rows included) whenever the projection changes. The cursor is
// deliberately NOT part of the cache: it is applied on top at render time.
func (m *Model) ensureLogRowsCache() {
	if len(m.logRowsCache) == len(m.logView) && m.logRowsCacheK == m.logViewGen {
		return
	}
	m.logRowsCache = make([]string, len(m.logView))
	for i := range m.logView {
		if i < len(m.logViewDim) && m.logViewDim[i] {
			m.logRowsCache[i] = m.styles.MutedText.Render(m.logRowPlain(i))
			continue
		}
		// Use pre-computed line number format instead of fmt.Sprintf
		lineNum := i + 1
		if lineNum < len(logLineFormatCache) {
			// Extract just the number part (first 5 chars) without "│ "
			num := logLineFormatCache[lineNum][:5]
			m.logRowsCache[i] = m.styles.LogGutter.Render(num) + m.styles.LogGutterSep.Render("│") + " " + m.logView[i]
		} else {
			num := fmt.Sprintf("%5d", lineNum)
			m.logRowsCache[i] = m.styles.LogGutter.Render(num) + m.styles.LogGutterSep.Render("│") + " " + m.logView[i]
		}
	}
	m.logRowsCacheK = m.logViewGen
}

func (m *Model) renderLogLines() string {
	m.ensureLogRowsCache()
	// Build a set of matched line indices so every search hit is highlighted as a
	// whole line, with the active match using the same (brighter) style.
	// Use slice instead of map for O(1) lookup with less allocation.
	matched := m.logMatchedCache
	if cap(matched) < len(m.logView) {
		matched = make([]bool, len(m.logView))
	} else {
		matched = matched[:len(m.logView)]
	}
	// Clear only the needed portion
	for i := range matched {
		matched[i] = false
	}
	curMatch := -1
	if m.logSearchQuery != "" && len(m.logSearchMatches) > 0 {
		for _, idx := range m.logSearchMatches {
			if idx < len(matched) {
				matched[idx] = true
			}
		}
		curMatch = m.logSearchMatches[m.logSearchIdx]
	}
	m.logMatchedCache = matched // Save for reuse
	var b strings.Builder
	b.Grow(len(m.logView) * 40)
	for i := range m.logView {
		switch {
		case i == curMatch || (i < len(matched) && matched[i]):
			b.WriteString(m.styles.LogSearchHit.Render(m.logRowPlain(i)))
		case i == m.logCursorLine:
			b.WriteString(m.styles.LogCursor.Render(m.logRowPlain(i)))
		default:
			b.WriteString(m.logRowsCache[i])
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// logRowOffsets returns the cumulative wrapped-row offsets for the current
// logView at viewport width vw, memoized per (projection generation, width).
// gotoLogLine calls logLineRow twice per jump; without the memo every jump
// re-measured up to 2×logBufferCap line widths (ANSI-aware width scans) even
// though nothing but the cursor had moved.
func (m *Model) logRowOffsets(vw int) []int {
	if m.logRowCache != nil && m.logRowCacheK.gen == m.logViewGen && m.logRowCacheK.vw == vw {
		return m.logRowCache
	}
	offsets := make([]int, len(m.logView)+1)
	row := 0
	for i, line := range m.logView {
		total := gutterW + lipgloss.Width(line)
		rows := (total + vw - 1) / vw
		if rows < 1 {
			rows = 1
		}
		row += rows
		offsets[i+1] = row
	}
	m.logRowCache = offsets
	m.logRowCacheK.gen = m.logViewGen
	m.logRowCacheK.vw = vw
	return m.logRowCache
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
	offsets := m.logRowOffsets(vw)
	if lineIdx < 0 {
		return 0
	}
	if lineIdx < 0 {
		return 0
	}
	if lineIdx > len(offsets)-1 {
		lineIdx = len(offsets) - 1
	}
	return offsets[lineIdx]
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
		m.logViewGen++
		return
	}
	q := m.logSearchQuery
	m.logSearchMatches = nil
	for i, line := range m.logView {
		if strings.Contains(strings.ToLower(line), q) {
			m.logSearchMatches = append(m.logSearchMatches, i)
		}
	}
	m.logViewGen++
	if m.logSearchIdx >= len(m.logSearchMatches) {
		m.logSearchIdx = 0
	}
}

// runLogSearch commits the typed query, recomputes matches and jumps to the
// first one (if any), turning off follow mode. A miss is acknowledged with a
// footer flash instead of being silently ignored.
func (m *Model) runLogSearch() {
	m.logSearchQuery = strings.ToLower(m.logSearchInput)
	m.logSearchIdx = 0
	m.recomputeLogSearch()
	if len(m.logSearchMatches) > 0 {
		m.logFollow = false
		m.gotoLogLine(m.logSearchMatches[0] + 1)
		return
	}
	if m.logSearchQuery != "" {
		m.notifyWarn(fmt.Sprintf("No matches for %q in visible log buffer. Try a different search term.", m.logSearchQuery))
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
		if m.composeTab == domain.ComposeTabContainers {
			st := m.selectedCompose()
			if st != nil && m.composeContainerSelIdx >= 0 && m.composeContainerSelIdx < len(st.Containers) {
				c := st.Containers[m.composeContainerSelIdx]
				return m.dockerService.InspectObjectCmd("Container: "+c.Name, "container", c.ID)
			}
		} else if m.composeTab == domain.ComposeTabImages {
			st := m.selectedCompose()
			if st != nil {
				imgs := m.composeStackImages(st)
				if m.composeImageSelIdx >= 0 && m.composeImageSelIdx < len(imgs) {
					img := imgs[m.composeImageSelIdx]
					id := img.ID
					if id == "" || id == "—" {
						id = img.Tag
					}
					return m.dockerService.InspectObjectCmd("Image: "+img.Tag, "image", id)
				}
			}
		} else if m.composeTab == domain.ComposeTabVolumes {
			st := m.selectedCompose()
			if st != nil {
				vols := m.composeStackVolumes(st)
				if m.composeVolumeSelIdx >= 0 && m.composeVolumeSelIdx < len(vols) {
					vol := vols[m.composeVolumeSelIdx]
					return m.dockerService.InspectObjectCmd("Volume: "+vol.Name, "volume", vol.Name)
				}
			}
		} else if len(m.compose) > m.selectedIdx {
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

// cycleSortColumn advances the active sort column for the current section
// (wrapping around). Direction stays the same; use [r] to flip Asc/Desc.
func (m *Model) cycleSortColumn(sec domain.Section) {
	names := tableColumnNames[sec]
	if len(names) == 0 {
		return
	}
	st := m.sortStateFor(sec)
	if st == nil {
		return
	}
	st.Column = (st.Column + 1) % len(names)
	m.applySort(sec)
	m.statusNotification = fmt.Sprintf("Sort by %s %s", names[st.Column], map[bool]string{true: "↑", false: "↓"}[st.Asc])
}

// setSortColumn sets the sort column for a section. Clicking the same column
// again toggles direction (standard table UX).
func (m *Model) setSortColumn(sec domain.Section, col int) {
	names := tableColumnNames[sec]
	if col < 0 || col >= len(names) {
		return
	}
	st := m.sortStateFor(sec)
	if st == nil {
		return
	}
	if st.Column == col {
		st.Asc = !st.Asc
	} else {
		st.Column = col
		st.Asc = true
	}
	m.applySort(sec)
	m.statusNotification = fmt.Sprintf("Sort by %s %s", names[st.Column], map[bool]string{true: "↑", false: "↓"}[st.Asc])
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

	// Fast path: return cached base frame if nothing changed and no overlay active.
	// Overlays (modals, palette, toasts, bell) are composed on top each frame.
	if m.frameCacheValid && m.activeModal == domain.ModalNone && !m.palette.open && len(m.queue) == 0 && !m.bellPending {
		return m.frameCache
	}

	headerView := m.renderHeader()
	sidebarView := m.renderSidebar()
	workspaceView := m.renderWorkspace()
	footerView := m.renderFooter()

	mainContent := lipgloss.JoinHorizontal(lipgloss.Top, sidebarView, workspaceView)
	baseLayout := lipgloss.JoinVertical(lipgloss.Left, headerView, mainContent, footerView)

	// Cache the base layout (without overlays) for next frame.
	m.frameCache = baseLayout
	m.frameCacheValid = true

	// Modals composite over the live UI (like toasts/palette) so the
	// underlying interface remains visible around the dialog.
	if modal := m.renderActiveModal(); modal != "" {
		baseLayout = m.composeModal(baseLayout, modal)
	}

	frame := m.composePalette(m.composeToasts(baseLayout))
	if m.bellPending {
		// Terminal bell for the last error notification: bubbletea v1 has no
		// bell command, so the BEL rides the next frame once and clears.
		m.bellPending = false
		return "\a" + frame
	}
	return frame
}

func (m *Model) renderHeader() string {
	connStatus := m.styles.StatusRunning.Render("● Connected")
	connPlain := "● Connected"
	if !m.systemStats.Connected {
		connStatus = m.styles.StatusStopped.Render("○ Disconnected")
		connPlain = "○ Disconnected"
	}

	activeName := ""
	if m.currentSection == domain.SectionContainers && len(m.containers) > 0 {
		idx := m.containerIndexBySelection()
		if idx >= 0 && idx < len(m.containers) {
			activeName = m.containers[idx].Name
		}
	}

	key := headerCacheKey{
		termWidth:  m.termWidth,
		connected:  m.systemStats.Connected,
		hostName:   m.systemStats.HostName,
		engineVer:  m.systemStats.EngineVer,
		activeName: activeName,
		appVersion: domain.AppVersion,
	}

	if key == m.headerCacheK && m.headerCache != "" {
		return m.headerCache
	}

	headLabel := "DOCKERMAN " + domain.AppVersion + "  |  Host: "
	const midLabel = "  |  Engine: "
	const tailLabel = "  |  "
	const actPrefix = "  |  Active: "

	host := m.systemStats.HostName
	engine := m.systemStats.EngineVer

	// The title must stay on one line: a wrapped header grows the frame past
	// the terminal height, the terminal scrolls every frame, and all mouse
	// hit-testing (which uses absolute terminal rows) shifts by the overflow.
	// Shrink the dynamic fields — the least important first — until it fits.
	budget := m.termWidth - 2
	if budget < 20 {
		budget = 20
	}
	fits := func() int {
		return lipgloss.Width(headLabel) + lipgloss.Width(host) + lipgloss.Width(midLabel) +
			lipgloss.Width(engine) + lipgloss.Width(tailLabel) + lipgloss.Width(connPlain) +
			lipgloss.Width(actPrefix) + lipgloss.Width(activeName)
	}
	for i := 0; i < 128 && fits() > budget; i++ {
		wHost, wEng, wAct := lipgloss.Width(host), lipgloss.Width(engine), lipgloss.Width(activeName)
		switch {
		case wAct > 8:
			activeName = truncateString(activeName, wAct-4)
		case wAct > 0:
			activeName = ""
		case wHost > 8 && wHost >= wEng:
			host = truncateString(host, wHost-4)
		case wEng > 4:
			engine = truncateString(engine, wEng-2)
		default:
			host = truncateString(host, 4)
			if fits() > budget { // labels alone overflow a very narrow terminal
				budget = fits()
			}
		}
	}

	// Subtle separators keep the chrome readable without a solid background bar.
	sep := m.styles.MutedText.Render(" | ")
	title := m.styles.Header.Width(m.termWidth - 2).Render(
		m.styles.AccentText.Bold(true).Render("DOCKERMAN") +
			" " + m.styles.VersionText.Render(domain.AppVersion) +
			sep + m.styles.MutedText.Render("Host: ") + host +
			sep + m.styles.MutedText.Render("Engine: ") + engine +
			sep + connStatus +
			m.styles.AccentText.Render(actPrefix+activeName),
	)

	m.headerCacheK, m.headerCache = key, title
	return title
}

func (m *Model) renderSidebar() string {
	layout := m.computeLayout()
	sidebarWidth := layout.SidebarWidth
	mainHeight := layout.MainHeight

	key := sidebarCacheKey{
		currentSection:   m.currentSection,
		currentFocus:     m.currentFocus,
		containerCount:   m.counts.Containers,
		imageCount:       m.counts.Images,
		volumeCount:      m.counts.Volumes,
		networkCount:     m.counts.Networks,
		composeCount:     m.counts.Compose,
		diagnosticsCount: m.counts.Diagnostics,
		eventsCount:      m.counts.Events,
		sidebarWidth:     sidebarWidth,
		mainHeight:       mainHeight,
	}

	if key == m.sidebarCacheK && m.sidebarCache != "" {
		return m.sidebarCache
	}

	var items []string
	for i, sec := range domain.SectionNavOrder() {
		label := fmt.Sprintf("[%d] %s", i+1, sec.Label)
		// System and Diagnostics are host-wide views, not entity lists —
		// a parenthesized action-count ("Diagnostics (10)") is misleading.
		if sec.Sec != domain.SectionSystem && sec.Sec != domain.SectionDiagnostics {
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

	out := style.Width(sidebarWidth - 2).Height(mainHeight - 2).Render(strings.Join(items, "\n\n"))
	m.sidebarCacheK, m.sidebarCache = key, out
	return out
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

	// Opt-in master-detail split: render the list + detail panes instead of the
	// default full-width workspace.
	if m.splitDetailActive() {
		return m.renderSplitWorkspace(layout, wsWidth, mainHeight)
	}

	// Measure context menu first so table height matches the real viewport
	// budget. Previously tableView used mainHeight-2 while the viewport was
	// shorter (mainHeight-4-chrome), so the body overflowed, a decorative
	// scrollbar appeared, and wheel/keys could not move it because list
	// sections window their own rows instead of using YOffset.
	// The menu text is static per (section, tab, expanded), so both its
	// styling (keyHint regex + chips per hint) and the width render are
	// memoized instead of rebuilt every frame.
	contextMenuView := m.workspaceContextMenuView(wsWidth)
	m.workspaceChromeRows = lipgloss.Height(contextMenuView) + 1

	vpHeight := mainHeight - 4 - m.workspaceChromeRows
	if vpHeight < 5 {
		vpHeight = 5
	}

	// Leave room for the section tab bar (~2 rows) so the table window matches
	// what is actually visible inside the viewport. Reserve 2 columns for the
	// list scrollbar so rows + bar fit the workspace width.
	tableH := vpHeight - 3
	if tableH < 5 {
		tableH = 5
	}
	tableW := wsWidth - 2
	if tableW < 10 {
		tableW = 10
	}
	m.tableView.SetDimensions(tableW, tableH)
	if st := m.sortStateFor(m.currentSection); st != nil {
		m.tableView.SetSort(st.Column, st.Asc)
	} else {
		m.tableView.SetSort(-1, true)
	}

	body := m.workspaceBody()

	style := m.styles.Workspace
	if m.currentFocus == domain.FocusWorkspace || m.currentFocus == domain.FocusFilePaneLocal || m.currentFocus == domain.FocusFilePaneContainer {
		style = m.styles.WorkspaceFocused
	}

	selfScroll := m.sectionManagesOwnScroll()
	// Reserve scrollbar columns only when the viewport itself scrolls.
	sbCols := 0
	if !selfScroll {
		sbCols = 2
	}
	m.workspaceViewport.Width = wsWidth - sbCols
	if m.workspaceViewport.Width < 10 {
		m.workspaceViewport.Width = 10
	}
	m.workspaceViewport.Height = vpHeight
	m.workspaceViewport.SetContent(body)

	// Self-windowed sections must stay at YOffset=0. A leftover offset from a
	// previous tall pane makes the content appear empty/stuck.
	if selfScroll {
		m.workspaceViewport.GotoTop()
	} else if m.workspaceViewport.TotalLineCount() <= m.workspaceViewport.Height {
		m.workspaceViewport.GotoTop()
	} else {
		maxOff := m.workspaceViewport.TotalLineCount() - m.workspaceViewport.Height
		if maxOff < 0 {
			maxOff = 0
		}
		if m.workspaceViewport.YOffset > maxOff {
			m.workspaceViewport.YOffset = maxOff
		}
		if m.workspaceViewport.YOffset < 0 {
			m.workspaceViewport.YOffset = 0
		}
	}

	// Only attach the custom scrollbar when the viewport is the scroll owner.
	// For list/System/Diagnostics the selection/offset already windows content;
	// showing a non-moving thumb was confusing and looked "broken".
	var vpView string
	if selfScroll {
		vpView = m.workspaceViewport.View()
	} else {
		wsSb := NewScrollbar(&m.workspaceViewport, DefaultScrollbarStyles(m.styles))
		vpView = wsSb.ScrollbarViewWithGap(" ")
	}
	fullWorkspace := lipgloss.JoinVertical(lipgloss.Left, vpView, "", contextMenuView)

	return style.Width(wsWidth + 2).Height(mainHeight - 2).MaxHeight(mainHeight - 2).Render(fullWorkspace)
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
// By default a compact primary-keys row is shown; press '.' to expand the full
// bar. Compose/System keep their specialized menus when expanded.
func (m *Model) workspaceContextMenu() string {
	if m.currentSection == domain.SectionCompose && m.actionBarExpanded {
		return m.composeContextMenu()
	}
	if m.currentSection == domain.SectionSystem {
		return m.systemContextMenu()
	}
	return m.renderWorkspaceActionBar()
}

// markListLoaded records that a section's list fetch completed successfully,
// clearing any previous load error.
func (m *Model) markListLoaded(section domain.Section) {
	if m.listEverLoaded == nil {
		m.listEverLoaded = map[domain.Section]bool{}
	}
	if m.listErr == nil {
		m.listErr = map[domain.Section]string{}
	}
	m.listEverLoaded[section] = true
	delete(m.listErr, section)
}

// markListError records a failed list fetch for the section's empty-state.
func (m *Model) markListError(section domain.Section, msg string) {
	if m.listErr == nil {
		m.listErr = map[domain.Section]string{}
	}
	m.listErr[section] = msg
}

// listEmptyMessage renders the reason an entity table is empty, replacing the
// old static "No X found." that read identically for a slow daemon, a failed
// fetch and a filter with no hits. Every branch suggests the next action.
func (m *Model) listEmptyMessage(section domain.Section, noun string) string {
	if msg := m.listErr[section]; msg != "" {
		return m.styles.StatusStopped.Render(fmt.Sprintf("Failed to load %s: %s  ·  [ctrl+r] retry", noun, truncateString(msg, 80)))
	}
	if !m.listEverLoaded[section] {
		return m.styles.MutedText.Render(fmt.Sprintf("Loading %s…", noun))
	}
	if q := m.listFilterLabel(); q != "" {
		return m.styles.MutedText.Render(fmt.Sprintf("No matches for %q — [esc] to clear", q))
	}
	return m.styles.MutedText.Render(fmt.Sprintf("No %s found.  [ctrl+r] refresh", noun))
}

// contextMenuCacheKey identifies the memoized action-hints bar. All menu
// builders return static strings per (section, active tab, expanded), so the
// cache is sound; wsWidth is included because the view is width-wrapped.
type contextMenuCacheKey struct {
	section  domain.Section
	tab      int
	expanded bool
	wsWidth  int
}

// contextMenuTabKey packs whichever per-section tab selector is active into a
// single int for the cache key.
func (m *Model) contextMenuTabKey() int {
	switch m.currentSection {
	case domain.SectionContainers:
		return int(m.currentTab)
	case domain.SectionImages:
		return 100 + int(m.imageTab)
	case domain.SectionVolumes:
		return 200 + int(m.volumeTab)
	case domain.SectionCompose:
		return 300 + int(m.composeTab)
	case domain.SectionDiagnostics:
		return 400 + int(m.diagnosticTab)
	default:
		return 0
	}
}

// workspaceContextMenuView returns the width-padded, styled action-hints bar,
// memoized per (section, tab, expanded, width). Every frame measured and
// re-rendered it through a fresh lipgloss style (and styleActionBar's keyHint
// regex walk) even though the content only changes on section/tab toggles.
func (m *Model) workspaceContextMenuView(wsWidth int) string {
	key := contextMenuCacheKey{
		section:  m.currentSection,
		tab:      m.contextMenuTabKey(),
		expanded: m.actionBarExpanded,
		wsWidth:  wsWidth,
	}
	if m.contextMenuCache != "" && m.contextMenuCacheK == key {
		return m.contextMenuCache
	}
	view := lipgloss.NewStyle().Width(wsWidth).Render(m.workspaceContextMenu())
	m.contextMenuCache = view
	m.contextMenuCacheK = key
	return m.contextMenuCache
}

// workspaceBody renders the body of the current section.
func (m *Model) workspaceBody() string {
	switch m.currentSection {
	case domain.SectionContainers:
		return m.renderContainersSection()
	case domain.SectionImages:
		return m.renderImagesSection()
	case domain.SectionNetworks:
		dispNets := m.networks
		netSel := m.selectedIdx
		if idxs := m.currentListFilterIndices(); idxs != nil {
			dispNets = make([]domain.NetworkItem, len(idxs))
			for i, ix := range idxs {
				dispNets[i] = m.networks[ix]
			}
			netSel = indexOfInt(idxs, m.selectedIdx)
		}
		if len(dispNets) == 0 {
			return m.listEmptyMessage(domain.SectionNetworks, "networks")
		}
		return m.tableView.RenderNetworks(dispNets, netSel)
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
		return styleActionBar(m.styles,
			"Actions: [o] Select | [c] Run | [s] Start | [t] Stop | [R] Restart | [p] Pause | [u] Unpause | [e] Shell\n"+
				"         [l] Limits/Policy | [m] Rename | [C] Commit | [y] Clone | [w] Recreate | [E] Export | [T] Connectivity | [d] Remove | [i] Inspect | [D] Dockerfile")
	case domain.TabLogs:
		return styleActionBar(m.styles,
			"Actions: [o] Select | [f] Follow | [g] Goto | [/] Search | [n/N] Next/Prev | [d] Save | [F] Filter\n"+
				"         [p] Pause | [C] Clear | [J] JSON | [T] Timestamps | [D] Dim non-match | [A] All containers")
	case domain.TabTop:
		return styleActionBar(m.styles, "Actions: [o] Select Container | [x] Kill Process | [↑/↓] Select Process")
	case domain.TabFiles:
		return styleActionBar(m.styles,
			"Actions: [o] Select Container | [Tab] Switch Pane | [Enter] Open | [Space] Select | [c] Copy | [v] View | [e] Edit\n"+
				"         [m] Move/Rename | [x] Delete | [D] Diff local ↔ container")
	case domain.TabEnv:
		return styleActionBar(m.styles, "Actions: [o] Select Container | [e] Env Manager | [h] Show/hide secrets | [s] Export .env")
	case domain.TabDiagnostics:
		return styleActionBar(m.styles,
			"Actions: [o] Select Container | [ctrl+r] Refresh | [↑/↓ PgUp/PgDn Home/End] Sockets | [/] Search\n"+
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

	tabBar := m.filterPromptRow(m.styles.TabBar.Width(wsWidth).Render(strings.Join(tabRenders, " ")), wsWidth, m.getCurrentSectionListLength())

	var content string
	switch m.currentTab {
	case domain.TabDetails:
		dispConts := m.containers
		contSel := m.selectedIdx
		if idxs := m.currentListFilterIndices(); idxs != nil {
			dispConts = make([]domain.ContainerItem, len(idxs))
			for i, ix := range idxs {
				dispConts[i] = m.containers[ix]
			}
			contSel = indexOfInt(idxs, m.selectedIdx)
		}
		var tableContent string
		if len(dispConts) == 0 {
			tableContent = m.listEmptyMessage(domain.SectionContainers, "containers")
		} else {
			tableContent = m.tableView.RenderContainers(dispConts, contSel)
		}
		content = lipgloss.JoinVertical(lipgloss.Left, tableContent, "", m.containerDetailBlock(wsWidth))

	case domain.TabLogs:
		if len(m.logLines) > 0 || m.logAllMode {
			follow := m.styles.MutedText.Render("follow:off")
			if m.logFollow {
				follow = m.styles.StatusRunning.Render("follow:on")
			}
			truncated := ""
			if m.logTruncatedLines > 0 {
				// The buffer is capped (logBufferCap); tell the user the head
				// was dropped instead of silently pretending it is all there.
				truncated = fmt.Sprintf(" | head %d/%d", len(m.logLines), int64(len(m.logLines))+m.logTruncatedLines)
			}
			status := fmt.Sprintf("%s | lines:%d/%d | %.1f/s%s%s",
				follow, len(m.logView), len(m.logLines), m.logFilter.RatePerSec, truncated, m.logFilterSummary())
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
			// Size the logs viewport to the real content area (tab bar + status
			// line + scrollbar column) so TotalLineCount/Height/YOffset stay in
			// sync with what is drawn — required for a correct thumb position.
			layout := m.computeLayout()
			logH := layout.MainHeight - 10
			if logH < 5 {
				logH = 5
			}
			logW := layout.WorkspaceWidth - 4 // gap + scrollbar column
			if logW < 20 {
				logW = 20
			}
			// Apply size first, then re-bind content so TotalLineCount matches
			// the current width (viewport wrapping depends on Width). Preserve
			// YOffset so resizing does not jump the user's place in the log.
			// The styled content comes from a memoized render, and SetContent
			// (which re-wraps the whole buffer) only re-runs when the content
			// string or the width actually changed.
			prevOff := m.logsViewport.YOffset
			m.logsViewport.Width = logW
			m.logsViewport.Height = logH
			if m.activeLogs != "" || len(m.logView) > 0 {
				content := m.renderLogLinesCached()
				if m.activeLogs != content || m.logSetWidth != logW {
					m.logsViewport.SetContent(content)
					m.activeLogs = content
					m.logSetWidth = logW
				}
				if m.logFollow && !m.logInitialLoad {
					m.logsViewport.GotoBottom()
				} else {
					m.logsViewport.SetYOffset(prevOff)
				}
			}
			// Scrollbar tracks logsViewport (the real scroll owner), not the
			// outer workspace viewport — otherwise the thumb never moves.
			logSb := NewScrollbar(&m.logsViewport, DefaultScrollbarStyles(m.styles))
			content = m.styles.LogsBox.Render(
				lipgloss.JoinVertical(lipgloss.Left, logSb.ScrollbarViewWithGap(" "), m.styles.MutedText.Render(status)),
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
		m.netConnDataTop = m.workspaceTopRow() + 2 + lipgloss.Height(diagBlock) + 1 + m.netConnPanelHeaderRows
		content = lipgloss.JoinVertical(lipgloss.Left, diagBlock, div, panel)
		// On a very short terminal the fixed diagnostics block alone can exceed
		// the workspace: clip it rather than pushing the context menu off screen.
		content = clipToRows(content, m.workspaceContentRows()-2,
			m.styles.MutedText.Render("... window too short to show everything - enlarge it or use [ / ] to switch tabs"))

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

// containerDetailBlock renders the selected-container detail (key fields +
// real-time stats + resource-history sparkline). Extracted from
// renderContainersSection so the master-detail split can reuse it in the right
// pane without duplicating layout math.
func (m *Model) containerDetailBlock(wsWidth int) string {
	if !(len(m.containers) > m.selectedIdx) {
		return ""
	}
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

	// Build cache key from all inputs that affect the rendered output.
	samples := m.containerHistory.Samples()
	historyLen := len(samples)
	var historyGen uint64
	if historyLen > 0 {
		last := samples[historyLen-1]
		// Use a hash of the last sample's time and net counters as generation
		historyGen = uint64(last.Time.Unix()) ^ uint64(last.NetRx) ^ uint64(last.NetTx)
	}

	key := detailCacheKey{
		selectedIdx:      m.selectedIdx,
		containerID:      cid,
		containerName:    sel.Name,
		containerState:   sel.State,
		containerStatus:  sel.Status,
		containerImage:   sel.Image,
		containerCreated: sel.CreatedAt,
		containerPorts:   sel.Ports,
		cpuPercent:       st.CPUPercent,
		memUsage:         st.MemoryUsage,
		memLimit:         st.MemoryLimit,
		netRx:            st.NetworkRx,
		netTx:            st.NetworkTx,
		blockRead:        st.BlockRead,
		blockWrite:       st.BlockWrite,
		historyLen:       historyLen,
		historyGen:       historyGen,
		width:            wsWidth,
	}

	if key == m.detailCacheK && m.detailCache != "" {
		return m.detailCache
	}

	divider := m.blockDivider(wsWidth)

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
		"Deep inspection (health, limits, security, mounts, sockets) lives on the [Diagnostics] tab — press ] to cycle"))

	m.detailCacheK, m.detailCache = key, sb.String()
	return m.detailCache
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
func (m *Model) systemBodyLines(width int) []string {
	hostLoad := fmt.Sprintf(
		"%s\n%s %s\n%s %s",
		m.styles.MutedText.Render("  machine load right now (not Docker-only)"),
		m.styles.FieldKey.Render("  CPU:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% of all cores", m.systemStats.CPUUsagePct)),
		m.styles.FieldKey.Render("  Memory:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% · %d MB total", m.systemStats.RAMUsagePct, m.systemStats.TotalMemory/(1024*1024))),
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
			"%s\n%s %s\n%s %s\n%s %s",
			m.styles.MutedText.Render("  sum of running containers only"),
			m.styles.FieldKey.Render("  Running:"), m.styles.FieldValue.Render(fmt.Sprintf("%d", m.allContainerRunning)),
			m.styles.FieldKey.Render("  CPU:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% combined · %.0f%% of host CPU", m.allContainerCPU, containerCPUPctOfHost)),
			m.styles.FieldKey.Render("  Memory:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB used / %d MB limit (%.0f%%)", m.allContainerMemUsage/(1024*1024), m.allContainerMemLimit/(1024*1024), memPct)),
		)
	} else {
		containerLoad = m.styles.MutedText.Render("  No running containers")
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

	// Total Docker disk usage (include build cache so System matches Storage analyzer).
	dockerBytes := diskUsage.ImagesSize + diskUsage.ContainersSize + diskUsage.VolumesSize + diskUsage.BuildCacheSize
	if dockerBytes == 0 {
		dockerBytes = diskUsage.LayersSize
	}
	dockerTotalMB := dockerBytes / (1024 * 1024)
	dockerTotalGB := float64(dockerBytes) / (1024 * 1024 * 1024)
	dockerPctOfHost := 0.0
	if diskUsage.HostTotalBytes > 0 && dockerBytes > 0 {
		dockerPctOfHost = float64(dockerBytes) / float64(diskUsage.HostTotalBytes) * 100
	}
	reclaimBytes := diskUsage.ImagesReclaimable + diskUsage.ContainersReclaimable + diskUsage.VolumesReclaimable + diskUsage.BuildCacheReclaimable
	if reclaimBytes == 0 {
		reclaimBytes = diskUsage.ReclaimableSpace
	}

	diskLines := []string{
		m.styles.MutedText.Render("  host partition that holds Docker root · breakdown in Diagnostics → Storage"),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Host:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f GB used / %.1f GB total (%.0f%%) · free %.1f GB", hostUsedGB, hostTotalGB, hostUsedPct, hostFreeGB))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Docker:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB (%.2f GB) · %.0f%% of host disk", dockerTotalMB, dockerTotalGB, dockerPctOfHost))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Reclaimable:"), m.styles.FieldValue.Render(fmt.Sprintf("%s unused (see Diagnostics → Actions Hub)", formatBytes(reclaimBytes)))),
	}

	daemonLines := []string{
		m.styles.TableHeader.Render("DAEMON"),
		m.styles.MutedText.Render("  Docker engine settings (read-only)"),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Storage driver:"), m.styles.FieldValue.Render(m.systemStats.StorageDriver)),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Data root:"), m.styles.FieldValue.Render(m.systemStats.DockerRootDir)),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Cgroup:"), m.styles.FieldValue.Render(m.systemStats.CgroupVersion)),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Arch:"), m.styles.FieldValue.Render(m.systemStats.Architecture)),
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

	// The System section is the host overview: current load, disk usage and
	// daemon info. The analysis surfaces (alerts, resource history, storage
	// analyzer, actions hub) live in the Diagnostics workspace tabs.
	block("HOST LOAD", hostLoad)
	block("CONTAINER LOAD", containerLoad)
	// Reading order for the host overview: load, disk usage, daemon info.
	// The reclaimable-space bar lives on the Diagnostics Storage analyzer tab,
	// so it is not drawn twice.
	block("DISK USAGE", strings.Join(diskLines, "\n"))
	block("", strings.Join(daemonLines, "\n"))
	return lines
}

// headerRows returns the measured height of the header chrome. When long
// host/engine names wrap it on narrow terminals, every fixed "row 2" assumption
// in the mouse math used to shift by the overflow amount; deriving from the
// measurement keeps click targets pinned to what is actually drawn.
func (m *Model) headerRows() int {
	return lipgloss.Height(m.renderHeader())
}

// workspaceTopRow is the terminal row of the first workspace content line:
// after the header chrome and the workspace frame's top border. 2 when the
// header fits on one line (the historic workspaceFirstRow), more when it wraps.
func (m *Model) workspaceTopRow() int {
	return m.headerRows() + 1
}

// systemTitleHeight measures the sticky System title. The table-header style
// draws a rule underneath, so it is taller than one line; measuring it keeps the
// scroll budget and the click rows in step with the style.
func (m *Model) systemTitleHeight() int {
	return lipgloss.Height(m.styles.TableHeader.Render("SYSTEM"))
}

// systemFirstContentRow is the terminal row of the first scrollable System line.
func (m *Model) systemFirstContentRow() int {
	return m.workspaceTopRow() + m.systemTitleHeight()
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

// systemContextMenu returns the System section hints. renderWorkspace shows it
// and systemScrollRows measures it, so the scroll budget can never disagree
// with what is actually drawn.
func (m *Model) systemContextMenu() string {
	return styleActionBar(m.styles,
		"Actions:\n"+
			"  [c] Disk Cleanup   [p] Prune Docker   [b]/[B] Clean build cache\n"+
			"  Alerts, history, storage analyzer and the actions hub live in Diagnostics [8]",
	)
}

// renderSystemSection renders the visible slice of the System workspace with a
// scrollbar when the body does not fit.
func (m *Model) renderSystemSection() string {
	width := m.tableView.width
	if width <= 0 {
		width = 80
	}

	lines := m.systemBodyLines(width - 2)
	m.systemLineCount = len(lines)
	m.systemVisibleRows = m.systemScrollRows()
	m.clampSystemScroll()

	start := m.systemScroll
	end := start + m.systemVisibleRows
	if end > len(lines) {
		end = len(lines)
	}
	if start > end {
		start = end
	}

	title := fmt.Sprintf("SYSTEM HOST OVERVIEW  (lines %d-%d of %d)", start+1, end, len(lines))
	if end < len(lines) {
		title += "  [more below]"
	}
	if start > 0 {
		title += "  [more above]"
	}
	titleLine := m.styles.TableHeader.Render(title)
	body := ""
	if start < end {
		body = strings.Join(lines[start:end], "\n")
	}
	content := titleLine + "\n" + body
	styles := DefaultScrollbarStyles(m.styles)
	bar := ListScrollbarView(styles, m.systemLineCount, m.systemVisibleRows, m.systemScroll)
	if bar == "" {
		return content
	}
	// Title row gets a track cell so the thumb aligns with body lines.
	return JoinWithScrollbar(content, styles.Track.Render("│")+"\n"+bar, " ")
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
	// Compact, high-contrast chip so sort state is glanceable without clutter.
	return m.styles.KeyChip.Render(fmt.Sprintf("Sort:%s %s", colName, dir))
}

// footerCacheKey captures every input renderFooter depends on.
type footerCacheKey struct {
	status      string
	statusLevel domain.ToastLevel
	opLabel     string
	spinnerView string
	opRunning   bool
	opTotal     int
	opDone      int
	width       int
	alertsGen   int
	filter      string
	contextKeys string
}

// detailCacheKey captures every input containerDetailBlock depends on.
type detailCacheKey struct {
	selectedIdx      int
	containerID      string
	containerName    string
	containerState   string
	containerStatus  string
	containerImage   string
	containerCreated string
	containerPorts   string
	cpuPercent       float64
	memUsage         uint64
	memLimit         uint64
	netRx            uint64
	netTx            uint64
	blockRead        uint64
	blockWrite       uint64
	historyLen       int
	historyGen       uint64 // generation counter from containerHistory
	width            int
}

// sparklineCacheKey captures every input renderContainerResourceHistory depends on.
type sparklineCacheKey struct {
	historyLen  int
	historyGen  uint64
	lastCPU     float64
	lastMem     float64
	lastNetRate float64
	width       int
}

// sidebarCacheKey captures every input renderSidebar depends on.
type sidebarCacheKey struct {
	currentSection   domain.Section
	currentFocus     domain.FocusArea
	containerCount   int
	imageCount       int
	volumeCount      int
	networkCount     int
	composeCount     int
	diagnosticsCount int
	eventsCount      int
	sidebarWidth     int
	mainHeight       int
}

// headerCacheKey captures every input renderHeader depends on.
type headerCacheKey struct {
	termWidth  int
	connected  bool
	hostName   string
	engineVer  string
	activeName string
	appVersion string
}

func (m *Model) renderFooter() string {
	key := footerCacheKey{
		status:      m.statusNotification,
		statusLevel: m.statusLevel,
		opRunning:   m.opRunning,
		opLabel:     m.opLabel,
		opTotal:     m.opTotal,
		opDone:      m.opDone,
		width:       m.termWidth,
		filter:      m.listFilterLabel(),
		contextKeys: m.primaryFooterKeys(),
	}
	key.alertsGen = m.alertsGen
	if m.opRunning {
		key.spinnerView = m.opSpinner.View()
	}
	if key == m.footerCacheK && m.footerCache != "" {
		return m.footerCache
	}
	out := m.buildFooter(key)
	m.footerCacheK, m.footerCache = key, out
	return out
}

// singleLineStatus collapses a status message onto one line: newlines,
// carriage returns and tabs become spaces and runs of blanks are squeezed.
func singleLineStatus(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	if strings.Contains(s, "  ") {
		s = strings.Join(strings.Fields(s), " ")
	}
	return strings.TrimSpace(s)
}

func (m *Model) buildFooter(key footerCacheKey) string {
	if key.opRunning {
		spin := m.styles.Progress.Render(key.spinnerView)
		var indicator string
		if key.opTotal > 1 {
			// Determinate bar + spinner so the footer keeps animating between steps.
			indicator = m.renderStepBar() + "  " + spin
		} else {
			indicator = spin
		}
		label := m.styles.AccentText.Render(key.opLabel)
		line := fmt.Sprintf("  %s  %s", indicator, label)
		if key.opTotal > 1 {
			step := key.opDone + 1
			if step > key.opTotal {
				step = key.opTotal
			}
			line += m.styles.MutedText.Render(fmt.Sprintf("  ·  step %d/%d", step, key.opTotal))
		}
		return m.styles.Footer.Width(key.width).Render(line)
	}

	status := key.status
	if status == "" {
		status = "Ready"
	}
	// Use only the first line of the status (summary) to avoid raw CLI tables
	// in the footer. Multi-line messages from ActionResultMsg embed full output
	// after a newline; we only want the summary line here.
	if idx := strings.Index(status, "\n"); idx >= 0 {
		status = status[:idx]
	}
	// Global chrome + dynamic primary keys for the current section/tab.
	shortcuts := "[1-8] Section  [?] Help  [Ctrl+K] Palette  [q] Quit"
	if key.contextKeys != "" {
		shortcuts = key.contextKeys + "  ·  " + shortcuts
	}
	filterChip := ""
	if key.filter != "" {
		filterChip = "  " + m.styles.KeyChip.Render("Filter:/"+key.filter)
	}
	sortInd := m.sortIndicator()
	if sortInd != "" {
		sortInd = "  " + sortInd
	}
	styledKeys := styleKeyHints(m.styles, shortcuts)
	prefixW := lipgloss.Width(styledKeys) + lipgloss.Width(sortInd) + lipgloss.Width(filterChip) + lipgloss.Width("  ·  Status: ")
	budget := key.width - 4 - prefixW
	if budget < 35 {
		budget = 35
	}
	status = truncateString(singleLineStatus(status), budget)
	// Color the status by its notification level so failures are visible at a
	// glance instead of reading as neutral "Ready" text. Direct writes to
	// statusNotification keep the info default (back-compat with the many
	// informational statuses set outside notify()).
	statusPrefix := m.styles.MutedText.Render("  ·  Status: ")
	var statusStyled string
	switch m.statusLevel {
	case domain.ToastError:
		statusStyled = m.styles.MutedText.Render("  ·  Status: ") + m.styles.StatusStopped.Render("⚠ "+status)
	case domain.ToastWarn:
		statusStyled = statusPrefix + m.styles.StatusWarning.Render(status)
	case domain.ToastSuccess:
		statusStyled = statusPrefix + m.styles.StatusRunning.Render(status)
	default:
		statusStyled = statusPrefix + m.styles.FieldValue.Render(status)
	}

	content := styledKeys + sortInd + filterChip + statusStyled
	// Use PlaceHorizontal to prevent wrapping; Footer has Padding(0,1) so inner width = key.width - 2
	footer := m.styles.Footer.Render(lipgloss.PlaceHorizontal(key.width-2, lipgloss.Left, content))
	if banner := m.alertBanner(); banner != "" {
		return banner + "\n" + footer
	}
	return footer
}

// markDirty invalidates the full-frame cache so the next View() recomposes.
// Call this whenever model state changes that affects rendering.
func (m *Model) markDirty() {
	m.frameCacheValid = false
}

func (m *Model) buildEventsOptions() docker.EventsOptions {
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
	return docker.EventsOptions{Filters: args}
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
		m.styles.TableHeader.Render(fmt.Sprintf("RESOURCE HISTORY  ·  %d/%d samples",
			len(samples), m.resourceHistory.Cap())),
		m.styles.MutedText.Render("  sparkline = recent trend · number = now · right = avg over window"),
		row("Host CPU", cpuSeries(samples), last.CPU, func(a domain.ResourceAverages) string { return formatAvgPct(a, a.CPU) }),
		row("Host MEM", memSeries(samples), last.Mem, func(a domain.ResourceAverages) string { return formatAvgPct(a, a.Mem) }),
		fmt.Sprintf("  %s %s %s   %s",
			m.styles.FieldKey.Render("Host NET"),
			m.sparkline(netSeries, sw),
			m.styles.FieldValue.Render(fmt.Sprintf("%9s", domain.FormatRate(lastRate))),
			m.styles.MutedText.Render(aggregateLine(samples, now, formatAvgRate))),
		m.styles.MutedText.Render("  containers (all running, combined)"),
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
		styledBar(m.styles, reclaimable, dockerTotal, barWidth),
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
	// Alert only when unused build cache is large enough that [b] would free space.
	if du.BuildCacheReclaimable > th.BuildCacheBytes {
		add(domain.RiskModerate, fmt.Sprintf("Build cache reclaimable %s — [b] cleans it", formatBytes(du.BuildCacheReclaimable)))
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
		m.notify(domain.ToastInfo, s.Status)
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
	m.notify(domain.ToastInfo, s.Status)
}

func (m *Model) applyFileDiff(msg docker.FileDiffMsg) {
	m.diffData.Loading = false
	if msg.Err != nil {
		m.diffData.Err = msg.Err.Error()
		m.notify(domain.ToastError, "Diff failed: "+msg.Err.Error())
		return
	}
	m.diffData.Err = ""
	m.diffData.Result = docker.ComputeLineDiff(docker.SplitDiffLines(msg.Local), docker.SplitDiffLines(msg.Container))
	m.diffData.Offset = 0
	m.notify(domain.ToastInfo, "Diff "+filepath.Base(msg.LocalPath)+": "+m.diffData.Result.Summary())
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
			for _, r := range msg.Runes {
				if r >= 32 && r != 127 {
					s.Input += string(r)
				}
			}
			if len(msg.Runes) == 0 && key == " " {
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

func (m *Model) handleContainerToolKeys(key string) (tea.Cmd, bool) {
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

// openSaveDockerfileComposePrompt opens the save dialog for Dockerfile or Compose file.
func (m *Model) openSaveDockerfileComposePrompt() tea.Cmd {
	if strings.TrimSpace(m.inspectContent) == "" {
		return m.setStatus("No content to save")
	}

	// Determine default filename based on content type
	defaultName := "dockerfile"
	if strings.Contains(strings.ToLower(m.inspectTitle), "compose") {
		defaultName = "docker-compose.yml"
	} else if strings.Contains(strings.ToLower(m.inspectTitle), "dockerfile") {
		defaultName = "Dockerfile"
	}

	// Try to extract a meaningful name from the context
	if m.currentSection == domain.SectionContainers && len(m.containers) > m.selectedIdx {
		c := m.containers[m.selectedIdx]
		defaultName = sanitizeFilename(c.Name) + ".Dockerfile"
	} else if m.currentSection == domain.SectionImages && len(m.images) > m.selectedIdx {
		img := m.images[m.selectedIdx]
		defaultName = sanitizeFilename(img.Tag) + ".Dockerfile"
	} else if m.currentSection == domain.SectionCompose && len(m.compose) > m.selectedIdx {
		st := m.compose[m.selectedIdx]
		defaultName = sanitizeFilename(st.Name) + ".docker-compose.yml"
	}

	m.saveLogForm = domain.SaveLogForm{
		Directory: userHomeDir(),
		FileName:  defaultName,
		Kind:      saveKindReport, // reuse the same form, but we'll handle it differently
	}
	m.formActiveField = 0
	m.modalInputs = nil
	m.lastModalInit = domain.ModalNone
	m.activeModal = domain.ModalSaveLog
	// Store the content type for the save handler
	m.pendingViewOp = "save_" + defaultName
	return nil
}

func (m *Model) orphanVolumeDataAction(key string) tea.Cmd {
	if m.orphanSel < 0 || m.orphanSel >= len(m.orphanVolumes) {
		return m.setStatus("No orphan volume highlighted")
	}
	vol := m.orphanVolumes[m.orphanSel]
	switch key {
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
		return nil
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

	// Build cache key from all inputs that affect the rendered output.
	var historyGen uint64
	if len(samples) > 0 {
		lastSample := samples[len(samples)-1]
		historyGen = uint64(lastSample.Time.Unix()) ^ uint64(lastSample.NetRx) ^ uint64(lastSample.NetTx)
	}

	key := sparklineCacheKey{
		historyLen:  len(samples),
		historyGen:  historyGen,
		lastCPU:     last.CPU,
		lastMem:     last.Mem,
		lastNetRate: lastRate,
		width:       width,
	}

	if key == m.sparklineCacheK && m.sparklineCache != "" {
		return m.sparklineCache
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

	out := strings.Join([]string{
		m.styles.TableHeader.Render(head),
		row("CPU", m.sparkline(cpuSeries(samples), sw), fmt.Sprintf("%6.1f%%", last.CPU),
			aggregateLine(samples, now, func(a domain.ResourceAverages) string { return formatAvgPct(a, a.CPU) })),
		row("MEM", m.sparkline(memSeries(samples), sw), fmt.Sprintf("%6.1f%%", last.Mem),
			aggregateLine(samples, now, func(a domain.ResourceAverages) string { return formatAvgPct(a, a.Mem) })),
		row("NET", m.sparkline(netSeries, sw), fmt.Sprintf("%9s", domain.FormatRate(lastRate)),
			aggregateLine(samples, now, formatAvgRate)),
	}, "\n")

	m.sparklineCacheK, m.sparklineCache = key, out
	return out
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

// diagnosticActionPreset maps an action to the cleanup-form preset, or "" when
// the action has no optional-filter modal.
func diagnosticActionPreset(kind domain.ActionType) string {
	switch kind {
	case domain.ActionPruneSystem:
		return "system"
	case domain.ActionPruneBuildxSourceCache:
		return "buildx"
	case domain.ActionPruneBuildxAll:
		return "buildx-all"
	case domain.ActionRemoveStopped:
		return "containers"
	case domain.ActionPruneOrphanVolumes:
		return "volumes"
	case domain.ActionPruneNetworks:
		return "networks"
	case domain.ActionOpenCleanupForm:
		return "default"
	default:
		return ""
	}
}

// runDiagnosticAction runs with defaults (no optional filters) after confirm.
func (m *Model) runDiagnosticAction(a domain.DiagnosticAction) tea.Cmd {
	return m.runDiagnosticActionMode(a, false)
}

// runDiagnosticActionOptions opens the cleanup form (Alt+key).
func (m *Model) runDiagnosticActionOptions(a domain.DiagnosticAction) tea.Cmd {
	return m.runDiagnosticActionMode(a, true)
}

func (m *Model) runDiagnosticActionMode(a domain.DiagnosticAction, withOptions bool) tea.Cmd {
	if !engineSupportsAction(a.Kind, docker.Caps()) {
		m.statusNotification = docker.UnsupportedMsg(a.Label)
		return nil
	}
	if a.Navigate != nil {
		m.currentSection = *a.Navigate
		m.selectedIdx = 0
		m.currentFocus = domain.FocusWorkspace
		m.clearFileSelections()
		return m.refreshCurrentSectionCmd()
	}
	if a.Kind == domain.ActionGenerateReport {
		return tea.Batch(m.startOp("Generating diagnostic report"), m.generateDiagnosticReportCmd())
	}
	// Disk Cleanup always opens the full form.
	if a.Kind == domain.ActionOpenCleanupForm {
		m.openCleanupFormPreset("default")
		return nil
	}
	// Modifier: optional filters / scopes modal.
	if withOptions {
		if preset := diagnosticActionPreset(a.Kind); preset != "" {
			m.openCleanupFormPreset(preset)
			return nil
		}
	}
	// Default: confirm, then execute without filters.
	frees, keeps := diagnosticActionCopy(a.Kind, m.diskUsage)
	m.openConfirm(domain.ConfirmModalData{
		Title:        a.Label,
		Message:      a.Desc,
		Action:       a.Kind,
		TargetID:     a.Key,
		TargetName:   a.Label,
		IsDangerous:  a.Risk == domain.RiskAggressive,
		Risk:         a.Risk,
		ShowRisk:     true,
		WhatFrees:    frees,
		WhatKeeps:    keeps,
		ActiveButton: 0,
	})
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
		m.notify(domain.ToastInfo, "No orphan volumes — every volume is mounted by a container")
	}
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

// ---- helpers ----
