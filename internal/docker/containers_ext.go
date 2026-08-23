package docker

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
)

// ContainerActionMsg is a generic result for container lifecycle operations.
type ContainerActionMsg struct {
	Action  string
	Message string
	Err     error
}

func (d *DockerService) ContainerPauseCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "pause", Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := d.cli.ContainerPause(ctx, id); err != nil {
			return ContainerActionMsg{Action: "pause", Err: err}
		}
		return ContainerActionMsg{Action: "pause", Message: "Paused container " + id}
	}
}

func (d *DockerService) ContainerUnpauseCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "unpause", Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := d.cli.ContainerUnpause(ctx, id); err != nil {
			return ContainerActionMsg{Action: "unpause", Err: err}
		}
		return ContainerActionMsg{Action: "unpause", Message: "Unpaused container " + id}
	}
}

func (d *DockerService) ContainerRenameCmd(id, newName string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "rename", Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := d.cli.ContainerRename(ctx, id, newName); err != nil {
			return ContainerActionMsg{Action: "rename", Err: err}
		}
		return ContainerActionMsg{Action: "rename", Message: fmt.Sprintf("Renamed container to %s", newName)}
	}
}

func (d *DockerService) ContainerCommitCmd(id, repo, tag string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "commit", Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ref := repo
		if tag != "" {
			ref = repo + ":" + tag
		}
		resp, err := d.cli.ContainerCommit(ctx, id, container.CommitOptions{Reference: ref})
		if err != nil {
			return ContainerActionMsg{Action: "commit", Err: err}
		}
		return ContainerActionMsg{Action: "commit", Message: fmt.Sprintf("Committed to image %s (id %s)", ref, resp.ID)}
	}
}

func (d *DockerService) ContainerCloneCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "clone", Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		insp, err := d.cli.ContainerInspect(ctx, id)
		if err != nil {
			return ContainerActionMsg{Action: "clone", Err: err}
		}
		cloneName := insp.Name + "-clone"
		if len(cloneName) > 1 && cloneName[0] == '/' {
			cloneName = cloneName[1:] + "-clone"
		}
		netCfg := &network.NetworkingConfig{EndpointsConfig: insp.NetworkSettings.Networks}
		created, err := d.cli.ContainerCreate(ctx, insp.Config, insp.HostConfig, netCfg, nil, cloneName)
		if err != nil {
			return ContainerActionMsg{Action: "clone", Err: err}
		}
		if err := d.cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
			return ContainerActionMsg{Action: "clone", Err: err}
		}
		return ContainerActionMsg{Action: "clone", Message: fmt.Sprintf("Cloned into %s", cloneName)}
	}
}

func (d *DockerService) ContainerRecreateCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "recreate", Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		insp, err := d.cli.ContainerInspect(ctx, id)
		if err != nil {
			return ContainerActionMsg{Action: "recreate", Err: err}
		}
		name := insp.Name
		if len(name) > 0 && name[0] == '/' {
			name = name[1:]
		}
		if err := d.cli.ContainerStop(ctx, id, container.StopOptions{}); err != nil {
			// best effort
			_ = err
		}
		if err := d.cli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true}); err != nil {
			return ContainerActionMsg{Action: "recreate", Err: err}
		}
		created, err := d.cli.ContainerCreate(ctx, insp.Config, insp.HostConfig, nil, nil, name)
		if err != nil {
			return ContainerActionMsg{Action: "recreate", Err: err}
		}
		if err := d.cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
			return ContainerActionMsg{Action: "recreate", Err: err}
		}
		return ContainerActionMsg{Action: "recreate", Message: fmt.Sprintf("Recreated container %s", name)}
	}
}

func (d *DockerService) ContainerExportCmd(id, path string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "export", Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		reader, err := d.cli.ContainerExport(ctx, id)
		if err != nil {
			return ContainerActionMsg{Action: "export", Err: err}
		}
		defer closeWithLog(reader)
		if path == "" {
			path = fmt.Sprintf("%s.tar", id)
		}
		if !filepath.IsAbs(path) {
			wd, _ := os.Getwd()
			path = filepath.Join(wd, path)
		}
		// security: 0600 — a container filesystem snapshot may contain
		// credentials from the image or runtime environment.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return ContainerActionMsg{Action: "export", Err: err}
		}
		defer closeWithLog(f)
		if _, err := io.Copy(f, reader); err != nil {
			return ContainerActionMsg{Action: "export", Err: err}
		}
		return ContainerActionMsg{Action: "export", Message: fmt.Sprintf("Exported container to %s", path)}
	}
}
