package ui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
	"dockerman/internal/testutil"
)

// stubCLI replaces the engine CLI with a script that records its arguments.
// PATH holds only the script, so a test can never reach a real daemon.
func stubCLI(t *testing.T) (calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n"
	if err := os.WriteFile(filepath.Join(dir, docker.CLI()), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return func() []string {
		b, _ := os.ReadFile(log)
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		// The capability probe runs once per process, in whichever test is first.
		return slices.DeleteFunc(lines, func(l string) bool { return l == "buildx version" })
	}
}

func mockModel(t *testing.T) (*Model, *testutil.MockDockerClient) {
	t.Helper()
	cli := testutil.NewMockDockerClient()
	svc, err := docker.NewDockerService(cli)
	if err != nil {
		t.Fatal(err)
	}
	m := newTestModel()
	m.dockerService = svc
	return m, cli
}

// runOp runs every step of the only operation, as the event loop would.
func runOp(t *testing.T, m *Model) {
	t.Helper()
	if len(m.ops) != 1 {
		t.Fatalf("got %d operations, want 1", len(m.ops))
	}
	op := m.ops[0]
	for i, n := 0, len(op.steps); i < n; i++ {
		m.Update(ownedBy(op.id, op.steps[i])())
	}
	if len(m.ops) != 0 {
		t.Fatal("the operation did not end")
	}
}

func TestDiskCleanupPassesFormFilters(t *testing.T) {
	calls := stubCLI(t)
	m, _ := mockModel(t)
	m.cleanupForm = domain.CleanupForm{
		Until: "24h", LabelFilter: "env=dev", ProjectName: "shop",
		RunSystemPrune: true, RunContainersPrune: true, RunImagesPrune: true,
		RunNetworksPrune: true, RunVolumesPrune: true, RunComposeDown: true,
	}
	m.executeCleanup()
	runOp(t, m)

	const filters = " --filter until=24h --filter label=env=dev"
	want := []string{
		"system prune -a -f" + filters,
		"container prune -f" + filters,
		"image prune -f -a" + filters,
		"network prune -f" + filters,
		"volume prune -f --all --filter label=env=dev", // volumes have no age filter
		"compose --project-name shop down --remove-orphans -v --rmi local",
	}
	if got := calls(); !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestVolumePruneOnEnginesWithoutAllFlag(t *testing.T) {
	for reply, want := range map[string]int{
		"unknown flag: --all": 2,
		`"--all" requires API version 1.42, but the Docker daemon API version is 1.41`: 2,
		"permission denied": 1,
	} {
		calls := stubCLI(t)
		bin := filepath.Join(os.Getenv("PATH"), docker.CLI())
		script, _ := os.ReadFile(bin)
		script = append(script, "case \"$*\" in *--all*) echo '"+reply+"' >&2; exit 1;; esac\n"...)
		if err := os.WriteFile(bin, script, 0o755); err != nil {
			t.Fatal(err)
		}
		m, _ := mockModel(t)
		msg := m.dockerService.VolumesPruneCmd(context.Background(), "env=dev")().(docker.ActionResultMsg)
		got := calls()
		if len(got) != want || (msg.Err == nil) != (want == 2) {
			t.Errorf("%q: calls %q, err %v", reply, got, msg.Err)
		}
		if want == 2 && got[len(got)-1] != "volume prune -f --filter label=env=dev" {
			t.Errorf("%q: the retry lost the filter: %q", reply, got)
		}
	}
}

func TestDiskCleanupAsksBeforeDeletingVolumes(t *testing.T) {
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	open := func(f domain.CleanupForm) *Model {
		m, _ := mockModel(t)
		m.cleanupForm = f
		m.activeModal = domain.ModalCleanup
		m.formActiveField = 5 // the first checkbox
		m.Update(enter)
		return m
	}
	stubCLI(t)

	for name, f := range map[string]domain.CleanupForm{
		"volumes": {RunVolumesPrune: true, RunContainersPrune: true},
		"compose": {RunComposeDown: true, ProjectName: "shop"},
	} {
		m := open(f)
		if m.activeModal != domain.ModalConfirm || len(m.ops) != 0 {
			t.Fatalf("%s: started without a confirm", name)
		}
		if warns := strings.Contains(m.confirmData.Message, "stopped containers first"); warns != f.RunVolumesPrune {
			t.Errorf("%s: message = %q", name, m.confirmData.Message)
		}
		m.Update(enter) // the focus starts on Cancel
		if len(m.ops) != 0 || m.activeModal != domain.ModalNone {
			t.Errorf("%s: a second Enter must cancel", name)
		}

		m = open(f)
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
		if len(m.ops) != 1 {
			t.Errorf("%s: the confirm did not start the cleanup", name)
		}
	}

	if m := open(domain.CleanupForm{RunImagesPrune: true}); len(m.ops) != 1 {
		t.Error("a cleanup without volumes must start at once")
	}
}

func TestVolumesAreOffByDefault(t *testing.T) {
	m, _ := mockModel(t)
	stubCLI(t)
	m.openCleanupForm()
	if m.cleanupForm.RunVolumesPrune {
		t.Error("volume cleanup deletes data, so the user must select it")
	}
}

func TestDiskCleanupWithoutFilters(t *testing.T) {
	calls := stubCLI(t)
	m, _ := mockModel(t)
	m.cleanupForm = domain.CleanupForm{RunContainersPrune: true, RunImagesPrune: true, DanglingOnly: true}
	m.executeCleanup()
	runOp(t, m)
	if got, want := calls(), []string{"container prune -f", "image prune -f"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCleanupPolicyRunsItsScopes(t *testing.T) {
	m, cli := mockModel(t)
	m.cleanupPolicies = []domain.CleanupPolicy{{
		ID: "p", Name: "weekly", Scopes: []domain.CleanupScope{domain.ScopeImages, domain.ScopeVolumes},
	}}
	m.runCleanupPolicyCmd("p")
	runOp(t, m)
	got := cli.GetCalls()
	if !slices.Contains(got, "ImagesPrune") || !slices.Contains(got, "VolumeRemove") {
		t.Errorf("calls = %v", got)
	}
}

func switched(m *Model) {
	m.Update(docker.ContextSwitchMsg{Name: "other", OK: true})
}

func closed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestContextSwitchRestartsEvents(t *testing.T) {
	m, _ := mockModel(t)
	m.currentSection = domain.SectionEvents
	m.restartEventStream()
	old, oldGen := m.eventStopCh, m.eventStreamGen
	m.events = []domain.DockerEvent{{Raw: "old daemon"}}

	// The first stream is still opening here: no channel has arrived yet.
	switched(m)
	if !closed(old) {
		t.Error("the stream of the old daemon still runs")
	}
	if m.eventStopCh == nil || m.eventStreamGen == oldGen {
		t.Error("no stream was opened on the new daemon")
	}
	if len(m.events) != 0 {
		t.Error("events of the old daemon are still listed")
	}
	m.Update(docker.EventsStreamStartedMsg{Gen: oldGen, Ch: make(chan domain.DockerEvent)})
	if m.eventStreamCh != nil {
		t.Error("a late start of the old stream was accepted")
	}
}

func TestContextSwitchDoesNotOpenUnusedEventStream(t *testing.T) {
	m, _ := mockModel(t)
	switched(m)
	if m.eventStopCh != nil {
		t.Error("an event stream opened although Events was never shown")
	}
}

func TestContextSwitchReloadsContainerLogs(t *testing.T) {
	m, _ := mockModel(t)
	m.currentTab = domain.TabLogs
	m.containers = []domain.ContainerItem{{ID: "old", Name: "old"}}
	m.startLogStream("old", "old")
	old, oldGen := m.logStopCh, m.logGen
	m.setLogLines([]string{"old line"})
	m.containerFileCache = map[string][]domain.FileItem{"k": nil}

	switched(m)
	if !closed(old) || len(m.logLines) != 0 || len(m.containerFileCache) != 0 {
		t.Error("data of the old daemon is still in use")
	}
	m.Update(docker.LogStreamStartedMsg{ContainerID: "old", Gen: oldGen, Ch: make(chan docker.LogChunkMsg)})
	if m.logStreamContainer == "old" {
		t.Error("a late start of the old log stream was accepted")
	}

	m.Update(docker.ContainersLoadedMsg{Containers: []domain.ContainerItem{{ID: "new", Name: "new"}}})
	stop := m.logStopCh
	if stop == nil {
		t.Fatal("the logs of the new container did not open")
	}
	m.Update(docker.ContainersLoadedMsg{Containers: []domain.ContainerItem{{ID: "new", Name: "new"}}})
	if m.logStopCh != stop {
		t.Error("a later refresh restarted the live log")
	}
}

func TestContextSwitchWaitsForTasks(t *testing.T) {
	m, _ := mockModel(t)
	m.contexts = []docker.ContextInfo{{Name: "other"}}
	m.activeModal = domain.ModalContexts
	m.startOp(opPlain, "Pulling", say(""))
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.ops) != 1 {
		t.Fatal("the context switch started while a task ran")
	}
	m.finish(m.ops[0].id, "")
	m.activeModal = domain.ModalContexts
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.ops) != 1 || m.ops[0].kind != opExclusive {
		t.Error("the context switch did not start on an idle app")
	}
}

func TestQuitKeysAskWhileTasksRun(t *testing.T) {
	for _, key := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("q")}, {Type: tea.KeyCtrlC}} {
		m, _ := mockModel(t)
		m.startOp(opPlain, "Pulling", say(""))
		m.Update(key)
		if m.activeModal != domain.ModalConfirm || m.confirmData.Action != domain.ActionQuit {
			t.Errorf("%s did not ask", key)
		}
	}
}

