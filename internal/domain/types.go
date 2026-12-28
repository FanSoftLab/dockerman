// Package domain holds dockerman's pure data types and pure functions:
// resource samples, alert thresholds, cleanup policies, sort preferences and
// the Section/Tab enums that drive the UI. The package imports nothing but
// the standard library, so both internal/docker and internal/ui can depend
// on it without cycles.

package domain

import (
	"time"
)

// AppVersion is the user-facing application version shown in the UI header.
// Overridden at link time via:
//
//	-ldflags "-X dockerman/internal/domain.AppVersion=<ver>"
//
// Default "dev" is used for local `go run` / untagged builds.
var AppVersion = "dev"

// ToastLevel classifies a transient toast so the UI can color it consistently
// and the caller can pick the right severity without passing raw colors.
type ToastLevel int

const (
	ToastInfo ToastLevel = iota
	ToastWarn
	ToastError
	ToastSuccess
)

// String returns the human-readable label for a toast level, used in tests
// and any textual rendering.
func (l ToastLevel) String() string {
	switch l {
	case ToastInfo:
		return "INFO"
	case ToastWarn:
		return "WARN"
	case ToastError:
		return "ERROR"
	case ToastSuccess:
		return "SUCCESS"
	default:
		return "INFO"
	}
}

type Section int

const (
	SectionContainers Section = iota
	SectionImages
	SectionVolumes
	SectionNetworks
	SectionCompose
	SectionSystem
	SectionDiagnostics
	SectionEvents
)

func (s Section) String() string {
	switch s {
	case SectionContainers:
		return "Containers"
	case SectionImages:
		return "Images"
	case SectionNetworks:
		return "Networks"
	case SectionVolumes:
		return "Volumes"
	case SectionCompose:
		return "Compose Stacks"
	case SectionSystem:
		return "System Overview"
	case SectionDiagnostics:
		return "Diagnostics"
	case SectionEvents:
		return "Events"
	default:
		return "Unknown"
	}
}

// sectionNavOrder is the single source of truth for the sidebar order and the
// 1..8 numeric shortcuts. Resources (containers/images/volumes/networks/
// compose) come first, then observation/operations (system/diagnostics/events).
func SectionNavOrder() []struct {
	Sec   Section
	Label string
} {
	return []struct {
		Sec   Section
		Label string
	}{
		{SectionContainers, "Containers"},
		{SectionImages, "Images"},
		{SectionVolumes, "Volumes"},
		{SectionNetworks, "Networks"},
		{SectionCompose, "Compose"},
		{SectionEvents, "Events"},
		{SectionSystem, "System"},
		{SectionDiagnostics, "Diagnostics"},
	}
}

type FocusArea int

const (
	FocusSidebar FocusArea = iota
	FocusWorkspace
	FocusFilePaneLocal
	FocusFilePaneContainer
)

type ContainerTab int

const (
	TabDetails ContainerTab = iota
	TabLogs
	TabTop
	TabEnv
	TabFiles
	TabDiagnostics
)

func (t ContainerTab) String() string {
	switch t {
	case TabDetails:
		return "Details"
	case TabLogs:
		return "Logs"
	case TabTop:
		return "Top"
	case TabFiles:
		return "Files"
	case TabEnv:
		return "Env"
	case TabDiagnostics:
		return "Diagnostics"
	default:
		return ""
	}
}

// containerTabs is the ordered tab list of the Containers workspace. The tab
// bar, the mouse hit test and the [ / ] tab cycle all iterate this single
// source of truth so they can never drift apart.
func ContainerTabs() []ContainerTab {
	return []ContainerTab{TabDetails, TabLogs, TabTop, TabEnv, TabFiles, TabDiagnostics}
}

// ImageTab enumerates the tabs of the Images workspace. The order mirrors the
// Containers workspace: identity first, then provenance (History), then what
// depends on it (Containers).
type ImageTab int

const (
	ImageTabDetails ImageTab = iota
	ImageTabHistory
	ImageTabContainers
)

func (t ImageTab) String() string {
	switch t {
	case ImageTabDetails:
		return "Details"
	case ImageTabHistory:
		return "History"
	case ImageTabContainers:
		return "Containers"
	default:
		return ""
	}
}

// ImageTabs returns the ordered tabs for the Images workspace.
func ImageTabs() []ImageTab {
	return []ImageTab{ImageTabDetails, ImageTabHistory, ImageTabContainers}
}

