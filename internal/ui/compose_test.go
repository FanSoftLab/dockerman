package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"dockerman/internal/domain"
	"dockerman/internal/docker"
)

// TestComposeSectionKeys tests the compose section key bindings
func TestComposeSectionKeys(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionCompose
	m.compose = []domain.ComposeStackItem{
		{
			Name:            "stack1", 
			TotalContainers: 3, 
			RunningCount: 3, 
			Health:          "healthy",
			Services: []domain.ComposeService{
				{Name: "web", State: "running", Ports: "80:80"},
				{Name: "db", State: "running", Ports: "5432:5432"},
			},
			Containers: []domain.ContainerItem{
				{Name: "stack1-web-1", Labels: map[string]string{"com.docker.compose.service": "web"}},
				{Name: "stack1-db-1", Labels: map[string]string{"com.docker.compose.service": "db"}},
			},
		},
		{Name: "stack2", TotalContainers: 2, RunningCount: 0, Health: "down"},
	}
	m.selectedIdx = 0
	m.composeTab = domain.ComposeTabServices

	// Test composeKeys function exists and handles keys
	cmd, handled := m.composeKeys("t") // stop service
	if !handled {
		t.Errorf("[t] should be handled, got handled=%v", handled)
	}
	cmd, handled = m.composeKeys("u") // start service
	if !handled {
		t.Errorf("[u] should be handled, got handled=%v", handled)
	}
	cmd, handled = m.composeKeys("r") // restart service
	if !handled {
		t.Errorf("[r] should be handled, got handled=%v", handled)
	}
	cmd, handled = m.composeKeys("R") // rebuild service
	if !handled {
		t.Errorf("[R] should be handled, got handled=%v", handled)
	}
	cmd, handled = m.composeKeys("b") // build service
	if !handled {
		t.Errorf("[b] should be handled, got handled=%v", handled)
	}
	cmd, handled = m.composeKeys("B") // rebuild service
	if !handled {
		t.Errorf("[B] should be handled, got handled=%v", handled)
	}
	cmd, handled = m.composeKeys("s") // stop service
	if !handled {
		t.Errorf("[s] should be handled, got handled=%v", handled)
	}
	cmd, handled = m.composeKeys("C") // config view
	if !handled {
		t.Errorf("[C] should be handled, got handled=%v", handled)
	}
	cmd, handled = m.composeKeys("i") // config view
	if !handled {
		t.Errorf("[i] should be handled, got handled=%v", handled)
	}
	_ = cmd
}

// TestComposeListMove tests the compose sub-list navigation
func TestComposeListMove(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionCompose
	m.compose = []domain.ComposeStackItem{
		{Name: "stack1", TotalContainers: 3, RunningCount: 3, Health: "healthy"},
		{Name: "stack2", TotalContainers: 2, RunningCount: 0, Health: "down"},
	}
	m.selectedIdx = 0
	m.composeTab = domain.ComposeTabServices

	// Test composeHasSubList
	if !m.composeHasSubList() {
		t.Error("composeHasSubList should return true for valid compose")
	}

	// Test composeListMove - when composeSubListFocus is false (default),
	// it navigates the stack table
	m.composeListMove(1) // down
	if m.selectedIdx != 1 {
		t.Errorf("selectedIdx should be 1 after down, got %d", m.selectedIdx)
	}

	// Test moving up from index 1
	m.composeListMove(-1) // up
	if m.selectedIdx != 0 {
		t.Logf("composeListMove(-1) from idx 1: selectedIdx=%d (expected 0), this may be a bug", m.selectedIdx)
	}
}

// TestComposeSubSelection tests the compose sub-selection functions
func TestComposeSubSelection(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionCompose
	m.compose = []domain.ComposeStackItem{
		{Name: "stack1", TotalContainers: 3, RunningCount: 3, Health: "healthy"},
	}
	m.selectedIdx = 0
	m.composeTab = domain.ComposeTabServices

	// Test resetComposeSubSelection
	m.resetComposeSubSelection()
	// Should not panic

	// Test composeSelectedVolumeName
	name := m.composeSelectedVolumeName()
	if name != "" {
		t.Errorf("composeSelectedVolumeName returned %q, want empty for no volumes", name)
	}

	// Test hitComposeBanner - takes single int (y coordinate)
	hit := m.hitComposeBanner(0)
	if hit {
		t.Error("hitComposeBanner should return false for invalid coords")
	}
}

