// rendering, dispatch and key-routing tests.

package ui

import "dockerman/internal/docker"
import "dockerman/internal/domain"

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// sampleDiff builds a small diff payload used by several tests.
func sampleDiff() docker.FileDiffData {
	left := []string{"DB_HOST=localhost", "DB_PORT=5432", "ONLY_LOCAL=1"}
	right := []string{"DB_HOST=db.internal", "DB_PORT=5432", "ONLY_CONTAINER=2"}
	return docker.FileDiffData{
		LeftLabel:  "local /tmp/app.env",
		RightLabel: "web /app/.env",
		LeftPath:   "/tmp/app.env",
		RightPath:  "/app/.env",
		Result:     docker.ComputeLineDiff(left, right),
	}
}

func TestRenderDiff_InlineSideBySideLoadingAndError(t *testing.T) {
	mv := NewModalView(DefaultStyles())
	w, h := 120, 40

	data := sampleDiff()
	inline := mv.RenderDiff(data, w, h)
	for _, want := range []string{"FILE DIFF", "inline", "DB_HOST=localhost", "DB_HOST=db.internal", "changed: DB_HOST", "read-only"} {
		if !strings.Contains(inline, want) {
			t.Errorf("inline diff should contain %q:\n%s", want, inline)
		}
	}

	data.SideBySide = true
	side := mv.RenderDiff(data, w, h)
	if !strings.Contains(side, "side-by-side") || !strings.Contains(side, "│") {
		t.Errorf("side-by-side diff missing columns:\n%s", side)
	}

	loading := mv.RenderDiff(docker.FileDiffData{Loading: true, LeftLabel: "a", RightLabel: "b"}, w, h)
	if !strings.Contains(loading, "loading") {
		t.Errorf("loading state missing:\n%s", loading)
	}

	failed := mv.RenderDiff(docker.FileDiffData{Err: "no such file"}, w, h)
	if !strings.Contains(failed, "no such file") {
		t.Errorf("error state missing:\n%s", failed)
	}

	same := mv.RenderDiff(docker.FileDiffData{Result: docker.ComputeLineDiff([]string{"a"}, []string{"a"})}, w, h)
	if !strings.Contains(same, "identical") {
		t.Errorf("identical files should say so:\n%s", same)
	}

	// A stale offset beyond the row count must not panic.
	data.Offset = 999
	_ = mv.RenderDiff(data, w, h)
	// Tiny terminals must not panic either.
	_ = mv.RenderDiff(data, 40, 12)
}

func TestDiffWindowClampsOffset(t *testing.T) {
	lines := make([]docker.DiffLine, 10)
	rows, label := diffWindow(lines, 0, 4)
	if len(rows) != 4 || label != "(1-4 of 10)" {
		t.Errorf("window = %d rows, label %q", len(rows), label)
	}
	rows, label = diffWindow(lines, 8, 4)
	if len(rows) != 2 || label != "(9-10 of 10)" {
		t.Errorf("tail window = %d rows, label %q", len(rows), label)
	}
	if rows, _ := diffWindow(lines, 99, 4); len(rows) != 0 {
		t.Errorf("out-of-range offset produced %d rows", len(rows))
	}
	if rows, _ := diffWindow(lines, -5, 4); len(rows) != 4 {
		t.Errorf("negative offset produced %d rows", len(rows))
	}
	if _, label := diffWindow(lines[:2], 0, 4); label != "" {
		t.Errorf("short lists need no position label, got %q", label)
	}
}

func TestHandleDiffKeys_ScrollAndToggle(t *testing.T) {
	m := newTestModel()
	m.activeModal = domain.ModalDiff
	m.diffData = sampleDiff()

	m.handleDiffKeys("down")
	if m.diffData.Offset != 1 {
		t.Errorf("offset after down = %d", m.diffData.Offset)
	}
	m.handleDiffKeys("up")
	m.handleDiffKeys("up")
	if m.diffData.Offset != 0 {
		t.Errorf("offset must not go negative, got %d", m.diffData.Offset)
	}
	m.handleDiffKeys("end")
	if m.diffData.Offset != len(m.diffData.Result.Lines)-1 {
		t.Errorf("end offset = %d, want %d", m.diffData.Offset, len(m.diffData.Result.Lines)-1)
	}
	m.handleDiffKeys("home")
	if m.diffData.Offset != 0 {
		t.Errorf("home offset = %d", m.diffData.Offset)
	}
	m.handleDiffKeys("pgdown")
	m.handleDiffKeys("pgup")
	if m.diffData.Offset != 0 {
		t.Errorf("paging back should return to the top, got %d", m.diffData.Offset)
	}

	if m.diffData.SideBySide {
		t.Fatal("diff starts inline")
	}
	m.handleDiffKeys("s")
	if !m.diffData.SideBySide {
		t.Error("[s] must toggle side-by-side")
	}
	m.handleDiffKeys("q")
	if m.activeModal != domain.ModalNone {
		t.Error("[q] must close the diff modal")
	}
}

