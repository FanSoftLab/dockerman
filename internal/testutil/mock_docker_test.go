package testutil

import (
	"context"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"

	"dockerman/internal/docker"
)

func TestNewMockDockerClient(t *testing.T) {
	mock := NewMockDockerClient()
	if mock == nil {
		t.Fatal("NewMockDockerClient() returned nil")
	}

	if mock.SystemInfo.Name != "test-host" {
		t.Errorf("Expected SystemInfo.Name to be 'test-host', got %q", mock.SystemInfo.Name)
	}

	if len(mock.Containers) != 2 {
		t.Errorf("Expected 2 containers, got %d", len(mock.Containers))
	}

	if len(mock.Images) != 2 {
		t.Errorf("Expected 2 images, got %d", len(mock.Images))
	}

	if len(mock.Networks) != 2 {
		t.Errorf("Expected 2 networks, got %d", len(mock.Networks))
	}

	if len(mock.Volumes) != 2 {
		t.Errorf("Expected 2 volumes, got %d", len(mock.Volumes))
	}
}

func TestMockDockerClient_ContainerList(t *testing.T) {
	mock := NewMockDockerClient()

	containers, err := mock.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		t.Fatalf("ContainerList failed: %v", err)
	}
	if len(containers) != 2 {
		t.Errorf("Expected 2 containers (all), got %d", len(containers))
	}

	containers, err = mock.ContainerList(context.Background(), container.ListOptions{All: false})
	if err != nil {
		t.Fatalf("ContainerList failed: %v", err)
	}
	if len(containers) != 2 {
		t.Errorf("Expected 2 running containers, got %d", len(containers))
	}
}

func TestMockDockerClient_ImageList(t *testing.T) {
	mock := NewMockDockerClient()

	images, err := mock.ImageList(context.Background(), docker.ImageListOptions{All: true})
	if err != nil {
		t.Fatalf("ImageList failed: %v", err)
	}
	if len(images) != 2 {
		t.Errorf("Expected 2 images, got %d", len(images))
	}
}

func TestMockDockerClient_NetworkList(t *testing.T) {
	mock := NewMockDockerClient()

	networks, err := mock.NetworkList(context.Background(), docker.NetworkListOptions{})
	if err != nil {
		t.Fatalf("NetworkList failed: %v", err)
	}
	if len(networks) != 2 {
		t.Errorf("Expected 2 networks, got %d", len(networks))
	}
}

func TestMockDockerClient_VolumeList(t *testing.T) {
	mock := NewMockDockerClient()

	volumes, err := mock.VolumeList(context.Background(), volume.ListOptions{})
	if err != nil {
		t.Fatalf("VolumeList failed: %v", err)
	}
	if len(volumes.Volumes) != 2 {
		t.Errorf("Expected 2 volumes, got %d", len(volumes.Volumes))
	}
}

func TestMockDockerClient_Info(t *testing.T) {
	mock := NewMockDockerClient()

	info, err := mock.Info(context.Background())
	if err != nil {
		t.Fatalf("Info failed: %v", err)
	}
	if info.Name != "test-host" {
		t.Errorf("Expected host name 'test-host', got %q", info.Name)
	}
}

func TestMockDockerClient_DiskUsage(t *testing.T) {
	mock := NewMockDockerClient()

	du, err := mock.DiskUsage(context.Background(), types.DiskUsageOptions{})
	if err != nil {
		t.Fatalf("DiskUsage failed: %v", err)
	}
	if du.LayersSize != 500000000 {
		t.Errorf("Expected LayersSize 500000000, got %d", du.LayersSize)
	}
}

func TestMockDockerClient_ContainerInspect(t *testing.T) {
	mock := NewMockDockerClient()

	inspect, err := mock.ContainerInspect(context.Background(), "abc123def456")
	if err != nil {
		t.Fatalf("ContainerInspect failed: %v", err)
	}
	if inspect.ID != "abc123def4567890abc123def4567890abc123def4567890abc123def4567890" {
		t.Errorf("Expected container ID, got %q", inspect.ID)
	}
}

func TestMockDockerClient_CallTracking(t *testing.T) {
	mock := NewMockDockerClient()

	_, _ = mock.Info(context.Background())
	_, _ = mock.ContainerList(context.Background(), container.ListOptions{All: true})
	_, _ = mock.ImageList(context.Background(), docker.ImageListOptions{All: true})

	calls := mock.GetCalls()
	if len(calls) != 3 {
		t.Errorf("Expected 3 calls, got %d: %v", len(calls), calls)
	}

	expectedCalls := []string{"Info", "ContainerList", "ImageList"}
	for i, expected := range expectedCalls {
		if calls[i] != expected {
			t.Errorf("Call %d: expected %q, got %q", i, expected, calls[i])
		}
	}
}

func TestMockDockerClient_ContainerLifecycle(t *testing.T) {
	mock := NewMockDockerClient()

	// Create container using the actual signature
	resp, err := mock.ContainerCreate(
		context.Background(),
		&container.Config{Image: "nginx:latest"},
		&container.HostConfig{},
		nil, // networkingConfig
		nil, // platform
		"test-container",
	)
	if err != nil {
		t.Fatalf("ContainerCreate failed: %v", err)
	}
	if resp.ID == "" {
		t.Error("Expected container ID in response")
	}

	// Verify it's in the list
	containers, err := mock.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		t.Fatalf("ContainerList failed: %v", err)
	}
	found := false
	for _, c := range containers {
		if c.ID == resp.ID {
			found = true
			break
		}
	}
	if !found {
		t.Error("Created container not found in list")
	}

	// Start the container
	err = mock.ContainerStart(context.Background(), resp.ID, container.StartOptions{})
	if err != nil {
		t.Fatalf("ContainerStart failed: %v", err)
	}

	// Stop the container
	err = mock.ContainerStop(context.Background(), resp.ID, container.StopOptions{})
	if err != nil {
		t.Fatalf("ContainerStop failed: %v", err)
	}

	// Remove the container
	err = mock.ContainerRemove(context.Background(), resp.ID, container.RemoveOptions{Force: true})
	if err != nil {
		t.Fatalf("ContainerRemove failed: %v", err)
	}

	// Verify it's gone
	containers, err = mock.ContainerList(context.Background(), container.ListOptions{All: true})
	if err != nil {
		t.Fatalf("ContainerList failed: %v", err)
	}
	for _, c := range containers {
		if c.ID == resp.ID {
			t.Error("Removed container still in list")
		}
	}
}