// VolumeTab enumerates the tabs of the Volumes workspace.
type VolumeTab int

const (
	VolumeTabDetails VolumeTab = iota
	VolumeTabFiles
)

func (t VolumeTab) String() string {
	switch t {
	case VolumeTabDetails:
		return "Details"
	case VolumeTabFiles:
		return "Files"
	default:
		return ""
	}
}

// VolumeTabs returns the ordered tabs for the Volumes workspace.
func VolumeTabs() []VolumeTab {
	return []VolumeTab{VolumeTabDetails, VolumeTabFiles}
}

// DiagnosticTab enumerates the tabs of the Diagnostics workspace: the four
// analysis surfaces (alerts, history, storage analyzer) plus the actions hub.
type DiagnosticTab int

const (
	DiagTabAlerts DiagnosticTab = iota
	DiagTabHistory
	DiagTabStorage
	DiagTabHub
)

func (t DiagnosticTab) String() string {
	switch t {
	case DiagTabAlerts:
		return "Alerts"
	case DiagTabHistory:
		return "History"
	case DiagTabStorage:
		return "Storage analyzer"
	case DiagTabHub:
		return "Actions hub"
	default:
		return ""
	}
}

// DiagnosticTabs returns the ordered tabs for the Diagnostics workspace.
func DiagnosticTabs() []DiagnosticTab {
	return []DiagnosticTab{DiagTabAlerts, DiagTabHistory, DiagTabStorage, DiagTabHub}
}

// ComposeTab enumerates the tabs of the Compose workspace, matching the
// Containers model: overview first, then declarative config, then runtime
// streams and entity breakdowns.
type ComposeTab int

const (
	ComposeTabDetails ComposeTab = iota
	ComposeTabConfig
	ComposeTabLogs
	ComposeTabServices
	ComposeTabContainers
	ComposeTabImages
	ComposeTabVolumes
)

func (t ComposeTab) String() string {
	switch t {
	case ComposeTabDetails:
		return "Details"
	case ComposeTabConfig:
		return "Configuration"
	case ComposeTabLogs:
		return "Logs"
	case ComposeTabServices:
		return "Services"
	case ComposeTabContainers:
		return "Containers"
	case ComposeTabImages:
		return "Images"
	case ComposeTabVolumes:
		return "Volumes"
	default:
		return ""
	}
}

// ComposeTabs returns the ordered tabs for the Compose workspace.
func ComposeTabs() []ComposeTab {
	return []ComposeTab{ComposeTabDetails, ComposeTabConfig, ComposeTabLogs, ComposeTabServices, ComposeTabContainers, ComposeTabImages, ComposeTabVolumes}
}

type ModalType int

const (
	ModalNone ModalType = iota
	ModalConfirm
	ModalRunContainer
	ModalCreateNetwork
	ModalCreateVolume
	ModalInspect
	ModalLimits
	ModalSaveLog
	ModalPullImage
	ModalScaleCompose
	ModalEditFile
	ModalViewFile
	ModalMoveFile
	ModalEditEnv
	ModalSelectContainer
	ModalCleanup

	ModalActions
	ModalImageTag
	ModalImagePush
	ModalImageSearch
	ModalRenameContainer
	ModalCommitContainer
	ModalConnectivity
	ModalOrphanVolumes
	ModalEnvManager
	ModalDiff
	ModalDiagnosticReport
	ModalEventsFilter
	ModalLogFilter
	ModalComposeService
	ModalVolumeBrowse

	ModalDockerfile
	ModalAlerts
	ModalCleanupPolicy
	ModalContexts
	ModalTasks
	ModalHelp
)

type ActionType int

