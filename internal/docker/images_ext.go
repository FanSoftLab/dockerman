package docker

import "dockerman/internal/domain"

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
)

// ImageHistoryMsg carries parsed docker image history rows. When Silent is set
// the UI populates the workspace tab without opening the inspect modal.
type ImageHistoryMsg struct {
	ImageID string
	History []domain.ImageHistoryEntry
	Silent  bool
	Err     error
}

// ImageLayersMsg carries per-layer size information.
type ImageLayersMsg struct {
	ImageID string
	Layers  []domain.ImageLayer
	Err     error
}

// ContainersUsingImageMsg reports container IDs/names using an image.
type ContainersUsingImageMsg struct {
	ImageID string
	Items   []domain.ContainerItem
	// Silent feeds the Images workspace Containers tab without opening the
	// inspect modal.
	Silent bool
	Err    error
}

// ImageTagMsg is the result of tagging.
type ImageTagMsg struct {
	Err error
}

// ImagePushMsg is the result of a registry push.
type ImagePushMsg struct {
	Output string
	Err    error
}

// ImageSearchMsg carries registry search results.
type ImageSearchMsg struct {
	Results []domain.ImageSearchResult
	Err     error
}

// ImageUpdateMsg is the result of pulling the same repo (update).
type ImageUpdateMsg struct {
	Message string
	Err     error
}

// ImageRemoveMsg is a generic image-removal result for dangling/unused.
type ImageRemoveMsg struct {
	Message string
	Err     error
}

// ImageDetailMsg carries the enriched image detail view. When Silent is set
// the UI populates the workspace tab without opening the inspect modal.
type ImageDetailMsg struct {
	Detail domain.ImageDetail
	Silent bool
	Err    error
}

func (d *DockerService) ImageHistoryCmd(imageID string, silent bool) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ImageHistoryMsg{ImageID: imageID, Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		hist, err := d.api().ImageHistory(ctx, imageID)
		if err != nil {
			return ImageHistoryMsg{ImageID: imageID, Err: err}
		}
		var rows []domain.ImageHistoryEntry
		for _, h := range hist {
			created := ""
			if h.Created != 0 {
				created = time.Unix(h.Created, 0).Format("2006-01-02 15:04")
			}
			cb := h.CreatedBy
			if len(cb) > 200 {
				cb = cb[:200] + "..."
			}
			rows = append(rows, domain.ImageHistoryEntry{
				ID:        h.ID,
				Created:   created,
				CreatedBy: cb,
				Size:      h.Size,
				SizeStr:   formatBytes(h.Size),
				Comment:   h.Comment,
			})
		}
		return ImageHistoryMsg{ImageID: imageID, History: rows, Silent: silent}
	}
}

func (d *DockerService) ImageLayersCmd(imageID string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ImageLayersMsg{ImageID: imageID, Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		// Inspect the image to get its layer IDs, then cross-reference history
		// sizes (best-effort per-layer size attribution).
		insp, _, err := d.api().ImageInspectWithRaw(ctx, imageID)
		if err != nil {
			return ImageLayersMsg{ImageID: imageID, Err: err}
		}
		hist, herr := d.api().ImageHistory(ctx, imageID)
		sizeByID := map[string]int64{}
		if herr == nil {
			for _, h := range hist {
				sizeByID[h.ID] = h.Size
			}
		}
		var layers []domain.ImageLayer
		for i, id := range insp.RootFS.Layers {
			sz := sizeByID[id]
			createdBy := ""
			if herr == nil && i < len(hist) {
				createdBy = hist[i].CreatedBy
				if len(createdBy) > 120 {
					createdBy = createdBy[:120] + "..."
				}
			}
			layers = append(layers, domain.ImageLayer{
				ID:        id,
				Size:      sz,
				SizeStr:   formatBytes(sz),
				CreatedBy: createdBy,
			})
		}
		return ImageLayersMsg{ImageID: imageID, Layers: layers}
	}
}

func (d *DockerService) ContainersUsingImageCmd(imageID string, silent bool) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainersUsingImageMsg{ImageID: imageID, Silent: silent, Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		containers, err := d.api().ContainerList(ctx, container.ListOptions{All: true, Filters: filters.NewArgs(filters.Arg("ancestor", imageID))})
		if err != nil {
			return ContainersUsingImageMsg{ImageID: imageID, Silent: silent, Err: err}
		}
		var items []domain.ContainerItem
		for _, c := range containers {
			name := "unnamed"
			if len(c.Names) > 0 {
				name = strings.TrimPrefix(c.Names[0], "/")
			}
			id := c.ID
			if len(id) > 12 {
				id = id[:12]
			}
			items = append(items, domain.ContainerItem{ID: id, Name: name, Image: c.Image, State: c.State, Status: c.Status})
		}
		return ContainersUsingImageMsg{ImageID: imageID, Items: items}
	}
}

