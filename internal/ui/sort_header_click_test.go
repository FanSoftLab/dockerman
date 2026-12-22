package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"dockerman/internal/domain"
)

// sortClickModel copies the shared fixture, because sorting reorders it.
func sortClickModel(sec domain.Section) *Model {
	m := tabNavModel(sec)
	m.termWidth, m.termHeight = 200, 40
	m.containers = append([]domain.ContainerItem(nil), benchContainers...)
	return m
}

// clickText paints a frame, then clicks the first cell of text in it.
func clickText(t *testing.T, m *Model, text string) {
	t.Helper()
	for y, line := range strings.Split(m.View(), "\n") {
		line = stripANSI(line)
		if i := strings.Index(line, text); i >= 0 {
			m.Update(tea.MouseMsg{X: lipgloss.Width(line[:i]), Y: y,
				Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			return
		}
	}
	t.Fatalf("%q is not on screen", text)
}

func TestHeaderClickSorts(t *testing.T) {
	cases := []struct {
		sec   domain.Section
		label string
		col   int
	}{
		{domain.SectionContainers, "STATE", 3},
		{domain.SectionContainers, "CONTAINER ID", 0},
		{domain.SectionImages, "CREATED AT", 3},
		{domain.SectionNetworks, "DRIVER", 2},
		{domain.SectionVolumes, "USED BY", 3},
		{domain.SectionCompose, "RUNNING/TOTAL", 1},
	}
	for _, split := range []bool{false, true} {
		for _, tc := range cases {
			m := sortClickModel(tc.sec)
			m.splitDetail = split
			m.networks = []domain.NetworkItem{{ID: "n1", Name: "app"}}
			// Start on another column: the active one carries a sort glyph.
			st := m.sortStateFor(tc.sec)
			*st = domain.SortState{Column: 0, Asc: false}
			if tc.col == 0 {
				st.Column = 1
			}

			clickText(t, m, tc.label)
			if *st != (domain.SortState{Column: tc.col, Asc: true}) {
				t.Errorf("%v split=%v: first click on %s gave %+v", tc.sec, split, tc.label, *st)
			}
			clickText(t, m, tc.label[:3])
			if *st != (domain.SortState{Column: tc.col, Asc: false}) {
				t.Errorf("%v split=%v: second click on %s gave %+v", tc.sec, split, tc.label, *st)
			}
		}
	}
}

func TestHeaderClickKeepsSelectedItem(t *testing.T) {
	m := sortClickModel(domain.SectionContainers)
	m.containers = []domain.ContainerItem{
		{ID: "1", Name: "a", Image: "z"}, {ID: "2", Name: "b", Image: "y"}, {ID: "3", Name: "c", Image: "x"},
	}
	m.sortPrefs.Containers = domain.SortState{Column: 1, Asc: true}
	m.selectedIdx = 0
	m.markDirty()
	clickText(t, m, "IMAGE")
	if got := m.containers[m.selectedIdx].ID; got != "1" || m.selectedIdx != 2 {
		t.Errorf("selection moved to container %s at row %d", got, m.selectedIdx)
	}
}

// The SERVICES column has no sort key, and rows below the header must still
// select instead of sort.
func TestHeaderClickIgnoresOtherTargets(t *testing.T) {
	m := sortClickModel(domain.SectionCompose)
	before := m.sortPrefs.Compose
	clickText(t, m, "SERVICES")
	if m.sortPrefs.Compose != before {
		t.Errorf("SERVICES click changed the sort to %+v", m.sortPrefs.Compose)
	}

	m = sortClickModel(domain.SectionContainers)
	beforeC := m.sortPrefs.Containers
	clickText(t, m, "service-name-02")
	if m.sortPrefs.Containers != beforeC || m.selectedIdx != 2 {
		t.Errorf("row click: sort %+v, selected %d", m.sortPrefs.Containers, m.selectedIdx)
	}
}
