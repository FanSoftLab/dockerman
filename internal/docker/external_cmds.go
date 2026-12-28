package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/client"
)

// ContextInfo describes a single docker context from `docker context ls`.
type ContextInfo struct {
	Name     string
	Type     string
	Endpoint string
	Current  bool
}

// DockerContextsMsg carries the parsed `docker context ls` output.
type DockerContextsMsg struct {
	Contexts []ContextInfo
	Err      error
}

// ContextSwitchMsg reports the result of reconnecting to a context.
type ContextSwitchMsg struct {
	Name string
	OK   bool
	Err  error
}

// SwarmNode is one row of `docker node ls`.
type SwarmNode struct {
	ID     string
	Host   string
	Status string
	Role   string
}

// SwarmService is one row of `docker service ls`.
type SwarmService struct {
	Name     string
	State    string
	Replicas string
	Image    string
}

// SwarmViewMsg carries the read-only swarm overview.
type SwarmViewMsg struct {
	InSwarm bool
	Content string
	Err     error
}

// LookPathFirst resolves the first available binary from the candidates.
func LookPathFirst(candidates ...string) string {
	for _, c := range candidates {
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

// RunVulnScanCmd runs `trivy image` or `grype` against a reference ONLY when the
// binary is installed. If neither is available it returns a clear notice. This
// is a deferred, optional hook — no hard dependency is added.
func (d *DockerService) RunVulnScanCmd(ctx context.Context, imageRef string) tea.Cmd {
	return func() tea.Msg {
		bin := LookPathFirst("trivy", "grype")
		if bin == "" {
			return InspectLoadedMsg{
				Title:   "Vulnerability Scan: " + imageRef,
				Content: "This feature requires Trivy or Grype (not installed).\n\nInstall one and retry:\n  • Trivy : https://trivy.dev  (brew install trivy)\n  • Grype : https://github.com/anchore/grype",
			}
		}
		args := []string{"image"}
		if strings.Contains(bin, "grype") {
			args = nil
		} else {
			args = append(args, "--severity", "HIGH,CRITICAL", "--quiet")
		}
		args = append(args, imageRef)
		var out, errb bytes.Buffer
		cmd := interruptible(exec.CommandContext(ctx, bin, args...))
		cmd.Stdout = &out
		cmd.Stderr = &errb
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return InspectLoadedMsg{Err: ctx.Err()}
			}
			msg := out.String()
			if msg == "" {
				msg = errb.String()
			}
			return InspectLoadedMsg{
				Title:   "Vulnerability Scan: " + imageRef,
				Content: fmt.Sprintf("Scan produced no output or failed.\n\n%s", msg),
			}
		}
		content := out.String()
		if strings.TrimSpace(content) == "" {
			content = "No HIGH/CRITICAL vulnerabilities found."
		}
		return InspectLoadedMsg{Title: "Vulnerability Scan: " + imageRef, Content: content}
	}
}

// ListDockerContextsCmd parses `docker context ls --format json` (or the table
// form) into a list of contexts.
func (d *DockerService) ListDockerContextsCmd() tea.Cmd {
	return func() tea.Msg {
		// Prefer JSON output; fall back to parsing the table.
		if p, err := exec.LookPath("docker"); err == nil {
			cmd := exec.Command(p, "context", "ls", "--format", "{{json .}}")
			var out, errb bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &errb
			if err := cmd.Run(); err == nil {
				ctxs := parseContextJSONLines(out.String())
				if len(ctxs) > 0 {
					return DockerContextsMsg{Contexts: ctxs}
				}
			}
		}
		return DockerContextsMsg{Err: fmt.Errorf("docker context ls unavailable: %s", "docker CLI not found")}
	}
}

func parseContextJSONLines(s string) []ContextInfo {
	var out []ContextInfo
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var row struct {
			Name     string `json:"Name"`
			Type     string `json:"Type"`
			Current  string `json:"Current"`
			DockerEp string `json:"DockerEndpoint"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		out = append(out, ContextInfo{
			Name:     row.Name,
			Type:     row.Type,
			Endpoint: row.DockerEp,
			Current:  row.Current == "true",
		})
	}
	return out
}

// ConnectContextCmd reconnects the DockerService client to the endpoint of the
// named context. It is guarded: on any failure the current client is preserved
// and an error message is returned. The caller must refresh all data afterwards.
func (d *DockerService) ConnectContextCmd(name string) tea.Cmd {
	return func() tea.Msg {
		p, err := exec.LookPath("docker")
		if err != nil {
			return ContextSwitchMsg{Name: name, OK: false, Err: fmt.Errorf("docker CLI not found")}
		}
		ep := inspectContextEndpoint(p, name)
		if ep == "" {
			return ContextSwitchMsg{Name: name, OK: false, Err: fmt.Errorf("could not resolve endpoint for context %q", name)}
		}
		newCli, err := client.NewClientWithOpts(client.WithHost(ep), client.WithAPIVersionNegotiation())
		if err != nil {
			return ContextSwitchMsg{Name: name, OK: false, Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := newCli.Ping(ctx); err != nil {
			return ContextSwitchMsg{Name: name, OK: false, Err: fmt.Errorf("context endpoint unreachable: %w", err)}
		}
		d.switchClient(newCli, ep)
		return ContextSwitchMsg{Name: name, OK: true}
	}
}

func inspectContextEndpoint(dockerBin, name string) string {
	cmd := exec.Command(dockerBin, "context", "inspect", name)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	var rows []struct {
		Endpoints struct {
			Docker struct {
				Host string `json:"Host"`
			} `json:"docker"`
		} `json:"Endpoints"`
	}
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil || len(rows) == 0 {
		return ""
	}
	return rows[0].Endpoints.Docker.Host
}

// SwarmInspectCmd produces a read-only swarm overview: whether the node is in a
// swarm, plus nodes and services (if any).
func (d *DockerService) SwarmInspectCmd() tea.Cmd {
	return func() tea.Msg {
		if !SupportsSwarm() {
			return SwarmViewMsg{Err: ErrUnsupported("swarm")}
		}
		bin := CLI()
		if _, err := exec.LookPath(bin); err != nil {
			return SwarmViewMsg{Err: fmt.Errorf("%s CLI not found", bin)}
		}
		var b strings.Builder
		out, err := runCapture(bin, "swarm", "inspect", "--format", "{{.ID}}")
		if err != nil || strings.TrimSpace(out) == "" {
			b.WriteString("This Docker engine is not part of a swarm.\n\nRun `docker swarm init` to create one, or `docker swarm join` to join an existing swarm.")
			return SwarmViewMsg{InSwarm: false, Content: b.String()}
		}
		b.WriteString("Swarm ID: " + strings.TrimSpace(out) + "\n\n")

		nodes, nerr := runCapture(bin, "node", "ls", "--format", "table {{.ID}}\t{{.Hostname}}\t{{.Status}}\t{{.Role}}")
		if nerr == nil {
			b.WriteString("=== Nodes ===\n" + nodes + "\n")
		}
		svcs, serr := runCapture(bin, "service", "ls", "--format", "table {{.Name}}\t{{.Mode}}\t{{.Replicas}}\t{{.Image}}")
		if serr == nil {
			b.WriteString("=== Services ===\n" + svcs + "\n")
		}
		return SwarmViewMsg{InSwarm: true, Content: b.String()}
	}
}

func runCapture(dockerBin string, args ...string) (string, error) {
	cmd := exec.Command(dockerBin, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return out.String(), err
}
