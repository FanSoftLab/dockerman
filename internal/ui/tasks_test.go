package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

func untilStopped(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		<-ctx.Done()
		return docker.ActionResultMsg{Err: ctx.Err()}
	}
}

func TestStopRunningTask(t *testing.T) {
	m := opsModel()
	m.startTask(opCleanup, "Pruning", untilStopped)
	m.startOp(opCleanup, "Next", say("done"))
	op := m.ops[0]
	m.cancelOp(op)
	if !strings.HasPrefix(m.opLabel, "Stopping: Pruning") || m.ops[1].running {
		t.Fatalf("label = %q; the next task must wait for the real end", m.opLabel)
	}
	m.Update(op.runStep()())
	if !strings.HasPrefix(m.statusNotification, "Cancelled: Pruning") {
		t.Errorf("status = %q", m.statusNotification)
	}
	if len(m.ops) != 1 || !m.ops[0].running {
		t.Error("the next task did not start")
	}
}

func TestStopSkipsLaterSteps(t *testing.T) {
	m := opsModel()
	op := &operation{kind: opLifecycle, label: "Copying", steps: []tea.Cmd{say("one"), say("two")}, done: "Copied"}
	m.submitOp(op)
	m.cancelOp(op)
	m.finish(op.id, "one")
	if len(m.ops) != 0 || !strings.HasPrefix(m.statusNotification, "Cancelled: Copying") {
		t.Errorf("ops = %d, status = %q", len(m.ops), m.statusNotification)
	}
}

func TestStopTooLateKeepsTheResult(t *testing.T) {
	m := opsModel()
	m.startTask(opPlain, "Pulling", untilStopped)
	op := m.ops[0]
	m.cancelOp(op)
	m.finish(op.id, "Pulled")
	if m.statusNotification != "Pulled" {
		t.Errorf("status = %q", m.statusNotification)
	}
}

func TestUnsafeTaskDoesNotStopMidway(t *testing.T) {
	m := opsModel()
	m.startOp(opLifecycle, "Restoring volume db", say("restored"))
	m.cancelOp(m.ops[0])
	if m.ops[0].canceled || !strings.Contains(m.statusNotification, "Cannot stop now") {
		t.Errorf("canceled = %v, status = %q", m.ops[0].canceled, m.statusNotification)
	}
}

func TestStopQueuedTaskFromTheTaskList(t *testing.T) {
	m := opsModel()
	m.startOp(opCleanup, "First", say(""))
	m.startOp(opCleanup, "Second", say(""))
	press := func(k tea.KeyMsg) { m.Update(k) }
	press(tea.KeyMsg{Type: tea.KeyCtrlX})
	if m.activeModal != domain.ModalTasks {
		t.Fatal("Ctrl+X did not open the task list")
	}
	if view := m.View(); !strings.Contains(view, "Queued") || !strings.Contains(view, "Second") {
		t.Error("the list does not show the queued task")
	}
	press(tea.KeyMsg{Type: tea.KeyDown})
	press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if len(m.ops) != 1 || m.ops[0].label != "First" {
		t.Errorf("ops = %d", len(m.ops))
	}
	press(tea.KeyMsg{Type: tea.KeyEsc})
	if m.activeModal != domain.ModalNone {
		t.Error("Esc did not close the list")
	}
}

// watchCLI prints a line, then works until SIGINT and leaves a mark.
func watchCLI(t *testing.T) (mark string) {
	t.Helper()
	dir := t.TempDir()
	mark = filepath.Join(dir, "stopped")
	script := "#!/bin/sh\ntrap 'echo x > \"" + mark + "\"; kill $!; exit 130' INT\nsleep 30 &\nprintf 'Watch \\033]52;c;eA==\\007enabled\\n'\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, docker.CLI()), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return mark
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timeout: " + what)
}

func TestWatchRunsUntilStopped(t *testing.T) {
	mark := watchCLI(t)
	m, _ := mockModel(t)
	m.currentSection = domain.SectionCompose
	m.compose = []domain.ComposeStackItem{{Name: "shop"}}
	m.startWatch("shop", "")
	op := m.watchOf("shop")
	if op == nil || m.opRunning {
		t.Fatal("watch must run without the progress footer")
	}
	if !strings.Contains(m.renderFooter(), "Watch:shop") {
		t.Error("the footer has no watch mark")
	}
	result := make(chan tea.Msg, 1)
	run := op.runStep()
	go func() { result <- run() }()
	waitFor(t, "watch output", func() bool { return len(op.output.Lines(1)) == 1 })
	m.openTasks()
	if view := m.View(); !strings.Contains(view, "enabled") || strings.Contains(view, "\x1b]52") {
		t.Error("the task list must show clean output")
	}
	m.activeModal = domain.ModalNone

	m.startOp(opCleanup, "Pruning", say(""))
	if len(m.ops) != 1 || !strings.Contains(m.statusNotification, "Stop compose watch first (shop)") {
		t.Errorf("ops = %d, status = %q", len(m.ops), m.statusNotification)
	}
	m.startWatch("shop", "")
	if len(m.ops) != 1 {
		t.Error("the same project is watched twice")
	}

	if _, handled := m.composeKeys("W"); !handled || !op.canceled {
		t.Fatal("W did not stop the watch")
	}
	m.Update(<-result)
	if len(m.ops) != 0 || !strings.Contains(m.statusNotification, "stopped for shop") {
		t.Errorf("ops = %d, status = %q", len(m.ops), m.statusNotification)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Error("the command did not get SIGINT")
	}
}

func TestQuitStopsWatch(t *testing.T) {
	mark := watchCLI(t)
	m, _ := mockModel(t)
	m.startWatch("shop", "")
	op := m.ops[0]
	run := op.runStep()
	go run()
	waitFor(t, "watch output", func() bool { return len(op.output.Lines(1)) == 1 })
	m.requestQuit()
	if m.activeModal != domain.ModalConfirm || !strings.Contains(m.confirmData.Message, "Compose watch: shop") {
		t.Errorf("message = %q", m.confirmData.Message)
	}
	m.StopTasks()
	if _, err := os.Stat(mark); err != nil {
		t.Error("the command still runs after quit")
	}
}

func TestWatchReportsFailure(t *testing.T) {
	stubCLI(t)
	bin := filepath.Join(os.Getenv("PATH"), docker.CLI())
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho none of the services is configured for watch\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, _ := mockModel(t)
	m.startWatch("shop", "")
	m.Update(m.ops[0].runStep()())
	if len(m.ops) != 0 || !strings.Contains(m.statusNotification, "none of the services") {
		t.Errorf("ops = %d, status = %q", len(m.ops), m.statusNotification)
	}
}