func TestApplyFileDiff_SuccessAndFailure(t *testing.T) {
	m := newTestModel()
	m.diffData = docker.FileDiffData{Loading: true}
	m.applyFileDiff(docker.FileDiffMsg{
		LocalPath: "/tmp/app.env", ContainerPath: "/app/.env",
		Local:     "DB_HOST=localhost\nSHARED=1\n",
		Container: "DB_HOST=db\nSHARED=1\n",
	})
	if m.diffData.Loading {
		t.Error("loading flag must be cleared")
	}
	if m.diffData.Result.Changed != 1 {
		t.Errorf("expected one changed line, got %+v", m.diffData.Result)
	}
	if !strings.Contains(m.statusNotification, "DB_HOST") {
		t.Errorf("status should summarise the diff: %q", m.statusNotification)
	}

	m.diffData.Loading = true
	m.applyFileDiff(docker.FileDiffMsg{Err: errString("permission denied")})
	if m.diffData.Err == "" || m.diffData.Loading {
		t.Errorf("failed diff = %+v", m.diffData)
	}
}

func TestOpenFileDiff_RequiresPairedFiles(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabFiles
	m.currentFocus = domain.FocusFilePaneLocal
	m.containers = []domain.ContainerItem{{ID: "abc123", Name: "web"}}
	m.selectedContainerID = "abc123"

	// No files selected at all: the user gets an explanation, not a modal.
	if cmd := m.openFileDiff(); cmd == nil {
		t.Error("expected a status command explaining the missing selection")
	} else {
		cmd()
	}
	if m.activeModal == domain.ModalDiff {
		t.Error("diff modal must not open without a file pair")
	}
	if !strings.Contains(m.statusNotification, "Diff needs") {
		t.Errorf("status = %q", m.statusNotification)
	}

	// Same name in both panes: the modal opens and a fetch is scheduled.
	m.localPath = "/home/user"
	m.containerPath = "/app"
	m.localFiles = []domain.FileItem{{Name: "app.env"}}
	m.containerFiles = []domain.FileItem{{Name: "app.env"}}
	cmd := m.openFileDiff()
	if cmd == nil {
		t.Fatal("expected a fetch command")
	}
	if m.activeModal != domain.ModalDiff {
		t.Fatalf("active modal = %v, want domain.ModalDiff", m.activeModal)
	}
	if m.diffData.LeftPath != "/home/user/app.env" || m.diffData.RightPath != "/app/app.env" {
		t.Errorf("diff paths = %q / %q", m.diffData.LeftPath, m.diffData.RightPath)
	}
	if !m.diffData.Loading {
		t.Error("diff should start in the loading state")
	}
}

func TestHandleWave2Keys_ClaimsOnlyItsCombinations(t *testing.T) {
	m := newTestModel()
	m.containers = []domain.ContainerItem{{ID: "abc123", Name: "web", Env: []string{"A=1"}}}
	m.selectedContainerID = "abc123"

	// Files tab: [D] opens the diff flow.
	m.currentTab = domain.TabFiles
	if _, handled := m.handleContainerToolKeys("D"); !handled {
		t.Error("[D] must be claimed on the Files tab")
	}
	if _, handled := m.handleContainerToolKeys("e"); handled {
		t.Error("[e] on the Files tab must stay with the file editor")
	}

	// Env tab: [e] opens the manager, [h] toggles masking.
	m.activeModal = domain.ModalNone
	m.currentTab = domain.TabEnv
	if _, handled := m.handleContainerToolKeys("e"); !handled || m.activeModal != domain.ModalEnvManager {
		t.Errorf("[e] on the Env tab must open the manager (modal=%v)", m.activeModal)
	}
	m.activeModal = domain.ModalNone
	cmd, handled := m.handleContainerToolKeys("h")
	if !handled || !m.envReveal {
		t.Error("[h] must reveal secrets")
	}
	if cmd != nil {
		cmd()
	}
	if _, handled := m.handleContainerToolKeys("h"); !handled || m.envReveal {
		t.Error("[h] must toggle back to masked")
	}

	// Details tab and other sections are untouched.
	m.currentTab = domain.TabDetails
	if _, handled := m.handleContainerToolKeys("e"); handled {
		t.Error("[e] on the Details tab must keep opening a shell")
	}
	m.currentSection = domain.SectionImages
	if _, handled := m.handleContainerToolKeys("D"); handled {
		t.Error("[D] in Images must stay with the image detail shortcut")
	}
}

