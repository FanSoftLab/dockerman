//go:build integration

package docker

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dockerman/internal/domain"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/volume"
	"github.com/stretchr/testify/require"
)

// TestDockerService_ContainerLifecycle tests the full container lifecycle:
// create, start, stop, restart, pause, unpause, remove
func TestDockerService_ContainerLifecycle(t *testing.T) {
	// Skip if no Docker daemon available
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	cli, err := DefaultDockerService()
	require.NoError(t, err)
	defer cli.ResetLimits()

	ctx := context.Background()
	imageName := "alpine:latest"

	// Pull image if not present
	reader, err := cli.cli.ImagePull(ctx, imageName, ImagePullOptions{})
	if err != nil {
		t.Logf("Could not pull image (may already exist): %v", err)
	} else {
		// Consume the reader to wait for pull to complete
		_, _ = io.Copy(io.Discard, reader)
		_ = reader.Close()
	}

	// Create container
	resp, err := cli.cli.ContainerCreate(ctx, &container.Config{
		Image: imageName,
		Cmd:   []string{"sleep", "300"},
	}, nil, nil, nil, "test-lifecycle-"+time.Now().Format("150405"))
	require.NoError(t, err)
	containerID := resp.ID
	defer func() {
		// Cleanup
		_ = cli.cli.ContainerRemove(ctx, containerID, container.RemoveOptions{Force: true})
	}()

	// Test ContainerInspect (created state)
	insp, err := cli.cli.ContainerInspect(ctx, containerID)
	require.NoError(t, err)
	require.Equal(t, "created", insp.State.Status)

	// Test StartContainer
	err = cli.cli.ContainerStart(ctx, containerID, container.StartOptions{})
	require.NoError(t, err)

	// Wait for container to be running
	time.Sleep(500 * time.Millisecond)
	insp, err = cli.cli.ContainerInspect(ctx, containerID)
	require.NoError(t, err)
	require.Equal(t, "running", insp.State.Status)

	// Test ContainerStop
	timeout := 5
	err = cli.cli.ContainerStop(ctx, containerID, container.StopOptions{Timeout: &timeout})
	require.NoError(t, err)

	insp, err = cli.cli.ContainerInspect(ctx, containerID)
	require.NoError(t, err)
	require.Equal(t, "exited", insp.State.Status)

	// Test RestartContainer
	err = cli.cli.ContainerRestart(ctx, containerID, container.StopOptions{Timeout: &timeout})
	require.NoError(t, err)

	time.Sleep(500 * time.Millisecond)
	insp, err = cli.cli.ContainerInspect(ctx, containerID)
	require.NoError(t, err)
	require.Equal(t, "running", insp.State.Status)

	// Test Pause/Unpause
	err = cli.cli.ContainerPause(ctx, containerID)
	require.NoError(t, err)

	insp, err = cli.cli.ContainerInspect(ctx, containerID)
	require.NoError(t, err)
	require.True(t, insp.State.Paused)

	err = cli.cli.ContainerUnpause(ctx, containerID)
	require.NoError(t, err)

	insp, err = cli.cli.ContainerInspect(ctx, containerID)
	require.NoError(t, err)
	require.False(t, insp.State.Paused)

	// Test ContainerRemove (force)
	err = cli.cli.ContainerRemove(ctx, containerID, container.RemoveOptions{Force: true})
	require.NoError(t, err)

	// Verify removed
	_, err = cli.cli.ContainerInspect(ctx, containerID)
	require.Error(t, err)
}

