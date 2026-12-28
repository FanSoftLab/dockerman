package docker

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/go-units"
)

// normalizeLogNewlines converts Docker's CRLF (and lone CR) line endings to LF
// so saved/logged output is free of stray carriage-return artifacts.
func normalizeLogNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

func sanitizeDockerLogs(data []byte) string {
	var result strings.Builder
	i := 0
	for i+8 <= len(data) {
		header := data[i : i+8]
		size := int(header[4])<<24 | int(header[5])<<16 | int(header[6])<<8 | int(header[7])
		i += 8
		if i+size > len(data) {
			// Incomplete trailing frame: stop to avoid writing raw/multiplexed bytes.
			break
		}
		result.Write(data[i : i+size])
		i += size
	}
	return normalizeLogNewlines(result.String())
}

func calculateCPUPercentUnix(v *StatsJSON) float64 {
	var (
		cpuPercent  = 0.0
		cpuDelta    = float64(v.CPUStats.CPUUsage.TotalUsage) - float64(v.PreCPUStats.CPUUsage.TotalUsage)
		systemDelta = float64(v.CPUStats.SystemUsage) - float64(v.PreCPUStats.SystemUsage)
		onlineCPUs  = float64(v.CPUStats.OnlineCPUs)
	)

	if onlineCPUs == 0.0 {
		onlineCPUs = float64(len(v.CPUStats.CPUUsage.PercpuUsage))
	}
	if onlineCPUs == 0.0 {
		onlineCPUs = 1.0
	}

	if systemDelta > 0.0 && cpuDelta > 0.0 {
		cpuPercent = (cpuDelta / systemDelta) * onlineCPUs * 100.0
	}
	return cpuPercent
}

func calculateBlockIO(v *StatsJSON) (read, write uint64) {
	for _, entry := range v.BlkioStats.IoServiceBytesRecursive {
		switch entry.Op {
		case "Read":
			read += entry.Value
		case "Write":
			write += entry.Value
		}
	}
	return read, write
}

func expandPath(path string) string {
	if path == "" || !strings.HasPrefix(path, "~") {
		return path
	}

	home := os.Getenv("HOME")
	if home == "" {
		usr, err := user.Current()
		if err != nil {
			return path // fallback to original path on error
		}
		home = usr.HomeDir
	}
	if home == "" {
		return path // fallback to original path if still empty
	}

	return filepath.Join(home, strings.TrimPrefix(path, "~"))
}

// normalizeUserPath expands a leading "~" and resolves the result to an
// absolute path (relative to the current working directory). It is used for
// every path the user types so that "~" and relative paths both resolve
// consistently across SaveLog, MoveFile, RunContainer volume mounts and the
// local file manager.
func normalizeUserPath(p string) string {
	if p == "" {
		return p
	}
	p = expandPath(p)
	if !filepath.IsAbs(p) {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
	}
	return p
}

// ParseMemoryBytes parses a memory specification (e.g., "512m", "2g", "50%") into
// bytes. Percentage values are resolved against totalRAM. Returns 0 for empty
// input.
func ParseMemoryBytes(input string, totalRAM uint64) (int64, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return 0, nil
	}

	if strings.HasSuffix(input, "%") {
		pctStr := strings.TrimSuffix(input, "%")
		pct, err := strconv.ParseFloat(pctStr, 64)
		if err != nil {
			return 0, err
		}
		return limitToInt64("memory", (pct/100.0)*float64(totalRAM))
	}

	bytes, err := units.RAMInBytes(input)
	if err != nil {
		return 0, err
	}
	return bytes, nil
}

// ParseNanoCPUs parses a CPU specification (e.g., "1.5", "2", "50%") into
// nanocpus (1e9 = 1 core). Percentage values are resolved against a single
// core. Returns 0 for empty input.
func ParseNanoCPUs(input string) (int64, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return 0, nil
	}

	if strings.HasSuffix(input, "%") {
		pctStr := strings.TrimSuffix(input, "%")
		pct, err := strconv.ParseFloat(pctStr, 64)
		if err != nil {
			return 0, err
		}
		return limitToInt64("CPU", (pct/100.0)*1e9)
	}

	cores, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return 0, err
	}
	return limitToInt64("CPU", cores*1e9)
}

// limitToInt64 checks the range before the conversion: converting an
// out-of-range float gives a different result on each CPU architecture. The
// negated form also rejects NaN.
func limitToInt64(what string, v float64) (int64, error) {
	if !(v >= 0 && v < math.MaxInt64) {
		return 0, fmt.Errorf("%s value %g is out of range", what, v)
	}
	return int64(v), nil
}

// parseVolumeMounts parses a VolumeMount spec of the form
// "host:container[:mode],host2:container2[:mode]". Each entry becomes a
// docker bind mount string. Invalid entries (fewer than 2 colon-separated
// parts) are skipped.

