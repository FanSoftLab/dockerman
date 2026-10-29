package ui

import (
	"strings"
	"testing"

	"dockerman/internal/domain"
)

// TestListEmptyMessageStates guards the T6 empty-table disambiguation: a
// first-load, a failed fetch, a filter with no hits and a genuinely empty
// daemon each explain themselves instead of one static "No X found."
func TestListEmptyMessageStates(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDetails

	// Before the first fetch: loading.
	note := plainVisible(m.listEmptyMessage(domain.SectionContainers, "containers"))
	if !strings.Contains(note, "Loading") {
		t.Errorf("unloaded section must show Loading, got %q", note)
	}

	// Failed fetch: error + retry hint.
	m.markListError(domain.SectionContainers, "Cannot connect to the Docker daemon")
	note = plainVisible(m.listEmptyMessage(domain.SectionContainers, "containers"))
	if !strings.Contains(note, "Failed to load") || !strings.Contains(note, "ctrl+r") {
		t.Errorf("failed section must show an error with retry hint, got %q", note)
	}

	// A later success clears the error.
	m.markListLoaded(domain.SectionContainers)
	if msg := m.listErr[domain.SectionContainers]; msg != "" {
		t.Errorf("success must clear the load error, got %q", msg)
	}

	// Filter with no matches names the query and the clear key.
	m.toggleListFilter() // opens capture and clears the query
	m.appendListFilterQuery("zzz-none")
	note = plainVisible(m.listEmptyMessage(domain.SectionContainers, "containers"))
	if !strings.Contains(note, "zzz-none") || !strings.Contains(note, "[esc]") {
		t.Errorf("filter miss must name the query and the esc clear key, got %q", note)
	}

	// Genuinely empty after a load: refresh hint.
	m.clearListFilter()
	note = plainVisible(m.listEmptyMessage(domain.SectionContainers, "containers"))
	if !strings.Contains(note, "No containers found") {
		t.Errorf("loaded-and-empty must keep the classic message, got %q", note)
	}
}

// TestEmptyWorkspaceShowsLoadingOrError drives the real render path: before
// the first fetch the Networks workspace says "Loading", and after a failed
// fetch it offers the retry hint.
func TestEmptyWorkspaceShowsLoadingOrError(t *testing.T) {
	m := newTestModel()
	m.termWidth, m.termHeight = 120, 40
	m.currentSection = domain.SectionNetworks
	m.currentFocus = domain.FocusWorkspace

	out := plainVisible(m.workspaceBody())
	if !strings.Contains(out, "Loading networks") {
		t.Errorf("fresh workspace should show the loading state, got %q", out)
	}

	m.markListError(domain.SectionNetworks, "connection refused")
	out = plainVisible(m.workspaceBody())
	if !strings.Contains(out, "Failed to load networks") || !strings.Contains(out, "retry") {
		t.Errorf("failed workspace should show an error with retry hint, got %q", out)
	}
}
