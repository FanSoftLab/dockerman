// split_detail.go — opt-in master-detail split panes. When m.splitDetail is on
// and the current section shows an entity list, the workspace renders a narrow
// list pane on the left and a detail pane on the right. The default layout is
// untouched when splitDetail is off, so existing mouse math and tests stay
// valid.

package ui

import (
	"fmt"
	"strings"

	"dockerman/internal/domain"

	"github.com/charmbracelet/lipgloss"
)

// applyFilterIdx builds the display sub-slice from matched full-list indices
// and returns the highlight index (position of selectedIdx within the match
// set, or -1). Generic so every list section can share the same filter path.
func applyFilterIdx[T any](full []T, idxs []int, selectedIdx int) ([]T, int) {
	disp := make([]T, len(idxs))
	for i, ix := range idxs {
		disp[i] = full[ix]
	}
	return disp, indexOfInt(idxs, selectedIdx)
}

// renderSplitWorkspace renders the list + detail panes side by side, with the
// shared context menu below (so the footer geometry never changes).
func (m *Model) renderSplitWorkspace(layout Layout, wsWidth, mainHeight int) string {
	// Measure and wrap the context menu first so the panes can be sized to the
	// height that remains. Without this the tall detail pane pushes the action
	// hints out of the frame and the menu is truncated vertically; without
	// wrapping the long hint lines overflow the right edge and get clipped.
	// Measure and wrap the context menu first so the panes can be sized to the
	// height that remains. Without this the tall detail pane pushes the action
	// hints out of the frame and the menu is truncated vertically; without
	// wrapping the long hint lines overflow the right edge and get clipped.
	// Shares the memoized styled+wrapped view with the plain workspace.
	contextMenuView := m.workspaceContextMenuView(wsWidth)
	m.workspaceChromeRows = lipgloss.Height(contextMenuView) + 1

	// The outer Workspace frame is rendered with Height(mainHeight-2) and a
	// border, so the inner content area is mainHeight-4. The context menu lives
	// inside that area, so the panes get the rest.
	panesHeight := mainHeight - 4 - m.workspaceChromeRows
	if panesHeight < 5 {
		panesHeight = 5
	}

	// lipgloss Width sets the inner (content) width; the rendered pane is
	// Width+border wide. Passing ListPaneWidth-2 yields a rendered list pane
	// exactly ListPaneWidth wide so list+detail total wsWidth and the outer
	// frame does not wrap the content (wrapping would add lines and crowd the
	// context menu out of the frame).
	listContentW := layout.ListPaneWidth - 4
	if listContentW < 1 {
		listContentW = 1
	}
	detailContentW := layout.DetailPaneWidth - 4
	if detailContentW < 1 {
		detailContentW = 1
	}

	m.tableView.SetDimensions(listContentW, panesHeight)
	if st := m.sortStateFor(m.currentSection); st != nil {
		m.tableView.SetSort(st.Column, st.Asc)
	} else {
		m.tableView.SetSort(-1, true)
	}

	listContent := m.renderSplitListTable(listContentW)
	detailContent := m.renderSplitDetail(detailContentW)

	// Pin both panes to panesHeight so the joined block plus the context menu
	// fit exactly inside the workspace frame (panes + blank + menu = mainHeight-2).
	// Height pads a short pane to panesHeight; MaxHeight truncates a tall one
	// (lipgloss Height alone only pads and never clips, so the detail pane would
	// otherwise overflow and crowd the action hints out of the frame).
	listPane := m.styles.Workspace.Width(layout.ListPaneWidth - 2).Height(panesHeight).MaxHeight(panesHeight + 2).Render(listContent)
	detailPane := m.styles.Workspace.Width(layout.DetailPaneWidth - 2).Height(panesHeight).MaxHeight(panesHeight + 2).Render(detailContent)
	panes := lipgloss.JoinHorizontal(lipgloss.Top, listPane, detailPane)

	style := m.styles.Workspace
	if m.currentFocus == domain.FocusWorkspace || m.currentFocus == domain.FocusFilePaneLocal || m.currentFocus == domain.FocusFilePaneContainer {
		style = m.styles.WorkspaceFocused
	}

	fullWorkspace := lipgloss.JoinVertical(lipgloss.Left, panes, "", contextMenuView)
	return style.Width(wsWidth + 2).Height(mainHeight - 2).MaxHeight(mainHeight).Render(fullWorkspace)
}

