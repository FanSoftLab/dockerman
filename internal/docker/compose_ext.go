package docker

import "dockerman/internal/domain"

import (
	"context"
	"fmt"
	"github.com/docker/docker/api/types"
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
func (d *DockerService) buildComposeStacks(containers []types.Container) []domain.ComposeStackItem {
	// Label-based grouping (running/stopped containers with compose labels).
	byProject := map[string][]types.Container{}
	runtime := map[string]map[string]serviceRuntime{} // project -> service -> runtime
	for _, c := range containers {
		proj := c.Labels["com.docker.compose.project"]
		svc := c.Labels["com.docker.compose.service"]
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
	for proj, info := range d.detectComposeFiles() {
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
		if _, ok := stacks[proj]; ok {
			continue
		}
		st := &domain.ComposeStackItem{Name: proj}
		running := 0
		for _, c := range clist {
			if c.State == "running" {
				running++
			}
			if svc := c.Labels["com.docker.compose.service"]; svc != "" {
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
func composeContainerItems(list []types.Container) []domain.ContainerItem {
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
		items = append(items, domain.ContainerItem{
			ID:     id,
			Name:   name,
			Image:  c.Image,
			Status: c.Status,
			State:  c.State,
			Labels: c.Labels,
		})
	}
	return items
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
func FormatContainerPorts(ports []types.Port) string {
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
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if out, err := runCompose(ctx, project, configPath, "down"); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose down: %v: %s", err, out)}
		}
		if out, err := runCompose(ctx, project, configPath, "up", "-d"); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose up: %v: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Recreated compose stack '%s'", project)}
	}
}

func (d *DockerService) ComposePullCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "pull")
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose pull: %v: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Pulled images for '%s'", project)}
	}
}

func (d *DockerService) ComposeBuildCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "build")
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose build: %v: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Built compose stack '%s'", project)}
	}
}

func (d *DockerService) ComposeWatchCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		// Watch is long-running; we capture the first ~20s of output so the user
		// gets immediate feedback. A true streaming UI is a follow-up.
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, _ := runCompose(ctx, project, configPath, "watch")
		return ActionResultMsg{Message: fmt.Sprintf("compose watch started for '%s' (captured %d bytes)", project, len(out))}
	}
}

func (d *DockerService) ComposeUpdateCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
		defer cancel()
		if out, err := runCompose(ctx, project, configPath, "pull"); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose pull: %v: %s", err, out)}
		}
		if out, err := runCompose(ctx, project, configPath, "up", "-d"); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose up: %v: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Updated compose stack '%s'", project)}
	}
}

// ComposeServiceBuildCmd builds a specific service in a compose stack.
func (d *DockerService) ComposeServiceBuildCmd(project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "build", serviceName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose build %s: %v: %s", serviceName, err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Built service '%s' in stack '%s'", serviceName, project)}
	}
}

// ComposeServiceRebuildCmd rebuilds a specific service (force recreate).
func (d *DockerService) ComposeServiceRebuildCmd(project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		// --build to rebuild images, --force-recreate to recreate containers, --no-deps to only affect this service
		out, err := runCompose(ctx, project, configPath, "up", "-d", "--build", "--force-recreate", "--no-deps", serviceName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose rebuild %s: %v: %s", serviceName, err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Rebuilt service '%s' in stack '%s'", serviceName, project)}
	}
}

// ComposeContainerRebuildCmd rebuilds the service that owns a specific container.
func (d *DockerService) ComposeContainerRebuildCmd(project, configPath, serviceName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		// --build to rebuild images, --force-recreate to recreate containers, --no-deps to only affect this service
		out, err := runCompose(ctx, project, configPath, "up", "-d", "--build", "--force-recreate", "--no-deps", serviceName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose rebuild %s: %v: %s", serviceName, err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Rebuilt service '%s' in stack '%s'", serviceName, project)}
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
	full := []string{"compose", "-p", project}
	if configPath != "" {
		full = append(full, "-f", configPath)
	}
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, "docker", full...)
	if configPath != "" {
		cmd.Dir = filepath.Dir(configPath)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}