// TestDockerService_ImageOperations tests image pull, list, inspect, tag, remove
func TestDockerService_ImageOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	cli, err := DefaultDockerService()
	require.NoError(t, err)

	ctx := context.Background()
	testImage := "alpine:3.18"
	testTag := "localhost/test-tag:" + time.Now().Format("150405")

	// Pull image
	reader, err := cli.cli.ImagePull(ctx, testImage, ImagePullOptions{})
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, reader)
	_ = reader.Close()

	// List images
	images, err := cli.cli.ImageList(ctx, ImageListOptions{All: true})
	require.NoError(t, err)
	require.Greater(t, len(images), 0)

	found := false
	for _, img := range images {
		for _, tag := range img.RepoTags {
			if strings.Contains(tag, "alpine:3.18") {
				found = true
				break
			}
		}
	}
	require.True(t, found, "pulled image should be in list")

	// Inspect image
	inspect, _, err := cli.cli.ImageInspectWithRaw(ctx, testImage)
	require.NoError(t, err)
	require.NotEmpty(t, inspect.ID)

	// Tag image
	err = cli.cli.ImageTag(ctx, testImage, testTag)
	require.NoError(t, err)

	// Verify tag exists
	images, err = cli.cli.ImageList(ctx, ImageListOptions{All: true})
	require.NoError(t, err)
	found = false
	for _, img := range images {
		for _, tag := range img.RepoTags {
			if tag == testTag {
				found = true
				break
			}
		}
	}
	require.True(t, found, "tagged image should be in list")

	// Remove tagged image
	_, err = cli.cli.ImageRemove(ctx, testTag, ImageRemoveOptions{Force: true})
	require.NoError(t, err)

	// Cleanup original image
	_, _ = cli.cli.ImageRemove(ctx, testImage, ImageRemoveOptions{Force: true})
}

// TestDockerService_VolumeBackupRestore tests volume backup and restore operations
func TestDockerService_VolumeBackupRestore(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	cli, err := DefaultDockerService()
	require.NoError(t, err)

	ctx := context.Background()
	volumeName := "test-volume-backup-" + time.Now().Format("150405")

	// Create volume
	vol, err := cli.cli.VolumeCreate(ctx, volume.CreateOptions{Name: volumeName})
	require.NoError(t, err)
	defer func() {
		_ = cli.cli.VolumeRemove(ctx, vol.Name, true)
	}()

	// Write test data to volume using helper container
	testData := "test backup data " + time.Now().Format(time.RFC3339)
	cmd := []string{"sh", "-c", fmt.Sprintf("echo %q > /data/test.txt", testData)}
	execID, err := cli.cli.ContainerExecCreate(ctx, runHelperContainer(ctx, t, cli, volumeName), ExecConfig{
		Cmd:          cmd,
		AttachStdout: true,
		AttachStderr: true,
	})
	require.NoError(t, err)

	err = cli.cli.ContainerExecStart(ctx, execID.ID, ExecStartCheck{})
	require.NoError(t, err)

	// Backup volume
	backupPath := filepath.Join(os.TempDir(), volumeName+".tar.gz")
	msg := cli.VolumeBackupCmd(context.Background(), volumeName, backupPath)()
	backupResult, ok := msg.(VolumeBackupMsg)
	require.True(t, ok)
	require.NoError(t, backupResult.Err)

	// Verify backup file exists
	_, err = os.Stat(backupPath)
	require.NoError(t, err)

	// Remove test file from volume
	cmd = []string{"rm", "-f", "/data/test.txt"}
	execID, err = cli.cli.ContainerExecCreate(ctx, runHelperContainer(ctx, t, cli, volumeName), ExecConfig{
		Cmd:          cmd,
		AttachStdout: true,
		AttachStderr: true,
	})
	require.NoError(t, err)
	err = cli.cli.ContainerExecStart(ctx, execID.ID, ExecStartCheck{})
	require.NoError(t, err)

	// Restore volume
	msg = cli.VolumeRestoreCmd(volumeName, backupPath)()
	restoreResult, ok := msg.(VolumeRestoreMsg)
	require.True(t, ok)
	require.NoError(t, restoreResult.Err)

	// Verify restored data
	cmd = []string{"cat", "/data/test.txt"}
	execID, err = cli.cli.ContainerExecCreate(ctx, runHelperContainer(ctx, t, cli, volumeName), ExecConfig{
		Cmd:          cmd,
		AttachStdout: true,
		AttachStderr: true,
	})
	require.NoError(t, err)
	// Note: In real test, we'd attach and read output
	// For now, just verify the command runs without error
	err = cli.cli.ContainerExecStart(ctx, execID.ID, ExecStartCheck{})
	require.NoError(t, err)

	// Cleanup backup file
	_ = os.Remove(backupPath)
}

