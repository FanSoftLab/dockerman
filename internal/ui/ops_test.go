package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

func opsModel() *Model {
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	return m
}

func say(text string) tea.Cmd {
	return func() tea.Msg { return docker.ActionResultMsg{Message: text} }
}

func fail(text string) tea.Cmd {
	return func() tea.Msg { return docker.ActionResultMsg{Err: errors.New(text)} }
}

func (m *Model) finish(id int, text string) {
	m.Update(opResultMsg{id: id, msg: docker.ActionResultMsg{Message: text}})
}

func TestSecondCleanupWaitsForFirst(t *testing.T) {
	m := opsModel()
	m.startOp(opCacheCleanup, "Cleaning build cache", say("cache"))
	m.startOp(opCleanup, "Pruning orphan volumes", say("volumes"))
	if !m.ops[0].running || m.ops[1].running {
		t.Fatal("the second cleanup must wait for the first")
	}

	m.finish(m.ops[0].id, "cache")
	if !m.opRunning || len(m.ops) != 1 || !m.ops[0].running {
		t.Fatal("the queued cleanup must start and keep the indicator on")
	}
	if m.opLabel != "Pruning orphan volumes" {
		t.Errorf("label = %q", m.opLabel)
	}

	m.finish(m.ops[0].id, "volumes")
	if m.opRunning || len(m.ops) != 0 {
		t.Error("the indicator must stop after the last task")
	}
}

func TestOpConflicts(t *testing.T) {
	for _, tc := range []struct {
		a, b opKind
		want bool
	}{
		{opLifecycle, opCleanup, true}, {opLifecycle, opLifecycle, false},
		{opLifecycle, opCacheCleanup, false}, {opCleanup, opCleanup, true},
		{opCleanup, opCacheCleanup, true}, {opPlain, opCleanup, false},
		{opPlain, opExclusive, true},
	} {
		if tc.a.conflictsWith(tc.b) != tc.want || tc.b.conflictsWith(tc.a) != tc.want {
			t.Errorf("kinds %d and %d: want conflict=%v in both directions", tc.a, tc.b, tc.want)
		}
	}
}

func TestSameCleanupIsNotQueuedTwice(t *testing.T) {
	m := opsModel()
	m.startOp(opCleanup, "Pruning", say(""))
	m.startOp(opCleanup, "Pruning", say(""))
	if len(m.ops) != 1 {
		t.Errorf("got %d operations, want 1", len(m.ops))
	}
}

func TestStepsRunInOrderAndCountFailures(t *testing.T) {
	m := opsModel()
	m.startOp(opCleanup, "Disk Cleanup", say("one"), fail("boom"), say("three"))
	id := m.ops[0].id
	if m.opTotal != 3 || m.opDone != 0 {
		t.Fatalf("progress %d/%d", m.opDone, m.opTotal)
	}
	m.Update(docker.ActionResultMsg{Message: "from another task"})
	if m.opDone != 0 {
		t.Error("a foreign result advanced the cleanup")
	}
	for i := 0; i < 3; i++ {
		op := m.ops[0]
		if op.step != i {
			t.Fatalf("step = %d, want %d", op.step, i)
		}
		m.Update(ownedBy(id, op.steps[i])())
	}
	if len(m.ops) != 0 {
		t.Fatal("the operation did not end")
	}
	if !strings.Contains(m.statusNotification, "1 of 3 steps failed") {
		t.Errorf("status = %q", m.statusNotification)
	}
}

func TestBatchStepEndsAfterEveryCommand(t *testing.T) {
	m := opsModel()
	m.startOp(opPlain, "Pulling", tea.Batch(say("a"), say("b")))
	id := m.ops[0].id
	m.Update(ownedBy(id, m.ops[0].steps[0])())
	if len(m.ops) != 1 || m.ops[0].pending != 2 {
		t.Fatalf("ops = %+v", m.ops)
	}
	m.finish(id, "a")
	if len(m.ops) != 1 {
		t.Fatal("ended after the first of two commands")
	}
	m.finish(id, "b")
	if len(m.ops) != 0 {
		t.Error("did not end after the last command")
	}
}

func TestForeignResultDoesNotReplaceDockerfile(t *testing.T) {
	m := opsModel()
	m.submitOp(&operation{label: "Fetching", steps: []tea.Cmd{say("FROM alpine")}, view: "Dockerfile"})
	id := m.ops[0].id
	m.Update(docker.ActionResultMsg{Message: "Pruned 6 orphan volumes"})
	if m.activeModal != domain.ModalNone {
		t.Fatal("a foreign result opened the viewer")
	}
	m.finish(id, "FROM alpine")
	if m.activeModal != domain.ModalInspect || m.inspectContent != "FROM alpine" {
		t.Errorf("modal=%v content=%q", m.activeModal, m.inspectContent)
	}
}

func TestQuitAsksWhileTasksRun(t *testing.T) {
	isQuit := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	m := opsModel()
	if !isQuit(m.requestQuit()) {
		t.Error("an idle app must quit at once")
	}
	m.startOp(opPlain, "Pulling", say(""))
	if m.requestQuit() != nil || m.activeModal != domain.ModalConfirm {
		t.Fatal("quit must ask while a task runs")
	}
	if m.confirmData.ActiveButton != 1 {
		t.Error("the focus must start on Cancel")
	}
	if !isQuit(m.executeConfirmAction()) {
		t.Error("the confirm must quit")
	}
}

