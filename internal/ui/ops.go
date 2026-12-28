package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// opKind says which operations must not overlap.
type opKind int

const (
	// opPlain runs next to anything except opExclusive.
	opPlain opKind = iota
	// opLifecycle changes containers, or needs volumes and images to stay. A
	// restart stops the container for a moment, and a cleanup at that moment
	// would delete the container, its network or its volumes.
	opLifecycle
	// opCacheCleanup prunes only the build cache.
	opCacheCleanup
	// opCleanup deletes unused objects. The daemon also rejects overlapping
	// prunes with "a prune operation is already running".
	opCleanup
	// opExclusive replaces the daemon connection.
	opExclusive
)

func (k opKind) isCleanup() bool { return k == opCleanup || k == opCacheCleanup }

func (k opKind) conflictsWith(o opKind) bool {
	switch {
	case k == opExclusive || o == opExclusive:
		return true
	case k.isCleanup() && o.isCleanup():
		return true
	case k == opCleanup:
		return o == opLifecycle
	case o == opCleanup:
		return k == opLifecycle
	}
	return false
}

// operation is one user-visible task. Its steps run one after another.
type operation struct {
	id      int
	kind    opKind
	label   string
	steps   []tea.Cmd
	step    int // index of the running step
	pending int // commands of the running step that have not returned
	failed  int
	running bool
	// view names the file to show in the inspect modal instead of a toast.
	view string
	// done is the closing message of a multi-step operation.
	done string

	// ctx ends when the user stops the operation. It is nil if a stop midway
	// could cause damage.
	ctx     context.Context
	cancel  context.CancelFunc
	control *taskControl
	// canceled records the request, interrupted that it changed the result.
	canceled    bool
	interrupted bool
	// watch is the project of a compose watch, output what it printed.
	watch  string
	output *docker.OutputTail
}

// opResultMsg carries a message together with the operation that produced it.
// Results used to be matched by type alone, so one task could end another.
type opResultMsg struct {
	id  int
	msg tea.Msg
}

func ownedBy(id int, cmd tea.Cmd) tea.Cmd {
	return func() tea.Msg {
		if cmd == nil {
			return opResultMsg{id: id}
		}
		return opResultMsg{id: id, msg: cmd()}
	}
}

// startOp runs an operation, or queues it behind the ones it conflicts with.
func (m *Model) startOp(kind opKind, label string, steps ...tea.Cmd) tea.Cmd {
	return m.submitOp(&operation{kind: kind, label: label, steps: steps})
}

func (m *Model) submitOp(op *operation) tea.Cmd {
	if len(op.steps) == 0 {
		return nil
	}
	if watched := m.watchedProjects(); op.kind == opCleanup && len(watched) > 0 {
		// Watch has no end, so a queued cleanup would block all later tasks.
		op.release()
		m.notifyWarn("Stop compose watch first (" + strings.Join(watched, ", ") + "), then start: " + op.label)
		return nil
	}
	if op.kind.isCleanup() {
		for _, o := range m.ops {
			if o.kind == op.kind && o.label == op.label {
				op.release()
				m.notifyInfo("Already in progress: " + op.label)
				return nil
			}
		}
	}
	m.opSeq++
	op.id = m.opSeq
	idle := !m.opRunning
	m.ops = append(m.ops, op)

	cmds := m.startReadyOps()
	if !op.running {
		m.notifyInfo("Queued: " + op.label + ". It starts when the current task ends")
	}
	if idle && m.opRunning {
		m.opSpinner = newOpSpinner()
		cmds = append(cmds, m.opSpinner.Tick)
	}
	return tea.Batch(cmds...)
}

