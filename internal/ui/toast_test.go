package ui

import (
	"testing"
	"time"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

func TestNotifyPushesToastAndHistory(t *testing.T) {
	m := newTestModel()
	m.notify(domain.ToastInfo, "hello")
	if len(m.queue) != 1 {
		t.Fatalf("queue len = %d, want 1", len(m.queue))
	}
	if len(m.history) != 1 {
		t.Fatalf("history len = %d, want 1", len(m.history))
	}
	if m.statusNotification != "hello" {
		t.Fatalf("statusNotification = %q, want hello (back-compat)", m.statusNotification)
	}
}

func TestNotifyEmptyIsNoop(t *testing.T) {
	m := newTestModel()
	m.notify(domain.ToastError, "")
	if len(m.queue) != 0 || len(m.history) != 0 {
		t.Fatalf("empty notify should not push; queue=%d history=%d", len(m.queue), len(m.history))
	}
}

func TestNotifyHistoryOrdering(t *testing.T) {
	m := newTestModel()
	m.notify(domain.ToastInfo, "a")
	m.notify(domain.ToastWarn, "b")
	m.notify(domain.ToastSuccess, "c")
	if len(m.history) != 3 {
		t.Fatalf("history len = %d, want 3", len(m.history))
	}
	if m.history[0].Msg != "a" || m.history[2].Msg != "c" {
		t.Fatalf("history order wrong: %v", []string{m.history[0].Msg, m.history[2].Msg})
	}
}

func TestQueueCap(t *testing.T) {
	m := newTestModel()
	for i := 0; i < toastCapVisible+5; i++ {
		m.notify(domain.ToastInfo, "x")
	}
	if len(m.queue) > toastCapVisible {
		t.Fatalf("queue len = %d, want <= %d", len(m.queue), toastCapVisible)
	}
	// History keeps growing but is capped too.
	if len(m.history) > toastCapHistory {
		t.Fatalf("history len = %d, want <= %d", len(m.history), toastCapHistory)
	}
}

func TestPruneExpiredToasts(t *testing.T) {
	m := newTestModel()
	now := time.Now()
	m.queue = []Toast{
		{Msg: "fresh", Level: domain.ToastInfo, CreatedAt: now, TTL: 4 * time.Second},
		{Msg: "old", Level: domain.ToastWarn, CreatedAt: now.Add(-10 * time.Second), TTL: 4 * time.Second},
	}
	m.pruneExpiredToasts(now)
	if len(m.queue) != 1 || m.queue[0].Msg != "fresh" {
		t.Fatalf("prune left queue = %v, want only fresh", m.queue)
	}
}

func TestDismissToast(t *testing.T) {
	m := newTestModel()
	m.notify(domain.ToastInfo, "a")
	m.notify(domain.ToastError, "b")
	m.dismissToast(0)
	if len(m.queue) != 1 || m.queue[0].Msg != "b" {
		t.Fatalf("after dismiss queue = %v, want [b]", m.queue)
	}
	m.dismissToast(99) // out of range, no-op
	if len(m.queue) != 1 {
		t.Fatalf("out-of-range dismiss should be no-op, queue=%d", len(m.queue))
	}
}

func TestToastLevelString(t *testing.T) {
	cases := map[domain.ToastLevel]string{
		domain.ToastInfo:    "INFO",
		domain.ToastWarn:    "WARN",
		domain.ToastError:   "ERROR",
		domain.ToastSuccess: "SUCCESS",
	}
	for lvl, want := range cases {
		if lvl.String() != want {
			t.Fatalf("ToastLevel(%d).String() = %q, want %q", lvl, lvl.String(), want)
		}
	}
}

// The tick must survive an empty queue, or toasts raised later never expire.
func TestToastTickSurvivesEmptyQueue(t *testing.T) {
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	_, cmd := m.Update(toastTickMsg(time.Now()))
	if cmd == nil {
		t.Fatal("toast tick stopped on an empty queue")
	}
	msg, ok := cmd().(toastTickMsg)
	if !ok {
		t.Fatal("toast tick did not schedule another toastTickMsg")
	}

	m.notify(domain.ToastInfo, "late")
	m.Update(toastTickMsg(time.Time(msg).Add(toastDefaultTTL + time.Second)))
	if len(m.queue) != 0 {
		t.Fatalf("expired toast still visible: %v", m.queue)
	}
}