func (d *DockerService) ImageTagCmd(source, target string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ImageTagMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := d.api().ImageTag(ctx, source, target); err != nil {
			return ImageTagMsg{Err: err}
		}
		return ImageTagMsg{}
	}
}

func (d *DockerService) ImagePushCmd(ctx context.Context, image string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		// Fall back to the CLI: the SDK push stream requires registry auth
		// plumbing that the CLI already handles via docker login.
		cmd := CommandContext(ctx, "push", image)
		out, err := cmd.CombinedOutput()
		return ImagePushMsg{Output: string(out), Err: err}
	}
}

func (d *DockerService) ImageSearchCmd(ctx context.Context, term string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ImageSearchMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		found, err := d.api().ImageSearch(ctx, term, ImageSearchOptions{Limit: 25})
		if err != nil {
			// Some daemons reject anonymous search; the CLI handles the registry
			// handshake (and any stored credentials) itself.
			if results, ferr := searchViaCLI(ctx, term); ferr == nil {
				return ImageSearchMsg{Results: results}
			}
			return ImageSearchMsg{Err: fmt.Errorf("image search failed: %w", err)}
		}
		results := make([]domain.ImageSearchResult, 0, len(found))
		for _, r := range found {
			results = append(results, domain.ImageSearchResult{
				Name:        r.Name,
				Description: r.Description,
				Stars:       r.StarCount,
				Official:    r.IsOfficial,
			})
		}
		return ImageSearchMsg{Results: results}
	}
}

// searchViaCLI is the `docker search` fallback for ImageSearchCmd.
func searchViaCLI(ctx context.Context, term string) ([]domain.ImageSearchResult, error) {
	out, err := CommandContext(ctx, "search", "--limit", "25",
		"--format", "{{.Name}}\t{{.StarCount}}\t{{.IsOfficial}}\t{{.Description}}", term).Output()
	if err != nil {
		return nil, err
	}
	var results []domain.ImageSearchResult
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			continue
		}
		stars := 0
		if n, e := strconv.Atoi(strings.TrimSpace(f[1])); e == nil {
			stars = n
		}
		results = append(results, domain.ImageSearchResult{
			Name:        f[0],
			Stars:       stars,
			Official:    strings.EqualFold(strings.TrimSpace(f[2]), "true") || strings.Contains(f[2], "[OK]"),
			Description: strings.TrimSpace(f[3]),
		})
	}
	return results, nil
}

func (d *DockerService) ImageUpdateCmd(ctx context.Context, imageID string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ImageUpdateMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		insp, _, err := d.api().ImageInspectWithRaw(ctx, imageID)
		if err != nil {
			return ImageUpdateMsg{Err: err}
		}
		repo := ""
		if len(insp.RepoTags) > 0 {
			repo = insp.RepoTags[0]
		} else if len(insp.RepoDigests) > 0 {
			repo = strings.SplitN(insp.RepoDigests[0], "@", 2)[0]
		}
		if repo == "" {
			return ImageUpdateMsg{Err: fmt.Errorf("cannot determine repository for image %s (untagged)", imageID)}
		}
		reader, err := d.api().ImagePull(ctx, repo, ImagePullOptions{})
		if err != nil {
			return ImageUpdateMsg{Err: err}
		}
		defer closeWithLog(reader)
		if err := drainPull(reader); err != nil {
			return ImageUpdateMsg{Err: err}
		}
		return ImageUpdateMsg{Message: "Updated image: " + repo}
	}
}

func (d *DockerService) RemoveDanglingCmd(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ImageRemoveMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		pruned, err := d.api().ImagesPrune(ctx, filters.NewArgs(filters.Arg("dangling", "true")))
		if err != nil {
			return ImageRemoveMsg{Err: err}
		}
		return ImageRemoveMsg{Message: fmt.Sprintf("Removed %d dangling image(s), freed %s",
			len(pruned.ImagesDeleted), formatBytes(int64(pruned.SpaceReclaimed)))}
	}
}

