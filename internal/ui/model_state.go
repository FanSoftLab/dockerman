// model_state.go

package ui

import (
	"sync"
	"time"

	"dockerman/internal/docker"
	"dockerman/internal/domain"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
)

// NavigationState tracks where the UI cursor is and the last pointer gesture
// used to disambiguate clicks/double-clicks.
type NavigationState struct {
	currentSection      domain.Section
	currentFocus        domain.FocusArea
	currentTab          domain.ContainerTab
	selectedIdx         int
	selectedProcIdx     int
	selectedContainerID string
	lastClickTime       time.Time
	lastClickX          int
	lastClickY          int
	lastClickPane       domain.FocusArea

	// listEverLoaded/listErrs record, per section, whether the first list
	// fetch completed and what the last load error was, so empty tables can
	// tell "loading" from "genuinely empty" from "daemon unreachable" instead
	// of showing a static "No X found." in all three.
	listEverLoaded map[domain.Section]bool
	listErr        map[domain.Section]string
}

// ContainerState holds the container list and the detail/process/stats of the
// currently focused container, plus the per-container history ring.
type ContainerState struct {
	containers           []domain.ContainerItem
	containerIndex       map[string]int
	containerDetail      domain.ContainerDetail
	containerDetailID    string
	activeStats          domain.ContainerRealtimeStats
	activeProcesses      []domain.ProcessItem
	containerHistory     domain.ResourceRing
	containerHistoryID   string
	allContainerCPU      float64
	allContainerMemUsage uint64
	allContainerMemLimit uint64
	allContainerRunning  int
	inspectViewport      viewport.Model
	inspectTitle         string
	inspectContent       string

	// In-section fuzzy quick-find filter (toggled with '/').
	listFilterQuery  string
	listFilterActive bool
}

// ImageState caches image-related lookups and search results, plus the tab the
// user is currently viewing for the selected image.
type ImageState struct {
	images               []domain.ImageItem
	imageHistoryCache    map[string][]domain.ImageHistoryEntry
	imageLayersCache     map[string][]domain.ImageLayer
	containersUsingCache map[string][]domain.ContainerItem
	imageDetailCache     map[string]domain.ImageDetail
	imageSearchResults   []domain.ImageSearchResult
	imageSearchSel       int
	imageTab             domain.ImageTab
	imageDetail          domain.ImageDetail
	imageHistory         []domain.ImageHistoryEntry
	imageContainers      []domain.ContainerItem
	selectedImageID      string

	// In-section fuzzy quick-find filter (toggled with '/').
	listFilterQuery  string
	listFilterActive bool
}

// VolumeState holds the volume list and the orphan/inspect browser state, plus
// the active tab for the selected volume.
type VolumeState struct {
	volumes            []domain.VolumeItem
	orphanVolumes      []domain.VolumeItem
	orphanSelected     map[int]bool
	orphanSel          int
	volumeTab          domain.VolumeTab
	selectedVolumeName string
	volumeBrowsePath   string
	volumeBrowseName   string
	volumeBrowseFiles  []domain.FileItem
	volumeBrowseSel    int
	volumeBrowseHelper bool
	volumeBrowseSub    string
	volumeBrowseMount  string
	volumeBrowseNote   string
	volumeBrowseReturn bool

	// In-section fuzzy quick-find filter (toggled with '/').
	listFilterQuery  string
	listFilterActive bool
}

// NetworkState holds the network list.
type NetworkState struct {
	networks []domain.NetworkItem

	// Stable identity so a background re-sort/refresh does not move the cursor
	// onto a different network (mirrors selectedImageID / selectedVolumeName).
	selectedNetworkID string

	// In-section fuzzy quick-find filter (toggled with '/').
	listFilterQuery  string
	listFilterActive bool
}

