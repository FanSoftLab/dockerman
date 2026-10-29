package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

func openRemovalConfirm(m *Model) {
	m.activeModal = domain.ModalNone
	m.openConfirm(domain.ConfirmModalData{
		Title:       "Confirm Image Removal",
		Message:     "Are you sure you want to forcibly remove this image?",
		Action:      domain.ActionRemoveImage,
		TargetID:    "abc123",
		TargetName:  "nginx:latest",
		IsDangerous: true,
	})
}

// TestDangerConfirmDefaultsToCancel guards the safety default: destructive
// dialogs must open focused on Cancel so a reflexive Enter cannot execute an
// irreversible action.
func TestDangerConfirmDefaultsToCancel(t *testing.T) {
	m := newTestModel()
	m.activeModal = domain.ModalOrphanVolumes
	m.orphanVolumes = []domain.VolumeItem{{Name: "data", IsOrphan: true}}
	m.orphanSel = 0

	m.orphanVolumeDataAction("Z") // Restore Volume, RiskAggressive
	if m.activeModal != domain.ModalConfirm {
		t.Fatalf("expected confirm modal, got %v", m.activeModal)
	}
	if m.confirmData.ActiveButton != 1 {
		t.Errorf("aggressive confirm must default to Cancel (ActiveButton=1), got %d", m.confirmData.ActiveButton)
	}

	// Enter with the Cancel default must close without executing.
	m.handleModalKeys(tea.KeyMsg{Type: tea.KeyEnter})
	if m.activeModal != domain.ModalNone {
		t.Fatalf("Enter on a danger dialog focused on Cancel should close the modal, got %v", m.activeModal)
	}

	// A plain dangerous confirm without an explicit default.
	m.openConfirm(domain.ConfirmModalData{
		Title:       "Confirm Container Removal",
		Action:      domain.ActionRemoveContainer,
		IsDangerous: true,
	})
	if m.confirmData.ActiveButton != 1 {
		t.Errorf("IsDangerous confirm must default to Cancel, got ActiveButton=%d", m.confirmData.ActiveButton)
	}
}

// TestModerateRiskConfirmDefaultsToCancel covers moderate-risk prompts (e.g.
// batch overwrite): anything above Safe opens focused on Cancel.
func TestModerateConfirmDefaultsToCancel(t *testing.T) {
	m := newTestModel()
	m.openConfirm(domain.ConfirmModalData{
		Title:    "Confirm Batch Copy",
		Action:   domain.ActionOverwriteBatch,
		Risk:     domain.RiskModerate,
		ShowRisk: true,
	})
	if m.confirmData.ActiveButton != 1 {
		t.Errorf("RiskModerate confirm must default to Cancel, got ActiveButton=%d", m.confirmData.ActiveButton)
	}
}

// TestSafeConfirmDefaultsToConfirm keeps one-keystroke convenience for safe
// actions: the backup dialog stays focused on Confirm.
func TestSafeConfirmDefaultsToConfirm(t *testing.T) {
	m := newTestModel()
	m.activeModal = domain.ModalOrphanVolumes
	m.orphanVolumes = []domain.VolumeItem{{Name: "data", IsOrphan: true}}
	m.orphanSel = 0
	m.orphanVolumeDataAction("B") // RiskSafe backup
	if m.confirmData.ActiveButton != 0 {
		t.Errorf("safe confirm should keep the Confirm default, got ActiveButton=%d", m.confirmData.ActiveButton)
	}
}