func TestRenderEnvManager_MaskingBaselineAndRestartDiff(t *testing.T) {
	mv := NewModalView(DefaultStyles())
	w, h := 130, 44

	s := NewEnvManagerState("abc123", "web", []string{"DB_HOST=localhost", "DB_PASSWORD=hunter2"})
	out := mv.RenderEnvManager(s, w, h)
	if !strings.Contains(out, "ENVIRONMENT MANAGER") || !strings.Contains(out, "web") {
		t.Errorf("manager header missing:\n%s", out)
	}
	if !strings.Contains(out, envMask) {
		t.Error("secret values must be masked by default")
	}
	if strings.Contains(out, "hunter2") {
		t.Error("masked secret leaked into the render")
	}
	if !strings.Contains(out, "localhost") {
		t.Error("non-secret values stay visible")
	}
	if !strings.Contains(out, "No baseline selected") {
		t.Error("the manager should explain how to pick a baseline")
	}

	s.Reveal = true
	if out := mv.RenderEnvManager(s, w, h); !strings.Contains(out, "hunter2") {
		t.Error("revealed secrets must be shown")
	}

	// Baseline comparison + restart diff.
	s.Reveal = false
	s.Baseline = []EnvVar{{"DB_HOST", "localhost"}, {"DB_PASSWORD", "hunter2"}, {"REQUIRED", "1"}}
	s.BaselinePath = "/tmp/base.env"
	s.HasBaseline = true
	s.Vars = SetEnvVar(s.Vars, "EXTRA", "x")
	s.Recompare()
	s.ShowRestartDiff = true
	out = mv.RenderEnvManager(s, w, h)
	for _, want := range []string{"BASELINE COMPARISON", "/tmp/base.env", "missing in container", "REQUIRED", "unused", "EXTRA", "DIFF BEFORE RESTART", "would be added"} {
		if !strings.Contains(out, want) {
			t.Errorf("manager render should contain %q:\n%s", want, out)
		}
	}

	// Sub-prompt mode shows the prompt instead of the hints.
	s.Mode = EnvInputAdd
	s.Input = "NEW_KEY=1"
	if out := mv.RenderEnvManager(s, w, h); !strings.Contains(out, "Add variable") || !strings.Contains(out, "NEW_KEY=1") {
		t.Errorf("sub-prompt not rendered:\n%s", out)
	}

	// Empty state and a tiny terminal must not panic.
	_ = mv.RenderEnvManager(NewEnvManagerState("id", "empty", nil), 60, 14)
}