const (
	ActionRemoveContainer ActionType = iota
	ActionRemoveImage
	ActionRemoveVolume
	ActionPruneSystem
	ActionKillProcess
	ActionDeleteSelection
	ActionOverwriteFile
	ActionOverwriteBatch
	ActionViewDockerfile
	ActionViewComposeFile
	ActionSaveDockerfile
	ActionSaveComposeFile
	ActionPruneBuildxSourceCache
	ActionPruneBuildxAll

	// Phase 1 actions
	ActionPauseContainer
	ActionUnpauseContainer
	ActionRenameContainer
	ActionCommitContainer
	ActionRecreateContainer
	ActionExportContainer
	ActionTagImage
	ActionPushImage
	ActionRemoveDangling
	ActionRemoveUnused
	ActionBrowseVolume
	ActionBackupVolume
	ActionRestoreVolume
	ActionConnectivityTest
	ActionGenerateReport
	ActionComposeRecreate
	ActionComposeBuild
	ActionComposePull
	ActionComposeWatch
	ActionComposeDown
	ActionUpdateImage

	// Diagnostics Actions Hub
	ActionOpenCleanupForm
	ActionUpdateAllImages
	ActionRestartAll
	ActionRemoveStopped
	ActionPruneNetworks
	ActionPruneOrphanVolumes

	// ActionComposeUpdate pulls newer images and rolls the stack forward
	// (`compose pull` + `compose up -d`), unlike ActionComposeRecreate which
	// tears the stack down first.
	ActionComposeUpdate
	// ActionRunCleanupPolicy executes a persisted cleanup policy (after the
	// dry-run estimate + explicit confirm).
	ActionRunCleanupPolicy

	// ActionManageRuntime batches the safe runtime-maintenance commands
	// (restart running, remove stopped, prune unused networks and orphan
	// volumes) behind a single risk-confirmed action from the System hub.
	ActionManageRuntime
	ActionRemoveNetwork
	ActionQuit
	ActionDiskCleanup
)

// RiskLevel categorizes how destructive/irreversible a cleanup action is so the
// UI can show the user a clear safety signal without Docker internals.
type RiskLevel int

const (
	RiskSafe RiskLevel = iota
	RiskModerate
	RiskAggressive
)

// Badge returns a short, plain-text risk label. Colour is applied by the
// caller through riskColor where colour is wanted, so the label itself stays
// ASCII and renders identically on every terminal.
func (r RiskLevel) Badge() string {
	switch r {
	case RiskSafe:
		return "[Safe]"
	case RiskModerate:
		return "[Moderate]"
	case RiskAggressive:
		return "[Aggressive]"
	default:
		return "[Unknown]"
	}
}

type ConfirmModalData struct {
	Title        string
	Message      string
	Action       ActionType
	TargetID     string
	TargetName   string
	IsDangerous  bool
	ActiveButton int

	// Risk communicates how safe the action is to the user. When set, it is
	// shown as a colored badge in the confirm modal.
	Risk RiskLevel
	// ShowRisk renders the risk badge in the confirm modal. It is separate from
	// Risk so that callers which leave Risk at its zero value (RiskSafe) opt in
	// explicitly rather than every legacy modal accidentally showing "Safe".
	ShowRisk bool
	// WhatFrees / WhatKeeps are short, user-facing one-liners describing what
	// gets removed and what is preserved (replacing raw Docker command text).
	WhatFrees string
	WhatKeeps string

	// ConfigPath is the compose file backing a stack action, so `docker compose`
	// can be pointed at a project that is not currently running.
	ConfigPath string

	// File overwrite confirmation fields
	SrcPath     string
	DstPath     string
	IsContainer bool
	ContainerID string
	IsMove      bool
	// ApplyToAll indicates the user chose "Apply to all" for batch operations
	ApplyToAll bool
}

type SystemStats struct {
	HostName    string
	EngineVer   string
	CPUUsagePct float64
	RAMUsagePct float64
	TotalMemory uint64
	Connected   bool

	// Phase 1 extended daemon fields
	StorageDriver string
	DockerRootDir string
	CgroupVersion string
	Architecture  string
}

type DiskUsageInfo struct {
	LayersSize       int64
	ImagesSize       int64
	ContainersSize   int64
	VolumesSize      int64
	ReclaimableSpace int64

	// Host disk usage
	HostTotalBytes int64
	HostUsedBytes  int64
	HostFreeBytes  int64

	// Phase 1 extended (per-category reclaimable + build cache)
	ImagesReclaimable     int64
	ContainersReclaimable int64
	VolumesReclaimable    int64
	BuildCacheSize        int64
	BuildCacheReclaimable int64
}

type SidebarCounts struct {
	Containers  int
	Images      int
	Networks    int
	Volumes     int
	Compose     int
	System      int
	Diagnostics int
	Events      int
}

// SortState describes how a single list is sorted. Column is the zero-based
// column index of the table and Asc selects ascending/descending order.
type SortState struct {
	Column int  `json:"column"`
	Asc    bool `json:"asc"`
}