// startReadyOps starts every queued operation that conflicts with nothing
// ahead of it. Queued ones count too, which keeps the order fair.
func (m *Model) startReadyOps() []tea.Cmd {
	var cmds []tea.Cmd
	for i, op := range m.ops {
		if op.running {
			continue
		}
		blocked := false
		for _, ahead := range m.ops[:i] {
			if op.kind.conflictsWith(ahead.kind) {
				blocked = true
				break
			}
		}
		if !blocked {
			op.running = true
			cmds = append(cmds, op.runStep())
		}
	}
	m.syncOpProgress()
	return cmds
}

func (op *operation) runStep() tea.Cmd {
	op.pending = 1
	return op.own(op.steps[op.step])
}

// syncOpProgress derives the footer fields from the operation list.
func (m *Model) syncOpProgress() {
	m.opLabel, m.opTotal, m.opDone = "", 0, 0
	count, shown := 0, false
	for _, op := range m.ops {
		if op.watch != "" {
			continue // has its own mark: it would hide the status for hours
		}
		count++
		if !op.running || shown {
			continue
		}
		shown = true
		m.opLabel, m.opTotal, m.opDone = op.label, len(op.steps), op.step
		if op.canceled {
			m.opLabel = "Stopping: " + op.label
		}
	}
	m.opRunning = count > 0
	if more := count - 1; more > 0 {
		m.opLabel += fmt.Sprintf(" (+%d more)", more)
	}
}

// handleOpResult advances the operation that produced msg.
func (m *Model) handleOpResult(res opResultMsg) []tea.Cmd {
	idx := -1
	for i, o := range m.ops {
		if o.id == res.id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return m.applyMsg(res.msg)
	}
	op := m.ops[idx]
	op.pending--

	var cmds []tea.Cmd
	switch msg := res.msg.(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			if c != nil {
				op.pending++
				cmds = append(cmds, op.own(c))
			}
		}
		res.msg = nil
	case docker.PullProgressMsg:
		if msg.Label != "" {
			op.label = msg.Label
		}
		if !msg.Finished && msg.Ch != nil {
			op.pending++
			cmds = append(cmds, op.own(docker.ListenPullProgressCmd(msg.Ch)))
		}
		res.msg = nil
	}

	if _, err := resultOf(res.msg); op.canceled && err != nil {
		op.interrupted = true
		res.msg = nil
	}
	multi := len(op.steps) > 1
	if multi {
		cmds = append(cmds, m.applyStepResult(op, res.msg)...)
		res.msg = nil
	}
	if op.pending > 0 {
		m.syncOpProgress()
		return append(cmds, m.applyMsg(res.msg)...)
	}
	if op.step+1 < len(op.steps) && op.canceled {
		op.interrupted = true
	} else if op.step+1 < len(op.steps) {
		op.step++
		m.syncOpProgress()
		return append(cmds, op.runStep())
	}

	op.release()
	m.ops = append(m.ops[:idx:idx], m.ops[idx+1:]...)
	m.syncOpProgress()
	switch msg := res.msg.(type) {
	case docker.ActionResultMsg:
		if op.view != "" {
			m.showFetchedFile(op.view, msg)
			res.msg = nil
		}
	}
	switch {
	case op.interrupted:
		res.msg = op.canceledResult()
	case multi:
		res.msg = op.closingResult()
	}
	cmds = append(cmds, m.applyMsg(res.msg)...)
	// Last, so that a context switch can drop the queue first.
	return append(cmds, m.startReadyOps()...)
}

func (m *Model) applyMsg(msg tea.Msg) []tea.Cmd {
	if msg == nil {
		return nil
	}
	_, cmd := m.Update(msg)
	if cmd == nil {
		return nil
	}
	return []tea.Cmd{cmd}
}

// applyStepResult reports one step of a multi-step operation. A failed step
// does not stop the next ones: they are independent of each other.
func (m *Model) applyStepResult(op *operation, msg tea.Msg) []tea.Cmd {
	text, err := resultOf(msg)
	switch {
	case err != nil:
		op.failed++
		m.notifyError(op.label + ": " + err.Error())
	case text != "" && op.kind.isCleanup():
		m.notifyInfo(text)
	case text != "":
		m.statusNotification = text
	}
	if msg != nil && op.kind.isCleanup() {
		return []tea.Cmd{m.dockerService.FetchDiskUsageCmdForce()}
	}
	return nil
}