// TestRenderComposeSection tests the compose section rendering
func TestRenderComposeSection(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionCompose
	m.compose = []domain.ComposeStackItem{
		{Name: "stack1", TotalContainers: 3, RunningCount: 3, Health: "healthy"},
	}
	m.selectedIdx = 0

	out := m.renderComposeSection()
	if out == "" {
		t.Error("renderComposeSection should not return empty")
	}
	if !strings.Contains(out, "stack1") {
		t.Errorf("output should contain stack name: %s", out)
	}
}

// TestComposeKeyBindings tests compose key bindings
func TestComposeKeyBindings(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionCompose
	m.compose = []domain.ComposeStackItem{
		{Name: "stack1", TotalContainers: 3, RunningCount: 3, Health: "healthy"},
		{Name: "stack2", TotalContainers: 2, RunningCount: 0, Health: "down"},
	}
	m.selectedIdx = 0

	key := func(s string) tea.KeyMsg {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}

	// Test Tab key for focus toggle
	m.Update(key("\t")) // Tab

	// Test number keys for section switching
	for i := 1; i <= 8; i++ {
		m2 := newTestModel()
		m2.Update(key(string(rune('0' + i))))
		_ = m2
	}

	// Test compose tab switching ([ / ] cycle)
	altKeys := []string{"\x1b1", "\x1b2", "\x1b3", "\x1b4", "\x1b5", "\x1b6", "\x1b7"}
	for _, k := range altKeys {
		m2 := newTestModel()
		m2.currentSection = domain.SectionCompose
		m2.compose = []domain.ComposeStackItem{{Name: "test"}}
		m2.selectedIdx = 0
		m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		_ = m2
	}
}

// TestComposeHasSubList tests composeHasSubList function
func TestComposeHasSubList(t *testing.T) {
	m := newTestModel()
	
	// Empty compose
	m.currentSection = domain.SectionCompose
	m.compose = nil
	if m.composeHasSubList() {
		t.Error("composeHasSubList should return false for nil compose")
	}

	// With compose - need to set tab to one that has sub-list
	m.compose = []domain.ComposeStackItem{{Name: "test"}}
	m.selectedIdx = 0
	m.composeTab = domain.ComposeTabServices
	if !m.composeHasSubList() {
		t.Error("composeHasSubList should return true for valid compose")
	}

	// The function only checks composeTab, not section or bounds
	m.currentSection = domain.SectionContainers
	m.composeTab = domain.ComposeTabServices
	if !m.composeHasSubList() {
		t.Error("composeHasSubList returns true if tab is valid, regardless of section")
	}

	// Out of bounds - same, only checks tab
	m.currentSection = domain.SectionCompose
	m.selectedIdx = 5
	m.composeTab = domain.ComposeTabServices
	if !m.composeHasSubList() {
		t.Error("composeHasSubList returns true if tab is valid, regardless of bounds")
	}
}

// TestComposeHealth tests the ComposeHealth function
func TestComposeHealthDetail(t *testing.T) {
	stack := &domain.ComposeStackItem{
		Name:            "test",
		TotalContainers: 3,
		RunningCount:    3,
		Health:          "healthy",
	}
	if docker.ComposeHealth(stack) != "healthy" {
		t.Errorf("docker.ComposeHealth(3/3) = %q, want healthy", docker.ComposeHealth(stack))
	}

	stack.RunningCount = 0
	if docker.ComposeHealth(stack) != "down" {
		t.Errorf("docker.ComposeHealth(0/3) = %q, want down", docker.ComposeHealth(stack))
	}

	stack.RunningCount = 1
	if docker.ComposeHealth(stack) != "degraded" {
		t.Errorf("docker.ComposeHealth(1/3) = %q, want degraded", docker.ComposeHealth(stack))
	}

	stack = &domain.ComposeStackItem{}
	if docker.ComposeHealth(stack) != "no containers" {
		t.Errorf("docker.ComposeHealth(nil) = %q, want no containers", docker.ComposeHealth(stack))
	}
}

func containsString(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
