// Package testutil provides testing utilities for dockerman unit tests.
// It includes a mock Docker client, test model creation, and assertion helpers.
package testutil

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/build"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/api/types/storage"
	"github.com/docker/docker/api/types/system"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	specs "github.com/opencontainers/image-spec/specs-go/v1"

	"dockerman/internal/docker"
)

// MockDockerClient is an in-memory implementation of docker.DockerClient
// that simulates Docker API responses without requiring a Docker daemon.
type MockDockerClient struct {
	mu sync.RWMutex

	// System
	SystemInfo system.Info

	// Containers
	Containers       map[string]*container.Summary
	ContainerDetails map[string]*container.InspectResponse

	// Images
	Images []image.Summary

	// Networks
	Networks []network.Summary

	// Volumes
	Volumes []*volume.Volume

	// Events
	EventCh chan events.Message
	ErrorCh chan error

	// Disk usage
	diskUsageData types.DiskUsage

	// Container stats
	ContainerStats map[string]*container.StatsResponseReader

	// Container logs
	containerLogsData map[string]io.ReadCloser

	// Container top
	containerTopData map[string]container.TopResponse

	// Container inspect
	containerInspectData map[string]*container.InspectResponse

	// Container exec
	ExecIDs     map[string]container.ExecCreateResponse
	ExecOutputs map[string]*bufio.Reader

	// Call tracking for assertions
	Calls []string
}

// NewMockDockerClient creates a new mock Docker client with default test data.
func NewMockDockerClient() *MockDockerClient {
	m := &MockDockerClient{
		Containers:           make(map[string]*container.Summary),
		ContainerDetails:     make(map[string]*container.InspectResponse),
		ContainerStats:       make(map[string]*container.StatsResponseReader),
		containerLogsData:    make(map[string]io.ReadCloser),
		containerTopData:     make(map[string]container.TopResponse),
		containerInspectData: make(map[string]*container.InspectResponse),
		ExecIDs:              make(map[string]container.ExecCreateResponse),
		ExecOutputs:          make(map[string]*bufio.Reader),
		Calls:                make([]string, 0),
		EventCh:              make(chan events.Message, 100),
		ErrorCh:              make(chan error, 10),
	}

	// Populate with default test data
	m.populateDefaults()
	return m
}

// recordCall records a method call for assertion tracking.
func (m *MockDockerClient) recordCall(method string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls = append(m.Calls, method)
}

// GetCalls returns all recorded method calls.
func (m *MockDockerClient) GetCalls() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	calls := make([]string, len(m.Calls))
	copy(calls, m.Calls)
	return calls
}