func TestContextSwitchDropsQueuedTasks(t *testing.T) {
	m := opsModel()
	m.startOp(opExclusive, "Switching", say(""))
	m.startOp(opCleanup, "Pruning", say(""))
	m.Update(opResultMsg{id: m.ops[0].id, msg: docker.ContextSwitchMsg{Name: "x", OK: true}})
	if len(m.ops) != 0 {
		t.Error("a queued prune would run on the new daemon")
	}
}

func TestStatsTimeoutIsNotFatal(t *testing.T) {
	m := opsModel()
	m.systemStats.Connected = true
	poll := docker.SystemStatsMsg{Err: context.DeadlineExceeded}
	m.Update(poll)
	if strings.Contains(m.View(), "Press q to exit") || !m.systemStats.Connected {
		t.Error("one missed poll must change nothing")
	}
	m.Update(poll)
	m.Update(poll)
	if m.systemStats.Connected {
		t.Error("three missed polls must show a lost connection")
	}
	m.Update(docker.SystemStatsMsg{Stats: domain.SystemStats{Connected: true}})
	if !m.systemStats.Connected || m.statsMisses != 0 {
		t.Error("a good poll must restore the state")
	}
}

func TestStripUnsafeEscapes(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                      "plain",
		"\x1b[1;31mred\x1b[0m":       "\x1b[1;31mred\x1b[0m",
		"\x1b[38:2::1:2:3mc":         "\x1b[38:2::1:2:3mc",
		"a\x1b]52;c;ZXZpbA==\x07b":   "ab",
		"a\x1b]52;c;ZXZpbA==\x1b\\b": "ab",
		"a\x1b[2Jb\x1b[10;10Hc":      "abc",
		"a\x1bcb":                    "ab",
		"a\u009b2Jb":                 "ab",
		"a\u009d0;title\u009cb":      "ab",
		"a\x1b]no end\nnext":         "ano end\nnext",
		"a\x07\r\x7fb\tc":            "ab\tc",
		"a\x1b":                      "a",
		"привіт ⇥ \u00a0":            "привіт ⇥ \u00a0",
		"\x1b\x1b]0;x\x07[2Jy":       "[2Jy",
		"\x1bPq\x1b[31m\x1b\\z":      "z",
	} {
		if got := stripUnsafeEscapes(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
		if out := stripUnsafeEscapes(in); stripUnsafeEscapes(out) != out {
			t.Errorf("%q: the result %q is still unsafe", in, out)
		}
	}
}

func openEditor(m *Model, msg docker.FileContentLoadedMsg) {
	m.openEditor(domain.EditFileForm{FilePath: msg.FilePath, IsContainer: msg.IsContainer})
	m.Update(editorFileMsg{seq: m.editorSeq, FileContentLoadedMsg: msg})
}

func TestEditorKeepsExactContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Makefile")
	for _, content := range []string{
		"all:\n\tgo build\n", "a\r\n\tb\r\n", "", "no newline", strings.Repeat("line\n", 500),
	} {
		m := opsModel()
		openEditor(m, docker.FileContentLoadedMsg{FilePath: path, Content: content})
		m.submitTextArea()
		runOp(t, m)
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("%.20q changed to %.40q", content, got)
		}
	}
}

func TestEditorRefusesWhatItCannotKeep(t *testing.T) {
	for name, msg := range map[string]docker.FileContentLoadedMsg{
		"truncated":      {Content: "a", Truncated: true},
		"read error":     {Err: errors.New("denied")},
		"too many lines": {Content: strings.Repeat("x\n", 12000)},
		"mixed endings":  {Content: "a\r\nb\n"},
	} {
		m := opsModel()
		openEditor(m, msg)
		if m.activeModal != domain.ModalNone {
			t.Errorf("%s: the editor stayed open", name)
		}
	}

	m := opsModel()
	m.activeModal = domain.ModalEditFile
	m.submitTextArea()
	if m.activeModal != domain.ModalEditFile {
		t.Error("a save before the content arrives must do nothing")
	}
}

func TestSaveDockerfileFromViewer(t *testing.T) {
	dir := t.TempDir()
	m := opsModel()
	m.showInspectText("Dockerfile", "FROM alpine")
	m.openSaveDockerfileComposePrompt()
	m.saveLogForm.Directory, m.saveLogForm.FileName = dir, "Dockerfile"
	if msg := m.submitModal()().(docker.ActionResultMsg); msg.Err != nil {
		t.Fatal(msg.Err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Dockerfile")); string(b) != "FROM alpine" {
		t.Errorf("saved %q", b)
	}
}

func TestCopyRunsOneItemAtATime(t *testing.T) {
	m := opsModel()
	m.containers = []domain.ContainerItem{{ID: "abcdefabcdef"}}
	m.pendingCopies = []pendingCopyItem{{srcPath: "/a", dstPath: "/b"}, {srcPath: "/c", dstPath: "/d"}}
	m.executeCopyBatch()
	if len(m.ops) != 1 || len(m.ops[0].steps) != 2 || m.ops[0].pending != 1 {
		t.Errorf("ops = %+v", m.ops)
	}
}