// SortPrefs holds the per-section sort selection. It is persisted to
// ~/.config/dockerman/prefs.json so column choices survive restarts.
type SortPrefs struct {
	Containers SortState `json:"Containers"`
	Images     SortState `json:"Images"`
	Networks   SortState `json:"Networks"`
	Volumes    SortState `json:"Volumes"`
	Compose    SortState `json:"Compose"`
	Processes  SortState `json:"Processes"`
}

// nameColumn returns the default column used for the "Name ASC" sort that the
// plan mandates as the default (prevents lists from jumping on refresh).
func (s *SortPrefs) nameColumn(sec Section) int {
	switch sec {
	case SectionContainers, SectionNetworks:
		return 1 // NAME
	case SectionImages:
		return 1 // TAG
	case SectionVolumes, SectionCompose:
		return 0 // NAME
	default:
		return 0
	}
}

func defaultSortPrefs() SortPrefs {
	mk := func(col int) SortState { return SortState{Column: col, Asc: true} }
	return SortPrefs{
		Containers: mk(1),
		Images:     mk(1),
		Networks:   mk(1),
		Volumes:    mk(0),
		Compose:    mk(0),
		Processes:  mk(0),
	}
}

type ContainerItem struct {
	ID        string
	Name      string
	Image     string
	Status    string
	State     string
	Ports     string
	IPAddress string
	CreatedAt string
	Env       []string
	Labels    map[string]string
}

type ImageItem struct {
	ID        string
	Tag       string
	Size      string
	CreatedAt string

	// Phase 1 extended
	Digest          string
	Platforms       string
	ContainersUsing []string
}

type NetworkItem struct {
	ID        string
	Name      string
	Driver    string
	Scope     string
	Subnet    string
	Gateway   string
	CreatedAt string
}

type VolumeItem struct {
	Name       string
	Driver     string
	Scope      string
	MountPoint string
	CreatedAt  string

	// Phase 1 extended
	UsedByContainers []string
	IsOrphan         bool
	UsageBytes       int64
	LastUsed         time.Time
}

type ComposeStackItem struct {
	Name            string
	TotalContainers int
	RunningCount    int
	Containers      []ContainerItem

	// Phase 1 extended
	Services   []ComposeService
	ConfigPath string
	Health     string
	// CreatedAt is the earliest container creation time in the stack
	// (empty when no containers are known). Formatted "2006-01-02 15:04".
	CreatedAt string
}

type ProcessItem struct {
	PID     string
	User    string
	CPU     string
	Mem     string
	Command string
}

type FileItem struct {
	Name    string
	Size    int64
	IsDir   bool
	Mode    string
	ModTime time.Time
}

type ContainerRealtimeStats struct {
	CPUPercent  float64
	MemoryUsage uint64
	MemoryLimit uint64
	NetworkRx   uint64
	NetworkTx   uint64
	BlockRead   uint64
	BlockWrite  uint64
}

type RunContainerForm struct {
	ImageName     string
	ContainerName string
	PortBindings  string
	EnvVars       string
	VolumeMount   string
}

type CreateNetworkForm struct {
	Name   string
	Driver string
	Subnet string
}

type CreateVolumeForm struct {
	Name   string
	Driver string
}

type LimitsForm struct {
	ContainerID   string
	ContainerName string
	CPUInput      string
	MemoryInput   string
	// PIDsInput limits the number of processes inside the container ("" or "0"
	// leaves it unlimited). RestartPolicy is applied together with the limits so
	// "restart with policy" is a single round-trip (no/on-failure/always/
	// unless-stopped).
	PIDsInput     string
	RestartPolicy string
}

type SaveLogForm struct {
	ContainerID string
	Directory   string
	FileName    string
	// Kind selects what the prompt saves: "" (container logs), "env" (a .env
	// export of the container's environment) or "report" (the diagnostic
	// report). It lets one form serve all three destinations.
	Kind string
}

type PullImageForm struct {
	ImageName string
}

type ScaleComposeForm struct {
	StackName   string
	ServiceName string
	Replicas    string
}

type EditFileForm struct {
	FilePath    string
	Content     string
	IsContainer bool
	// ContainerID is fixed when the editor opens: the selection can move while
	// the user types.
	ContainerID string
	// Loaded is false until the content arrives. An unloaded form must not save.
	Loaded bool
	// CRLF restores Windows line endings on save.
	CRLF bool
}

type ViewFileModal struct {
	FilePath string
	Content  string
}

type MoveFileForm struct {
	OldPath     string
	NewName     string
	IsContainer bool
}