// populateDefaults adds default test data.
func (m *MockDockerClient) populateDefaults() {
	m.SystemInfo = system.Info{
		Name:          "test-host",
		ServerVersion: "24.0.5",
		NCPU:          4,
		MemTotal:      8589934592,
		Driver:        "overlay2",
		DockerRootDir: "/var/lib/docker",
		CgroupVersion: "v2",
		Architecture:  "x86_64",
	}

	now := time.Now()
	nowUnix := now.Unix()
	nowRFC3339 := now.Format(time.RFC3339)

	m.Containers["abc123def456"] = &container.Summary{
		ID:     "abc123def4567890abc123def4567890abc123def4567890abc123def4567890",
		Names:  []string{"/test-container-1"},
		Image:  "nginx:latest",
		Status: "running",
		State:  "running",
		Ports: []container.Port{
			{PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
		},
		NetworkSettings: &container.NetworkSettingsSummary{
			Networks: map[string]*network.EndpointSettings{
				"bridge": {
					IPAddress: "172.17.0.2",
					Gateway:   "172.17.0.1",
				},
			},
		},
		Created: nowUnix,
		Labels:  map[string]string{"com.docker.compose.project": "test-project"},
	}

	m.Containers["def4567890abc"] = &container.Summary{
		ID:     "def4567890abc123def4567890abc123def4567890abc123def4567890abc123",
		Names:  []string{"/test-container-2"},
		Image:  "redis:alpine",
		Status: "running",
		State:  "running",
		Ports: []container.Port{
			{PrivatePort: 6379, PublicPort: 6379, Type: "tcp"},
		},
		NetworkSettings: &container.NetworkSettingsSummary{
			Networks: map[string]*network.EndpointSettings{
				"bridge": {
					IPAddress: "172.17.0.3",
					Gateway:   "172.17.0.1",
				},
			},
		},
		Created: nowUnix,
		Labels:  map[string]string{},
	}

	m.Images = []image.Summary{
		{
			ID:       "sha256:nginx1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcd",
			RepoTags: []string{"nginx:latest", "nginx:1.25"},
			Size:     187000000,
			Created:  nowUnix,
		},
		{
			ID:       "sha256:redis1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcd",
			RepoTags: []string{"redis:alpine", "redis:7-alpine"},
			Size:     31000000,
			Created:  nowUnix,
		},
	}

	m.Networks = []network.Summary{
		{
			Name:   "bridge",
			ID:     "bridge-network-id",
			Driver: "bridge",
			Scope:  "local",
			IPAM: network.IPAM{
				Config: []network.IPAMConfig{{Subnet: "172.17.0.0/16", Gateway: "172.17.0.1"}},
			},
			Created: now,
		},
		{
			Name:    "host",
			ID:      "host-network-id",
			Driver:  "host",
			Scope:   "local",
			IPAM:    network.IPAM{},
			Created: now,
		},
	}

	m.Volumes = []*volume.Volume{
		{
			Name:       "test-volume-1",
			Driver:     "local",
			Mountpoint: "/var/lib/docker/volumes/test-volume-1/_data",
			CreatedAt:  nowRFC3339,
			Labels:     map[string]string{"com.docker.compose.project": "test-project"},
			Scope:      "local",
		},
		{
			Name:       "test-volume-2",
			Driver:     "local",
			Mountpoint: "/var/lib/docker/volumes/test-volume-2/_data",
			CreatedAt:  nowRFC3339,
			Labels:     map[string]string{},
			Scope:      "local",
		},
	}

	m.diskUsageData = types.DiskUsage{
		LayersSize: 500000000,
		Images: []*image.Summary{
			{ID: "sha256:nginx", Size: 187000000},
			{ID: "sha256:redis", Size: 31000000},
		},
		Containers: []*container.Summary{
			{ID: "abc123", SizeRw: 100000000},
		},
		Volumes: []*volume.Volume{
			{Name: "test-volume-1", UsageData: &volume.UsageData{Size: 500000000}},
		},
		BuildCache:  []*build.CacheRecord{},
		BuilderSize: 1000000000,
	}
}

// --- SystemClient ---

func (m *MockDockerClient) Info(ctx context.Context) (system.Info, error) {
	m.recordCall("Info")
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.SystemInfo, nil
}

func (m *MockDockerClient) DiskUsage(ctx context.Context, options types.DiskUsageOptions) (types.DiskUsage, error) {
	m.recordCall("DiskUsage")
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.diskUsageData, nil
}

// --- ContainerClient ---

func (m *MockDockerClient) ContainerList(ctx context.Context, options container.ListOptions) ([]container.Summary, error) {
	m.recordCall("ContainerList")
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []container.Summary
	for _, c := range m.Containers {
		if options.All || c.State == "running" {
			result = append(result, *c)
		}
	}
	return result, nil
}

func (m *MockDockerClient) ContainerLogs(ctx context.Context, containerID string, options container.LogsOptions) (io.ReadCloser, error) {
	m.recordCall("ContainerLogs")
	m.mu.RLock()
	defer m.mu.RUnlock()

	if logs, ok := m.containerLogsData[containerID]; ok {
		return logs, nil
	}
	// Return empty logs by default
	return io.NopCloser(new(bytes.Buffer)), nil
}

func (m *MockDockerClient) ContainerStatsOneShot(ctx context.Context, containerID string) (container.StatsResponseReader, error) {
	m.recordCall("ContainerStatsOneShot")
	m.mu.RLock()
	defer m.mu.RUnlock()

	if stats, ok := m.ContainerStats[containerID]; ok {
		return *stats, nil
	}
	return container.StatsResponseReader{}, nil
}

func (m *MockDockerClient) ContainerTop(ctx context.Context, containerID string, args []string) (container.TopResponse, error) {
	m.recordCall("ContainerTop")
	m.mu.RLock()
	defer m.mu.RUnlock()

	if top, ok := m.containerTopData[containerID]; ok {
		return top, nil
	}
	return container.TopResponse{
		Titles: []string{"PID", "USER", "%CPU", "%MEM", "COMMAND"},
		Processes: [][]string{
			{"1", "root", "0.5", "1.2", "nginx: master process"},
			{"2", "www-data", "0.1", "0.5", "nginx: worker process"},
		},
	}, nil
}

func (m *MockDockerClient) ContainerExecCreate(ctx context.Context, containerID string, config docker.ExecConfig) (container.ExecCreateResponse, error) {
	m.recordCall("ContainerExecCreate")
	m.mu.RLock()
	defer m.mu.RUnlock()

	execID := fmt.Sprintf("exec-%s-%d", containerID[:8], time.Now().UnixNano())
	resp := container.ExecCreateResponse{ID: execID}
	m.ExecIDs[execID] = resp
	return resp, nil
}

func (m *MockDockerClient) ContainerExecStart(ctx context.Context, execID string, check docker.ExecStartCheck) error {
	m.recordCall("ContainerExecStart")
	return nil
}

func (m *MockDockerClient) ContainerExecAttach(ctx context.Context, execID string, config docker.ExecStartCheck) (types.HijackedResponse, error) {
	m.recordCall("ContainerExecAttach")
	m.mu.RLock()
	defer m.mu.RUnlock()

	if reader, ok := m.ExecOutputs[execID]; ok {
		return types.HijackedResponse{Conn: nil, Reader: reader}, nil
	}
	// Create a pipe and return a bufio.Reader
	pr, pw := io.Pipe()
	go func() { _ = pw.Close() }()
	return types.HijackedResponse{Conn: nil, Reader: bufio.NewReader(pr)}, nil
}

func (m *MockDockerClient) ContainerUpdate(ctx context.Context, containerID string, config container.UpdateConfig) (container.UpdateResponse, error) {
	m.recordCall("ContainerUpdate")
	return container.UpdateResponse{Warnings: nil}, nil
}

func (m *MockDockerClient) ContainerRemove(ctx context.Context, containerID string, options container.RemoveOptions) error {
	m.recordCall("ContainerRemove")
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.Containers, containerID)
	return nil
}