func parseVolumeMounts(spec string) []string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil
	}
	var binds []string
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.Split(part, ":")
		if len(fields) < 2 {
			continue
		}
		host := fields[0]
		cont := fields[1]
		if host == "" || cont == "" {
			continue
		}
		// The host side of a bind mount is a local path the user typed, so
		// resolve "~" and relative paths to an absolute location.
		host = normalizeUserPath(host)
		mode := ""
		if len(fields) > 2 {
			mode = strings.Join(fields[2:], ":")
		}
		b := host + ":" + cont
		if mode != "" {
			b += ":" + mode
		}
		binds = append(binds, b)
	}
	return binds
}

func (d *DockerService) BuildxPruneReserveCmd(ctx context.Context, reserved string) tea.Cmd {
	return func() tea.Msg {
		if IsPodman() {
			return ActionResultMsg{Err: fmt.Errorf("build cache prune is not available on %s (Docker only)", DetectRuntime())}
		}
		if strings.TrimSpace(reserved) == "" {
			reserved = "5g"
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()

		// builder --keep-storage is the portable equivalent of reserved space.
		out, err := CommandContext(ctx, "builder", "prune", "-a", "-f", "--keep-storage", reserved).CombinedOutput()
		if err != nil {
			// Fallback to buildx reserved-space on the selected builder.
			out2, err2 := CommandContext(ctx, "buildx", "prune", "-f", "--reserved-space", reserved).CombinedOutput()
			if err2 != nil {
				return ActionResultMsg{Err: fmt.Errorf("build cache prune (reserved %s): builder: %w (%s); buildx: %w (%s)",
					reserved, err, strings.TrimSpace(string(out)), err2, strings.TrimSpace(string(out2)))}
			}
			out = out2
		}
		reclaimed := extractReclaimedSpace(string(out))
		if reclaimed != "" {
			return ActionResultMsg{Message: fmt.Sprintf("Build cache pruned (keep %s) — reclaimed: %s", reserved, reclaimed)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Build cache pruned (keep %s)", reserved)}
	}
}

func (d *DockerService) BuildxPruneUntilCmd(ctx context.Context, until string) tea.Cmd {
	return func() tea.Msg {
		if IsPodman() {
			return ActionResultMsg{Err: fmt.Errorf("build cache prune is not available on %s (Docker only)", DetectRuntime())}
		}
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()

		args := []string{"builder", "prune", "-f"}
		until = strings.TrimSpace(until)
		if until != "" {
			args = append(args, "--filter", "until="+until)
		}
		out, err := CommandContext(ctx, args...).CombinedOutput()
		if err != nil {
			bArgs := []string{"buildx", "prune", "-f"}
			if until != "" {
				bArgs = append(bArgs, "--filter", "until="+until)
			}
			out2, err2 := CommandContext(ctx, bArgs...).CombinedOutput()
			if err2 != nil {
				return ActionResultMsg{Err: fmt.Errorf("build cache prune: builder: %w (%s); buildx: %w (%s)",
					err, strings.TrimSpace(string(out)), err2, strings.TrimSpace(string(out2)))}
			}
			out = out2
		}
		reclaimed := extractReclaimedSpace(string(out))
		scope := "all ages"
		if until != "" {
			scope = "until " + until
		}
		if reclaimed != "" {
			return ActionResultMsg{Message: fmt.Sprintf("Build cache pruned (%s) — reclaimed: %s", scope, reclaimed)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Build cache pruned (%s)", scope)}
	}
}

// pruneFilterArgs builds the --filter flags. Every prune gets each filter it
// supports: a dropped filter would delete more than the user asked for.
func pruneFilterArgs(until, label string) []string {
	var args []string
	if until = strings.TrimSpace(until); until != "" {
		args = append(args, "--filter", "until="+until)
	}
	if label = strings.TrimSpace(label); label != "" {
		args = append(args, "--filter", "label="+label)
	}
	return args
}

func (d *DockerService) SystemPruneUntilCmd(ctx context.Context, until, label string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()

		// -a removes unused (not just dangling) images so the action matches its
		// description ("unused containers, networks and images"). Volumes stay
		// untouched — never pass --volumes here.
		args := []string{"system", "prune", "-a", "-f"}
		until = strings.TrimSpace(until)
		args = append(args, pruneFilterArgs(until, label)...)
		cmd := CommandContext(ctx, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("system prune: %w: %s", err, string(out))}
		}
		reclaimed := extractReclaimedSpace(string(out))
		scope := "all unused (no volumes)"
		if until != "" {
			scope = "until " + until + ", no volumes"
		}
		if reclaimed != "" {
			return ActionResultMsg{Message: fmt.Sprintf("System pruned (%s) — reclaimed: %s", scope, reclaimed)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("System pruned (%s)", scope)}
	}
}

func (d *DockerService) ContainersPruneUntilCmd(ctx context.Context, until, label string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()

		args := []string{"container", "prune", "-f"}
		until = strings.TrimSpace(until)
		args = append(args, pruneFilterArgs(until, label)...)
		cmd := CommandContext(ctx, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("container prune: %w: %s", err, string(out))}
		}
		reclaimed := extractReclaimedSpace(string(out))
		scope := "all stopped"
		if until != "" {
			scope = "until " + until
		}
		if reclaimed != "" {
			return ActionResultMsg{Message: fmt.Sprintf("Stopped containers pruned (%s) — reclaimed: %s", scope, reclaimed)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Stopped containers pruned (%s)", scope)}
	}
}

// ImagesPruneCmd removes unused images. danglingOnly=true keeps only dangling
// (default docker image prune). until and label are optional filters.
func (d *DockerService) ImagesPruneCmd(ctx context.Context, until, label string, danglingOnly bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()

		args := []string{"image", "prune", "-f"}
		if !danglingOnly {
			args = append(args, "-a")
		}
		until = strings.TrimSpace(until)
		if until != "" {
			args = append(args, "--filter", "until="+until)
		}
		label = strings.TrimSpace(label)
		if label != "" {
			args = append(args, "--filter", "label="+label)
		}
		cmd := CommandContext(ctx, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("image prune: %w: %s", err, string(out))}
		}
		reclaimed := extractReclaimedSpace(string(out))
		kind := "all unused"
		if danglingOnly {
			kind = "dangling only"
		}
		if reclaimed != "" {
			return ActionResultMsg{Message: fmt.Sprintf("Images pruned (%s) — reclaimed: %s", kind, reclaimed)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Images pruned (%s)", kind)}
	}
}

// NetworksPruneCmd removes unused networks.
func (d *DockerService) NetworksPruneCmd(ctx context.Context, until, label string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		cmd := CommandContext(ctx, append([]string{"network", "prune", "-f"}, pruneFilterArgs(until, label)...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("network prune: %w: %s", err, string(out))}
		}
		return ActionResultMsg{Message: "Unused networks pruned"}
	}
}

// VolumesPruneCmd removes unused volumes, named ones too. Since Docker 23 that
// needs --all. Older engines and Podman do not know the flag and remove named
// volumes without it.
func (d *DockerService) VolumesPruneCmd(ctx context.Context, label string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, longOpTimeout)
		defer cancel()
		filter := pruneFilterArgs("", label)
		out, err := CommandContext(ctx, append([]string{"volume", "prune", "-f", "--all"}, filter...)...).CombinedOutput()
		if err != nil && lacksAllFlag(string(out)) {
			out, err = CommandContext(ctx, append([]string{"volume", "prune", "-f"}, filter...)...).CombinedOutput()
		}
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("volume prune: %w: %s", err, string(out))}
		}
		reclaimed := extractReclaimedSpace(string(out))
		if reclaimed != "" {
			return ActionResultMsg{Message: fmt.Sprintf("Orphan volumes pruned — reclaimed: %s", reclaimed)}
		}
		return ActionResultMsg{Message: "Orphan volumes pruned"}
	}
}