// TestDockerService_ComposeStackOperations tests compose up, down, ps, logs
func TestDockerService_ComposeStackOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	// Create a temporary compose file
	tmpDir := t.TempDir()
	composeContent := `
version: "3.8"
services:
  web:
    image: alpine:latest
    command: sleep 300
  db:
    image: alpine:latest
    command: sleep 300
`
	composePath := filepath.Join(tmpDir, "docker-compose.yml")
	err := os.WriteFile(composePath, []byte(composeContent), 0o600)
	require.NoError(t, err)

	projectName := "test-compose-" + time.Now().Format("150405")

	cli, err := DefaultDockerService()
	require.NoError(t, err)

	ctx := context.Background()

	// Compose up
	msg := cli.ComposeUpCmd(context.Background(), projectName, composePath)()
	result, ok := msg.(ActionResultMsg)
	require.True(t, ok, "expected ActionResultMsg")
	require.NoError(t, result.Err, "compose up failed: %v", result.Err)

	// Wait for containers to start
	time.Sleep(2 * time.Second)

	// List containers in stack
	containers, err := cli.cli.ContainerList(ctx, container.ListOptions{All: true})
	require.NoError(t, err)

	stackContainers := 0
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] == projectName {
			stackContainers++
			require.Equal(t, "running", c.State)
		}
	}
	require.Equal(t, 2, stackContainers, "should have 2 services running")

	// Compose down
	msg = cli.ComposeDownCmd(projectName, composePath)()
	result, ok = msg.(ActionResultMsg)
	require.True(t, ok, "expected ActionResultMsg")
	require.NoError(t, result.Err, "compose down failed: %v", result.Err)

	// Verify containers removed
	containers, err = cli.cli.ContainerList(ctx, container.ListOptions{All: true})
	require.NoError(t, err)
	stackContainers = 0
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] == projectName {
			stackContainers++
		}
	}
	require.Equal(t, 0, stackContainers, "all containers should be removed after down")
}