func TestEnvManagerKeys_AddRemoveRevealResetAndPrompts(t *testing.T) {
	m := newTestModel()
	m.containers = []domain.ContainerItem{{ID: "abc123", Name: "web", Env: []string{"A=1", "DB_PASSWORD=x"}}}
	m.selectedContainerID = "abc123"
	m.currentTab = domain.TabEnv
	m.openEnvManager()
	if m.activeModal != domain.ModalEnvManager || len(m.envManager.Vars) != 2 {
		t.Fatalf("manager not seeded: modal=%v vars=%+v", m.activeModal, m.envManager.Vars)
	}

	press := func(k string) tea.Cmd {
		if len(k) == 1 {
			return m.handleEnvManagerKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		}
		switch k {
		case "enter":
			return m.handleEnvManagerKeys(tea.KeyMsg{Type: tea.KeyEnter})
		case "backspace":
			return m.handleEnvManagerKeys(tea.KeyMsg{Type: tea.KeyBackspace})
		case "down":
			return m.handleEnvManagerKeys(tea.KeyMsg{Type: tea.KeyDown})
		case "up":
			return m.handleEnvManagerKeys(tea.KeyMsg{Type: tea.KeyUp})
		case "esc":
			return m.handleEnvManagerKeys(tea.KeyMsg{Type: tea.KeyEsc})
		}
		t.Fatalf("unhandled key %q", k)
		return nil
	}

	// Navigation is clamped.
	press("down")
	press("down")
	press("down")
	if m.envManager.Sel != 1 {
		t.Errorf("selection = %d, want the last row (1)", m.envManager.Sel)
	}
	press("up")
	press("up")
	if m.envManager.Sel != 0 {
		t.Errorf("selection = %d, want 0", m.envManager.Sel)
	}

	// Masking toggle stays in sync with the Env tab.
	press("h")
	if !m.envManager.Reveal || !m.envReveal {
		t.Error("[h] should reveal in both the modal and the tab")
	}
	press("h")

	// Add a variable through the sub-prompt.
	press("a")
	if m.envManager.Mode != EnvInputAdd {
		t.Fatalf("mode = %v, want add", m.envManager.Mode)
	}
	for _, r := range "NEW=42" {
		press(string(r))
	}
	press("backspace")
	press("enter")
	if v, ok := EnvLookup(m.envManager.Vars, "NEW"); !ok || v != "4" {
		t.Errorf("added variable = %q/%v", v, ok)
	}
	if m.envManager.Mode != EnvInputNone {
		t.Error("the prompt must close after Enter")
	}
	if !m.envManager.Dirty() {
		t.Error("adding a variable makes the working set dirty")
	}

	// Malformed input is rejected with a message.
	press("a")
	for _, r := range "NOEQUALS" {
		press(string(r))
	}
	press("enter")
	if !strings.Contains(m.envManager.Status, "KEY=VALUE") {
		t.Errorf("status = %q", m.envManager.Status)
	}

	// Remove the selected variable, then reset back to the container's env.
	m.envManager.Sel = 0
	press("x")
	if _, ok := EnvLookup(m.envManager.Vars, "A"); ok {
		t.Error("[x] should remove the selected variable")
	}
	press("r")
	if m.envManager.Dirty() || len(m.envManager.Vars) != 2 {
		t.Errorf("[r] should restore the original env, got %+v", m.envManager.Vars)
	}

	// Import/export/compare prompts produce commands with a path.
	press("E")
	if m.envManager.Mode != EnvInputExport || m.envManager.Input == "" {
		t.Errorf("export prompt = %v / %q", m.envManager.Mode, m.envManager.Input)
	}
	if cmd := press("enter"); cmd == nil {
		t.Error("export must return a write command")
	}
	press("c")
	for _, r := range "/tmp/base.env" {
		press(string(r))
	}
	if cmd := press("enter"); cmd == nil {
		t.Error("compare must return a load command")
	}
	press("i")
	if m.envManager.Mode != EnvInputImportMerge {
		t.Errorf("[i] mode = %v", m.envManager.Mode)
	}
	press("esc")
	if m.envManager.Mode != EnvInputNone || m.activeModal != domain.ModalEnvManager {
		t.Error("Esc must cancel the prompt without closing the modal")
	}
	press("I")
	if m.envManager.Mode != EnvInputImportReplace {
		t.Errorf("[I] mode = %v", m.envManager.Mode)
	}
	press("esc")

	// Restart-diff toggle and the hand-off to the raw text editor.
	press("d")
	if !m.envManager.ShowRestartDiff {
		t.Error("[d] should show the restart diff")
	}
	press("t")
	if m.activeModal != domain.ModalEditEnv || !strings.Contains(m.editEnvForm.EnvContent, "A=1") {
		t.Errorf("[t] must open the raw editor seeded with the working set: %q", m.editEnvForm.EnvContent)
	}
}