func TestEditorSavesToTheContainerItOpened(t *testing.T) {
	m, cli := mockModel(t)
	m.containers = []domain.ContainerItem{{ID: "first"}, {ID: "second"}}
	m.openEditor(domain.EditFileForm{FilePath: "/a", IsContainer: true, ContainerID: "first"})
	m.Update(editorFileMsg{seq: m.editorSeq, FileContentLoadedMsg: docker.FileContentLoadedMsg{Content: "x"}})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !strings.Contains(m.modalTextArea.Value(), editorTab) {
		t.Error("Tab did not insert a tab")
	}
	m.selectedIdx, m.selectedContainerID = 1, "second"
	if m.editFileForm.ContainerID != "first" {
		t.Error("the target container moved with the selection")
	}
	m.submitTextArea()
	runOp(t, m)
	if !slices.Contains(cli.GetCalls(), "CopyToContainer") {
		t.Error("nothing was saved")
	}
}

func TestViewerMarksTruncatedFile(t *testing.T) {
	m, _ := mockModel(t)
	m.Update(docker.FileContentLoadedMsg{FilePath: "/a", Content: "x", Truncated: true})
	if m.activeModal != domain.ModalViewFile || !strings.HasSuffix(m.viewFileModal.Content, docker.TruncationNote) {
		t.Errorf("content = %q", m.viewFileModal.Content)
	}
}