// renderSplitListTable builds the (possibly filtered) list table for the
// current section at the given pane width.
func (m *Model) renderSplitListTable(w int) string {
	idxs := m.currentListFilterIndices()
	switch m.currentSection {
	case domain.SectionContainers:
		if m.currentTab != domain.TabDetails {
			return ""
		}
		disp, sel := m.containers, m.selectedIdx
		if idxs != nil {
			disp, sel = applyFilterIdx(m.containers, idxs, m.selectedIdx)
		}
		return m.tableView.RenderContainers(disp, sel)
	case domain.SectionImages:
		if m.imageTab != domain.ImageTabDetails {
			return ""
		}
		disp, sel := m.images, m.selectedIdx
		if idxs != nil {
			disp, sel = applyFilterIdx(m.images, idxs, m.selectedIdx)
		}
		return m.tableView.RenderImages(disp, sel)
	case domain.SectionVolumes:
		if m.volumeTab != domain.VolumeTabDetails {
			return ""
		}
		disp, sel := m.volumes, m.selectedIdx
		if idxs != nil {
			disp, sel = applyFilterIdx(m.volumes, idxs, m.selectedIdx)
		}
		return m.tableView.RenderVolumes(disp, sel)
	case domain.SectionNetworks:
		disp, sel := m.networks, m.selectedIdx
		if idxs != nil {
			disp, sel = applyFilterIdx(m.networks, idxs, m.selectedIdx)
		}
		return m.tableView.RenderNetworks(disp, sel)
	case domain.SectionCompose:
		disp, sel := m.compose, m.selectedIdx
		if idxs != nil {
			disp, sel = applyFilterIdx(m.compose, idxs, m.selectedIdx)
		}
		return m.tableView.RenderCompose(disp, sel)
	}
	return ""
}

// renderSplitDetail builds the right-hand detail pane for the current section.
func (m *Model) renderSplitDetail(dw int) string {
	switch m.currentSection {
	case domain.SectionContainers:
		if m.currentTab != domain.TabDetails {
			return ""
		}
		return m.containerDetailBlock(dw)
	case domain.SectionImages:
		if m.imageTab != domain.ImageTabDetails {
			return ""
		}
		return m.renderImageDetails(dw)
	case domain.SectionVolumes:
		if m.volumeTab != domain.VolumeTabDetails {
			return ""
		}
		return m.renderVolumeDetails(dw)
	case domain.SectionNetworks:
		return m.renderNetworkDetails(dw)
	case domain.SectionCompose:
		return m.renderComposeDetails(dw)
	}
	return ""
}

// renderNetworkDetails renders the detail block for the selected network.
func (m *Model) renderNetworkDetails(dw int) string {
	if len(m.networks) == 0 || m.selectedIdx >= len(m.networks) {
		return m.styles.MutedText.Render("Select a network to view its details.")
	}
	n := m.networks[m.selectedIdx]
	kv := func(k, v string) string {
		return fmt.Sprintf("  %s %s", m.styles.FieldKey.Render(k+":"), m.styles.FieldValue.Render(v))
	}
	var b strings.Builder
	b.WriteString(m.styles.TableHeader.Render(fmt.Sprintf("NETWORK (%s):", n.Name)))
	b.WriteString("\n")
	b.WriteString(kv("ID", truncateString(n.ID, dw-8)))
	b.WriteString("\n")
	b.WriteString(kv("Driver", n.Driver))
	b.WriteString("\n")
	b.WriteString(kv("Scope", n.Scope))
	b.WriteString("\n")
	b.WriteString(kv("Subnet", n.Subnet))
	b.WriteString("\n")
	b.WriteString(kv("Gateway", n.Gateway))
	return b.String()
}
