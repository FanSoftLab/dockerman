package docker

import (
	"fmt"
	"sort"
	"strings"
)

// DockerfileInstruction is one parsed line of a Dockerfile.
type DockerfileInstruction struct {
	Command string // FROM, RUN, ENV, USER, WORKDIR, EXPOSE, CMD, ENTRYPOINT, ...
	Args    string
	LineNo  int
}

// DockerfileWarning is an advisory surfaced by AnalyzeDockerfile.
type DockerfileWarning struct {
	Line     int
	Severity string // "warn" | "info"
	Message  string
}

// ParseDockerfile does a best-effort parse of Dockerfile content, honoring line
// continuations and ignoring comments/blank lines. It is deliberately tolerant:
// unknown instructions are returned with their command so callers can ignore
// them.
func ParseDockerfile(content string) []DockerfileInstruction {
	var out []DockerfileInstruction
	lines := strings.Split(content, "\n")
	var continuation strings.Builder
	contLine := 0
	for i, raw := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if continuation.Len() > 0 {
			continuation.WriteString(" " + strings.TrimSpace(strings.TrimPrefix(trimmed, "\\")))
			if !strings.HasSuffix(trimmed, "\\") {
				full := strings.TrimSpace(continuation.String())
				out = append(out, splitInstruction(full, contLine))
				continuation.Reset()
			}
			continue
		}
		if strings.HasSuffix(trimmed, "\\") {
			continuation.WriteString(strings.TrimSpace(strings.TrimSuffix(trimmed, "\\")))
			contLine = lineNo
			continue
		}
		out = append(out, splitInstruction(trimmed, lineNo))
	}
	if continuation.Len() > 0 {
		out = append(out, splitInstruction(strings.TrimSpace(continuation.String()), contLine))
	}
	return out
}

func splitInstruction(line string, lineNo int) DockerfileInstruction {
	parts := strings.SplitN(line, " ", 2)
	cmd := strings.ToUpper(parts[0])
	args := ""
	if len(parts) > 1 {
		args = strings.TrimSpace(parts[1])
	}
	return DockerfileInstruction{Command: cmd, Args: args, LineNo: lineNo}
}

// AnalyzeDockerfile surfaces advisory warnings about a Dockerfile: using the
// `latest` tag, running as root, missing USER, too many RUN layers, exposed
// ports, etc. It is read-only and never executes anything.
func AnalyzeDockerfile(content string) []DockerfileWarning {
	insts := ParseDockerfile(content)
	var warnings []DockerfileWarning

	if len(insts) == 0 {
		return []DockerfileWarning{{Line: 0, Severity: "warn", Message: "Dockerfile appears empty or unparsable."}}
	}

	hasFrom := false
	hasUser := false
	runCount := 0
	fromTag := ""
	for _, in := range insts {
		switch in.Command {
		case "FROM":
			hasFrom = true
			fromTag = parseFromTag(in.Args)
			if fromTag == "latest" {
				warnings = append(warnings, DockerfileWarning{
					Line: in.LineNo, Severity: "warn",
					Message: "Base image uses the 'latest' tag — pin to an explicit version for reproducible builds.",
				})
			}
		case "RUN":
			runCount++
		case "USER":
			hasUser = true
			if strings.EqualFold(in.Args, "root") || in.Args == "0" {
				warnings = append(warnings, DockerfileWarning{
					Line: in.LineNo, Severity: "warn",
					Message: "Container runs as root — prefer a non-root USER for better security.",
				})
			}
		case "EXPOSE":
			// informational; nothing wrong
		case "ENTRYPOINT", "CMD":
			// informational
		}
	}

	if !hasFrom {
		warnings = append(warnings, DockerfileWarning{Line: 0, Severity: "warn", Message: "No FROM instruction found."})
	}
	if !hasUser {
		warnings = append(warnings, DockerfileWarning{
			Line: 0, Severity: "warn",
			Message: "No USER instruction — the container will run as root by default.",
		})
	}
	if runCount > 10 {
		warnings = append(warnings, DockerfileWarning{
			Line: 0, Severity: "info",
			Message: fmt.Sprintf("Many RUN layers (%d) — consider chaining with '&&' or multi-stage builds to shrink the image.", runCount),
		})
	}

	sort.SliceStable(warnings, func(i, j int) bool {
		if warnings[i].Line == warnings[j].Line {
			return warnings[i].Severity == "warn"
		}
		return warnings[i].Line < warnings[j].Line
	})
	return warnings
}

// parseFromTag extracts the tag portion of a FROM argument, handling the
// `FROM --platform=... image:tag AS name` form.
func parseFromTag(args string) string {
	args = strings.TrimSpace(args)
	// strip build flags
	for strings.HasPrefix(args, "--") {
		sp := strings.IndexByte(args, ' ')
		if sp < 0 {
			return ""
		}
		args = strings.TrimSpace(args[sp+1:])
	}
	// drop stage alias
	if as := strings.Index(args, " AS "); as >= 0 {
		args = strings.TrimSpace(args[:as])
	} else if as := strings.Index(args, " as "); as >= 0 {
		args = strings.TrimSpace(args[:as])
	}
	// registry/namespace handling: split on last ':'
	if idx := strings.LastIndex(args, ":"); idx >= 0 {
		// ensure ':' is in the image part, not a port
		if !strings.Contains(args[idx:], "/") {
			return strings.TrimSpace(args[idx+1:])
		}
	}
	return ""
}

// FormatDockerfileReport renders the analysis warnings into a viewport-ready
// string for the inspect modal.
func FormatDockerfileReport(content string) string {
	warns := AnalyzeDockerfile(content)
	if len(warns) == 0 {
		return "No issues found in this Dockerfile."
	}
	var b strings.Builder
	b.WriteString("Dockerfile Analysis\n")
	b.WriteString("====================\n\n")
	for _, w := range warns {
		loc := "global"
		if w.Line > 0 {
			loc = fmt.Sprintf("line %d", w.Line)
		}
		b.WriteString(fmt.Sprintf("[%s] %s: %s\n", strings.ToUpper(w.Severity), loc, w.Message))
	}
	return b.String()
}
