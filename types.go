package main

import (
	"time"

	"github.com/charmbracelet/bubbles/viewport"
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
		return "[Alt+1] Details & Stats"
	case TabLogs:
		return "[Alt+2] Logs"
	case TabTop:
		return "[Alt+3] Top Processes"
	case TabFiles:
		return "[Alt+4] File Manager"
	case TabEnv:
		return "[Alt+5] Environment"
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
	ModalKillProcess
	ModalSelectContainer
)

type ActionType int

const (
	ActionRemoveContainer ActionType = iota
	ActionRemoveImage
	ActionRemoveVolume
	ActionPruneSystem
	ActionDeleteLocalFile
	ActionDeleteContainerFile
	ActionKillProcess
)

type ConfirmModalData struct {
	Title       string
	Message     string
	Action      ActionType
	TargetID    string
	TargetName  string
	IsDangerous bool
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
}

type SidebarCounts struct {
	Containers int
	Images     int
	Networks   int
	Volumes    int
	Compose    int
	System     int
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

type LogViewport struct {
	VP viewport.Model
}