// ComposeState holds the compose stacks and the expanded service view, plus
// the active tab and the loaded Configuration/Logs payloads for the selected
// stack.
type ComposeState struct {
	compose                []domain.ComposeStackItem
	composeServiceView     *domain.ComposeStackItem
	composeServiceSel      int
	composeTab             domain.ComposeTab
	composeConfig          string
	composeLogs            string
	composeConfigLoaded    bool
	composeLogsLoaded      bool
	selectedComposeName    string
	composeInspectViewport viewport.Model
	composeContainerStats  map[string]domain.ContainerRealtimeStats // containerID -> stats

	// Compose logs state (mirrors LogState for container logs)
	composeLogLines         []string
	composeLogView          []string
	composeLogViewDim       []bool
	composeLogFollow        bool
	composeLogInitialLoad   bool
	composeLogStreamCh      <-chan docker.LogChunkMsg
	composeLogStreamProject string
	composeLogGen           int
	composeLogStopCh        chan struct{}
	composeLogMu            sync.Mutex
	composeLogGotoMode      bool
	composeLogGotoInput     string
	composeLogSearchMode    bool
	composeLogSearchInput   string
	composeLogSearchQuery   string
	composeLogSearchMatches []int
	composeLogSearchIdx     int
	composeLogCursorLine    int
	composeLogFilter        domain.LogFilterState

	// composeLogViewGen bumps when the compose log projection is rebuilt;
	// composeLogPlainRows caches the wrapped plain rows per logical line so
	// scrolling re-styles only the cursor line. composeLogsContent/Width
	// guard the viewport re-wrap (SetContent) so it only runs when the buffer
	// or the pane width actually changed.
	composeLogViewGen   int
	composeLogPlainRows [][]string
	composeLogPlainK    struct {
		gen int
		vw  int
	}
	composeLogsContent string
	composeLogsWidth   int

	// Selection indices for tab tables
	composeContainerSelIdx int // for Containers tab
	composeImageSelIdx     int // for Images tab
	composeVolumeSelIdx    int // for Volumes tab
	composeConfigSel       int // for Configuration tab file list

	// composeSubListFocus is true when keyboard navigates the lower
	// (Services/Containers/Images/Volumes) list; false for the upper stack table.
	// Mouse clicks set this based on which list was clicked.
	composeSubListFocus bool

	// In-section fuzzy quick-find filter (toggled with '/').
	listFilterQuery  string
	listFilterActive bool
}

// LogState holds the active container log stream/projection and its search,
// goto and follow controls.
type LogState struct {
	activeLogs         string
	logLines           []string
	logFollow          bool
	logInitialLoad     bool
	logRenderScheduled bool
	logStreamCh        <-chan docker.LogChunkMsg
	logStreamContainer string
	logGen             int
	logStopCh          chan struct{}
	logMu              sync.Mutex
	logGotoMode        bool
	logGotoInput       string
	logSearchMode      bool
	logSearchInput     string
	logSearchQuery     string
	logSearchMatches   []int
	logSearchIdx       int
	logCursorLine      int
	logsViewport       viewport.Model
	logFilter          domain.LogFilterState
	logView            []string
	logViewDim         []bool
	logAllMode         bool
	logFilterForm      domain.LogFilterForm

	// logViewGen bumps whenever the styled projection (logView/logViewDim)
	// or the search-match set is rebuilt, so the rendered-log cache can key
	// on it. logRenderCache memoizes the styled view so View() stops
	// re-styling the whole buffer (up to logBufferCap lines) on every frame.
	logViewGen      int
	logRenderCache  string
	logRenderCacheK logRenderKey
	logSetWidth     int

	// logRowsCache memoizes the styled rendering of each logical log line
	// (gutter + plain text), WITHOUT the moving cursor highlight. Scrolling a
	// long buffer re-styles only the single cursor row and reuses the rest, so
	// a 5000-line log does not re-run lipgloss per line on every arrow press.
	logRowsCache  []string
	logRowsCacheK int // logViewGen the cache was built for

	// logRowCache memoizes the cumulative wrapped-row table used by
	// gotoLogLine/nextLogSearch jumps (see logRowOffsets).
	logRowCache  []int
	logRowCacheK struct {
		gen int
		vw  int
	}

	// logTruncatedLines counts log lines dropped from the head of the capped
	// buffer, so the log status can show "head 5000/N".
	logTruncatedLines int64
}

// FileMgrState holds the two-pane file manager state.

// FileMgrState holds the two-pane file manager state.
type FileMgrState struct {
	localFiles         []domain.FileItem
	containerFiles     []domain.FileItem
	containerFileCache map[string][]domain.FileItem
	localPath          string
	containerPath      string
	selectedLocalIdx   int
	selectedContIdx    int
	localSelection     map[int]bool
	containerSelection map[int]bool
	localSelAnchor     int
	containerSelAnchor int
	pendingDeletes     []string
	pendingDeleteCont  bool
	// Pending copy operations (for batch overwrite confirmation)
	pendingCopies       []pendingCopyItem
	pendingCopyCont     bool // true = container→local, false = local→container
	pendingCopyApplyAll bool // apply overwrite decision to all conflicts
}

// pendingCopyItem represents a single file/directory to copy with its source/destination paths.
type pendingCopyItem struct {
	srcPath     string
	dstPath     string
	fileName    string
	hasConflict bool
	isDir       bool
}

