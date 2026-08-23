// types_v28_compat.go — package-local aliases bridging the flat api/types
// names (pre-v26 docker client) to their post-refactor sub-package homes, so
// the DockerClient interface and its mock keep one spelling per type.

package docker

import (
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/api/types/volume"
)

type (
	ContainersPruneReport  = container.PruneReport
	ContainerStats         = container.StatsResponse
	ExecConfig             = container.ExecOptions
	ExecStartCheck         = container.ExecStartOptions
	ImageListOptions       = image.ListOptions
	ImageRemoveOptions     = image.RemoveOptions
	NetworksPruneReport    = network.PruneReport
	NetworkInspectOptions  = network.InspectOptions
	ImagePullOptions       = image.PullOptions
	NetworkCreate          = network.CreateOptions
	NetworkCreateResponse  = network.CreateResponse
	ContainerPathStat      = container.PathStat
	CopyToContainerOptions = container.CopyToContainerOptions
	VolumesPruneReport     = volume.PruneReport
	ImagesPruneReport      = image.PruneReport
	EventsOptions          = events.ListOptions
	ImageSearchOptions     = registry.SearchOptions
	NetworkListOptions     = network.ListOptions
)

// StatsJSON mirrors the Docker stats wire payload. The upstream type was
// removed from api/types in v26+; only the fields this codebase reads are
// kept, with the original JSON tags so decoding is byte-compatible.
type StatsJSON struct {
	CPUStats    CPUStats                `json:"cpu_stats"`
	PreCPUStats CPUStats                `json:"precpu_stats"`
	MemoryStats MemoryStats             `json:"memory_stats"`
	BlkioStats  BlkioStats              `json:"blkio_stats"`
	Networks    map[string]NetworkStats `json:"networks,omitempty"`
}

type CPUStats struct {
	CPUUsage    CPUUsage `json:"cpu_usage"`
	SystemUsage uint64   `json:"system_cpu_usage"`
	OnlineCPUs  uint32   `json:"online_cpus"`
}

type CPUUsage struct {
	TotalUsage        uint64   `json:"total_usage"`
	PercpuUsage       []uint64 `json:"percpu_usage"`
	UsageInKernelmode uint64   `json:"usage_in_kernelmode"`
	UsageInUsermode   uint64   `json:"usage_in_usermode"`
}

type MemoryStats struct {
	Usage    uint64            `json:"usage"`
	MaxUsage uint64            `json:"max_usage"`
	Limit    uint64            `json:"limit"`
	Stats    map[string]uint64 `json:"stats,omitempty"`
}

type BlkioStatEntry struct {
	Major uint64 `json:"major"`
	Minor uint64 `json:"minor"`
	Op    string `json:"op"`
	Value uint64 `json:"value"`
}

type BlkioStats struct {
	IoServiceBytesRecursive []BlkioStatEntry `json:"io_service_bytes_recursive"`
	IoServicedRecursive     []BlkioStatEntry `json:"io_serviced_recursive"`
}

type NetworkStats struct {
	RxBytes   uint64 `json:"rx_bytes"`
	TxBytes   uint64 `json:"tx_bytes"`
	RxPackets uint64 `json:"rx_packets"`
	TxPackets uint64 `json:"tx_packets"`
}
