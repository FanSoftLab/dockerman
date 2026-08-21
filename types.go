package main

import (
	"time"
)

type Section int

const (
	SectionContainers Section = iota
	SectionImages
	SectionNetworks
	SectionVolumes
	SectionCompose
	SectionSystem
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
	default:
		return "Unknown"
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
	TabFiles
	TabEnv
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
	default:
		return ""
	}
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
	ActionPruneBuildxSourceCache
	ActionPruneBuildxAll
)

// RiskLevel categorizes how destructive/irreversible a cleanup action is so the
// UI can show the user a clear safety signal without Docker internals.
type RiskLevel int

const (
	RiskSafe RiskLevel = iota
	RiskModerate
	RiskAggressive
)

// Badge returns a short, human-readable risk label with a color emoji.
func (r RiskLevel) Badge() string {
	switch r {
	case RiskSafe:
		return "🟢 Safe"
	case RiskModerate:
		return "🟡 Moderate"
	case RiskAggressive:
		return "🔴 Aggressive"
	default:
		return "⚪ Unknown"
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

	// File overwrite confirmation fields
	SrcPath     string
	DstPath     string
	IsContainer bool
	ContainerID string
	IsMove      bool
}

type SystemStats struct {
	HostName    string
	EngineVer   string
	CPUUsagePct float64
	RAMUsagePct float64
	TotalMemory uint64
	Connected   bool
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
}

type SidebarCounts struct {
	Containers int
	Images     int
	Networks   int
	Volumes    int
	Compose    int
	System     int
}

// SortState describes how a single list is sorted. Column is the zero-based
// column index of the table and Asc selects ascending/descending order.
type SortState struct {
	Column int
	Asc    bool
}

// SortPrefs holds the per-section sort selection. It is persisted to
// ~/.config/dockerman/prefs.json so column choices survive restarts.
type SortPrefs struct {
	Containers SortState
	Images     SortState
	Networks   SortState
	Volumes    SortState
	Compose    SortState
	Processes  SortState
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
}

type ComposeStackItem struct {
	Name            string
	TotalContainers int
	RunningCount    int
	Containers      []ContainerItem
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
}

type SaveLogForm struct {
	ContainerID string
	Directory   string
	FileName    string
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
type CleanupForm struct {
	ProjectName      string // --project-name (for compose down)
	ReservedSpace    string // buildx --reserved-space, default "5g"
	BuildCacheMaxAge string // buildx --filter until=, default "168h"
	Until            string // system/container prune --filter until=, default "24h"

	RunBuildxReserve   bool // docker buildx prune --reserved-space -f
	RunBuildxUntil     bool // docker buildx prune --filter "until=..." -f
	RunSystemPrune     bool // docker system prune -f --filter "until=..." (no -v)
	RunContainersPrune bool // docker container prune -f --filter "until=..."
	RunComposeDown     bool // docker compose --project-name X down --remove-orphans -v --rmi local
}