// TestYIsAbsoluteConfirm ensures y confirms regardless of focus, so
// Esc/←-then-Enter stays the safe cancel path while y remains a fast confirm.
func TestYIsAbsoluteConfirm(t *testing.T) {
	m := newTestModel()
	openRemovalConfirm(m)
	// Default focus is Cancel; y must still confirm.
	cmd := m.handleModalKeys(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.activeModal != domain.ModalNone || cmd == nil {
		t.Fatalf("y must confirm even when Cancel is focused (modal=%v cmd=%v)", m.activeModal, cmd)
	}
}

func TestConfirmMouseHitZones(t *testing.T) {
	m := newTestModel()
	openRemovalConfirm(m)

	// Locate the rendered buttons so the assertions stay in sync with layout.
	l, top, w, h, btnY, c0, c1, n0, n1 := m.confirmModalGeometry()
	if btnY < 0 {
		t.Fatal("confirm modal must render a locatable button row")
	}
	if c0 <= l || c1 > l+w || n0 <= l || n1 > l+w {
		t.Fatalf("button rects must sit inside the modal box: box=[%d..%d] confirm=[%d..%d] cancel=[%d..%d]", l, l+w, c0, c1, n0, n1)
	}
	if n0 < c1 {
		t.Fatalf("cancel rect must start after confirm rect: %d < %d", n0, c1)
	}

	// Clicking anywhere on the left half of the screen outside the rendered
	// Confirm button must never execute the action.
	for _, pt := range [][2]int{
		{1, top},
		{2, top + h/2},
		{l + w - 1, top},
		{m.termWidth/2 - 1, btnY},
	} {
		m2 := newTestModel()
		openRemovalConfirm(m2)
		if cmd := m2.handleModalMouse(pt[0], pt[1]); cmd != nil {
			t.Errorf("click at (%d,%d) must not execute the destructive action", pt[0], pt[1])
		}
	}

	// Click on the Confirm button executes.
	m2 := newTestModel()
	openRemovalConfirm(m2)
	if cmd := m2.handleModalMouse((c0+c1)/2, btnY); cmd == nil {
		t.Error("clicking the rendered Confirm button should execute the action")
	}

	// Click on the Cancel button cancels.
	m3 := newTestModel()
	openRemovalConfirm(m3)
	if cmd := m3.handleModalMouse((n0+n1)/2, btnY); cmd != nil {
		t.Error("cancel click must not return an executing cmd")
	}
	if m3.activeModal != domain.ModalNone {
		t.Error("clicking Cancel must close the modal")
	}

	// Click on the modal title line: ignored, modal stays open.
	m4 := newTestModel()
	openRemovalConfirm(m4)
	if cmd := m4.handleModalMouse(l+w/2, top+1); cmd != nil || m4.activeModal != domain.ModalConfirm {
		t.Errorf("click on modal body must be ignored, got cmd=%v modal=%v", cmd, m4.activeModal)
	}
}

// TestConfirmBackdropClickCancelsNotExecutes verifies the safe backdrop
// semantics: a click on the dimmed area dismisses as Cancel.
func TestConfirmBackdropClickCancelsNotExecutes(t *testing.T) {
	m := newTestModel()
	openRemovalConfirm(m)
	if cmd := m.handleModalMouse(1, 1); cmd != nil {
		t.Error("backdrop click must not execute the action")
	}
	if m.activeModal != domain.ModalNone {
		t.Error("backdrop click should dismiss the dialog")
	}
}

// TestConfirmTabTogglesFocus covers the new Tab binding and that Enter
// activates the focused (Cancel) button without executing.
func TestConfirmTabTogglesFocus(t *testing.T) {
	m := newTestModel()
	openRemovalConfirm(m)
	if m.confirmData.ActiveButton != 1 {
		t.Fatalf("danger confirm must open focused on Cancel, got %d", m.confirmData.ActiveButton)
	}
	m.handleModalKeys(tea.KeyMsg{Type: tea.KeyTab})
	if m.confirmData.ActiveButton != 0 {
		t.Fatalf("Tab must toggle the focused button, got %d", m.confirmData.ActiveButton)
	}
	m.confirmData.ActiveButton = 1
	if cmd := m.handleModalKeys(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Error("Enter must not execute while Cancel is focused")
	}
	if m.activeModal != domain.ModalNone {
		t.Errorf("Enter on focused Cancel should close the modal, got %v", m.activeModal)
	}
}
