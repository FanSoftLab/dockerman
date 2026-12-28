package docker

import "dockerman/internal/domain"

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/container"
)

// logsOptionsFor converts the advanced log filter state into Docker's
// LogsOptions. Only the daemon-side controls live here (timestamps, tail,
// since/until); level/regex/JSON filtering is applied client-side so it can be
// toggled without re-fetching.
func LogsOptionsFor(f domain.LogFilterState, follow bool) container.LogsOptions {
	tail := strings.TrimSpace(f.TailN)
	if tail == "" {
		tail = "5000"
	}
	return container.LogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Timestamps: f.Timestamps,
		Follow:     follow,
		Tail:       tail,
		Since:      strings.TrimSpace(f.Since),
		Until:      strings.TrimSpace(f.Until),
	}
}

// logLevelOf classifies a log line into error/warn/info/debug, or "" when no
// severity keyword is present. It mirrors colorizeLogLine's precedence so the
// filter and the colors always agree.
func LogLevelOf(line string) string {
	u := strings.ToUpper(line)
	switch {
	case strings.Contains(u, "ERROR"), strings.Contains(u, "ERR "), strings.Contains(u, "FATAL"), strings.Contains(u, "PANIC"):
		return "error"
	case strings.Contains(u, "WARN"):
		return "warn"
	case strings.Contains(u, "INFO"):
		return "info"
	case strings.Contains(u, "DEBUG"), strings.Contains(u, "TRACE"):
		return "debug"
	}
	return ""
}

// logLevelRank orders severities so a "warn" filter also shows errors, matching
// how log levels are conventionally understood as thresholds.
func logLevelRank(level string) int {
	switch level {
	case "error":
		return 3
	case "warn":
		return 2
	case "info":
		return 1
	case "debug":
		return 0
	}
	return -1
}

// logLineMatchesFilter reports whether a line survives the level + regex
// filters. A nil re means "no regex filter".
func LogLineMatchesFilter(line string, level string, re *regexp.Regexp) bool {
	if level != "" {
		want := logLevelRank(level)
		got := logLevelRank(LogLevelOf(line))
		if got < want {
			return false
		}
	}
	if re != nil && !re.MatchString(line) {
		return false
	}
	return true
}

// compileLogRegex compiles the user's regex, returning nil when it is empty or
// invalid (an invalid pattern must never hide the whole buffer).
func CompileLogRegex(pattern string) *regexp.Regexp {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil
	}
	return re
}

// prettyJSONLine pretty-prints the JSON object embedded in a log line, keeping
// any leading timestamp prefix intact. Non-JSON lines are returned unchanged.
func PrettyJSONLine(line string) string {
	prefix := ""
	body := line
	if idx := strings.IndexAny(line, "{["); idx > 0 {
		prefix = line[:idx]
		body = line[idx:]
	}
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return line
	}
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(trimmed), strings.Repeat(" ", 6), "  "); err != nil {
		return line
	}
	return prefix + out.String()
}

// logTimestampOf parses the RFC3339 timestamp Docker prepends when Timestamps
// is enabled. ok is false when the line carries no parsable timestamp.
func logTimestampOf(line string) (time.Time, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, fields[0]); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// computeLogRate estimates the incoming log rate (lines/second) from the
// timestamps present in the tail of the buffer. It returns 0 when the buffer
// carries no usable timestamps or spans no measurable time.
func ComputeLogRate(lines []string) float64 {
	const window = 200
	start := 0
	if len(lines) > window {
		start = len(lines) - window
	}
	var first, last time.Time
	counted := 0
	for _, l := range lines[start:] {
		t, ok := logTimestampOf(l)
		if !ok {
			continue
		}
		if counted == 0 {
			first = t
		}
		last = t
		counted++
	}
	if counted < 2 {
		return 0
	}
	span := last.Sub(first).Seconds()
	if span <= 0 {
		return 0
	}
	return float64(counted-1) / span
}

// AllContainerLogsMsg carries the aggregated multi-container log snapshot.
type AllContainerLogsMsg struct {
	Lines []string
	Err   error
}

// FetchAllContainersLogsCmd fans out `ContainerLogs` across every running
// container and returns a single interleaved, name-prefixed buffer. Used by the
// "all containers" logs view.
func (d *DockerService) FetchAllContainersLogsCmd(f domain.LogFilterState) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return AllContainerLogsMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		containers, err := d.api().ContainerList(ctx, container.ListOptions{})
		if err != nil {
			return AllContainerLogsMsg{Err: fmt.Errorf("failed to list containers for logs: %w", err)}
		}

		opts := LogsOptionsFor(f, false)
		// A per-container tail keeps the aggregate buffer bounded regardless of
		// how many containers are running.
		opts.Tail = "300"

		var all []string
		for _, c := range containers {
			name := "unnamed"
			if len(c.Names) > 0 {
				name = strings.TrimPrefix(c.Names[0], "/")
			}
			reader, rerr := d.api().ContainerLogs(ctx, c.ID, opts)
			if rerr != nil {
				all = append(all, fmt.Sprintf("[%s] <logs unavailable: %v>", name, rerr))
				continue
			}
			buf := new(bytes.Buffer)
			_, _ = io.Copy(buf, reader)
			closeWithLog(reader)
			// TTY containers emit raw bytes; frame-stripping them would drop
			// every line from the aggregate view.
			text := buf.String()
			if !d.containerIsTTY(ctx, c.ID) {
				text = sanitizeDockerLogs(buf.Bytes())
			}
			for _, line := range splitLogLines(normalizeLogNewlines(text)) {
				all = append(all, "["+name+"] "+line)
			}
		}
		if len(all) == 0 {
			all = []string{"<no running containers>"}
		}
		return AllContainerLogsMsg{Lines: all}
	}
}