// RemoveUnusedCmd removes images that no container uses. olderThan (a Go
// duration such as "168h", or empty) spares images created more recently, and
// keepLastN spares the N newest images of each repository. An invalid
// olderThan is an error: nothing is removed.
func (d *DockerService) RemoveUnusedCmd(ctx context.Context, olderThan string, keepLastN int) tea.Cmd {
	return func() tea.Msg {
		var minAge time.Duration
		if olderThan = strings.TrimSpace(olderThan); olderThan != "" {
			age, err := time.ParseDuration(olderThan)
			if err != nil || age < 0 {
				return ImageRemoveMsg{Err: fmt.Errorf("invalid image age limit %q: use a duration such as 168h", olderThan)}
			}
			minAge = age
		}
		if err := d.ensureClient(); err != nil {
			return ImageRemoveMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		if minAge > 0 || keepLastN > 0 {
			return d.removeUnusedWithLimits(ctx, minAge, keepLastN)
		}
		pruned, err := d.api().ImagesPrune(ctx, filters.NewArgs(filters.Arg("dangling", "false")))
		if err != nil {
			return ImageRemoveMsg{Err: err}
		}
		return ImageRemoveMsg{Message: fmt.Sprintf("Removed %d unused image(s), freed %s",
			len(pruned.ImagesDeleted), formatBytes(int64(pruned.SpaceReclaimed)))}
	}
}

// removeUnusedWithLimits removes images one by one, because the prune API has
// no keep-last filter. Removal is never forced, so the daemon still refuses an
// image that a container started using in the meantime.
func (d *DockerService) removeUnusedWithLimits(ctx context.Context, minAge time.Duration, keepLastN int) ImageRemoveMsg {
	images, err := d.api().ImageList(ctx, ImageListOptions{})
	if err != nil {
		return ImageRemoveMsg{Err: err}
	}
	containers, err := d.api().ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return ImageRemoveMsg{Err: err}
	}
	used := make(map[string]bool, len(containers))
	for _, c := range containers {
		used[c.ImageID] = true
	}

	removed := 0
	var failures []string
	for _, img := range selectUnusedImages(images, used, time.Now().Add(-minAge), keepLastN) {
		// The daemon refuses to remove a multi-tag image by ID without force,
		// so remove each tag. The last one deletes the image.
		refs := imageTags(img)
		if len(refs) == 0 {
			refs = []string{img.ID}
		}
		var rmErr error
		for _, ref := range refs {
			if _, rmErr = d.api().ImageRemove(ctx, ref, ImageRemoveOptions{PruneChildren: true}); rmErr != nil {
				failures = append(failures, fmt.Sprintf("%s (%v)", ref, rmErr))
				break
			}
		}
		if rmErr == nil {
			removed++
		}
	}
	if len(failures) > 0 {
		return ImageRemoveMsg{Err: fmt.Errorf("removed %d unused image(s); failed: %s", removed, strings.Join(failures, ", "))}
	}
	return ImageRemoveMsg{Message: fmt.Sprintf("Removed %d unused image(s) within the policy limits", removed)}
}

// selectUnusedImages returns the images that are unused, created before cutoff
// and not among the keepLastN newest of any repository they are tagged in.
// Used images count towards keepLastN. Untagged images have no repository, so
// only the age limit protects them.
func selectUnusedImages(images []image.Summary, used map[string]bool, cutoff time.Time, keepLastN int) []image.Summary {
	sorted := append([]image.Summary(nil), images...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Created > sorted[j].Created })

	kept := map[string]int{}
	var out []image.Summary
	for _, img := range sorted {
		protected := false
		repos := map[string]bool{}
		for _, tag := range imageTags(img) {
			repos[imageRepository(tag)] = true
		}
		for repo := range repos {
			if kept[repo] < keepLastN {
				kept[repo]++
				protected = true
			}
		}
		if protected || used[img.ID] || !time.Unix(img.Created, 0).Before(cutoff) {
			continue
		}
		out = append(out, img)
	}
	return out
}

// imageTags returns the real tags of an image, without the "<none>:<none>"
// placeholder that some daemons report for untagged images.
func imageTags(img image.Summary) []string {
	var tags []string
	for _, t := range img.RepoTags {
		if t != "" && !strings.HasPrefix(t, "<none>") {
			tags = append(tags, t)
		}
	}
	return tags
}

// imageRepository strips the tag from a reference, keeping a registry port
// ("host:5000/app:1.0" gives "host:5000/app").
func imageRepository(ref string) string {
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i]
	}
	return ref
}