func (m *MockDockerClient) ContainersPrune(ctx context.Context, pruneFilters filters.Args) (docker.ContainersPruneReport, error) {
	m.recordCall("ContainersPrune")
	return docker.ContainersPruneReport{ContainersDeleted: []string{}, SpaceReclaimed: 0}, nil
}

func (m *MockDockerClient) ContainerCreate(ctx context.Context, config *container.Config, hostConfig *container.HostConfig, networkingConfig *network.NetworkingConfig, platform *specs.Platform, containerName string) (container.CreateResponse, error) {
	nowUnix := time.Now().Unix()
	m.recordCall("ContainerCreate")
	m.mu.Lock()
	defer m.mu.Unlock()

	id := fmt.Sprintf("new-container-%d", time.Now().UnixNano())
	resp := container.CreateResponse{ID: id, Warnings: nil}

	newContainer := &container.Summary{
		ID:      id,
		Names:   []string{"/" + containerName},
		Image:   config.Image,
		Status:  "created",
		State:   "created",
		Created: nowUnix,
		Labels:  config.Labels,
	}
	m.Containers[id] = newContainer
	return resp, nil
}

func (m *MockDockerClient) ContainerStart(ctx context.Context, containerID string, options container.StartOptions) error {
	m.recordCall("ContainerStart")
	m.mu.Lock()
	defer m.mu.Unlock()

	if c, ok := m.Containers[containerID]; ok {
		c.State = "running"
		c.Status = "Up 1 second"
	}
	return nil
}

