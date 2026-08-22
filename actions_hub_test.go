package main

import (
	"strings"
	"testing"
)

func TestSystemActionHubSeed(t *testing.T) {
	m := NewModel()
	hub := m.systemActions
	if len(hub) != 7 {
		t.Fatalf("expected 7 action entries, got %d", len(hub))
	}
	// Labels are plain ASCII: no emoji anywhere in the UI.
	wantLabels := []string{
		"Clean up disk", "Diagnose Docker", "Analyze resources",
		"Test connectivity", "Update images", "Backup data", "Manage runtime",
	}
	for i, want := range wantLabels {
		if hub[i].Label != want {
			t.Errorf("entry %d: expected label %q, got %q", i, want, hub[i].Label)
		}
		if hub[i].Risk == RiskLevel(-1) {
			t.Errorf("entry %d: risk not set", i)
		}
	}
}

func TestActionHubEstimateFormatting(t *testing.T) {
	m := NewModel()
	m.diskUsage.ReclaimableSpace = 1024 * 1024 * 1024 * 3 // 3 GiB
	m.diskUsage.ContainersReclaimable = 1024 * 1024 * 512
	m.diskUsage.VolumesReclaimable = 1024 * 1024 * 512

	if got := m.systemActions[0].Estimate(m); !strings.Contains(got, "GB") {
		t.Errorf("cleanup estimate should contain 'GB', got %q", got)
	}
	if got := m.systemActions[6].Estimate(m); got == "" {
		t.Errorf("manage-runtime estimate should be non-empty")
	}
}

func TestRenderActionsHubNoPanic(t *testing.T) {
	m := NewModel()
	m.selectedIdx = 0
	out := m.renderActionsHub(80)
	for _, label := range []string{"ACTIONS HUB", "Clean up disk", "Moderate"} {
		if !strings.Contains(out, label) {
			t.Errorf("rendered hub missing %q", label)
		}
	}
}

func TestLaunchSystemActionNavigation(t *testing.T) {
	m := NewModel()
	// Diagnose Docker should switch to the Diagnostics section without opening a modal.
	m.selectedIdx = 1
	if cmd := m.launchSystemAction(1); cmd != nil {
		_ = cmd
	}
	if m.currentSection != SectionDiagnostics {
		t.Errorf("expected switch to Diagnostics, got %v", m.currentSection)
	}
	if m.activeModal != ModalNone {
		t.Errorf("navigation should not open a modal, got %v", m.activeModal)
	}

	// A destructive entry (Update images) must open the confirm modal.
	m = NewModel()
	m.selectedIdx = 4
	if cmd := m.launchSystemAction(4); cmd != nil {
		_ = cmd
	}
	if m.activeModal != ModalConfirm {
		t.Errorf("destructive entry should open confirm modal, got %v", m.activeModal)
	}
	if m.confirmData.Action != ActionUpdateAllImages {
		t.Errorf("confirm action mismatch: %v", m.confirmData.Action)
	}
}
