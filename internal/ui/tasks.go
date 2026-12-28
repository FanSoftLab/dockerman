package ui

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// taskControl interrupts tasks. Shutdown uses it from the signal goroutine, so
// it does not touch the operation list.
type taskControl struct {
	ctx    context.Context
	cancel context.CancelFunc
	active atomic.Int32 // interruptible commands that have not returned
}

func newTaskControl() *taskControl {
	c := &taskControl{}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	return c
}

func (c *taskControl) track(cmd tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		c.active.Add(1)
		defer c.active.Add(-1)
		return cmd()
	}
}

// StopTasks interrupts the tasks that can stop midway and waits for them, so
// that no engine CLI keeps running after dockerman ends.
func (m *Model) StopTasks() {
	if m.tasks == nil {
		return
	}
	m.tasks.cancel()
	deadline := time.Now().Add(docker.InterruptGrace + time.Second)
	for m.tasks.active.Load() > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
}

// newTask returns an operation that can stop midway. Pass its ctx to every step
// that is safe to interrupt.
func (m *Model) newTask(kind opKind, label string) *operation {
	if m.tasks == nil {
		m.tasks = newTaskControl()
	}
	op := &operation{kind: kind, label: label, control: m.tasks}
	op.ctx, op.cancel = context.WithCancel(m.tasks.ctx)
	return op
}

// startTask runs a single-step operation that can stop midway.
func (m *Model) startTask(kind opKind, label string, step func(context.Context) tea.Cmd) tea.Cmd {
	op := m.newTask(kind, label)
	op.steps = []tea.Cmd{step(op.ctx)}
	return m.submitOp(op)
}

// own binds a command of the operation to it.
func (op *operation) own(cmd tea.Cmd) tea.Cmd {
	if op.control != nil && cmd != nil {
		cmd = op.control.track(cmd)
	}
	return ownedBy(op.id, cmd)
}

// release frees the context of an operation that ended or never started.
func (op *operation) release() {
	if op.cancel != nil {
		op.cancel()
	}
}

// cancelOp stops an operation: at once if it can stop midway, else after its
// current step.
func (m *Model) cancelOp(op *operation) tea.Cmd {
	switch {
	case op.canceled:
		return nil
	case !op.running:
		for i, o := range m.ops {
			if o == op {
				m.ops = append(m.ops[:i:i], m.ops[i+1:]...)
				break
			}
		}
		op.release()
		m.notifyInfo("Cancelled: " + op.label)
		return tea.Batch(m.startReadyOps()...)
	case op.ctx == nil && op.step+1 >= len(op.steps):
		m.notifyWarn("Cannot stop now: " + op.label + ". An incomplete result could cause damage")
		return nil
	}
	op.canceled = true
	op.release()
	if op.ctx == nil {
		m.notifyInfo("Stops after the current step: " + op.label)
	}
	m.syncOpProgress()
	return nil
}

func (op *operation) canceledResult() docker.ActionResultMsg {
	text := "Cancelled: " + op.label
	if op.kind.isCleanup() {
		text += ". Objects that it already deleted stay deleted"
	}
	return docker.ActionResultMsg{Message: text}
}

// startWatch runs compose watch until the user stops it.
func (m *Model) startWatch(project, configPath string) tea.Cmd {
	if m.watchOf(project) != nil {
		return nil
	}
	op := m.newTask(opLifecycle, "Compose watch: "+project)
	op.watch, op.output = project, &docker.OutputTail{}
	op.steps = []tea.Cmd{m.dockerService.ComposeWatchCmd(op.ctx, project, configPath, op.output)}
	cmd := m.submitOp(op)
	if op.running {
		m.notifyInfo("Compose watch runs for " + project + ". Press W to stop it, or Ctrl+X to see its output")
	}
	return cmd
}

func (m *Model) watchOf(project string) *operation {
	for _, op := range m.ops {
		if op.watch != "" && op.watch == project {
			return op
		}
	}
	return nil
}

func (m *Model) watchedProjects() []string {
	var names []string
	for _, op := range m.ops {
		if op.watch != "" {
			names = append(names, op.watch)
		}
	}
	return names
}

func (m *Model) openTasks() {
	m.taskSel = 0
	m.activeModal = domain.ModalTasks
}

func (m *Model) handleTasksKey(key string) tea.Cmd {
	m.taskSel = max(0, min(m.taskSel, len(m.ops)-1))
	switch key {
	case "q", "esc", "ctrl+x":
		m.activeModal = domain.ModalNone
	case "up", "k":
		m.taskSel = max(0, m.taskSel-1)
	case "down", "j":
		m.taskSel = max(0, min(m.taskSel+1, len(m.ops)-1))
	case "x":
		if m.taskSel < len(m.ops) {
			return m.cancelOp(m.ops[m.taskSel])
		}
	}
	return nil
}

func (op *operation) state() string {
	switch {
	case op.canceled:
		return "Stopping"
	case !op.running:
		return "Queued"
	case len(op.steps) > 1:
		return fmt.Sprintf("Step %d/%d", op.step+1, len(op.steps))
	}
	return "Running"
}

// RenderTasks lists the tasks, and the last output of the selected one.
func (m *ModalView) RenderTasks(ops []*operation, sel, termWidth, termHeight int) string {
	const outputLines = 8
	width := formModalWidth(termWidth) - m.styles.ModalBox.GetHorizontalFrameSize()
	sel = max(0, min(sel, len(ops)-1))

	// The title, hints, output and borders need the other rows.
	rows := max(1, termHeight-outputLines-12)
	first := max(0, sel-rows+1)
	var lines []string
	if len(ops) == 0 {
		lines = append(lines, m.styles.FieldValue.Render("No tasks"))
	}
	for i := first; i < len(ops) && i < first+rows; i++ {
		mark, style := "  ", m.styles.TableRow
		if i == sel {
			mark, style = "> ", m.styles.TableRowSelected
		}
		text := mark + padRight(ops[i].state(), 11) + singleLineStatus(ops[i].label)
		lines = append(lines, style.Render(ansi.Truncate(text, width, "…")))
	}
	if sel < len(ops) && ops[sel].output != nil {
		lines = append(lines, "", m.styles.FieldKey.Render("Output"))
		output := ops[sel].output.Lines(outputLines)
		if len(output) == 0 {
			output = []string{"No output yet"}
		}
		for _, l := range output {
			l = singleLineStatus(ansi.Strip(stripUnsafeEscapes(l)))
			lines = append(lines, m.styles.MutedText.Render(ansi.Truncate(l, width, "…")))
		}
	}
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.ModalTitle.Render("Tasks"),
		strings.Join(lines, "\n"),
		m.renderKeyHints("[ ↑/↓ ] Navigate  |  [ x ] Stop task  |  [ Esc ] Close"),
	)
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}
