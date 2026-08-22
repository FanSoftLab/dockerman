package docker

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/volume"
)

func (d *DockerService) UpdateAllImagesCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		images, err := d.cli.ImageList(ctx, types.ImageListOptions{All: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		seen := map[string]bool{}
		var lastErr error
		count := 0
		for _, img := range images {
			repo := ""
			if len(img.RepoTags) > 0 && img.RepoTags[0] != "<none>:<none>" {
				repo = img.RepoTags[0]
			} else if len(img.RepoDigests) > 0 {
				repo = strings.Split(img.RepoDigests[0], "@")[0]
			}
			if repo == "" || seen[repo] {
				continue
			}
			seen[repo] = true
			if err := pullImageRef(ctx, d, repo); err != nil {
				lastErr = err
			} else {
				count++
			}
		}
		if lastErr != nil {
			return ActionResultMsg{Err: fmt.Errorf("updated %d images; last error: %w", count, lastErr)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Updated %d images", count)}
	}
}

func (d *DockerService) RestartAllContainersCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		n := 0
		for _, c := range containers {
			if c.State == "running" {
				if err := d.cli.ContainerRestart(ctx, c.ID, container.StopOptions{}); err == nil {
					n++
				}
			}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Restarted %d containers", n)}
	}
}

func (d *DockerService) RemoveStoppedContainersCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		n := 0
		for _, c := range containers {
			if c.State != "running" {
				if err := d.cli.ContainerRemove(ctx, c.ID, container.RemoveOptions{Force: true}); err == nil {
					n++
				}
			}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Removed %d stopped containers", n)}
	}
}

func (d *DockerService) PruneNetworksCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		pruneFilters := filters.NewArgs()
		report, err := d.cli.NetworksPrune(ctx, pruneFilters)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Pruned %d networks", len(report.NetworksDeleted))}
	}
}

func (d *DockerService) PruneOrphanVolumesCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ActionResultMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		vols, err := d.cli.VolumeList(ctx, volume.ListOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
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
		for _, v := range vols.Volumes {
			if !used[v.Name] {
				if err := d.cli.VolumeRemove(ctx, v.Name, false); err == nil {
					n++
				}
			}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Pruned %d orphan volumes", n)}
	}
}

// pullImageRef pulls a single image reference, discarding the stream.
func pullImageRef(ctx context.Context, d *DockerService, ref string) error {
	rc, err := d.cli.ImagePull(ctx, ref, types.ImagePullOptions{})
	if err != nil {
		return err
	}
	defer closeWithLog(rc)
	_, _ = io.Copy(io.Discard, rc)
	return nil
}