func TestApplyEnvFile_MergeReplaceBaselineAndError(t *testing.T) {
	m := newTestModel()
	m.envManager = NewEnvManagerState("id", "web", []string{"A=1"})

	m.applyEnvFile(EnvFileLoadedMsg{Path: "/tmp/x.env", Purpose: EnvPurposeMerge, Vars: []EnvVar{{"B", "2"}}})
	if len(m.envManager.Vars) != 2 {
		t.Errorf("merge = %+v", m.envManager.Vars)
	}
	m.applyEnvFile(EnvFileLoadedMsg{Path: "/tmp/x.env", Purpose: EnvPurposeReplace, Vars: []EnvVar{{"ONLY", "1"}}})
	if len(m.envManager.Vars) != 1 || m.envManager.Vars[0].Key != "ONLY" {
		t.Errorf("replace = %+v", m.envManager.Vars)
	}
	m.applyEnvFile(EnvFileLoadedMsg{Path: "/tmp/base.env", Purpose: EnvPurposeBaseline, Vars: []EnvVar{{"ONLY", "1"}, {"MISSING", "1"}}})
	if !m.envManager.HasBaseline || len(m.envManager.Compare.Missing) != 1 {
		t.Errorf("baseline = %+v", m.envManager.Compare)
	}
	m.applyEnvFile(EnvFileLoadedMsg{Path: "/tmp/bad.env", Purpose: EnvPurposeMerge, Err: errString("nope")})
	if !strings.Contains(m.statusNotification, "Failed to read") {
		t.Errorf("status = %q", m.statusNotification)
	}
}

func TestEnvManagerEnvLoadedReseedsLazily(t *testing.T) {
	m := newTestModel()
	m.activeModal = domain.ModalEnvManager
	m.envManager = NewEnvManagerState("abc", "web", nil)
	m.envManagerEnvLoaded("abc", []string{"A=1", "B=2"})
	if len(m.envManager.Vars) != 2 {
		t.Errorf("late env load should seed the manager: %+v", m.envManager.Vars)
	}
	// A different container must not overwrite the open manager.
	m.envManagerEnvLoaded("other", []string{"X=1"})
	if len(m.envManager.Vars) != 2 {
		t.Error("another container's env must be ignored")
	}
	// Once edited, a reload must not discard the user's working set.
	m.envManager.Vars = SetEnvVar(m.envManager.Vars, "EDITED", "1")
	m.envManagerEnvLoaded("abc", []string{"A=1"})
	if _, ok := EnvLookup(m.envManager.Vars, "EDITED"); !ok {
		t.Error("edits must survive a late env load")
	}
}

func TestEnvVarsForSaveUsesWorkingSet(t *testing.T) {
	m := newTestModel()
	m.containers = []domain.ContainerItem{{ID: "abc", Name: "web", Env: []string{"A=1"}}}

	// Without a manager the container's own env is exported.
	if got := m.envVarsForSave("abc"); len(got) != 1 || got[0].Key != "A" {
		t.Errorf("fallback export = %+v", got)
	}
	// With a manager open on that container, its (edited) working set wins.
	m.envManager = NewEnvManagerState("abc", "web", []string{"A=1"})
	m.envManager.Vars = SetEnvVar(m.envManager.Vars, "B", "2")
	if got := m.envVarsForSave("abc"); len(got) != 2 {
		t.Errorf("working-set export = %+v", got)
	}
	if got := m.envVarsForSave("unknown"); got != nil {
		t.Errorf("unknown container = %+v", got)
	}
}

func TestEnvTabRenderMasksSecrets(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabEnv
	m.containers = []domain.ContainerItem{{ID: "abc", Name: "web", Env: []string{"DB_HOST=localhost", "API_KEY=topsecret"}}}
	m.selectedContainerID = "abc"

	out := m.renderContainersSection()
	if strings.Contains(out, "topsecret") {
		t.Error("the Env tab must mask secret values by default")
	}
	if !strings.Contains(out, envMask) || !strings.Contains(out, "localhost") {
		t.Errorf("Env tab render:\n%s", out)
	}
	m.envReveal = true
	if out := m.renderContainersSection(); !strings.Contains(out, "topsecret") {
		t.Error("[h] reveal must show the secret in the tab")
	}
}