type EditEnvForm struct {
	ContainerID string
	EnvContent  string
	CursorPos   int
}

// CleanupForm holds the parameters for the disk-cleanup modal.
// Filter string fields are optional: leave empty to apply no age/label filter.
type CleanupForm struct {
	ProjectName      string // --project-name (compose down only)
	ReservedSpace    string // buildx --reserved-space (e.g. "5g"); empty → "5g"
	BuildCacheMaxAge string // optional buildx until= (e.g. "168h"); empty → no age filter
	Until            string // optional system/container/image until=; empty → no age filter
	LabelFilter      string // optional label=key=value for image prune

	RunBuildxReserve   bool // docker buildx prune --reserved-space -f
	RunBuildxUntil     bool // docker buildx prune [-f] [--filter until=…]
	RunSystemPrune     bool // docker system prune -f (containers+networks+images, no -v)
	RunContainersPrune bool // docker container prune -f
	RunImagesPrune     bool // docker image prune -f (+ -a unless DanglingOnly)
	RunNetworksPrune   bool // docker network prune -f
	RunVolumesPrune    bool // docker volume prune -f --all (orphans only)
	RunComposeDown     bool // compose down --remove-orphans -v --rmi local
	DanglingOnly       bool // when RunImagesPrune: only dangling images
}

// ---------------------------------------------------------------------------
// Phase 1 extension types
// ---------------------------------------------------------------------------

// Diagnostic thresholds (constants). Used by the Storage Analyzer and the
// Diagnostics dashboard to raise colored alerts.
const (
	AlertDiskUsagePct     = 80.0
	AlertMemUsagePct      = 85.0
	AlertDockerStoragePct = 80.0
	AlertBuildCacheBytes  = int64(2 * 1024 * 1024 * 1024) // 2 GiB
)

// ThresholdsConfig holds the configurable thresholds used by the resource
// alerts. Kept simple (hard-coded defaults) for Phase 1.
type ThresholdsConfig struct {
	DiskUsagePct     float64 `json:"DiskUsagePct"`
	MemUsagePct      float64 `json:"MemUsagePct"`
	DockerStoragePct float64 `json:"DockerStoragePct"`
	BuildCacheBytes  int64   `json:"BuildCacheBytes"`
}

// DefaultThresholds returns the built-in alert thresholds.
func DefaultThresholds() ThresholdsConfig {
	return ThresholdsConfig{
		DiskUsagePct:     AlertDiskUsagePct,
		MemUsagePct:      AlertMemUsagePct,
		DockerStoragePct: AlertDockerStoragePct,
		BuildCacheBytes:  AlertBuildCacheBytes,
	}
}

// DockerEvent is a single decoded Docker event (from `docker events`).
type DockerEvent struct {
	Type   string
	Action string
	Actor  string // actor/name
	Scope  string
	Time   time.Time
	Raw    string
}

// VolumeUsage augments a volume with derived usage/orphan information.
type VolumeUsage struct {
	Name             string
	UsedByContainers []string
	IsOrphan         bool
	UsageBytes       int64
	LastUsed         time.Time
}

// ImageLayer describes one layer of an image with its size.
type ImageLayer struct {
	ID        string
	Size      int64
	SizeStr   string
	CreatedBy string
}

// ImageHistoryEntry is one row of `docker image history`.
type ImageHistoryEntry struct {
	ID        string
	Created   string
	CreatedBy string
	Size      int64
	SizeStr   string
	Comment   string
}

// ImageDetail is an enriched view of a single image.
type ImageDetail struct {
	ID              string
	Tag             string
	Digest          string
	Platforms       string
	Created         string
	Parent          string
	ContainersUsing []string
	History         []ImageHistoryEntry
	Layers          []ImageLayer
}

// ImageSearchResult is one entry from `docker search`.
type ImageSearchResult struct {
	Name        string
	Description string
	Stars       int
	Official    bool
}

// NetworkConnectivityResult is one probe outcome.
type NetworkConnectivityResult struct {
	Target  string // human label e.g. "web (172.20.0.2:80)"
	Address string // ip:port
	Kind    string // "tcp" | "dns" | "host" | "gateway" | "internet"
	OK      bool
	Err     string
}

// ContainerPort describes an exposed/published port.
type ContainerPort struct {
	PrivatePort int
	PublicPort  int
	Type        string
	IP          string
}

