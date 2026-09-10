// env_manager.go — Wave 2 (2.3): the environment manager backing domain.ModalEnvManager.
// Everything in this file is pure (parse/compare/format/mask) except the two
// small file commands at the bottom, so the diff/missing/unused logic is unit
// testable without a Docker daemon.

package ui

import "dockerman/internal/docker"

import (
	"dockerman/internal/domain"
	"fmt"
	"os"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// envMask is what a masked (secret) value renders as.
const envMask = "********"

// EnvVar is a single KEY=VALUE pair.
type EnvVar struct {
	Key   string
	Value string
}

// String renders the pair back into its KEY=VALUE form.
func (e EnvVar) String() string { return e.Key + "=" + e.Value }

// ParseEnvEntries parses the raw `KEY=VALUE` strings Docker reports for a
// container. Entries without "=" are kept with an empty value so nothing is
// silently dropped from the user's view.
func ParseEnvEntries(entries []string) []EnvVar {
	var out []EnvVar
	for _, e := range entries {
		e = strings.TrimRight(e, "\r")
		if strings.TrimSpace(e) == "" {
			continue
		}
		k, v, found := strings.Cut(e, "=")
		if !found {
			out = append(out, EnvVar{Key: strings.TrimSpace(e)})
			continue
		}
		out = append(out, EnvVar{Key: strings.TrimSpace(k), Value: v})
	}
	return out
}

// ParseDotEnv parses a `.env` file body: comments and blank lines are skipped,
// an optional `export ` prefix is dropped and surrounding quotes are removed.
func ParseDotEnv(content string) []EnvVar {
	var out []EnvVar
	for _, raw := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		val := strings.TrimSpace(v)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		out = append(out, EnvVar{Key: key, Value: val})
	}
	return out
}

// FormatDotEnv renders variables as a `.env` file body (one KEY=VALUE per line,
// trailing newline included).
func FormatDotEnv(vars []EnvVar) string {
	var b strings.Builder
	for _, v := range vars {
		b.WriteString(v.Key)
		b.WriteString("=")
		b.WriteString(v.Value)
		b.WriteString("\n")
	}
	return b.String()
}

// EnvLookup finds a key (exact match).
func EnvLookup(vars []EnvVar, key string) (string, bool) {
	for _, v := range vars {
		if v.Key == key {
			return v.Value, true
		}
	}
	return "", false
}

// SetEnvVar adds or updates a key, preserving the existing order.
func SetEnvVar(vars []EnvVar, key, value string) []EnvVar {
	for i := range vars {
		if vars[i].Key == key {
			vars[i].Value = value
			return vars
		}
	}
	return append(vars, EnvVar{Key: key, Value: value})
}

// RemoveEnvVar deletes a key if present.
func RemoveEnvVar(vars []EnvVar, key string) []EnvVar {
	out := make([]EnvVar, 0, len(vars))
	for _, v := range vars {
		if v.Key == key {
			continue
		}
		out = append(out, v)
	}
	return out
}

// MergeEnv overlays one set onto another: existing keys are updated in place
// and new keys are appended, so a merge import never reorders the container's
// own variables.
func MergeEnv(base, overlay []EnvVar) []EnvVar {
	out := make([]EnvVar, len(base))
	copy(out, base)
	for _, v := range overlay {
		out = SetEnvVar(out, v.Key, v.Value)
	}
	return out
}

// EnvChange records a key whose value differs between two sets.
type EnvChange struct {
	Key  string
	From string
	To   string
}

// EnvComparison is the result of comparing a current env against a baseline.
// Missing = defined in the baseline but absent from the current set.
// Unused   = present in the current set but absent from the baseline.
type EnvComparison struct {
	Missing []EnvVar
	Unused  []EnvVar
	Changed []EnvChange
	Same    int
}

// Empty reports whether the two sets are equivalent.
func (c EnvComparison) Empty() bool {
	return len(c.Missing) == 0 && len(c.Unused) == 0 && len(c.Changed) == 0
}

// Summary renders the short, user-facing description of the comparison.
func (c EnvComparison) Summary() string {
	if c.Empty() {
		return fmt.Sprintf("identical (%d variables match)", c.Same)
	}
	parts := []string{
		fmt.Sprintf("%d missing", len(c.Missing)),
		fmt.Sprintf("%d unused", len(c.Unused)),
		fmt.Sprintf("%d changed", len(c.Changed)),
	}
	out := strings.Join(parts, ", ")
	if len(c.Changed) > 0 {
		var keys []string
		for i, ch := range c.Changed {
			if i >= 4 {
				keys = append(keys, "…")
				break
			}
			keys = append(keys, ch.Key)
		}
		out += "  •  changed: " + strings.Join(keys, ", ")
	}
	return out
}