func TestResourceHistoryRendering(t *testing.T) {
	m := newTestModel()

	// Empty rings render a hint, never a panic.
	if got := m.renderContainerResourceHistory(100); !strings.Contains(got, "collecting samples") {
		t.Errorf("empty container history = %q", got)
	}
	if got := m.renderResourceHistoryPanel(100); !strings.Contains(got, "collecting samples") {
		t.Errorf("empty host history = %q", got)
	}

	now := time.Now()
	for i := 0; i < 10; i++ {
		ts := now.Add(time.Duration(-10+i) * 3 * time.Second)
		m.containerHistory.Add(domain.ResourceSample{Time: ts, CPU: float64(i * 5), Mem: float64(i * 2), NetRx: uint64(i * 1000)})
		m.resourceHistory.Add(domain.ResourceSample{Time: ts, CPU: float64(i), Mem: float64(i),
			DockerCPU: float64(i) / 2, DockerMem: float64(i) / 3, NetRx: uint64(i * 500), NetTx: uint64(i * 250)})
	}

	cont := m.renderContainerResourceHistory(100)
	for _, want := range []string{"RESOURCE HISTORY", "CPU", "MEM", "NET"} {
		if !strings.Contains(cont, want) {
			t.Errorf("container history should mention %q:\n%s", want, cont)
		}
	}

	panel := m.renderResourceHistoryPanel(100)
	for _, want := range []string{"Host CPU", "Host MEM", "Host NET", "Cont CPU", "Cont MEM", "samples"} {
		if !strings.Contains(panel, want) {
			t.Errorf("host panel should mention %q:\n%s", want, panel)
		}
	}

	// The panel now lives on the Diagnostics History tab.
	m.currentSection = domain.SectionDiagnostics
	m.diagnosticTab = domain.DiagTabHistory
	if got := m.renderDiagnosticsSection(); !strings.Contains(got, "RESOURCE HISTORY") {
		t.Error("the Diagnostics history tab must include the resource-history panel")
	}
	// Narrow terminals must not panic.
	_ = m.renderContainerResourceHistory(20)
	_ = m.renderResourceHistoryPanel(20)
}

func TestRecordSamplesAreCappedAndResetOnSwitch(t *testing.T) {
	m := newTestModel()
	m.allContainerCPU = 40
	m.allContainerMemUsage = 512
	m.allContainerMemLimit = 1024

	m.recordResourceSample(domain.ResourceSample{CPU: 10, Mem: 20})
	last, ok := m.resourceHistory.Last()
	if !ok || last.DockerCPU != 40 || last.DockerMem != 50 {
		t.Errorf("host sample should carry the Docker aggregates: %+v", last)
	}
	if last.Time.IsZero() {
		t.Error("samples must be timestamped")
	}

	for i := 0; i < resourceHistoryCap+10; i++ {
		m.recordResourceSample(domain.ResourceSample{CPU: 1})
	}
	if m.resourceHistory.Len() > resourceHistoryCap {
		t.Errorf("host ring grew to %d", m.resourceHistory.Len())
	}

	m.recordContainerSample("abc", domain.ContainerRealtimeStats{CPUPercent: 5, MemoryUsage: 1, MemoryLimit: 2})
	m.recordContainerSample("abc", domain.ContainerRealtimeStats{CPUPercent: 6, MemoryUsage: 1, MemoryLimit: 2})
	if m.containerHistory.Len() != 2 || m.containerHistoryID != "abc" {
		t.Fatalf("container ring = %d samples for %q", m.containerHistory.Len(), m.containerHistoryID)
	}
	// Switching containers must drop the previous series.
	m.recordContainerSample("def", domain.ContainerRealtimeStats{CPUPercent: 1, MemoryUsage: 1, MemoryLimit: 2})
	if m.containerHistory.Len() != 1 || m.containerHistoryID != "def" {
		t.Errorf("container switch left %d samples for %q", m.containerHistory.Len(), m.containerHistoryID)
	}
	m.recordContainerSample("", domain.ContainerRealtimeStats{})
	if m.containerHistoryID != "def" {
		t.Error("an empty container id must be ignored")
	}

	// refreshSelectedContainerID also resets the series on selection change.
	m.currentSection = domain.SectionContainers
	m.containers = []domain.ContainerItem{{ID: "zzz", Name: "other"}}
	m.selectedIdx = 0
	m.refreshSelectedContainerID()
	if m.containerHistory.Len() != 0 || m.containerHistoryID != "zzz" {
		t.Errorf("selection change left %d samples for %q", m.containerHistory.Len(), m.containerHistoryID)
	}
}

func TestCurrentResourceSampleFallsBackToSystemStats(t *testing.T) {
	m := newTestModel()
	m.systemStats = domain.SystemStats{CPUUsagePct: 33, RAMUsagePct: 44}
	m.allContainerCPU = 11
	m.allContainerMemUsage = 256
	m.allContainerMemLimit = 1024

	s := m.currentResourceSample()
	if s.CPU != 33 || s.Mem != 44 || s.DockerCPU != 11 || s.DockerMem != 25 {
		t.Errorf("fallback sample = %+v", s)
	}

	m.recordResourceSample(domain.ResourceSample{CPU: 99, Mem: 98})
	if got := m.currentResourceSample(); got.CPU != 99 {
		t.Errorf("buffered sample should win: %+v", got)
	}
}

