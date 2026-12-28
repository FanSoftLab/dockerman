// Package docker wraps the Docker Engine API and the docker/compose CLIs
// behind DockerService: every UI interaction becomes an async tea.Cmd that
// resolves into a typed message (ContainersLoadedMsg, ActionResultMsg, ...).
// The SDK client is abstracted as DockerClient so tests can mock it.

package docker

import (
	"context"
	"github.com/docker/docker/api/types"
	"io"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/api/types/system"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	specs "github.com/opencontainers/image-spec/specs-go/v1"
)

// DockerClient interface defines the methods used from *client.Client
// This enables dependency injection and mocking for tests
// Role interfaces — each groups the SDK calls for one Docker resource so
// consumers and mocks can depend on a narrow contract instead of the
// 40-method composite ("the bigger the interface, the weaker the
// abstraction"). DockerClient composes them; nothing else changes.
type (
	// SystemClient is host/engine level queries.
	SystemClient interface {
		Info(ctx context.Context) (system.Info, error)
		DiskUsage(ctx context.Context, options types.DiskUsageOptions) (types.DiskUsage, error)
	}

	// ContainerClient is container lifecycle, logs, stats, exec and filesystem access.
	ContainerClient interface {
		ContainerList(ctx context.Context, options container.ListOptions) ([]container.Summary, error)
		ContainerLogs(ctx context.Context, containerID string, options container.LogsOptions) (io.ReadCloser, error)
		ContainerStatsOneShot(ctx context.Context, containerID string) (container.StatsResponseReader, error)
		ContainerTop(ctx context.Context, containerID string, args []string) (container.TopResponse, error)
		ContainerExecCreate(ctx context.Context, containerID string, config ExecConfig) (container.ExecCreateResponse, error)
		ContainerExecAttach(ctx context.Context, execID string, config ExecStartCheck) (types.HijackedResponse, error)
		ContainerExecStart(ctx context.Context, execID string, check ExecStartCheck) error
		ContainerUpdate(ctx context.Context, containerID string, config container.UpdateConfig) (container.UpdateResponse, error)
		ContainerRemove(ctx context.Context, containerID string, options container.RemoveOptions) error
		ContainersPrune(ctx context.Context, pruneFilters filters.Args) (ContainersPruneReport, error)
		ContainerCreate(ctx context.Context, config *container.Config, hostConfig *container.HostConfig, networkingConfig *network.NetworkingConfig, platform *specs.Platform, containerName string) (container.CreateResponse, error)
		ContainerStart(ctx context.Context, containerID string, options container.StartOptions) error
		ContainerStop(ctx context.Context, containerID string, options container.StopOptions) error
		ContainerRestart(ctx context.Context, containerID string, options container.StopOptions) error
		CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, ContainerPathStat, error)
		CopyToContainer(ctx context.Context, containerID, path string, content io.Reader, options CopyToContainerOptions) error
		ContainerInspect(ctx context.Context, containerID string) (container.InspectResponse, error)
		ContainerPause(ctx context.Context, containerID string) error
		ContainerUnpause(ctx context.Context, containerID string) error
		ContainerRename(ctx context.Context, containerID, newName string) error
		ContainerCommit(ctx context.Context, containerID string, options container.CommitOptions) (container.CommitResponse, error)
		ContainerExport(ctx context.Context, containerID string) (io.ReadCloser, error)
	}

	// ImageClient is image registry operations and local image management.
	ImageClient interface {
		ImageList(ctx context.Context, options ImageListOptions) ([]image.Summary, error)
		ImageRemove(ctx context.Context, imageID string, options ImageRemoveOptions) ([]image.DeleteResponse, error)
		ImagesPrune(ctx context.Context, pruneFilters filters.Args) (ImagesPruneReport, error)
		ImagePull(ctx context.Context, imageID string, options ImagePullOptions) (io.ReadCloser, error)
		ImageInspectWithRaw(ctx context.Context, imageID string) (image.InspectResponse, []byte, error)
		ImageHistory(ctx context.Context, imageID string, ops ...client.ImageHistoryOption) ([]image.HistoryResponseItem, error)
		ImageTag(ctx context.Context, source, target string) error
		ImageSearch(ctx context.Context, term string, options ImageSearchOptions) ([]registry.SearchResult, error)
	}

	// NetworkClient is network inspection and lifecycle.
	NetworkClient interface {
		NetworkList(ctx context.Context, options NetworkListOptions) ([]network.Summary, error)
		NetworksPrune(ctx context.Context, pruneFilters filters.Args) (NetworksPruneReport, error)
		NetworkCreate(ctx context.Context, name string, options NetworkCreate) (NetworkCreateResponse, error)
		NetworkRemove(ctx context.Context, networkID string) error
		NetworkInspect(ctx context.Context, networkID string, options NetworkInspectOptions) (network.Inspect, error)
	}

	// VolumeClient is volume inspection and lifecycle.
	VolumeClient interface {
		VolumeList(ctx context.Context, options volume.ListOptions) (volume.ListResponse, error)
		VolumeRemove(ctx context.Context, volumeID string, force bool) error
		VolumesPrune(ctx context.Context, pruneFilters filters.Args) (VolumesPruneReport, error)
		VolumeCreate(ctx context.Context, options volume.CreateOptions) (volume.Volume, error)
		VolumeInspect(ctx context.Context, volumeID string) (volume.Volume, error)
	}

	// EventsClient is the real-time event stream.
	EventsClient interface {
		Events(ctx context.Context, options EventsOptions) (<-chan events.Message, <-chan error)
	}
)

// DockerClient composes the role interfaces DockerService consumes.
type DockerClient interface {
	SystemClient
	ContainerClient
	ImageClient
	NetworkClient
	VolumeClient
	EventsClient
}

// compile-time assertion that the real client satisfies our interface
var (
	_ DockerClient    = (*client.Client)(nil)
	_ SystemClient    = (*client.Client)(nil)
	_ ContainerClient = (*client.Client)(nil)
	_ ImageClient     = (*client.Client)(nil)
	_ NetworkClient   = (*client.Client)(nil)
	_ VolumeClient    = (*client.Client)(nil)
	_ EventsClient    = (*client.Client)(nil)
)

var (
	modifiedContainersLock sync.Mutex
	// modifiedContainers maps each ID to the client of its daemon: a context
	// switch can come between the change and the reset.
	modifiedContainers = make(map[string]DockerClient)
)

// TrackModifiedContainer records a container ID so its resource limits can be
// reset on shutdown. Thread-safe.
func TrackModifiedContainer(cli DockerClient, id string) {
	modifiedContainersLock.Lock()
	defer modifiedContainersLock.Unlock()
	modifiedContainers[id] = cli
}

// ResetAllContainerLimits resets CPU and memory limits on all containers that
// were modified during the session. It is a best-effort operation; individual
// failures are ignored so one stuck container cannot block the rest.
func ResetAllContainerLimits() {
	modifiedContainersLock.Lock()
	defer modifiedContainersLock.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for id, cli := range modifiedContainers {
		_, _ = cli.ContainerUpdate(ctx, id, container.UpdateConfig{
			Resources: container.Resources{
				Memory:   0,
				NanoCPUs: 0,
			},
		})
	}
}

// ResetLimits restores any container resource limits that were applied during
// the session.
func (d *DockerService) ResetLimits() {
	ResetAllContainerLimits()
}
