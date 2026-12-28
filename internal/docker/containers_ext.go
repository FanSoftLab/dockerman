package docker

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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
		if err := d.api().ContainerPause(ctx, id); err != nil {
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
		if err := d.api().ContainerUnpause(ctx, id); err != nil {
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
		if err := d.api().ContainerRename(ctx, id, newName); err != nil {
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
		ctx, cancel := context.WithTimeout(context.Background(), longOpTimeout)
		defer cancel()
		ref := repo
		if tag != "" {
			ref = repo + ":" + tag
		}
		resp, err := d.api().ContainerCommit(ctx, id, container.CommitOptions{Reference: ref})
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
		insp, err := d.api().ContainerInspect(ctx, id)
		if err != nil {
			return ContainerActionMsg{Action: "clone", Err: err}
		}
		cloneName := strings.TrimPrefix(insp.Name, "/") + "-clone"
		created, err := d.api().ContainerCreate(ctx, insp.Config, insp.HostConfig, endpointsFor(insp, false), nil, cloneName)
		if err != nil {
			return ContainerActionMsg{Action: "clone", Err: err}
		}
		if err := d.api().ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
			_ = d.api().ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true})
			return ContainerActionMsg{Action: "clone", Err: err}
		}
		return ContainerActionMsg{Action: "clone", Message: fmt.Sprintf("Cloned into %s", cloneName)}
	}
}

// ContainerRecreateCmd replaces a container with a new one that has the same
// configuration. The old container is removed only after the new one runs, so
// a failure (missing image, busy port) puts the old one back.
func (d *DockerService) ContainerRecreateCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "recreate", Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), longOpTimeout)
		defer cancel()
		name, err := d.recreateContainer(ctx, id)
		if err != nil {
			return ContainerActionMsg{Action: "recreate", Err: err}
		}
		return ContainerActionMsg{Action: "recreate", Message: fmt.Sprintf("Recreated container %s", name)}
	}
}

func (d *DockerService) recreateContainer(ctx context.Context, id string) (string, error) {
	cli := d.api()
	insp, err := cli.ContainerInspect(ctx, id)
	if err != nil {
		return "", err
	}
	if insp.ContainerJSONBase == nil || insp.HostConfig == nil {
		return "", fmt.Errorf("incomplete container configuration")
	}
	name := strings.TrimPrefix(insp.Name, "/")
	wasRunning := insp.State != nil && insp.State.Running

	hostCfg := *insp.HostConfig
	hostCfg.Binds = append(append([]string(nil), hostCfg.Binds...), anonymousVolumeBinds(insp)...)

	created, err := cli.ContainerCreate(ctx, insp.Config, &hostCfg, endpointsFor(insp, true), nil, name+"-recreate")
	if err != nil {
		return "", fmt.Errorf("create the new container: %w (the old one is unchanged)", err)
	}
	discardNew := func() {
		_ = cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true})
	}
	if err := cli.ContainerStop(ctx, id, container.StopOptions{}); err != nil {
		discardNew()
		return "", fmt.Errorf("stop the old container: %w", err)
	}
	if err := cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
		if hostCfg.AutoRemove {
			// Stopping an auto-remove container deleted it. Its replacement is
			// the only copy of the configuration left.
			return "", fmt.Errorf("start %s: %w (the old auto-remove container is gone, the new one is kept)", name+"-recreate", err)
		}
		discardNew()
		if wasRunning {
			if serr := cli.ContainerStart(ctx, id, container.StartOptions{}); serr != nil {
				return "", fmt.Errorf("start the new container: %w; restart of the old one failed: %w", err, serr)
			}
		}
		return "", fmt.Errorf("start the new container: %w (the old one is restored)", err)
	}
	if err := cli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true}); err != nil && !hostCfg.AutoRemove {
		return "", fmt.Errorf("the new container runs as %s, but the old one was not removed: %w", name+"-recreate", err)
	}
	if err := cli.ContainerRename(ctx, created.ID, name); err != nil {
		return "", fmt.Errorf("the new container runs as %s, but the rename failed: %w", name+"-recreate", err)
	}
	return name, nil
}

// anonymousVolumeBinds returns binds for volumes that exist only as mounts of
// the container. Without them the new container gets empty volumes.
func anonymousVolumeBinds(insp container.InspectResponse) []string {
	declared := map[string]bool{}
	for _, b := range insp.HostConfig.Binds {
		if parts := strings.Split(b, ":"); len(parts) > 1 {
			declared[parts[1]] = true
		}
	}
	for _, mnt := range insp.HostConfig.Mounts {
		declared[mnt.Target] = true
	}
	var binds []string
	for _, mnt := range insp.Mounts {
		if mnt.Type != "volume" || mnt.Name == "" || declared[mnt.Destination] {
			continue
		}
		bind := mnt.Name + ":" + mnt.Destination
		if !mnt.RW {
			bind += ":ro"
		}
		binds = append(binds, bind)
	}
	return binds
}

// endpointsFor copies the user-set part of the network attachments. The rest
// (addresses, endpoint IDs) belongs to the old container. A static IP is kept
// only for a replacement: two running containers cannot share it.
func endpointsFor(insp container.InspectResponse, keepIP bool) *network.NetworkingConfig {
	if insp.NetworkSettings == nil || len(insp.NetworkSettings.Networks) == 0 {
		return nil
	}
	out := make(map[string]*network.EndpointSettings, len(insp.NetworkSettings.Networks))
	for name, ep := range insp.NetworkSettings.Networks {
		if ep == nil {
			continue
		}
		cp := &network.EndpointSettings{Links: ep.Links, DriverOpts: ep.DriverOpts}
		for _, alias := range ep.Aliases {
			// The daemon adds the short container ID as an alias.
			if insp.ContainerJSONBase == nil || len(alias) != 12 || !strings.HasPrefix(insp.ID, alias) {
				cp.Aliases = append(cp.Aliases, alias)
			}
		}
		if keepIP {
			cp.IPAMConfig = ep.IPAMConfig
		}
		out[name] = cp
	}
	return &network.NetworkingConfig{EndpointsConfig: out}
}

func (d *DockerService) ContainerExportCmd(ctx context.Context, id, path string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerActionMsg{Action: "export", Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		reader, err := d.api().ContainerExport(ctx, id)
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
		err = writeWhole(path, 0o600, func(w io.Writer) error {
			_, err := io.Copy(w, reader)
			return err
		})
		if err != nil {
			return ContainerActionMsg{Action: "export", Err: err}
		}
		return ContainerActionMsg{Action: "export", Message: fmt.Sprintf("Exported container to %s", path)}
	}
}
