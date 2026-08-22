package docker

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ComposeWarning is an advisory surfaced by AnalyzeComposeFile.
type ComposeWarning struct {
	Service  string
	Severity string // "warn" | "info"
	Message  string
}

// composeService is a best-effort projection of a compose service entry.
type composeService struct {
	Image     string        `yaml:"image"`
	Build     interface{}   `yaml:"build"`
	DependsOn interface{}   `yaml:"depends_on"`
	Ports     []interface{} `yaml:"ports"`
	Volumes   []interface{} `yaml:"volumes"`
}

type composeDoc struct {
	Version  string                    `yaml:"version"`
	Services map[string]composeService `yaml:"services"`
}

// hostPortOf extracts the host-side port from a compose port mapping, which may
// be a "HOST:CONTAINER" string or a mapping with a `published` key.
func hostPortOf(raw interface{}) string {
	switch v := raw.(type) {
	case string:
		if idx := strings.IndexByte(v, ':'); idx >= 0 {
			return strings.TrimSpace(v[:idx])
		}
		return strings.TrimSpace(v)
	case map[string]interface{}:
		if p, ok := v["published"]; ok {
			return fmt.Sprintf("%v", p)
		}
		if p, ok := v["target"]; ok {
			return fmt.Sprintf("%v", p)
		}
	}
	return ""
}

func serviceNames(deps interface{}) []string {
	var names []string
	switch d := deps.(type) {
	case []interface{}:
		for _, x := range d {
			names = append(names, fmt.Sprintf("%v", x))
		}
	case map[string]interface{}:
		for k := range d {
			names = append(names, k)
		}
	}
	return names
}

// AnalyzeComposeFile does a best-effort lint of compose YAML content and returns
// advisory warnings. It tolerates unreadable/malformed input by returning a
// single error warning rather than panicking.
func AnalyzeComposeFile(content string) []ComposeWarning {
	var doc composeDoc
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return []ComposeWarning{{Service: "", Severity: "warn", Message: "Could not parse YAML: " + err.Error()}}
	}
	if doc.Services == nil {
		return []ComposeWarning{{Service: "", Severity: "warn", Message: "No 'services' section found."}}
	}

	var warnings []ComposeWarning
	declaredVolumes := map[string]bool{}
	for name, svc := range doc.Services {
		if svc.Image == "" && svc.Build == nil {
			warnings = append(warnings, ComposeWarning{
				Service: name, Severity: "warn",
				Message: "Service has neither 'image' nor 'build' — it cannot be created.",
			})
		}
		for _, dep := range serviceNames(svc.DependsOn) {
			if _, ok := doc.Services[dep]; !ok {
				warnings = append(warnings, ComposeWarning{
					Service: name, Severity: "warn",
					Message: fmt.Sprintf("depends_on references undefined service '%s'.", dep),
				})
			}
		}
		for _, p := range svc.Ports {
			port := hostPortOf(p)
			if port != "" {
				if _, err := strconv.Atoi(strings.Split(port, "/")[0]); err != nil {
					warnings = append(warnings, ComposeWarning{
						Service: name, Severity: "warn",
						Message: fmt.Sprintf("Port mapping '%s' is not a valid host port.", port),
					})
				}
			}
		}
		for _, vol := range svc.Volumes {
			if vs, ok := vol.(string); ok {
				// named volume form: name:/path or ./bind:/path
				parts := strings.SplitN(vs, ":", 2)
				if len(parts) == 2 && !strings.HasPrefix(parts[0], ".") && !strings.HasPrefix(parts[0], "/") {
					declaredVolumes[parts[0]] = true
				}
			}
		}
	}

	// Detect host port collisions across services.
	seen := map[string]string{}
	for name, svc := range doc.Services {
		for _, p := range svc.Ports {
			port := hostPortOf(p)
			if port == "" {
				continue
			}
			if owner, ok := seen[port]; ok {
				warnings = append(warnings, ComposeWarning{
					Service: name, Severity: "warn",
					Message: fmt.Sprintf("Host port %s collides with service '%s'.", port, owner),
				})
			} else {
				seen[port] = name
			}
		}
	}

	// Detect top-level volumes declared but unused by any service.
	var topVols map[string]interface{}
	if m, err := decodeTopLevelVolumes(content); err == nil {
		topVols = m
	}
	for vol := range topVols {
		if !declaredVolumes[vol] {
			warnings = append(warnings, ComposeWarning{
				Service: "", Severity: "info",
				Message: fmt.Sprintf("Top-level volume '%s' is declared but not used by any service.", vol),
			})
		}
	}

	sort.SliceStable(warnings, func(i, j int) bool {
		if warnings[i].Service == warnings[j].Service {
			return warnings[i].Message < warnings[j].Message
		}
		return warnings[i].Service < warnings[j].Service
	})
	return warnings
}

// decodeTopLevelVolumes extracts the top-level `volumes:` mapping independently
// so the per-service scan does not have to understand the whole schema.
func decodeTopLevelVolumes(content string) (map[string]interface{}, error) {
	var top struct {
		Volumes map[string]interface{} `yaml:"volumes"`
	}
	if err := yaml.Unmarshal([]byte(content), &top); err != nil {
		return nil, err
	}
	return top.Volumes, nil
}

// FormatComposeReport renders the compose analysis warnings into a
// viewport-ready string for the inspect modal.
func FormatComposeReport(content string) string {
	warns := AnalyzeComposeFile(content)
	if len(warns) == 0 {
		return "No issues found in this compose file."
	}
	var b strings.Builder
	b.WriteString("Compose Config Analysis\n")
	b.WriteString("========================\n\n")
	for _, w := range warns {
		svc := "global"
		if w.Service != "" {
			svc = w.Service
		}
		b.WriteString(fmt.Sprintf("[%s] %s: %s\n", strings.ToUpper(w.Severity), svc, w.Message))
	}
	return b.String()
}