// ModalState holds the active modal and every form/editor it can host, plus
// the in-flight file operation progress.
type ModalState struct {
	activeModal          domain.ModalType
	confirmData          domain.ConfirmModalData
	modalInputs          []textinput.Model
	modalTextArea        textarea.Model
	lastModalInit        domain.ModalType
	modalContainerSelect int
	formActiveField      int
	opRunning            bool
	opLabel              string
	opTotal              int
	opDone               int
	opSpinner            spinner.Model
	// actionBarExpanded shows the full action bar instead of the compact
	// primary-keys row. Toggled with '.' while the workspace has focus.
	actionBarExpanded bool
	// contextMenuCache memoizes the styled + width-padded action-hints bar
	// (see workspaceContextMenuView).
	contextMenuCache  string
	contextMenuCacheK contextMenuCacheKey
	// Pending view operation type for Dockerfile/Compose file
	pendingViewOp    string // "dockerfile" or "compose"
	runForm          domain.RunContainerForm
	createNetForm    domain.CreateNetworkForm
	createVolForm    domain.CreateVolumeForm
	limitsForm       domain.LimitsForm
	saveLogForm      domain.SaveLogForm
	pullImageForm    domain.PullImageForm
	scaleComposeForm domain.ScaleComposeForm
	editFileForm     domain.EditFileForm
	viewFileModal    domain.ViewFileModal
	moveFileForm     domain.MoveFileForm
	editEnvForm      domain.EditEnvForm
	cleanupForm      domain.CleanupForm
	renameForm       domain.RenameContainerForm
	commitForm       domain.CommitContainerForm
	imageTagForm     domain.ImageTagForm
	imagePushForm    domain.ImagePushForm
	imageSearchForm  domain.ImageSearchForm
	eventsFilterForm domain.EventsFilterForm
	diffData         docker.FileDiffData
	diffContent      string
}

// SystemState holds host/Docker aggregates, alerts, cleanup policies, system
// section scroll state and the shared diagnostic report.
type SystemState struct {
	systemStats        domain.SystemStats
	counts             domain.SidebarCounts
	diskUsage          domain.DiskUsageInfo
	statusNotification string
	statusLevel        domain.ToastLevel
	// bellPending rings the terminal bell once in the next rendered frame
	// after an error notification (bubbletea v1 has no tea.Bell command).
	bellPending bool
	// keybinds holds the user-remapped global bindings (prefs.json
	// "keybinds"); keyAliases is the derived physical→canonical table used by
	// the key dispatch (see keybinds.go).
	keybinds            domain.Keybinds
	keyAliases          map[string]string
	thresholds          domain.ThresholdsConfig
	cleanupPolicies     []domain.CleanupPolicy
	dockerfilePath      string
	alertFields         [4]string
	contexts            []docker.ContextInfo
	contextSel          int
	activeAlerts        []domain.ResourceAlert
	lastAlertEval       time.Time
	cleanupPolicySel    int
	resourceHistory     domain.ResourceRing
	diagnosticReport    domain.DiagnosticReport
	workspaceChromeRows int
	workspaceViewport   viewport.Model
	systemScroll        int
	systemLineCount     int
	systemVisibleRows   int

	// Diagnostics body window (Alerts / History / Storage / Hub). Same pattern
	// as systemScroll so tall panels get a real scrollbar instead of clipping.
	diagnosticScroll      int
	diagnosticLineCount   int
	diagnosticVisibleRows int
	// diagnosticBodyTop is the terminal row of the first visible body line
	// (below the sticky tab bar). Used to map clicks → absolute body lines.
	diagnosticBodyTop int
}

// EventsState holds the live Docker events stream and its filter controls.
type EventsState struct {
	events           []domain.DockerEvent
	eventStreamCh    <-chan domain.DockerEvent
	eventStreamGen   int
	eventStopCh      chan struct{}
	eventPaused      bool
	eventFilterOpts  docker.EventsFilterOpts
	eventFilterField int
}

// DiagnosticsState holds the container diagnostics action list plus the
// active analysis tab of the Diagnostics workspace.
type DiagnosticsState struct {
	diagnosticActions    []domain.DiagnosticAction
	diagnosticSel        int
	diagnosticActionRows map[int]int
	diagnosticTab        domain.DiagnosticTab
}

// NetConnState holds the container diagnostics network-connection panel state,
// plus the network connectivity probe results.
type NetConnState struct {
	netConnScroll          int
	netConnSel             int
	netConnRows            int
	netConnFilter          string
	netConnFilterMode      bool
	netConnFilterInput     string
	netConnStateIdx        int
	netConnSearch          string
	netConnSearchMode      bool
	netConnSearchInput     string
	netConnMatches         []int
	netConnMatchIdx        int
	netConnDataTop         int
	netConnPanelHeaderRows int
	connectivityResults    []domain.NetworkConnectivityResult
	connectivityNetwork    string
	connectivitySource     string
}

// EnvState holds the environment manager state and its reveal toggle.
type EnvState struct {
	envManager EnvManagerState
	envReveal  bool
}

// PrefsState holds the persisted user preferences.
type PrefsState struct {
	sortPrefs domain.SortPrefs
	// splitDetail enables the opt-in master-detail panes (default off so the
	// original full-width layout and its mouse math stay the default).
	splitDetail bool
}
