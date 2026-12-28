package docker

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/volume"
)

func (d *DockerService) UpdateAllImagesCmd(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		images, err := d.api().ImageList(ctx, ImageListOptions{All: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		seen := map[string]bool{}
		count := 0
		var failures []string
		for _, img := range images {
			for _, ref := range imageTags(img) {
				if seen[ref] {
					continue
				}
				seen[ref] = true
				if err := pullImageRef(ctx, d, ref); err != nil {
					failures = append(failures, fmt.Sprintf("%s (%v)", ref, err))
					continue
				}
				count++
			}
		}
		if len(failures) > 0 {
			return ActionResultMsg{Err: fmt.Errorf("updated %d image(s), %d failed: %s", count, len(failures), strings.Join(failures, ", "))}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Updated %d images", count)}
	}
}

func (d *DockerService) RestartAllContainersCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), longOpTimeout)
		defer cancel()
		containers, err := d.api().ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		n := 0
		var failures []string
		for _, c := range containers {
			if c.State == "running" {
				if err := d.api().ContainerRestart(ctx, c.ID, container.StopOptions{}); err != nil {
					failures = append(failures, fmt.Sprintf("%s (%v)", containerLabel(c.Names, c.ID), err))
					continue
				}
				n++
			}
		}
		if len(failures) > 0 {
			return ActionResultMsg{Err: fmt.Errorf("restarted %d container(s), %d failed: %s", n, len(failures), strings.Join(failures, ", "))}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Restarted %d containers", n)}
	}
}

func (d *DockerService) RemoveStoppedContainersCmd(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		containers, err := d.api().ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		n := 0
		var failures []string
		for _, c := range containers {
			// Paused and restarting containers are alive. Without Force the
			// daemon also refuses one that started after the list was read.
			switch c.State {
			case "exited", "created", "dead":
			default:
				continue
			}
			if err := d.api().ContainerRemove(ctx, c.ID, container.RemoveOptions{}); err != nil {
				failures = append(failures, fmt.Sprintf("%s (%v)", containerLabel(c.Names, c.ID), err))
				continue
			}
			n++
		}
		if len(failures) > 0 {
			return ActionResultMsg{Err: fmt.Errorf("removed %d container(s), %d failed: %s", n, len(failures), strings.Join(failures, ", "))}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Removed %d stopped containers", n)}
	}
}

func (d *DockerService) PruneNetworksCmd(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		pruneFilters := filters.NewArgs()
		report, err := d.api().NetworksPrune(ctx, pruneFilters)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Pruned %d networks", len(report.NetworksDeleted))}
	}
}

func (d *DockerService) PruneOrphanVolumesCmd(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		vols, err := d.api().VolumeList(ctx, volume.ListOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		containers, err := d.api().ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		used := map[string]bool{}
		for _, c := range containers {
			for _, m := range c.Mounts {
				if m.Type == "volume" && m.Name != "" {
					used[m.Name] = true
				}
			}
		}
		n := 0
		var failures []string
		for _, v := range vols.Volumes {
			if !used[v.Name] {
				if err := d.api().VolumeRemove(ctx, v.Name, false); err != nil {
					failures = append(failures, fmt.Sprintf("%s (%v)", v.Name, err))
					continue
				}
				n++
			}
		}
		if len(failures) > 0 {
			return ActionResultMsg{Err: fmt.Errorf("pruned %d orphan volume(s), %d failed: %s", n, len(failures), strings.Join(failures, ", "))}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Pruned %d orphan volumes", n)}
	}
}

// pullImageRef pulls a single image reference, discarding the stream.
func pullImageRef(ctx context.Context, d *DockerService, ref string) error {
	rc, err := d.api().ImagePull(ctx, ref, ImagePullOptions{})
	if err != nil {
		return err
	}
	defer closeWithLog(rc)
	return drainPull(rc)
}

func containerLabel(names []string, id string) string {
	if len(names) > 0 {
		return strings.TrimPrefix(names[0], "/")
	}
	return id
}
