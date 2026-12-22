package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

// A scheduled run has no confirm, so a disabled policy must never start.
func TestScheduledCleanupNeedsEnabledPolicy(t *testing.T) {
	for _, tc := range []struct{ enabled, scheduled, want bool }{
		{false, true, false}, {true, false, false}, {false, false, false}, {true, true, true},
	} {
		m := tabNavModel(domain.SectionContainers)
		m.cleanupPolicies = []domain.CleanupPolicy{{
			ID: "p", Enabled: tc.enabled, Scheduled: tc.scheduled,
			Scopes: []domain.CleanupScope{domain.ScopeImages},
		}}
		m.Update(ScheduledCleanupTickMsg(time.Now()))
		if m.opRunning != tc.want {
			t.Errorf("enabled=%v scheduled=%v: ran=%v, want %v", tc.enabled, tc.scheduled, m.opRunning, tc.want)
		}
	}
}

func TestNetworkRemoveKey(t *testing.T) {
	m := tabNavModel(domain.SectionNetworks)
	m.networks = []domain.NetworkItem{{ID: "n1", Name: "app"}, {ID: "n2", Name: "bridge"}}

	m.Update(tabKey("d"))
	if m.activeModal != domain.ModalConfirm || m.confirmData.Action != domain.ActionRemoveNetwork || m.confirmData.TargetID != "n1" {
		t.Fatalf("d opened modal %v with %+v", m.activeModal, m.confirmData)
	}
	if m.executeConfirmAction() == nil {
		t.Error("the confirm must run a command")
	}

	m.activeModal = domain.ModalNone
	m.selectedIdx = 1
	m.Update(tabKey("d"))
	if m.activeModal != domain.ModalNone {
		t.Error("a predefined network must not open the removal confirm")
	}
}

func TestCtrlRRefreshesEverySection(t *testing.T) {
	for _, nav := range domain.SectionNavOrder() {
		if nav.Sec == domain.SectionEvents {
			continue // already a live stream
		}
		m := tabNavModel(nav.Sec)
		_, tabs, _ := m.currentTabIndex()
		for i := 0; i < max(tabs, 1); i++ {
			if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlR}); cmd == nil {
				t.Errorf("%s tab %d: ctrl+r did nothing", nav.Label, i)
			}
			m.Update(tabKey("]"))
		}
	}
}

func TestWritePrivateFileRestrictsExistingFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no Unix permissions")
	}
	path := filepath.Join(t.TempDir(), "app.env")
	if err := os.WriteFile(path, []byte("OLD=longer-than-new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writePrivateFile(path, []byte("A=1")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	if data, _ := os.ReadFile(path); string(data) != "A=1" {
		t.Errorf("content = %q", data)
	}
}