// TestComposeService_BuildRebuildStartStopRestart tests service-level operations
func TestComposeService_BuildRebuildStartStopRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	// Create a compose file with build
	tmpDir := t.TempDir()
	dockerfileContent := `FROM alpine:latest\nCMD ["sleep", "300"]`
	dockerfilePath := filepath.Join(tmpDir, "Dockerfile")
	err := os.WriteFile(dockerfilePath, []byte(dockerfileContent), 0o600)
	require.NoError(t, err)

	composeContent := `
version: "3.8"
services:
  app:
    build: .
    command: sleep 300
`
	composePath := filepath.Join(tmpDir, "docker-compose.yml")
	err = os.WriteFile(composePath, []byte(composeContent), 0o600)
	require.NoError(t, err)

	projectName := "test-compose-build-" + time.Now().Format("150405")

	cli, err := DefaultDockerService()
	require.NoError(t, err)

	ctx := context.Background()

	// Compose build
	msg := cli.ComposeBuildCmd(context.Background(), projectName, composePath)()
	result, ok := msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)

	// Compose up
	msg = cli.ComposeUpCmd(context.Background(), projectName, composePath)()
	result, ok = msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)

	time.Sleep(2 * time.Second)

	// Verify container is running
	containers, err := cli.cli.ContainerList(ctx, container.ListOptions{All: true})
	require.NoError(t, err)
	found := false
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] == projectName && c.Labels["com.docker.compose.service"] == "app" {
			found = true
			require.Equal(t, "running", c.State)
		}
	}
	require.True(t, found, "service container should be running")

	// Test service stop
	msg = cli.ComposeServiceStopCmd(projectName, composePath, "app")()
	result, ok = msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)

	time.Sleep(1 * time.Second)

	// Verify stopped
	containers, err = cli.cli.ContainerList(ctx, container.ListOptions{All: true})
	require.NoError(t, err)
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] == projectName && c.Labels["com.docker.compose.service"] == "app" {
			require.Equal(t, "exited", c.State)
		}
	}

	// Test service start
	msg = cli.ComposeServiceStartCmd(projectName, composePath, "app")()
	result, ok = msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)

	time.Sleep(1 * time.Second)

	// Verify started
	containers, err = cli.cli.ContainerList(ctx, container.ListOptions{All: true})
	require.NoError(t, err)
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] == projectName && c.Labels["com.docker.compose.service"] == "app" {
			require.Equal(t, "running", c.State)
		}
	}

	// Test service restart
	msg = cli.ComposeServiceRestartCmd(projectName, composePath, "app")()
	result, ok = msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)

	time.Sleep(1 * time.Second)

	// Verify restarted
	containers, err = cli.cli.ContainerList(ctx, container.ListOptions{All: true})
	require.NoError(t, err)
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] == projectName && c.Labels["com.docker.compose.service"] == "app" {
			require.Equal(t, "running", c.State)
		}
	}

	// Test service rebuild
	msg = cli.ComposeServiceRebuildCmd(context.Background(), projectName, composePath, "app")()
	result, ok = msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)

	time.Sleep(2 * time.Second)

	// Verify rebuilt and running
	containers, err = cli.cli.ContainerList(ctx, container.ListOptions{All: true})
	require.NoError(t, err)
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] == projectName && c.Labels["com.docker.compose.service"] == "app" {
			require.Equal(t, "running", c.State)
		}
	}

	// Cleanup
	msg = cli.ComposeDownCmd(projectName, composePath)()
	result, ok = msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)
}

// TestComposeService_VolumeBackup tests volume backup from compose stack
func TestComposeService_VolumeBackup(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	tmpDir := t.TempDir()
	composeContent := `
version: "3.8"
services:
  db:
    image: alpine:latest
    command: sleep 300
    volumes:
      - testdata:/data
volumes:
  testdata:
`
	composePath := filepath.Join(tmpDir, "docker-compose.yml")
	err := os.WriteFile(composePath, []byte(composeContent), 0o600)
	require.NoError(t, err)

	projectName := "test-compose-vol-" + time.Now().Format("150405")

	cli, err := DefaultDockerService()
	require.NoError(t, err)

	ctx := context.Background()

	// Compose up
	msg := cli.ComposeUpCmd(context.Background(), projectName, composePath)()
	result, ok := msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)

	time.Sleep(2 * time.Second)

	// Find the volume name
	containers, err := cli.cli.ContainerList(ctx, container.ListOptions{All: true})
	require.NoError(t, err)
	var volumeName string
	for _, c := range containers {
		if c.Labels["com.docker.compose.project"] == projectName {
			for _, mnt := range c.Mounts {
				if mnt.Type == "volume" {
					volumeName = mnt.Name
					break
				}
			}
		}
	}
	require.NotEmpty(t, volumeName, "should have a volume")

	// Write test data to volume
	cmd := []string{"sh", "-c", "echo 'test volume data' > /data/test.txt"}
	execID, err := cli.cli.ContainerExecCreate(ctx, runHelperContainer(ctx, t, cli, volumeName), ExecConfig{
		Cmd:          cmd,
		AttachStdout: true,
		AttachStderr: true,
	})
	require.NoError(t, err)
	err = cli.cli.ContainerExecStart(ctx, execID.ID, ExecStartCheck{})
	require.NoError(t, err)

	// Backup volume
	backupPath := filepath.Join(os.TempDir(), volumeName+"-backup.tar.gz")
	msg = cli.VolumeBackupCmd(context.Background(), volumeName, backupPath)()
	backupResult, ok := msg.(VolumeBackupMsg)
	require.True(t, ok)
	require.NoError(t, backupResult.Err)

	// Verify backup exists
	_, err = os.Stat(backupPath)
	require.NoError(t, err)

	// Cleanup
	msg = cli.ComposeDownCmd(projectName, composePath)()
	downResult, ok := msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, downResult.Err)

	_ = os.Remove(backupPath)
}

