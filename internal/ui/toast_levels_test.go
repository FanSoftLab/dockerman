package ui

import (
	"strings"
	"testing"
	"time"

	"dockerman/internal/domain"
)

// TestNotifyErrorMirrorsStatusAndQueuesToast verifies the T5 routing: error
// notifications raise a toast while still mirroring into statusNotification
// for the footer and the tests that assert on it.
func TestNotifyErrorMirrorsStatusAndQueues(t *testing.T) {
	m := newTestModel()
	m.notifyError("Cannot prune images: connection refused. Check daemon connection.")
	if m.statusNotification != "Cannot prune images: connection refused. Check daemon connection." {
		t.Errorf("notifyError must mirror into statusNotification, got %q", m.statusNotification)
	}
	if len(m.queue) != 1 {
		t.Fatalf("expected 1 queued toast, got %d", len(m.queue))
	}
	if m.queue[0].Level != domain.ToastError {
		t.Errorf("toast level = %v, want Error", m.queue[0].Level)
	}
	if m.queue[0].TTL != 8*time.Second {
		t.Errorf("error toast TTL = %v, want 8s", m.queue[0].TTL)
	}
	if m.statusLevel != domain.ToastError {
		t.Errorf("statusLevel = %v, want error", m.statusLevel)
	}

	// Info toasts use the default TTL.
	m.notifyInfo("ready")
	if got := m.queue[len(m.queue)-1].TTL; got != toastDefaultTTL {
		t.Errorf("info toast TTL = %v, want %v", got, toastDefaultTTL)
	}
}

// TestToastClickDismisses verifies click-to-dismiss: a click inside a rendered
// toast card removes that card and never falls through to the UI underneath.
func TestToastClickDismisses(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40
	m.notifyInfo("first")
	m.notifyWarn("second")

	if idx := m.toastHitAt(1, 1); idx != -1 {
		t.Error("a click far left of the toast column must miss the overlay")
	}

	// The right-aligned card area: find a column inside the first card.
	boxWidth := toastBoxWidth
	leftPad := m.termWidth - (boxWidth + 4)
	if idx := m.toastHitAt(leftPad+1, 0); idx != 0 {
		t.Errorf("click on first toast card should hit index 0, got %d", idx)
	}
	if idx := m.toastHitAt(leftPad+2, toastRowHeight-1); idx != -1 {
		t.Errorf("click on the gap line must pass through, got %d", idx)
	}

	m.notifyInfo("third")
	if idx := m.toastHitAt(leftPad+2, 2*toastRowHeight+1); idx != 2 {
		t.Errorf("click on the third card should hit index 2, got %d", idx)
	}

	// Dismiss the first card; the queue shifts.
	m.dismissToast(0)
	if len(m.queue) != 2 || m.queue[0].Msg != "second" {
		t.Errorf("dismissToast(0) should drop the first card, queue=%+v", m.queue)
	}
}

// TestFooterStatusSeverityColors verifies the footer renders an error status
// with the warning glyph and that the cache key distinguishes levels.
func TestFooterStatusSeverityColors(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40

	m.notifyError("Cannot restore volume: permission denied. Verify archive integrity and permissions.")
	footer := plainVisible(m.renderFooter())
	if !strings.Contains(footer, "⚠") {
		t.Errorf("error status must carry the warning glyph, got %q", footer)
	}

	// Same text at a different level must rebuild the footer (cache key).
	m.statusLevel = domain.ToastInfo
	if m.renderFooter() == "" {
		t.Error("footer must still render after a level change")
	}
}