func TestFrameHasNoClipboardSequence(t *testing.T) {
	m, _ := mockModel(t)
	const osc = "\x1b]52;c;ZXZpbA==\x07"
	m.containers = []domain.ContainerItem{{ID: "abcdefabcdef", Name: "web" + osc, Image: osc}}
	m.notifyInfo("toast " + osc)
	if strings.Contains(m.View(), "\x1b]52") {
		t.Error("the frame carries a clipboard sequence")
	}
}

func TestPullOperationEndsWithStream(t *testing.T) {
	m, _ := mockModel(t)
	m.startOp(opPlain, "Pulling", say(""))
	id := m.ops[0].id
	m.Update(opResultMsg{id: id, msg: docker.PullProgressMsg{Label: "Pulling 40%", Ch: make(chan docker.PullProgressMsg)}})
	if len(m.ops) != 1 || m.opLabel != "Pulling 40%" {
		t.Fatalf("label = %q, operations = %d", m.opLabel, len(m.ops))
	}
	m.Update(opResultMsg{id: id, msg: docker.PullProgressMsg{Finished: true}})
	if len(m.ops) != 0 {
		t.Error("the pull did not end")
	}
}

func TestEditorIgnoresLateContent(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("content of "+p), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := mockModel(t)
	loadA := m.openEditor(domain.EditFileForm{FilePath: a})
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	loadB := m.openEditor(domain.EditFileForm{FilePath: b})
	m.Update(loadA())
	if m.editFileForm.Loaded {
		t.Fatal("the content of the first file landed in the editor of the second")
	}
	m.Update(loadB())
	if m.modalTextArea.Value() != "content of "+b {
		t.Errorf("editor holds %q", m.modalTextArea.Value())
	}

	load := m.openEditor(domain.EditFileForm{FilePath: a})
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.Update(load())
	if m.activeModal != domain.ModalNone {
		t.Error("late content opened a dialog after the user closed the editor")
	}
}

func TestEditorClosesOnContainerReadError(t *testing.T) {
	m, _ := mockModel(t)
	// The mock returns an empty archive, so this read fails as a real one does.
	m.Update(m.openEditor(domain.EditFileForm{FilePath: "/a", IsContainer: true, ContainerID: "x"})())
	if m.activeModal != domain.ModalNone {
		t.Error("the editor stayed open without content")
	}
}

func TestEnvEditorSavesUnderItsOwnContainer(t *testing.T) {
	t.Chdir(t.TempDir())
	m, _ := mockModel(t)
	m.containers = []domain.ContainerItem{{ID: "1", Name: "first"}, {ID: "2", Name: "second"}}
	m.editEnvForm = domain.EditEnvForm{ContainerID: "1", EnvContent: "A=1"}
	m.activeModal = domain.ModalEditEnv
	m.initModalInputs()
	m.selectedIdx = 1
	if msg := m.submitTextArea()().(docker.ActionResultMsg); msg.Err != nil {
		t.Fatal(msg.Err)
	}
	if b, _ := os.ReadFile("first.env"); string(b) != "A=1" {
		t.Errorf("first.env = %q", b)
	}
}

func TestComposeLogsReportSilentFailure(t *testing.T) {
	stubCLI(t)
	bin := filepath.Join(os.Getenv("PATH"), docker.CLI())
	m, _ := mockModel(t)
	run := func(script string) docker.InspectLoadedMsg {
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return m.dockerService.ComposeLogsCmd("shop", "")().(docker.InspectLoadedMsg)
	}
	if msg := run("exit 1"); msg.Err == nil {
		t.Error("a failure without output showed an empty window")
	}
	if msg := run("echo no such project; exit 1"); msg.Err != nil || !strings.Contains(msg.Content, "no such project") {
		t.Errorf("the reason is lost: %+v", msg)
	}
	if msg := run("echo line"); msg.Err != nil || !strings.Contains(msg.Content, "line") {
		t.Errorf("normal logs: %+v", msg)
	}
}
