package ui

import (
	"testing"

	"dockerman/internal/domain"
)

func TestZZImageCTab(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionImages
	m.images = []domain.ImageItem{{ID: "abc", Tag: "alpine"}}
	m.selectedIdx = 0
	m.currentFocus = domain.FocusWorkspace

	if cmd, handled := m.handleSectionKeys("c"); !handled {
		t.Fatal("imageKeys must claim [c]")
	} else {
		_ = cmd
	}
	if m.imageTab != domain.ImageTabContainers {
		t.Errorf("imageTab = %v, want Containers", m.imageTab)
	}
}