func TestModelView_DispatchesWave2Modals(t *testing.T) {
	for _, mt := range []domain.ModalType{domain.ModalDiff, domain.ModalEnvManager} {
		m := newTestModel()
		m.activeModal = mt
		m.diffData = sampleDiff()
		m.envManager = NewEnvManagerState("abc", "web", []string{"A=1"})
		out := m.View()
		if strings.TrimSpace(out) == "" {
			t.Errorf("modal %d rendered nothing", mt)
		}
		// Modals overlay the live layout, so the footer may still appear in the
		// dimmed backdrop. Assert the modal itself is present in the composite.
		modalOnly := m.renderActiveModal()
		if strings.TrimSpace(modalOnly) == "" {
			t.Errorf("modal %d produced empty box content", mt)
			continue
		}
		for _, line := range strings.Split(modalOnly, "\n") {
			if s := strings.TrimSpace(plainVisible(line)); s != "" {
				if !strings.Contains(plainVisible(out), s) {
					t.Errorf("modal %d not composited onto layout; missing %q", mt, s)
				}
				break
			}
		}
	}
}

func TestSaveLogPromptTitlesByKind(t *testing.T) {
	mv := NewModalView(DefaultStyles())
	cases := map[string]string{
		saveKindLogs:   "Save Container Logs",
		saveKindEnv:    "Export Environment",
		saveKindReport: "Save Diagnostic Report",
	}
	for kind, want := range cases {
		got := mv.RenderSaveLog(domain.SaveLogForm{Directory: "/tmp", FileName: "x", Kind: kind}, nil, 100, 24)
		if !strings.Contains(got, want) {
			t.Errorf("kind %q should render %q:\n%s", kind, want, got)
		}
	}
}

func TestOpenSaveReportPromptRequiresAReport(t *testing.T) {
	m := newTestModel()
	if cmd := m.openSaveReportPrompt(); cmd != nil {
		cmd()
	}
	if m.activeModal == domain.ModalSaveLog {
		t.Error("without a report the prompt must not open")
	}
	if !strings.Contains(m.statusNotification, "Generate a diagnostic report") {
		t.Errorf("status = %q", m.statusNotification)
	}

	m.diagnosticReport = domain.DiagnosticReport{Body: "body"}
	m.openSaveReportPrompt()
	if m.activeModal != domain.ModalSaveLog || m.saveLogForm.Kind != saveKindReport {
		t.Fatalf("prompt not opened: modal=%v kind=%q", m.activeModal, m.saveLogForm.Kind)
	}
	if !strings.HasPrefix(m.saveLogForm.FileName, "dockerman-report-") {
		t.Errorf("default file name = %q", m.saveLogForm.FileName)
	}
	if m.saveLogForm.Directory == "" {
		t.Error("the prompt should default to the home directory")
	}
}

func TestOrphanVolumeDataActionsAreReachable(t *testing.T) {
	m := newTestModel()
	m.activeModal = domain.ModalOrphanVolumes
	m.orphanVolumes = []domain.VolumeItem{{Name: "old-data", IsOrphan: true}}
	m.orphanSel = 0

	m.orphanVolumeDataAction("B")
	if m.activeModal != domain.ModalConfirm || m.confirmData.Action != domain.ActionBackupVolume {
		t.Errorf("[B] should confirm a backup, got modal=%v action=%v", m.activeModal, m.confirmData.Action)
	}
	m.activeModal = domain.ModalOrphanVolumes
	m.orphanVolumeDataAction("Z")
	if m.confirmData.Action != domain.ActionRestoreVolume || m.confirmData.Risk != domain.RiskAggressive {
		t.Errorf("[Z] should confirm an aggressive restore: %+v", m.confirmData)
	}
	m.activeModal = domain.ModalOrphanVolumes
	if cmd := m.orphanVolumeDataAction("X"); cmd == nil {
		t.Error("[X] should start an export")
	}

	// An empty list must not panic.
	m.orphanVolumes = nil
	if cmd := m.orphanVolumeDataAction("B"); cmd != nil {
		cmd()
	}
	if !strings.Contains(m.statusNotification, "No orphan volume") {
		t.Errorf("status = %q", m.statusNotification)
	}
}