func (d *DockerService) ImageDetailCmd(imageID, tag string, silent bool) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ImageDetailMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		insp, _, err := d.api().ImageInspectWithRaw(ctx, imageID)
		if err != nil {
			return ImageDetailMsg{Err: err}
		}
		created := ""
		if t := insp.Created; t != "" {
			if parsed, perr := time.Parse(time.RFC3339Nano, t); perr == nil {
				created = parsed.Format("2006-01-02 15:04")
			} else {
				created = t
			}
		}
		digest := ""
		if len(insp.RepoDigests) > 0 {
			digest = insp.RepoDigests[0]
		}
		//lint:ignore SA1019 the API has no other source for the parent image
		parent := insp.Parent //nolint:staticcheck // see above
		plat := insp.Os + "/" + insp.Architecture
		if insp.Variant != "" {
			plat += "/" + insp.Variant
		}
		detail := domain.ImageDetail{
			ID:        imageID,
			Tag:       tag,
			Digest:    digest,
			Platforms: plat,
			Created:   created,
			Parent:    parent,
		}
		// Containers using image (ancestor filter)
		containers, cerr := d.api().ContainerList(ctx, container.ListOptions{All: true, Filters: filters.NewArgs(filters.Arg("ancestor", imageID))})
		if cerr == nil {
			for _, c := range containers {
				name := "unnamed"
				if len(c.Names) > 0 {
					name = strings.TrimPrefix(c.Names[0], "/")
				}
				detail.ContainersUsing = append(detail.ContainersUsing, name)
			}
		}
		// History + layers
		if hist, herr := d.api().ImageHistory(ctx, imageID); herr == nil {
			for _, h := range hist {
				cb := h.CreatedBy
				if len(cb) > 200 {
					cb = cb[:200] + "..."
				}
				detail.History = append(detail.History, domain.ImageHistoryEntry{
					ID:        h.ID,
					CreatedBy: cb,
					Size:      h.Size,
					SizeStr:   formatBytes(h.Size),
				})
			}
		}
		if insp.RootFS.Layers != nil {
			for _, id := range insp.RootFS.Layers {
				detail.Layers = append(detail.Layers, domain.ImageLayer{ID: id})
			}
		}
		return ImageDetailMsg{Detail: detail, Silent: silent}
	}
}

// CompareImagesCmd is best-effort: it returns a note comparing two images by
// their layer counts/sizes. Full layer-diff requires image-diff tooling that is
// out of scope, so we surface a structured comparison only.
type ImageCompareMsg struct {
	A, B    string
	Summary string
	Err     error
}

func (d *DockerService) CompareImagesCmd(a, b string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		ia, _, ea := d.api().ImageInspectWithRaw(ctx, a)
		ib, _, eb := d.api().ImageInspectWithRaw(ctx, b)
		if ea != nil || eb != nil {
			return ImageCompareMsg{A: a, B: b, Err: fmt.Errorf("inspect failed: %w / %w", ea, eb)}
		}
		summary := fmt.Sprintf("A layers=%d size=%s | B layers=%d size=%s",
			len(ia.RootFS.Layers), formatBytes(ia.Size), len(ib.RootFS.Layers), formatBytes(ib.Size))
		return ImageCompareMsg{A: a, B: b, Summary: summary}
	}
}

// GetImageDockerfileCmd reconstructs a Dockerfile from an image's history.
func (d *DockerService) GetImageDockerfileCmd(imageID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		hist, err := d.api().ImageHistory(ctx, imageID)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to get image history: %w", err)}
		}
		dockerfile := reconstructDockerfileFromHistory(hist)
		return ActionResultMsg{Message: dockerfile}
	}
}

// GetContainerDockerfileCmd gets the Dockerfile for a container's image.
func (d *DockerService) GetContainerDockerfileCmd(containerID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		insp, err := d.api().ContainerInspect(ctx, containerID)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to inspect container: %w", err)}
		}
		imageID := insp.Image
		hist, err := d.api().ImageHistory(ctx, imageID)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to get image history: %w", err)}
		}
		dockerfile := reconstructDockerfileFromHistory(hist)
		return ActionResultMsg{Message: dockerfile}
	}
}