func (m *MockDockerClient) ContainerStop(ctx context.Context, containerID string, options container.StopOptions) error {
	m.recordCall("ContainerStop")
	m.mu.Lock()
	defer m.mu.Unlock()

	if c, ok := m.Containers[containerID]; ok {
		c.State = "exited"
		c.Status = "Exited (0) 1 second ago"
	}
	return nil
}

func (m *MockDockerClient) ContainerRestart(ctx context.Context, containerID string, options container.StopOptions) error {
	m.recordCall("ContainerRestart")
	m.mu.Lock()
	defer m.mu.Unlock()

	if c, ok := m.Containers[containerID]; ok {
		c.State = "running"
		c.Status = "Up 1 second"
	}
	return nil
}

func (m *MockDockerClient) ContainerInspect(ctx context.Context, containerID string) (container.InspectResponse, error) {
	m.recordCall("ContainerInspect")
	m.mu.RLock()
	defer m.mu.RUnlock()

	if inspect, ok := m.containerInspectData[containerID]; ok {
		return *inspect, nil
	}

	// Return default container inspect
	if c, ok := m.Containers[containerID]; ok {
		return container.InspectResponse{
			ContainerJSONBase: &container.ContainerJSONBase{
				ID:              c.ID,
				Created:         time.Unix(c.Created, 0).Format(time.RFC3339),
				Path:            "",
				Args:            []string{},
				State:           &container.State{Status: c.State, Running: c.State == "running"},
				Image:           c.Image,
				ResolvConfPath:  "",
				HostnamePath:    "",
				HostsPath:       "",
				LogPath:         "",
				Name:            c.Names[0],
				RestartCount:    0,
				Driver:          "overlay2",
				Platform:        "linux",
				MountLabel:      "",
				ProcessLabel:    "",
				AppArmorProfile: "",
				ExecIDs:         nil,
				HostConfig:      &container.HostConfig{},
				GraphDriver:     storage.DriverData{Data: map[string]string{}, Name: "overlay2"},
			},
			Mounts:          nil,
			Config:          &container.Config{Image: c.Image, Env: []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}},
			NetworkSettings: &container.NetworkSettings{Networks: c.NetworkSettings.Networks},
		}, nil
	}

	return container.InspectResponse{}, fmt.Errorf("container not found: %s", containerID)
}

func (m *MockDockerClient) ContainerPause(ctx context.Context, containerID string) error {
	m.recordCall("ContainerPause")
	m.mu.Lock()
	defer m.mu.Unlock()

	if c, ok := m.Containers[containerID]; ok {
		c.State = "paused"
		c.Status = "Paused"
	}
	return nil
}

func (m *MockDockerClient) ContainerUnpause(ctx context.Context, containerID string) error {
	m.recordCall("ContainerUnpause")
	m.mu.Lock()
	defer m.mu.Unlock()

	if c, ok := m.Containers[containerID]; ok {
		c.State = "running"
		c.Status = "Up 1 minute"
	}
	return nil
}

func (m *MockDockerClient) ContainerRename(ctx context.Context, containerID, newName string) error {
	m.recordCall("ContainerRename")
	m.mu.Lock()
	defer m.mu.Unlock()

	if c, ok := m.Containers[containerID]; ok {
		c.Names = []string{"/" + newName}
	}
	return nil
}

func (m *MockDockerClient) ContainerCommit(ctx context.Context, containerID string, options container.CommitOptions) (container.CommitResponse, error) {
	m.recordCall("ContainerCommit")
	return container.CommitResponse{ID: "sha256:committed-image-id"}, nil
}

func (m *MockDockerClient) ContainerExport(ctx context.Context, containerID string) (io.ReadCloser, error) {
	m.recordCall("ContainerExport")
	return io.NopCloser(new(bytes.Buffer)), nil
}

func (m *MockDockerClient) CopyFromContainer(ctx context.Context, containerID, srcPath string) (io.ReadCloser, docker.ContainerPathStat, error) {
	m.recordCall("CopyFromContainer")
	return io.NopCloser(new(bytes.Buffer)), docker.ContainerPathStat{}, nil
}

func (m *MockDockerClient) CopyToContainer(ctx context.Context, containerID, path string, content io.Reader, options docker.CopyToContainerOptions) error {
	m.recordCall("CopyToContainer")
	return nil
}