func TestImageHistoryTextHasPerLayerSizeBar(t *testing.T) {
	rows := []domain.ImageHistoryEntry{
		{ID: "sha256:aaa", Created: "2026-01-01 10:00", Size: 100 * 1024 * 1024, SizeStr: "100 MB", CreatedBy: "RUN apt-get install"},
		{ID: "<missing>", Created: "2026-01-01 09:00", Size: 1024, SizeStr: "1 kB", CreatedBy: "ENV PATH=/bin"},
	}
	got := imageHistoryText(rows)
	if !strings.Contains(got, "SHARE") {
		t.Error("history table should have a per-layer size bar column")
	}
	if !strings.Contains(got, "█") {
		t.Errorf("the largest layer should render a filled bar:\n%s", got)
	}
	if !strings.Contains(got, "RUN apt-get install") {
		t.Error("created-by must still be shown")
	}
	if got := imageHistoryText(nil); !strings.Contains(got, "No history") {
		t.Errorf("empty history = %q", got)
	}
}

// errString is a tiny error helper for message-construction tests.
type errString string

func (e errString) Error() string { return string(e) }

func TestUpdateRoutesWave2KeysEndToEnd(t *testing.T) {
	key := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

	// [D] on the Files tab opens the diff for a same-named file pair.
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabFiles
	m.currentFocus = domain.FocusFilePaneLocal
	m.containers = []domain.ContainerItem{{ID: "abc", Name: "web", Env: []string{"A=1"}}}
	m.selectedContainerID = "abc"
	m.localPath = "/home/user"
	m.containerPath = "/app"
	m.localFiles = []domain.FileItem{{Name: "app.env"}}
	m.containerFiles = []domain.FileItem{{Name: "app.env"}}
	if _, cmd := m.Update(key("D")); cmd == nil {
		t.Error("[D] should schedule the diff fetch")
	}
	if m.activeModal != domain.ModalDiff {
		t.Fatalf("[D] did not open the diff modal (modal=%v)", m.activeModal)
	}

	// [e] on the Env tab opens the manager instead of the raw editor.
	m2 := newTestModel()
	m2.dockerService = &docker.DockerService{}
	m2.currentSection = domain.SectionContainers
	m2.currentTab = domain.TabEnv
	m2.containers = []domain.ContainerItem{{ID: "abc", Name: "web", Env: []string{"A=1"}}}
	m2.selectedContainerID = "abc"
	m2.Update(key("e"))
	if m2.activeModal != domain.ModalEnvManager {
		t.Fatalf("[e] on the Env tab opened %v, want domain.ModalEnvManager", m2.activeModal)
	}

	// [s] on the Env tab still opens the save prompt, now flagged as a .env export.
	m3 := newTestModel()
	m3.dockerService = &docker.DockerService{}
	m3.currentSection = domain.SectionContainers
	m3.currentTab = domain.TabEnv
	m3.containers = []domain.ContainerItem{{ID: "abc", Name: "web", Env: []string{"A=1"}}}
	m3.selectedContainerID = "abc"
	m3.Update(key("s"))
	if m3.activeModal != domain.ModalSaveLog || m3.saveLogForm.Kind != saveKindEnv {
		t.Fatalf("[s] on the Env tab = modal %v kind %q", m3.activeModal, m3.saveLogForm.Kind)
	}
	if m3.saveLogForm.FileName != "web.env" {
		t.Errorf("default export name = %q", m3.saveLogForm.FileName)
	}

	// The Logs tab keeps [D] as its dim-non-match toggle (no regression).
	m4 := newTestModel()
	m4.dockerService = &docker.DockerService{}
	m4.currentSection = domain.SectionContainers
	m4.currentTab = domain.TabLogs
	m4.currentFocus = domain.FocusWorkspace
	m4.containers = []domain.ContainerItem{{ID: "abc", Name: "web"}}
	m4.selectedContainerID = "abc"
	m4.Update(key("D"))
	if !m4.logFilter.DimNonMatch {
		t.Error("[D] on the Logs tab must still toggle dim-non-match")
	}
	if m4.activeModal != domain.ModalNone {
		t.Errorf("[D] on the Logs tab opened %v", m4.activeModal)
	}
}