// CompareEnv compares a current environment against a baseline (usually a
// `.env` file). The result is deterministic: every slice is sorted by key.
func CompareEnv(current, baseline []EnvVar) EnvComparison {
	curMap := make(map[string]string, len(current))
	curOrder := make([]string, 0, len(current))
	for _, v := range current {
		if _, dup := curMap[v.Key]; !dup {
			curOrder = append(curOrder, v.Key)
		}
		curMap[v.Key] = v.Value
	}
	baseMap := make(map[string]string, len(baseline))
	baseOrder := make([]string, 0, len(baseline))
	for _, v := range baseline {
		if _, dup := baseMap[v.Key]; !dup {
			baseOrder = append(baseOrder, v.Key)
		}
		baseMap[v.Key] = v.Value
	}

	var cmp EnvComparison
	for _, k := range baseOrder {
		bv := baseMap[k]
		cv, ok := curMap[k]
		switch {
		case !ok:
			cmp.Missing = append(cmp.Missing, EnvVar{Key: k, Value: bv})
		case cv != bv:
			cmp.Changed = append(cmp.Changed, EnvChange{Key: k, From: cv, To: bv})
		default:
			cmp.Same++
		}
	}
	for _, k := range curOrder {
		if _, ok := baseMap[k]; !ok {
			cmp.Unused = append(cmp.Unused, EnvVar{Key: k, Value: curMap[k]})
		}
	}

	sort.Slice(cmp.Missing, func(i, j int) bool { return cmp.Missing[i].Key < cmp.Missing[j].Key })
	sort.Slice(cmp.Unused, func(i, j int) bool { return cmp.Unused[i].Key < cmp.Unused[j].Key })
	sort.Slice(cmp.Changed, func(i, j int) bool { return cmp.Changed[i].Key < cmp.Changed[j].Key })
	return cmp
}

// envSecretHints are the key fragments that mark a value as sensitive.
var envSecretHints = []string{
	"PASS", "SECRET", "TOKEN", "KEY", "CREDENTIAL", "PRIVATE", "AUTH",
	"SALT", "SIGNATURE", "CERT", "DSN", "SESSION",
}

// IsSecretKey reports whether a variable name looks like it holds a secret and
// should therefore be masked until the user explicitly reveals it.
func IsSecretKey(key string) bool {
	up := strings.ToUpper(key)
	for _, h := range envSecretHints {
		if strings.Contains(up, h) {
			return true
		}
	}
	return false
}

// MaskEnvValue returns the fixed-width mask used for hidden values.
func MaskEnvValue(string) string { return envMask }

// RenderEnvValue masks secret-looking values unless reveal is set. Non-secret
// values are always shown so the tab stays useful with masking on.
func RenderEnvValue(key, value string, reveal bool) string {
	if reveal || !IsSecretKey(key) {
		return value
	}
	if value == "" {
		return ""
	}
	return MaskEnvValue(value)
}

// ---------------------------------------------------------------------------
// Model state
// ---------------------------------------------------------------------------

// EnvInputMode is the sub-prompt currently active inside the env manager.
type EnvInputMode int

const (
	// EnvInputNone means the list has the keyboard.
	EnvInputNone EnvInputMode = iota
	// EnvInputAdd prompts for a KEY=VALUE pair.
	EnvInputAdd
	// EnvInputImportMerge prompts for a .env path to merge in.
	EnvInputImportMerge
	// EnvInputImportReplace prompts for a .env path that replaces the set.
	EnvInputImportReplace
	// EnvInputExport prompts for the .env path to write.
	EnvInputExport
	// EnvInputBaseline prompts for the .env baseline to compare against.
	EnvInputBaseline
)

// Prompt returns the label shown for the active sub-prompt.
func (m EnvInputMode) Prompt() string {
	switch m {
	case EnvInputAdd:
		return "Add variable (KEY=VALUE):"
	case EnvInputImportMerge:
		return "Import .env (merge) — path:"
	case EnvInputImportReplace:
		return "Import .env (replace all) — path:"
	case EnvInputExport:
		return "Export .env — path:"
	case EnvInputBaseline:
		return "Compare with .env baseline — path:"
	}
	return ""
}