func (op *operation) closingResult() docker.ActionResultMsg {
	if op.failed > 0 {
		return docker.ActionResultMsg{Err: fmt.Errorf("%s: %d of %d steps failed", op.label, op.failed, len(op.steps))}
	}
	if op.done != "" {
		return docker.ActionResultMsg{Message: op.done}
	}
	return docker.ActionResultMsg{Message: op.label + ": completed"}
}

func resultOf(msg tea.Msg) (string, error) {
	switch r := msg.(type) {
	case docker.ActionResultMsg:
		return r.Message, r.Err
	case docker.ContainerActionMsg:
		return r.Message, r.Err
	case docker.ImageRemoveMsg:
		return r.Message, r.Err
	case docker.ImageUpdateMsg:
		return r.Message, r.Err
	case docker.ImagePushMsg:
		return "", r.Err
	case docker.ImageSearchMsg:
		return "", r.Err
	case docker.InspectLoadedMsg:
		return "", r.Err
	case docker.VolumeBackupMsg:
		return r.Output, r.Err
	case docker.VolumeExportMsg:
		return "", r.Err
	case nil:
		return "", nil
	}
	return "", errors.New("unexpected result")
}

// showFetchedFile shows a Dockerfile in the inspect modal.
func (m *Model) showFetchedFile(title string, msg docker.ActionResultMsg) {
	if msg.Err != nil {
		m.notifyError("Cannot fetch file: " + msg.Err.Error() + ". Check path and daemon access.")
		return
	}
	m.showInspectText(title, msg.Message)
	m.statusNotification = "Loaded - press [S] to save"
}

// dropQueuedOps discards tasks that have not started.
func (m *Model) dropQueuedOps() {
	kept := m.ops[:0]
	dropped := 0
	for _, op := range m.ops {
		if op.running {
			kept = append(kept, op)
		} else {
			op.release()
			dropped++
		}
	}
	m.ops = kept
	m.syncOpProgress()
	if dropped > 0 {
		m.notifyWarn(fmt.Sprintf("Cancelled %d queued task(s): the Docker context changed", dropped))
	}
}

// resetForNewDaemon drops what the previous daemon supplied and reopens the
// live streams, which stay connected to the old daemon otherwise.
func (m *Model) resetForNewDaemon() tea.Cmd {
	m.stopLogStream()
	m.logGen++ // ignore chunks that are already on the way
	m.logAllMode = false
	m.resetLogBuffer()
	clear(m.containerFileCache)
	m.selectedContainerID = ""
	m.reloadTabOnList = true

	// A stop channel exists from the moment a stream is requested, so this
	// also covers a stream that is still opening.
	if m.eventStopCh == nil {
		return nil
	}
	m.events = nil
	return m.restartEventStream()
}

// requestQuit quits at once when nothing runs, and asks first otherwise.
func (m *Model) requestQuit() tea.Cmd {
	if len(m.ops) == 0 {
		return tea.Quit
	}
	var names []string
	for _, op := range m.ops {
		names = append(names, op.label)
	}
	const shown = 3
	if more := len(names) - shown; more > 0 {
		names = append(names[:shown], fmt.Sprintf("%d more", more))
	}
	m.openConfirm(domain.ConfirmModalData{
		Title:       "Quit While Tasks Run",
		Message:     fmt.Sprintf("%d task(s) are not complete: %s.\nQuit interrupts them. Queued tasks do not start.", len(m.ops), strings.Join(names, "; ")),
		Action:      domain.ActionQuit,
		TargetName:  "dockerman",
		IsDangerous: true,
	})
	return nil
}