// reconstructDockerfileFromHistory reconstructs a Dockerfile from image history.
// This is a best-effort reconstruction - some information (multi-stage builds,
// build context, ARGs, COPY/ADD source paths) is lost in the history.
// The result is clearly marked as reconstructed.
func reconstructDockerfileFromHistory(hist []image.HistoryResponseItem) string {
	if len(hist) == 0 {
		return "# No history available\n"
	}

	var lines []string
	lines = append(lines, "# Reconstructed Dockerfile from image history")
	lines = append(lines, "# NOTE: This is a best-effort reconstruction. Some information may be lost:")
	lines = append(lines, "# - Multi-stage builds are flattened")
	lines = append(lines, "# - COPY/ADD source paths are not available")
	lines = append(lines, "# - Build ARGs and build context are not preserved")
	lines = append(lines, "# - BuildKit-specific metadata is not available")
	lines = append(lines, "")

	// Process history in reverse (oldest first) to reconstruct build order
	for i := len(hist) - 1; i >= 0; i-- {
		h := hist[i]
		createdBy := h.CreatedBy
		if createdBy == "" {
			continue
		}

		// Clean up the createdBy string
		createdBy = strings.TrimSpace(createdBy)
		createdBy = strings.TrimPrefix(createdBy, "/bin/sh -c ")
		// Remove leading #(nop) for no-op commands
		createdBy = strings.TrimPrefix(createdBy, "#(nop) ")
		createdBy = strings.TrimSpace(createdBy)

		if createdBy == "" {
			continue
		}

		// Detect instruction type
		if strings.HasPrefix(createdBy, "FROM ") || strings.HasPrefix(createdBy, "from ") {
			lines = append(lines, strings.ToUpper(createdBy[:5])+" "+createdBy[5:])
		} else if strings.HasPrefix(createdBy, "RUN ") || strings.HasPrefix(createdBy, "run ") {
			lines = append(lines, "RUN "+createdBy[4:])
		} else if strings.HasPrefix(createdBy, "COPY ") || strings.HasPrefix(createdBy, "copy ") {
			lines = append(lines, "# COPY instruction (source paths lost in history)")
			lines = append(lines, "COPY <src> <dest>  # reconstructed from: "+createdBy)
		} else if strings.HasPrefix(createdBy, "ADD ") || strings.HasPrefix(createdBy, "add ") {
			lines = append(lines, "# ADD instruction (source paths lost in history)")
			lines = append(lines, "ADD <src> <dest>  # reconstructed from: "+createdBy)
		} else if strings.HasPrefix(createdBy, "ENV ") || strings.HasPrefix(createdBy, "env ") {
			lines = append(lines, "ENV "+createdBy[4:])
		} else if strings.HasPrefix(createdBy, "EXPOSE ") || strings.HasPrefix(createdBy, "expose ") {
			lines = append(lines, "EXPOSE "+createdBy[7:])
		} else if strings.HasPrefix(createdBy, "VOLUME ") || strings.HasPrefix(createdBy, "volume ") {
			lines = append(lines, "VOLUME "+createdBy[7:])
		} else if strings.HasPrefix(createdBy, "WORKDIR ") || strings.HasPrefix(createdBy, "workdir ") {
			lines = append(lines, "WORKDIR "+createdBy[8:])
		} else if strings.HasPrefix(createdBy, "ENTRYPOINT ") || strings.HasPrefix(createdBy, "entrypoint ") {
			lines = append(lines, "ENTRYPOINT "+createdBy[11:])
		} else if strings.HasPrefix(createdBy, "CMD ") || strings.HasPrefix(createdBy, "cmd ") {
			lines = append(lines, "CMD "+createdBy[4:])
		} else if strings.HasPrefix(createdBy, "USER ") || strings.HasPrefix(createdBy, "user ") {
			lines = append(lines, "USER "+createdBy[5:])
		} else if strings.HasPrefix(createdBy, "LABEL ") || strings.HasPrefix(createdBy, "label ") {
			lines = append(lines, "LABEL "+createdBy[6:])
		} else if strings.HasPrefix(createdBy, "ARG ") || strings.HasPrefix(createdBy, "arg ") {
			lines = append(lines, "ARG "+createdBy[4:])
		} else if strings.HasPrefix(createdBy, "ONBUILD ") || strings.HasPrefix(createdBy, "onbuild ") {
			lines = append(lines, "ONBUILD "+createdBy[8:])
		} else if strings.HasPrefix(createdBy, "STOPSIGNAL ") || strings.HasPrefix(createdBy, "stopsignal ") {
			lines = append(lines, "STOPSIGNAL "+createdBy[11:])
		} else if strings.HasPrefix(createdBy, "HEALTHCHECK ") || strings.HasPrefix(createdBy, "healthcheck ") {
			lines = append(lines, "HEALTHCHECK "+createdBy[12:])
		} else if strings.HasPrefix(createdBy, "SHELL ") || strings.HasPrefix(createdBy, "shell ") {
			lines = append(lines, "SHELL "+createdBy[6:])
		} else {
			// Unknown instruction - comment it out
			lines = append(lines, "# Unknown: "+createdBy)
		}
	}

	lines = append(lines, "")
	lines = append(lines, "# End of reconstructed Dockerfile")
	return strings.Join(lines, "\n")
}