// EnvManagerState is the state behind domain.ModalEnvManager.
type EnvManagerState struct {
	ContainerID   string
	ContainerName string
	// Original is the container's env as loaded; Vars is the working set the
	// user edits. Applying the working set requires a container recreate, so the
	// manager only ever shows the delta ("diff before restart") and exports.
	Original []EnvVar
	Vars     []EnvVar

	Reveal bool
	Sel    int

	BaselinePath string
	Baseline     []EnvVar
	HasBaseline  bool
	Compare      EnvComparison

	ShowRestartDiff bool

	Mode   EnvInputMode
	Input  string
	Status string
}

// NewEnvManagerState seeds the manager from a container's env list.
func NewEnvManagerState(containerID, name string, env []string) EnvManagerState {
	vars := ParseEnvEntries(env)
	working := make([]EnvVar, len(vars))
	copy(working, vars)
	return EnvManagerState{
		ContainerID:   containerID,
		ContainerName: name,
		Original:      vars,
		Vars:          working,
	}
}

// PendingChanges is the "diff before restart": what would change if the
// container were recreated with the working set.
func (s EnvManagerState) PendingChanges() EnvComparison {
	// Baseline = working set, current = original, so "missing" reads as
	// "variables the restart would add".
	return CompareEnv(s.Original, s.Vars)
}

// Dirty reports whether the working set differs from the container's env.
func (s EnvManagerState) Dirty() bool {
	return !s.PendingChanges().Empty()
}

// Recompare refreshes the baseline comparison after the working set changed.
func (s *EnvManagerState) Recompare() {
	if s.HasBaseline {
		s.Compare = CompareEnv(s.Vars, s.Baseline)
	}
}

// ClampSel keeps the cursor inside the working set.
func (s *EnvManagerState) ClampSel() {
	if s.Sel < 0 {
		s.Sel = 0
	}
	if s.Sel > len(s.Vars)-1 {
		s.Sel = len(s.Vars) - 1
	}
	if s.Sel < 0 {
		s.Sel = 0
	}
}

// ---------------------------------------------------------------------------
// File commands (.env import/export)
// ---------------------------------------------------------------------------

// EnvFilePurpose distinguishes what a loaded `.env` file is used for.
type EnvFilePurpose int

const (
	// EnvPurposeMerge merges the file into the working set.
	EnvPurposeMerge EnvFilePurpose = iota
	// EnvPurposeReplace replaces the working set with the file.
	EnvPurposeReplace
	// EnvPurposeBaseline stores the file as the comparison baseline.
	EnvPurposeBaseline
)

// EnvFileLoadedMsg carries a parsed `.env` file.
type EnvFileLoadedMsg struct {
	Path    string
	Vars    []EnvVar
	Purpose EnvFilePurpose
	Err     error
}

// LoadEnvFileCmd reads and parses a `.env` file (read-only).
func LoadEnvFileCmd(path string, purpose EnvFilePurpose) tea.Cmd {
	return func() tea.Msg {
		full := normalizeUserPath(path)
		data, err := os.ReadFile(full)
		if err != nil {
			return EnvFileLoadedMsg{Path: full, Purpose: purpose, Err: err}
		}
		return EnvFileLoadedMsg{Path: full, Purpose: purpose, Vars: ParseDotEnv(string(data))}
	}
}

// WriteEnvFileCmd writes the working set to a `.env` file.
func WriteEnvFileCmd(path string, vars []EnvVar) tea.Cmd {
	body := FormatDotEnv(vars)
	return func() tea.Msg {
		full := normalizeUserPath(path)
		if err := os.WriteFile(full, []byte(body), 0644); err != nil {
			return docker.ActionResultMsg{Err: fmt.Errorf("failed to write %s: %w", full, err)}
		}
		return docker.ActionResultMsg{Message: fmt.Sprintf("Exported %d variable(s) to %s", len(vars), full)}
	}
}

// EnvEditFormFromVars builds an EditEnvForm from a raw environment string for
// the modal editor.
func EnvEditFormFromVars(containerID string, vars string) domain.EditEnvForm {
	return domain.EditEnvForm{
		ContainerID: containerID,
		EnvContent:  vars,
	}
}

func envVarsToStrings(vars []EnvVar) []string {
	out := make([]string, len(vars))
	for i, v := range vars {
		out[i] = v.Key + "=" + v.Value
	}
	return out
}