// lacksAllFlag recognizes a CLI without --all, and a new CLI that talks to an
// old daemon.
func lacksAllFlag(out string) bool {
	return strings.Contains(out, "unknown flag: --all") ||
		(strings.Contains(out, "--all") && strings.Contains(out, "requires API version"))
}

func (d *DockerService) ComposeDownPruneCmd(project, until string) tea.Cmd {
	return func() tea.Msg {
		if strings.TrimSpace(project) == "" {
			return ActionResultMsg{Err: fmt.Errorf("compose down requires a project name")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), longOpTimeout)
		defer cancel()

		// NOTE: `docker compose down` does NOT support `--filter`. We apply
		// remove-orphans + volumes + local-image removal to the whole project.
		cmd := CommandContext(ctx, ComposeArgs("--project-name", project, "down", "--remove-orphans", "-v", "--rmi", "local")...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose down (%s): %w: %s", project, err, string(out))}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Compose project '%s' brought down", project)}
	}
}

// humanizeAge renders how long ago t was in a compact, human-readable form
// (used by the orphan-volume list and event timestamps).
func humanizeAge(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

var reclaimedRe = regexp.MustCompile(`(?i)Total reclaimed space:\s*(\S+)`)

// extractReclaimedSpace parses the "Total reclaimed space" line from docker prune output.
func extractReclaimedSpace(output string) string {
	matches := reclaimedRe.FindStringSubmatch(output)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}
