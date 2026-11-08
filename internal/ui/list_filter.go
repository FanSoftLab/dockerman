// list_filter.go — in-section fuzzy quick-find ('/') for the entity lists.
//
// The filter is intentionally a thin view-layer concern: it never mutates the
// underlying slices. m.selectedIdx always indexes the FULL list, so detail
// panes (which read m.images[m.selectedIdx] etc.) keep working unchanged; the
// rendered table simply receives a filtered sub-slice and the highlight is the
// position of m.selectedIdx within that sub-slice. This keeps selection stable
// across background refreshes — the same container/image ID stays selected
// because the filtered set is derived deterministically from the query.

package ui

import (
	"fmt"

	"dockerman/internal/domain"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// listFilterState returns pointers to the per-section filter query/active
// fields for the section that currently shows a list, or nil when the current
// section/tab is not filterable.
func (m *Model) listFilterState() (*string, *bool) {
	switch m.currentSection {
	case domain.SectionContainers:
		return &m.ContainerState.listFilterQuery, &m.ContainerState.listFilterActive
	case domain.SectionImages:
		return &m.ImageState.listFilterQuery, &m.ImageState.listFilterActive
	case domain.SectionVolumes:
		return &m.VolumeState.listFilterQuery, &m.VolumeState.listFilterActive
	case domain.SectionNetworks:
		return &m.NetworkState.listFilterQuery, &m.NetworkState.listFilterActive
	case domain.SectionCompose:
		return &m.ComposeState.listFilterQuery, &m.ComposeState.listFilterActive
	}
	return nil, nil
}

// listFilterable reports whether the current section/tab shows a list the
// quick-find can operate on.
func (m *Model) listFilterable() bool {
	switch m.currentSection {
	case domain.SectionContainers:
		return m.currentTab == domain.TabDetails
	case domain.SectionImages:
		return m.imageTab == domain.ImageTabDetails
	case domain.SectionVolumes:
		return m.volumeTab == domain.VolumeTabDetails
	case domain.SectionNetworks, domain.SectionCompose:
		return true
	}
	return false
}

func (m *Model) listFilterActiveNow() bool {
	_, active := m.listFilterState()
	return active != nil && *active
}

func (m *Model) listFilterLabel() string {
	q, active := m.listFilterState()
	if active == nil || !*active {
		return ""
	}
	return *q
}

// toggleListFilter flips the filter capture on/off for the current list section.
func (m *Model) toggleListFilter() {
	q, a := m.listFilterState()
	if q == nil {
		return
	}
	*a = !*a
	*q = ""
	if *a {
		m.ensureFilterSelectionVisible()
	}
}

func (m *Model) clearListFilter() {
	q, a := m.listFilterState()
	if q == nil {
		return
	}
	*a = false
	*q = ""
}

func (m *Model) appendListFilterQuery(s string) {
	q, a := m.listFilterState()
	if q == nil || !*a {
		return
	}
	*q += s
	m.ensureFilterSelectionVisible()
}

func (m *Model) backspaceListFilterQuery() {
	q, a := m.listFilterState()
	if q == nil || !*a {
		return
	}
	if len(*q) > 0 {
		*q = (*q)[:len(*q)-1]
	}
	m.ensureFilterSelectionVisible()
}

func (m *Model) clearListFilterQuery() {
	q, a := m.listFilterState()
	if q == nil || !*a {
		return
	}
	*q = ""
	m.ensureFilterSelectionVisible()
}

// filterPromptRow renders the tab bar with a right-aligned inline quick-find
// prompt: "/query▌  (12/87)". While the capture is open the query and its live
// match count sit directly above the list — previously the query was visible
// only as a footer chip with no indication of how many rows matched.
// full is the unfiltered list length; pass 0 when the section has no list.
func (m *Model) filterPromptRow(bar string, wsWidth, full int) string {
	q, active := m.listFilterState()
	if active == nil || !*active {
		return bar
	}
	matches := full
	if idxs := m.currentListFilterIndices(); idxs != nil {
		matches = len(idxs)
	}
	prompt := m.styles.KeyChip.Render(fmt.Sprintf("/%s▌  %d/%d", *q, matches, full))
	return lipgloss.JoinHorizontal(lipgloss.Center, bar, "  ", prompt)
}

// currentListFilterIndices returns the matched full-list indices for the
// current list section (nil when the filter is inactive).
func (m *Model) currentListFilterIndices() []int {
	if !m.listFilterActiveNow() {
		return nil
	}
	switch m.currentSection {
	case domain.SectionContainers:
		return fuzzyFilter(m.ContainerState.listFilterQuery, containerNames(m.containers))
	case domain.SectionImages:
		return fuzzyFilter(m.ImageState.listFilterQuery, imageNames(m.images))
	case domain.SectionVolumes:
		return fuzzyFilter(m.VolumeState.listFilterQuery, volumeNames(m.volumes))
	case domain.SectionNetworks:
		return fuzzyFilter(m.NetworkState.listFilterQuery, networkNames(m.networks))
	case domain.SectionCompose:
		return fuzzyFilter(m.ComposeState.listFilterQuery, composeNames(m.compose))
	}
	return nil
}

// ensureFilterSelectionVisible snaps m.selectedIdx onto the first filtered
// item when the current selection is no longer in the filtered set.
func (m *Model) ensureFilterSelectionVisible() {
	idxs := m.currentListFilterIndices()
	if len(idxs) == 0 {
		return
	}
	if indexOfInt(idxs, m.selectedIdx) < 0 {
		m.selectedIdx = idxs[0]
		m.afterListSelectionChange()
	}
}

// afterListSelectionChange keeps the stable ID / detail state in sync after the
// cursor moves within a filtered list.
func (m *Model) afterListSelectionChange() {
	switch m.currentSection {
	case domain.SectionContainers:
		m.refreshSelectedContainerID()
	case domain.SectionImages, domain.SectionVolumes, domain.SectionNetworks, domain.SectionCompose:
		m.syncSectionSelection()
	}
}

// moveListSelection moves the cursor by delta, honouring the active filter. It
// returns the command that reloads the selected entity's tab content, mirroring
// the inline up/down handlers it replaces.
func (m *Model) moveListSelection(delta int) tea.Cmd {
	if delta == 0 {
		return nil
	}

	if !m.listFilterActiveNow() {
		maxLen := m.getCurrentSectionListLength()
		if maxLen == 0 {
			return nil
		}
		prev := m.selectedIdx
		m.selectedIdx += delta
		if m.selectedIdx < 0 {
			m.selectedIdx = 0
		}
		if m.selectedIdx >= maxLen {
			m.selectedIdx = maxLen - 1
		}
		if m.selectedIdx == prev {
			return nil
		}
		m.afterListSelectionChange()
		m.markDirty()
		return m.loadSectionEntityCmd()
	}

	idxs := m.currentListFilterIndices()
	if len(idxs) == 0 {
		return nil
	}
	pos := indexOfInt(idxs, m.selectedIdx)
	if pos < 0 {
		pos = 0
		m.selectedIdx = idxs[0]
	}
	np := pos + delta
	if np < 0 {
		np = 0
	}
	if np >= len(idxs) {
		np = len(idxs) - 1
	}
	if idxs[np] == m.selectedIdx {
		return nil
	}
	m.selectedIdx = idxs[np]
	m.afterListSelectionChange()
	m.markDirty()
	return m.loadSectionEntityCmd()
}

func containerNames(cs []domain.ContainerItem) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		if c.Name != "" {
			out[i] = c.Name
		} else {
			out[i] = c.ID
		}
	}
	return out
}

func imageNames(is []domain.ImageItem) []string {
	out := make([]string, len(is))
	for i, im := range is {
		if im.Tag != "" {
			out[i] = im.Tag
		} else {
			out[i] = im.ID
		}
	}
	return out
}

func volumeNames(vs []domain.VolumeItem) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.Name
	}
	return out
}

func networkNames(ns []domain.NetworkItem) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Name
	}
	return out
}

func composeNames(cs []domain.ComposeStackItem) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Name
	}
	return out
}
