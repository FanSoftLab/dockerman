package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/domain"
)

func imageTestModel() *Model {
	m := newTestModel()
	m.currentSection = domain.SectionImages
	m.currentFocus = domain.FocusWorkspace
	m.images = []domain.ImageItem{{ID: "abc", Tag: "alpine"}}
	m.selectedIdx = 0
	return m
}

// TestImageSortKeyReachable guards the fixed S/F conflict: on Images the
// Docker Hub search moved to [F], so the advertised global [S] Sort col must
// reach the global sort handler instead of being swallowed by the search.
func TestImageSortKeyReachable(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionImages
	m.images = []domain.ImageItem{{ID: "abc", Tag: "alpine"}}
	m.selectedIdx = 0
	m.currentFocus = domain.FocusWorkspace

	if _, handled := m.imageKeys("S"); handled {
		t.Error("[S] must not be claimed by imageKeys: global sort cycling must stay reachable on Images")
	}

	m.imageKeys("F")
	if m.activeModal != domain.ModalImageSearch {
		t.Errorf("[F] must open the Docker Hub search modal, got %v", m.activeModal)
	}
}

// TestImageDockerfileKeyReachable verifies the Dockerfile viewer is reachable
// from the keyboard on the Details tab (it was dead under the unconditional
// tab-switch claim).
func TestImageDockerfileKeyReachable(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionImages
	m.currentFocus = domain.FocusWorkspace
	m.images = []domain.ImageItem{{ID: "sha256:abc", Tag: "alpine:latest"}}
	m.selectedIdx = 0
	m.imageTab = domain.ImageTabDetails

	cmd, handled := m.imageKeys("D")
	if !handled || cmd == nil {
		t.Fatal("[D] on Images Details must open the Dockerfile viewer")
	}
	if m.pendingViewOp != "dockerfile" {
		t.Errorf("pendingViewOp = %q, want dockerfile", m.pendingViewOp)
	}

	// From the Containers tab, [D] first jumps to the Details tab.
	m.imageTab = domain.ImageTabContainers
	if _, handled := m.imageKeys("D"); !handled {
		t.Fatal("[D] from Containers tab must jump to Details")
	}
	if m.imageTab != domain.ImageTabDetails {
		t.Errorf("imageTab = %v, want Details", m.imageTab)
	}
}

// TestImageEnterRunsMatchesDocs ensures Enter opens the Run form (the
// documented "[Enter] Run") and the vulnerability scan lives on [v].
func TestImageEnterRunsAndVulnScanHasOwnKey(t *testing.T) {
	// The Enter branch lives in the global key switch, which only runs when a
	// docker service exists (Update's degraded mode owns keys otherwise).
	m2 := NewModel()
	if m2.dockerService != nil {
		m2.currentSection = domain.SectionImages
		m2.currentFocus = domain.FocusWorkspace
		m2.images = []domain.ImageItem{{ID: "abc", Tag: "alpine"}}
		m2.selectedIdx = 0
		_, _ = m2.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if m2.activeModal != domain.ModalRunContainer {
			t.Fatalf("Enter on Images must open the Run Container form, got modal=%v", m2.activeModal)
		}
		if m2.runForm.ImageName != "alpine" {
			t.Errorf("Enter should prefill the run form with the image tag, got %q", m2.runForm.ImageName)
		}
	}

	// The dedicated scan key works without a live daemon (the cmd closure
	// resolves trivy/grype lazily).
	m := newTestModel()
	m.currentSection = domain.SectionImages
	m.currentFocus = domain.FocusWorkspace
	m.images = []domain.ImageItem{{ID: "abc", Tag: "alpine"}}
	m.selectedIdx = 0
	cmd, handled := m.imageKeys("v")
	if !handled || cmd == nil {
		t.Fatal("[v] must start the vulnerability scan")
	}
}

// TestEnvTabEOpensEnvManager documents the Env-tab dispatch: [e] belongs to
// the env manager and the direct raw-editor branch stays deleted (the raw
// editor is the env manager's [t] hand-off).
func TestEnvTabEOpensEnvManager(t *testing.T) {
	m := newTestModel()
	m.containers = []domain.ContainerItem{{ID: "c1", Name: "web", Env: []string{"A=1"}}}
	m.selectedIdx = 0
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabEnv

	if _, handled := m.handleContainerToolKeys("e"); !handled {
		t.Fatal("[e] on Env tab must open the env manager")
	}
	if m.activeModal != domain.ModalEnvManager {
		t.Errorf("modal = %v, want EnvManager", m.activeModal)
	}
}