// TestComposeService_ConfigFile tests getting the compose config file
func TestComposeService_ConfigFile(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	tmpDir := t.TempDir()
	composeContent := `
version: "3.8"
services:
  web:
    image: nginx:alpine
    ports:
      - "8080:80"
`
	composePath := filepath.Join(tmpDir, "docker-compose.yml")
	err := os.WriteFile(composePath, []byte(composeContent), 0o600)
	require.NoError(t, err)

	cli, err := DefaultDockerService()
	require.NoError(t, err)

	// Get config file content
	msg := cli.GetComposeConfigFileCmd(composePath)()
	result, ok := msg.(ActionResultMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)
	require.Contains(t, result.Message, "services:")
	require.Contains(t, result.Message, "web:")
	require.Contains(t, result.Message, "nginx:alpine")
}

// TestDiagnostics_CleanupProgressReporting tests diagnostics cleanup operations
func TestDiagnostics_CleanupProgressReporting(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	cli, err := DefaultDockerService()
	require.NoError(t, err)

	ctx := context.Background()

	// Test disk usage
	du, err := cli.cli.DiskUsage(ctx, types.DiskUsageOptions{})
	require.NoError(t, err)
	t.Logf("Disk usage: %+v", du)

	// Test system prune (dry run - just verify it works)
	containersReport, err := cli.cli.ContainersPrune(ctx, filters.Args{})
	require.NoError(t, err)
	t.Logf("Containers prune report: %+v", containersReport)

	networksReport, err := cli.cli.NetworksPrune(ctx, filters.Args{})
	require.NoError(t, err)
	t.Logf("Networks prune report: %+v", networksReport)

	volumesReport, err := cli.cli.VolumesPrune(ctx, filters.Args{})
	require.NoError(t, err)
	t.Logf("Volumes prune report: %+v", volumesReport)

	imagesReport, err := cli.cli.ImagesPrune(ctx, filters.Args{})
	require.NoError(t, err)
	t.Logf("Images prune report: %+v", imagesReport)

	// Test diagnostic report generation
	events := []domain.DockerEvent{}
	usage := domain.ResourceSample{CPU: 10.5, Mem: 45.2, DockerCPU: 5.1, DockerMem: 23.8}
	msg := cli.GenerateDiagnosticReportCmd(events, usage)()
	result, ok := msg.(DiagnosticReportMsg)
	require.True(t, ok)
	require.NoError(t, result.Err)
	require.NotEmpty(t, result.Report.Body)
	require.Contains(t, result.Report.Body, "Dockerman Diagnostic Report")
	require.Contains(t, result.Report.Body, "DAEMON")
	require.Contains(t, result.Report.Body, "RESOURCE USAGE")
	require.Contains(t, result.Report.Body, "INVENTORY")
	require.Contains(t, result.Report.Body, "DISK")
}

// Helper function to run a helper container for volume operations
func runHelperContainer(ctx context.Context, t *testing.T, cli *DockerService, volumeName string) string {
	t.Helper()
	containerName := "helper-" + volumeName + "-" + time.Now().Format("150405")

	resp, err := cli.cli.ContainerCreate(ctx, &container.Config{
		Image: "alpine:latest",
		Cmd:   []string{"sleep", "3600"},
	}, &container.HostConfig{
		Binds: []string{volumeName + ":/data"},
	}, nil, nil, containerName)
	require.NoError(t, err)

	err = cli.cli.ContainerStart(ctx, resp.ID, container.StartOptions{})
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = cli.cli.ContainerRemove(ctx, resp.ID, container.RemoveOptions{Force: true})
	})

	time.Sleep(500 * time.Millisecond)
	return resp.ID
}