// --- ImageClient ---

func (m *MockDockerClient) ImageList(ctx context.Context, options docker.ImageListOptions) ([]image.Summary, error) {
	m.recordCall("ImageList")
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.Images, nil
}

func (m *MockDockerClient) ImageRemove(ctx context.Context, imageID string, options docker.ImageRemoveOptions) ([]image.DeleteResponse, error) {
	m.recordCall("ImageRemove")
	m.mu.Lock()
	defer m.mu.Unlock()

	// Remove from images list
	for i, img := range m.Images {
		if img.ID == imageID || img.ID == "sha256:"+imageID {
			m.Images = append(m.Images[:i], m.Images[i+1:]...)
			break
		}
	}
	return []image.DeleteResponse{{Deleted: imageID}}, nil
}

func (m *MockDockerClient) ImagesPrune(ctx context.Context, pruneFilters filters.Args) (docker.ImagesPruneReport, error) {
	m.recordCall("ImagesPrune")
	return docker.ImagesPruneReport{ImagesDeleted: []image.DeleteResponse{}, SpaceReclaimed: 0}, nil
}

func (m *MockDockerClient) ImagePull(ctx context.Context, imageID string, options docker.ImagePullOptions) (io.ReadCloser, error) {
	m.recordCall("ImagePull")
	return io.NopCloser(new(bytes.Buffer)), nil
}

func (m *MockDockerClient) ImageInspectWithRaw(ctx context.Context, imageID string) (image.InspectResponse, []byte, error) {
	m.recordCall("ImageInspectWithRaw")
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, img := range m.Images {
		if img.ID == imageID || img.ID == "sha256:"+imageID {
			return image.InspectResponse{
				ID:       img.ID,
				RepoTags: img.RepoTags,
				Size:     img.Size,
				Created:  time.Unix(img.Created, 0).Format(time.RFC3339),
			}, nil, nil
		}
	}
	return image.InspectResponse{}, nil, fmt.Errorf("image not found: %s", imageID)
}

func (m *MockDockerClient) ImageHistory(ctx context.Context, imageID string, ops ...client.ImageHistoryOption) ([]image.HistoryResponseItem, error) {
	m.recordCall("ImageHistory")
	return []image.HistoryResponseItem{
		{ID: imageID, CreatedBy: "/bin/sh -c #(nop) CMD [\"nginx\" \"-g\" \"daemon off;\"]", Size: 0},
	}, nil
}

func (m *MockDockerClient) ImageTag(ctx context.Context, source, target string) error {
	m.recordCall("ImageTag")
	return nil
}

func (m *MockDockerClient) ImageSearch(ctx context.Context, term string, options docker.ImageSearchOptions) ([]registry.SearchResult, error) {
	m.recordCall("ImageSearch")
	return []registry.SearchResult{
		{Name: term, Description: "Official " + term + " image", IsOfficial: true, StarCount: 1000},
	}, nil
}

// --- NetworkClient ---

func (m *MockDockerClient) NetworkList(ctx context.Context, options docker.NetworkListOptions) ([]network.Summary, error) {
	m.recordCall("NetworkList")
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.Networks, nil
}

func (m *MockDockerClient) NetworksPrune(ctx context.Context, pruneFilters filters.Args) (docker.NetworksPruneReport, error) {
	m.recordCall("NetworksPrune")
	return docker.NetworksPruneReport{NetworksDeleted: []string{}}, nil
}

func (m *MockDockerClient) NetworkCreate(ctx context.Context, name string, options docker.NetworkCreate) (docker.NetworkCreateResponse, error) {
	m.recordCall("NetworkCreate")
	m.mu.Lock()
	defer m.mu.Unlock()

	id := fmt.Sprintf("network-%s-%d", name, time.Now().UnixNano())
	newNet := network.Summary{
		Name:    name,
		ID:      id,
		Driver:  options.Driver,
		Scope:   "local",
		IPAM:    network.IPAM{Config: options.IPAM.Config},
		Created: time.Now(),
	}
	m.Networks = append(m.Networks, newNet)
	return docker.NetworkCreateResponse{ID: id}, nil
}

