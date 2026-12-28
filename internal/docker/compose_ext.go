package docker

import "dockerman/internal/domain"

import (
	"context"
	"fmt"
	"github.com/docker/docker/api/types/container"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbletea"
	"gopkg.in/yaml.v3"
)

// ComposePaths are the roots scanned for compose files during filesystem-based
// stack detection. Each root and its immediate subdirectories are inspected.
// Override with DOCKERMAN_COMPOSE_PATHS (os.PathListSeparator-separated).
var ComposePaths = []string{".", "~/docker", "/opt"}

// composeFileNames are the filenames Docker Compose recognizes, in preference
// order.
var composeFileNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// composeScanRoots returns the configured roots, honouring the environment
// override and expanding "~".
func composeScanRoots() []string {
	roots := ComposePaths
	if env := strings.TrimSpace(os.Getenv("DOCKERMAN_COMPOSE_PATHS")); env != "" {
		roots = strings.Split(env, string(os.PathListSeparator))
	}
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		out = append(out, expandHome(r))
	}
	return out
}

// buildComposeStacks combines label-based grouping of the running containers
// with filesystem detection of compose files, so services are listed even when
// the whole stack is stopped.
func (d *DockerService) buildComposeStacks(containers []container.Summary) []domain.ComposeStackItem {
	// Label-based grouping (running/stopped containers with compose labels).
	byProject := map[string][]container.Summary{}
	runtime := map[string]map[string]serviceRuntime{} // project -> service -> runtime
	for _, c := range containers {
		proj := composeProjectFromLabels(c.Labels)
		svc := composeServiceFromLabels(c.Labels)
		if proj == "" {
			continue
		}
		byProject[proj] = append(byProject[proj], c)
		if svc != "" {
			if runtime[proj] == nil {
				runtime[proj] = map[string]serviceRuntime{}
			}
			runtime[proj][svc] = serviceRuntime{
				state:  c.State,
				health: HealthFromStatus(c.Status),
				ports:  FormatContainerPorts(c.Ports),
				image:  c.Image,
			}
		}
	}

	stacks := map[string]*domain.ComposeStackItem{}

	// Filesystem detection: scan the configured paths for compose files.
	for proj, info := range d.detectComposeFilesCached() {
		st := &domain.ComposeStackItem{Name: proj, ConfigPath: info.path}
		running := 0
		for _, c := range byProject[proj] {
			if c.State == "running" {
				running++
			}
		}
		st.RunningCount = running
		st.TotalContainers = len(byProject[proj])
		st.Containers = composeContainerItems(byProject[proj])
		st.CreatedAt = earliestContainerCreated(byProject[proj])
		for _, svc := range info.services {
			cs := domain.ComposeService{Name: svc, State: "stopped"}
			if det, ok := info.serviceDetail[svc]; ok {
				cs.Image = det.image
				cs.Ports = strings.Join(det.ports, ", ")
				cs.DependsOn = det.dependsOn
				cs.Env = det.env
				cs.Volumes = det.volumes
				cs.Networks = det.networks
			}
			// Runtime facts (live state, health, published ports) win over the
			// declared configuration when the service is actually up.
			if rt, ok := runtime[proj][svc]; ok {
				cs.State = rt.state
				cs.Health = rt.health
				if rt.ports != "" {
					cs.Ports = rt.ports
				}
				if cs.Image == "" {
					cs.Image = rt.image
				}
			}
			st.Services = append(st.Services, cs)
		}
		st.Health = ComposeHealth(st)
		stacks[proj] = st
	}

	// Label-only projects (no compose file found on the scanned paths) are still
	// represented so the pre-existing behaviour never regresses.
	for proj, clist := range byProject {
		if st, ok := stacks[proj]; ok {
			// Filesystem path may be empty/wrong — enrich from container labels.
			if st.ConfigPath == "" {
				st.ConfigPath = configPathFromLabels(clist)
			}
			continue
		}
		st := &domain.ComposeStackItem{Name: proj, ConfigPath: configPathFromLabels(clist)}
		running := 0
		seenSvc := map[string]bool{}
		for _, c := range clist {
			if c.State == "running" {
				running++
			}
			if svc := composeServiceFromLabels(c.Labels); svc != "" && !seenSvc[svc] {
				seenSvc[svc] = true
				st.Services = append(st.Services, domain.ComposeService{
					Name:   svc,
					State:  c.State,
					Health: HealthFromStatus(c.Status),
					Image:  c.Image,
					Ports:  FormatContainerPorts(c.Ports),
				})
			}
		}
		st.RunningCount = running
		st.TotalContainers = len(clist)
		st.Containers = composeContainerItems(clist)
		st.CreatedAt = earliestContainerCreated(clist)
		st.Health = ComposeHealth(st)
		stacks[proj] = st
	}

	out := make([]domain.ComposeStackItem, 0, len(stacks))
	for _, st := range stacks {
		sort.Slice(st.Services, func(i, j int) bool { return st.Services[i].Name < st.Services[j].Name })
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// composeContainerItems converts the raw containers of a stack into the
// domain.ContainerItem shape the rest of the UI uses.
func composeContainerItems(list []container.Summary) []domain.ContainerItem {
	items := make([]domain.ContainerItem, 0, len(list))
	for _, c := range list {
		name := "unnamed"
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		id := c.ID
		if len(id) > 12 {
			id = id[:12]
		}
		createdAt := ""
		if c.Created > 0 {
			createdAt = time.Unix(c.Created, 0).Format("2006-01-02 15:04")
		}
		items = append(items, domain.ContainerItem{
			ID:        id,
			Name:      name,
			Image:     c.Image,
			Status:    c.Status,
			State:     c.State,
			Ports:     FormatContainerPorts(c.Ports),
			Labels:    c.Labels,
			CreatedAt: createdAt,
		})
	}
	return items
}

// configPathFromLabels reads the compose file path from Docker Compose labels
// that the engine attaches to every container of a project:
//
//	com.docker.compose.project.config_files  (may be comma-separated)
//	com.docker.compose.project.working_dir    (used when config_files is relative)
func configPathFromLabels(list []container.Summary) string {
	for _, c := range list {
		cfg := composeConfigFilesLabel(c.Labels)
		if cfg == "" {
			continue
		}
		// Prefer the first path when multiple are listed.
		if i := strings.IndexByte(cfg, ','); i >= 0 {
			cfg = strings.TrimSpace(cfg[:i])
		}
		cfg = strings.TrimSpace(cfg)
		if cfg == "" {
			continue
		}
		if filepath.IsAbs(cfg) {
			if st, err := os.Stat(cfg); err == nil && !st.IsDir() {
				return cfg
			}
			// Absolute path that no longer exists — still return it so
			// `docker compose -f` can report a clearer error.
			return cfg
		}
		wd := composeWorkingDirLabel(c.Labels)
		if wd != "" {
			full := filepath.Join(wd, cfg)
			if st, err := os.Stat(full); err == nil && !st.IsDir() {
				return full
			}
			return full
		}
		return cfg
	}
	// Fallback: working_dir + standard compose filenames.
	for _, c := range list {
		wd := composeWorkingDirLabel(c.Labels)
		if wd == "" {
			continue
		}
		if path, ok := ComposeFileIn(wd); ok {
			return path
		}
	}
	return ""
}

// earliestContainerCreated returns the earliest Created timestamp among the
// given containers, formatted for display, or "" if none have a valid time.
func earliestContainerCreated(list []container.Summary) string {
	var earliest int64
	for _, c := range list {
		if c.Created <= 0 {
			continue
		}
		if earliest == 0 || c.Created < earliest {
			earliest = c.Created
		}
	}
	if earliest == 0 {
		return ""
	}
	return time.Unix(earliest, 0).Format("2006-01-02 15:04")
}

// ComposeHealth derives a one-word health summary for a compose stack based on
// the running/total container counts.
func ComposeHealth(st *domain.ComposeStackItem) string {
	if st.TotalContainers == 0 {
		return "no containers"
	}
	if st.RunningCount == st.TotalContainers {
		return "healthy"
	}
	if st.RunningCount == 0 {
		return "down"
	}
	return "degraded"
}

type composeFileInfo struct {
	path          string
	services      []string
	serviceDetail map[string]serviceDetail
}

type serviceDetail struct {
	image     string
	ports     []string
	dependsOn []string
	env       []string
	volumes   []string
	networks  []string
}

// serviceRuntime holds the live facts for one compose service, taken from the
// container that currently implements it.
type serviceRuntime struct {
	state  string
	health string
	ports  string
	image  string
}

// healthFromStatus extracts the health suffix Docker appends to a container's
// status string, e.g. "Up 2 hours (healthy)".
func HealthFromStatus(status string) string {
	open := strings.LastIndex(status, "(")
	closeIdx := strings.LastIndex(status, ")")
	if open < 0 || closeIdx <= open {
		return ""
	}
	inner := strings.ToLower(strings.TrimSpace(status[open+1 : closeIdx]))
	switch inner {
	case "healthy", "unhealthy", "health: starting", "starting":
		return inner
	}
	return ""
}

// formatContainerPorts renders a compact "host->container/proto" port summary.
func FormatContainerPorts(ports []container.Port) string {
	var parts []string
	seen := map[string]bool{}
	for _, p := range ports {
		var label string
		if p.PublicPort > 0 {
			label = fmt.Sprintf("%d->%d/%s", p.PublicPort, p.PrivatePort, p.Type)
		} else {
			label = fmt.Sprintf("%d/%s", p.PrivatePort, p.Type)
		}
		if seen[label] {
			continue
		}
		seen[label] = true
		parts = append(parts, label)
	}
	return strings.Join(parts, ", ")
}

// detectComposeFiles scans the configured roots (and their immediate
// subdirectories, which is where per-project compose files usually live) for a
// compose file and parses its services. Unreadable paths are skipped silently
// so a missing /opt never breaks the Compose section. The project name follows
// Docker Compose's own default: the containing directory's name.
func (d *DockerService) detectComposeFiles() map[string]composeFileInfo {
	result := map[string]composeFileInfo{}

	scan := func(dir string) {
		path, ok := ComposeFileIn(dir)
		if !ok {
			return
		}
		project := ComposeProjectName(dir)
		if project == "" {
			return
		}
		if _, exists := result[project]; exists {
			return
		}
		if info, err := ParseComposeFile(path); err == nil {
			result[project] = info
		}
	}

	for _, root := range composeScanRoots() {
		scan(root)
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			scan(filepath.Join(root, e.Name()))
		}
	}
	return result
}

// composeFileIn returns the first recognized compose file inside dir.
func ComposeFileIn(dir string) (string, bool) {
	for _, name := range composeFileNames {
		full := filepath.Join(dir, name)
		if st, err := os.Stat(full); err == nil && !st.IsDir() {
			return full, true
		}
	}
	return "", false
}

// composeProjectName mirrors Compose's default project name: the base name of
// the directory holding the compose file, normalized to lowercase.
func ComposeProjectName(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	return strings.ToLower(filepath.Base(abs))
}

// ParseComposeFile parses a docker-compose.yml into a structured summary of
// services, images, ports, dependencies, env, volumes, and networks. It
// returns the parsed info and any YAML error.
func ParseComposeFile(path string) (composeFileInfo, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return composeFileInfo{}, err
	}
	var doc struct {
		Services map[string]struct {
			Image       string    `yaml:"image"`
			Ports       yaml.Node `yaml:"ports"`
			DependsOn   yaml.Node `yaml:"depends_on"`
			Environment yaml.Node `yaml:"environment"`
			Volumes     yaml.Node `yaml:"volumes"`
			Networks    yaml.Node `yaml:"networks"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return composeFileInfo{}, err
	}
	info := composeFileInfo{path: path, serviceDetail: map[string]serviceDetail{}}
	for name, svc := range doc.Services {
		info.services = append(info.services, name)
		info.serviceDetail[name] = serviceDetail{
			image: svc.Image,
			// depends_on, ports, volumes and networks each accept both the list
			// and the mapping form in the Compose spec, so all of them go
			// through the same flattener.
			ports:     FlattenYAMLStrings(svc.Ports),
			dependsOn: FlattenYAMLStrings(svc.DependsOn),
			env:       FlattenYAMLStrings(svc.Environment),
			volumes:   FlattenYAMLStrings(svc.Volumes),
			networks:  FlattenYAMLStrings(svc.Networks),
		}
	}
	sort.Strings(info.services)
	return info, nil
}

// flattenYAMLStrings reduces a Compose field to a []string, accepting the
// scalar, sequence and mapping forms the spec allows. For mappings only the keys
// are kept (env values are secrets and must not be surfaced).
func FlattenYAMLStrings(node yaml.Node) []string {
	var out []string
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Value != "" {
			out = append(out, node.Value)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			out = append(out, node.Content[i].Value)
		}
	case yaml.SequenceNode:
		for _, c := range node.Content {
			switch c.Kind {
			case yaml.ScalarNode:
				out = append(out, c.Value)
			case yaml.MappingNode:
				// Long-form entries (e.g. ports with target/published) are
				// summarized by their values.
				var parts []string
				for i := 0; i+1 < len(c.Content); i += 2 {
					parts = append(parts, c.Content[i].Value+"="+c.Content[i+1].Value)
				}
				out = append(out, strings.Join(parts, " "))
			}
		}
	}
	return out
}

// composeFileCacheTTL bounds how long a compose-file scan+parse result is
// reused. The filesystem scan itself is cheap; the YAML parse is not, so a
// 60-second window eliminates repeated parsing on every Compose-section tick
// while still catching file saves within a reasonable time.
const composeFileCacheTTL = 60 * time.Second

// composeCacheEntry is one memoized detectComposeFiles result.
type composeCacheEntry struct {
	info       map[string]composeFileInfo
	at         time.Time
	fileMtimes map[string]time.Time
}

// detectComposeFilesCached returns the same result as detectComposeFiles, but
// caches it per (root, mtime) pair so repeated calls within the TTL window
// skip both the filesystem scan and the YAML parse.
func (d *DockerService) detectComposeFilesCached() map[string]composeFileInfo {
	d.composeMu.RLock()
	if d.composeCache != nil {
		cached := d.composeCache[""]
		if time.Since(cached.at) < composeFileCacheTTL {
			d.composeMu.RUnlock()
			return cached.info
		}
	}
	d.composeMu.RUnlock()

	result := d.detectComposeFiles()

	// Capture mtimes for cache invalidation on file change.
	mtimes := map[string]time.Time{}
	for proj, info := range result {
		if st, err := os.Stat(info.path); err == nil {
			mtimes[proj] = st.ModTime()
		}
	}

	d.composeMu.Lock()
	if d.composeCache == nil {
		d.composeCache = map[string]composeCacheEntry{}
	}
	d.composeCache[""] = composeCacheEntry{info: result, at: time.Now(), fileMtimes: mtimes}
	d.composeMu.Unlock()
	return result
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// ---- Compose lifecycle commands ----

func (d *DockerService) ComposeRecreateCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), longOpTimeout)
		defer cancel()
		if out, err := runCompose(ctx, project, configPath, "down"); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose down: %w: %s", err, out)}
		}
		if out, err := runCompose(ctx, project, configPath, "up", "-d"); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose up: %w: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Recreated compose stack '%s'", project)}
	}
}

func (d *DockerService) ComposePullCmd(ctx context.Context, project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "pull")
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose pull: %w: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Pulled images for '%s'", project)}
	}
}

func (d *DockerService) ComposeBuildCmd(ctx context.Context, project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "build")
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose build: %w: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Built compose stack '%s'", project)}
	}
}

// ComposeWatchCmd runs compose watch until ctx ends. Its output goes to tail.
func (d *DockerService) ComposeWatchCmd(ctx context.Context, project, configPath string, tail *OutputTail) tea.Cmd {
	return func() tea.Msg {
		cmd := composeCommand(ctx, project, configPath, "watch")
		cmd.Stdout, cmd.Stderr = tail, tail
		err := cmd.Run()
		switch {
		case ctx.Err() != nil:
			return ActionResultMsg{Message: "Compose watch stopped for " + project}
		case err != nil:
			return ActionResultMsg{Err: fmt.Errorf("compose watch: %w: %s", err, strings.Join(tail.Lines(10), "\n"))}
		}
		return ActionResultMsg{Message: "Compose watch ended by itself for " + project}
	}
}

func (d *DockerService) ComposeUpdateCmd(ctx context.Context, project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		if out, err := runCompose(ctx, project, configPath, "pull"); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose pull: %w: %s", err, out)}
		}
		if out, err := runCompose(ctx, project, configPath, "up", "-d"); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose up: %w: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Updated compose stack '%s'", project)}
	}
}

// ComposeServiceBuildCmd builds a specific service in a compose stack.
func (d *DockerService) ComposeServiceBuildCmd(ctx context.Context, project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "build", serviceName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose build %s: %w: %s", serviceName, err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Built service '%s' in stack '%s'", serviceName, project)}
	}
}

// ComposeServiceRebuildCmd rebuilds a specific service (force recreate).
func (d *DockerService) ComposeServiceRebuildCmd(ctx context.Context, project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		// --build to rebuild images, --force-recreate to recreate containers, --no-deps to only affect this service
		out, err := runCompose(ctx, project, configPath, "up", "-d", "--build", "--force-recreate", "--no-deps", serviceName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose rebuild %s: %w: %s", serviceName, err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Rebuilt service '%s' in stack '%s'", serviceName, project)}
	}
}

// ComposeContainerRebuildCmd rebuilds the service that owns a specific container.
func (d *DockerService) ComposeContainerRebuildCmd(ctx context.Context, project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		// --build to rebuild images, --force-recreate to recreate containers, --no-deps to only affect this service
		out, err := runCompose(ctx, project, configPath, "up", "-d", "--build", "--force-recreate", "--no-deps", serviceName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose rebuild %s: %w: %s", serviceName, err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Rebuilt service '%s' in stack '%s'", serviceName, project)}
	}
}

// ComposeServiceStopCmd stops a single service in a compose stack.
func (d *DockerService) ComposeServiceStopCmd(project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), longOpTimeout)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "stop", serviceName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose stop %s: %w: %s", serviceName, err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Stopped service '%s' in stack '%s'", serviceName, project)}
	}
}

// ComposeServiceStartCmd starts a single service (compose start SERVICE).
func (d *DockerService) ComposeServiceStartCmd(project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), longOpTimeout)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "start", serviceName)
		if err != nil {
			// Fallback: service may never have been created — try up -d --no-deps.
			out2, err2 := runCompose(ctx, project, configPath, "up", "-d", "--no-deps", serviceName)
			if err2 != nil {
				return ActionResultMsg{Err: fmt.Errorf("compose start %s: %w: %s; up: %w: %s", serviceName, err, out, err2, out2)}
			}
			return ActionResultMsg{Message: fmt.Sprintf("Started service '%s' in stack '%s'", serviceName, project)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Started service '%s' in stack '%s'", serviceName, project)}
	}
}

// ComposeServiceRestartCmd restarts a single service in a compose stack.
func (d *DockerService) ComposeServiceRestartCmd(project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), longOpTimeout)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "restart", serviceName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose restart %s: %w: %s", serviceName, err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Restarted service '%s' in stack '%s'", serviceName, project)}
	}
}

// GetComposeConfigFileCmd reads the raw docker-compose.yml file from the config path.
func (d *DockerService) GetComposeConfigFileCmd(configPath string) tea.Cmd {
	return func() tea.Msg {
		if configPath == "" {
			return ActionResultMsg{Err: fmt.Errorf("no compose config path provided")}
		}
		configPath = expandHome(configPath)
		data, err := os.ReadFile(configPath)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to read compose file: %w", err)}
		}
		return ActionResultMsg{Message: string(data)}
	}
}

// runCompose invokes `docker compose` for a project. When configPath is known
// it is passed with -f so stacks that are not currently running (detected on the
// filesystem) can still be operated on.
func runCompose(ctx context.Context, project, configPath string, args ...string) (string, error) {
	out, err := composeCommand(ctx, project, configPath, args...).CombinedOutput()
	return string(out), err
}

func composeCommand(ctx context.Context, project, configPath string, args ...string) *exec.Cmd {
	full := ComposeArgs("-p", project)
	if configPath != "" {
		full = append(full, "-f", configPath)
	}
	full = append(full, args...)
	cmd := CommandContext(ctx, full...)
	if configPath != "" {
		cmd.Dir = filepath.Dir(configPath)
	}
	return cmd
}