// ContainerDetail is an enriched inspection of a container.
type ContainerDetail struct {
	ID            string
	Name          string
	Image         string
	State         string
	Status        string
	Healthcheck   string
	RestartCount  int
	ExitCode      int
	OOMKilled     bool
	RestartPolicy string
	ReadOnly      bool
	Privileged    bool
	CPULimit      string
	MemLimit      string
	PIDsLimit     int64
	Runtime       string
	SecurityOpt   []string
	Capabilities  []string
	OpenPorts     []ContainerPort
	// Mounts lists the container's bind mounts and volumes as
	// "source -> destination (mode)" entries.
	Mounts []string
	// Connections holds the container's decoded TCP socket table (see
	// netconn.go). It replaces the previous raw /proc/net/tcp text dump.
	Connections []NetConn
	// ConnectionsNote explains an empty Connections list in plain words (e.g.
	// the container is not running, or /proc could not be read).
	ConnectionsNote string
}

// ComposeService is one service inside a compose stack.
type ComposeService struct {
	Name      string
	State     string // running/stopped/unknown
	Health    string
	Image     string
	Ports     string
	DependsOn []string
	Env       []string
	Volumes   []string
	Networks  []string
}

// ResourceSample is a single point-in-time resource measurement. It is used for
// both the host/Docker aggregate history and the per-container history, so CPU
// and Mem are percentages in either case and the cumulative network counters are
// only populated for container samples.
type ResourceSample struct {
	Time      time.Time
	CPU       float64 // host cpu % (or container cpu % for container samples)
	Mem       float64 // host mem % (or container mem % of its limit)
	DockerCPU float64 // aggregate container cpu %
	DockerMem float64 // aggregate container mem %
	NetRx     uint64  // cumulative bytes received (container samples)
	NetTx     uint64  // cumulative bytes sent (container samples)
}

// DiagnosticReport is a snapshot blob used by the diagnostic-report modal.
type DiagnosticReport struct {
	GeneratedAt time.Time
	Version     string
	Daemon      SystemStats
	Disk        DiskUsageInfo
	Counts      SidebarCounts
	Events      []DockerEvent
	Alerts      []string
	Body        string
}

// LogFilterState holds the advanced log controls introduced in Phase 1.
type LogFilterState struct {
	Timestamps  bool
	TailN       string
	Since       string
	Until       string
	Level       string // "", error, warn, info, debug
	Regex       string
	Paused      bool
	JSONMode    bool
	DimNonMatch bool
	RatePerSec  float64
}

// DiagnosticAction describes one entry in the System/Diagnostics Actions hub.
type DiagnosticAction struct {
	Key      string
	Label    string
	Desc     string
	Risk     RiskLevel
	Kind     ActionType
	Navigate *Section
}

// ---------------------------------------------------------------------------
// Phase 1 modal form structs
// ---------------------------------------------------------------------------

// RenameContainerForm backs ModalRenameContainer.
type RenameContainerForm struct {
	ContainerID string
	OldName     string
	NewName     string
}

// CommitContainerForm backs ModalCommitContainer (container -> image).
type CommitContainerForm struct {
	ContainerID   string
	ContainerName string
	Repository    string
	Tag           string
}

// ImageTagForm backs ModalImageTag.
type ImageTagForm struct {
	SourceID  string
	SourceTag string
	Target    string
}

// ImagePushForm backs ModalImagePush.
type ImagePushForm struct {
	Reference string
}

// ImageSearchForm backs ModalImageSearch.
type ImageSearchForm struct {
	Term string
}

// LogFilterForm backs ModalLogFilter. It mirrors the editable parts of
// LogFilterState so the generic text-input machinery can drive it.
type LogFilterForm struct {
	TailN string
	Since string
	Until string
	Level string
	Regex string
}

// EventsFilterForm backs ModalEventsFilter.
type EventsFilterForm struct {
	Container string
	Image     string
	Network   string
	Volume    string
	Service   string
	Type      string
}

// VolumeBackupForm backs the volume backup/restore prompts.
type VolumeBackupForm struct {
	VolumeName string
	Path       string
	IsRestore  bool
}

// DefaultLogFilterState returns the log defaults matching the pre-Phase-1
// behaviour (timestamps on, tail 5000) so existing flows are unchanged.
func DefaultLogFilterState() LogFilterState {
	return LogFilterState{
		Timestamps: true,
		TailN:      "5000",
	}
}