func (m *MockDockerClient) NetworkRemove(ctx context.Context, networkID string) error {
	m.recordCall("NetworkRemove")
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, n := range m.Networks {
		if n.ID == networkID || n.Name == networkID {
			m.Networks = append(m.Networks[:i], m.Networks[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("network not found: %s", networkID)
}

func (m *MockDockerClient) NetworkInspect(ctx context.Context, networkID string, options docker.NetworkInspectOptions) (network.Inspect, error) {
	m.recordCall("NetworkInspect")
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, n := range m.Networks {
		if n.ID == networkID || n.Name == networkID {
			return network.Inspect{
				Name:   n.Name,
				ID:     n.ID,
				Driver: n.Driver,
				Scope:  n.Scope,
				IPAM:   n.IPAM,
			}, nil
		}
	}
	return network.Inspect{}, fmt.Errorf("network not found: %s", networkID)
}

// --- VolumeClient ---

func (m *MockDockerClient) VolumeList(ctx context.Context, options volume.ListOptions) (volume.ListResponse, error) {
	m.recordCall("VolumeList")
	m.mu.RLock()
	defer m.mu.RUnlock()
	return volume.ListResponse{Volumes: m.Volumes, Warnings: nil}, nil
}

func (m *MockDockerClient) VolumeRemove(ctx context.Context, volumeID string, force bool) error {
	m.recordCall("VolumeRemove")
	m.mu.Lock()
	defer m.mu.Unlock()

	for i, v := range m.Volumes {
		if v.Name == volumeID {
			m.Volumes = append(m.Volumes[:i], m.Volumes[i+1:]...)
			break
		}
	}
	return nil
}

func (m *MockDockerClient) VolumesPrune(ctx context.Context, pruneFilters filters.Args) (docker.VolumesPruneReport, error) {
	m.recordCall("VolumesPrune")
	return docker.VolumesPruneReport{VolumesDeleted: []string{}, SpaceReclaimed: 0}, nil
}

func (m *MockDockerClient) VolumeCreate(ctx context.Context, options volume.CreateOptions) (volume.Volume, error) {
	m.recordCall("VolumeCreate")
	m.mu.Lock()
	defer m.mu.Unlock()

	newVol := &volume.Volume{
		Name:       options.Name,
		Driver:     options.Driver,
		Mountpoint: "/var/lib/docker/volumes/" + options.Name + "/_data",
		CreatedAt:  time.Now().Format(time.RFC3339),
		Labels:     options.Labels,
		Scope:      "local",
	}
	m.Volumes = append(m.Volumes, newVol)
	return *newVol, nil
}

func (m *MockDockerClient) VolumeInspect(ctx context.Context, volumeID string) (volume.Volume, error) {
	m.recordCall("VolumeInspect")
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, v := range m.Volumes {
		if v.Name == volumeID {
			return *v, nil
		}
	}
	return volume.Volume{}, fmt.Errorf("volume not found: %s", volumeID)
}

// --- EventsClient ---

func (m *MockDockerClient) Events(ctx context.Context, options docker.EventsOptions) (<-chan events.Message, <-chan error) {
	m.recordCall("Events")
	return m.EventCh, m.ErrorCh
}

// EmitEvent sends an event to the event channel.
func (m *MockDockerClient) EmitEvent(event events.Message) {
	select {
	case m.EventCh <- event:
	default:
		// Channel full, drop event
	}
}

// EmitError sends an error to the error channel.
func (m *MockDockerClient) EmitError(err error) {
	select {
	case m.ErrorCh <- err:
	default:
	}
}

// compile-time interface checks
var _ docker.DockerClient = (*MockDockerClient)(nil)
var _ docker.SystemClient = (*MockDockerClient)(nil)
var _ docker.ContainerClient = (*MockDockerClient)(nil)
var _ docker.ImageClient = (*MockDockerClient)(nil)
var _ docker.NetworkClient = (*MockDockerClient)(nil)
var _ docker.VolumeClient = (*MockDockerClient)(nil)
var _ docker.EventsClient = (*MockDockerClient)(nil)
