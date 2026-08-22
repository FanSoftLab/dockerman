package ui

import "dockerman/internal/domain"

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbletea"
)

// ActionEntry is one row of the System section's intent-based Actions hub.
// Each entry maps to an existing flow or command (never reinvents one) and is
// rendered with its risk badge, an optional estimated freed-space figure, and
// what-frees / what-keeps one-liners. Destructive entries open the existing
// confirm modal (domain.ConfirmModalData) so the user always sees the risk before
// anything runs.
type ActionEntry struct {
	Key   string // quick-access alias (kept for readability; main shortcuts c/p/b/B are preserved separately)
	Label string // intent label, e.g. "Clean up disk" (plain ASCII, no emoji)
	Desc  string // short human description

	Risk domain.RiskLevel

	// Estimate returns a non-empty "estimated freed space" string (already
	// formatted, e.g. "1.2 GB") or "" when no estimate is known.
	Estimate func(m *Model) string

	WhatFrees string
	WhatKeeps string

	// Exactly one of Run / Navigate / Action drives what happens when the entry
	// is launched:
	//   - Run, if set, performs the action directly (e.g. a probe or a section
	//     switch that needs pre-work) and returns any command to batch.
	//   - Navigate, if non-nil, switches to that section (no confirm needed —
	//     it is not destructive).
	//   - Action, if non-zero, opens the confirm modal (which then runs the
	//     mapped domain.ActionType) so risk + frees/keeps are shown first.
	Run      func(m *Model) tea.Cmd
	Navigate *domain.Section
	Action   domain.ActionType
}

// systemActionHub returns the seed list for the System actions hub. The order
// matches the intent-based roadmap: cleanup, diagnose, analyze, connectivity,
// update, backup, runtime management.
func systemActionHub() []ActionEntry {
	// Local copies so we can take their address for the *domain.Section navigate field.
	diag := domain.SectionDiagnostics
	sys := domain.SectionSystem
	vol := domain.SectionVolumes
	return []ActionEntry{
		{
			Key:      "d",
			Label:    "Diagnose Docker",
			Desc:     "Open the Diagnostics dashboard (resources, alerts, report)",
			Risk:     domain.RiskSafe,
			Navigate: &diag,
		},
		{
			Key:      "r",
			Label:    "Analyze resources",
			Desc:     "Resource history & alerts shown in this view (above)",
			Risk:     domain.RiskSafe,
			Navigate: &sys,
		},
		{
			Key:   "t",
			Label: "Test connectivity",
			Desc:  "Probe container-to-container reachability on the first network",
			Risk:  domain.RiskSafe,
			Run: func(m *Model) tea.Cmd {
				if len(m.networks) == 0 {
					m.statusNotification = "No networks available to test"
					return nil
				}
				net := m.networks[0]
				return tea.Batch(
					m.startOp("Testing connectivity on "+net.Name),
					m.dockerService.NetworkConnectivityCmd(net.Name, ""),
				)
			},
		},
		{
			Key:      "v",
			Label:    "Backup data",
			Desc:     "Go to Volumes to browse and back up a volume",
			Risk:     domain.RiskSafe,
			Navigate: &vol,
		},
		{
			Key:       "c",
			Label:     "Clean up disk",
			Desc:      "Full configurable cleanup (containers, networks, images, volumes)",
			Risk:      domain.RiskModerate,
			Estimate:  func(m *Model) string { return formatBytes(m.diskUsage.ReclaimableSpace) },
			WhatFrees: "Containers, images and build cache you no longer need.",
			WhatKeeps: "Running containers and your volumes (data).",
			Action:    domain.ActionOpenCleanupForm,
		},
		{
			Key:       "u",
			Label:     "Update images",
			Desc:      "Re-pull the latest tags for every local image",
			Risk:      domain.RiskModerate,
			WhatFrees: "Nothing is deleted; newer image layers are downloaded.",
			WhatKeeps: "All running containers keep the images they started from.",
			Action:    domain.ActionUpdateAllImages,
		},
		{
			Key:   "m",
			Label: "Manage runtime",
			Desc:  "Restart all, remove stopped, prune unused networks & orphan volumes",
			Risk:  domain.RiskModerate,
			Estimate: func(m *Model) string {
				return formatBytes(m.diskUsage.ContainersReclaimable + m.diskUsage.VolumesReclaimable)
			},
			WhatFrees: "Stopped containers, unused networks and orphan volumes.",
			WhatKeeps: "Running containers and volumes still in use.",
			Action:    domain.ActionManageRuntime,
		},
	}
}

// actionsHubLines renders the System section's intent-based Actions list as
// individual lines, together with a map of hub index -> line offset. The System
// workspace is scrollable and clickable, so it needs to know exactly which line
// each action landed on; renderActionsHub keeps the plain-string form for
// callers that only display it.
func (m *Model) actionsHubLines(width int) ([]string, map[int]int) {
	if width <= 0 {
		width = 80
	}
	var lines []string
	rowOf := make(map[int]int, len(m.systemActions))

	// Styled blocks can render as more than one terminal line (the table header
	// draws a rule underneath), so every block is flattened before it is
	// appended: the scroll offset and the click rows count terminal lines.
	lines = appendRenderedLines(lines,
		m.styles.TableHeader.Render("ACTIONS HUB - CHOOSE AN INTENT"),
		m.styles.MutedText.Render("  [j/k] select  [Enter] or click: launch  |  [c] cleanup  [p] prune  [b] cache"),
		"")

	for i, a := range m.systemActions {
		cursor := "  "
		if i == m.selectedIdx {
			cursor = "> "
		}
		est := ""
		if a.Estimate != nil {
			if e := a.Estimate(m); e != "" {
				est = "  frees ~" + e
			}
		}
		// One style per row (no nested colours) and a description bounded by the
		// remaining width, so a hub row never wraps and shifts the click rows.
		const labelW, riskW = 22, 12
		descBudget := width - 2 - labelW - 1 - riskW - 1 - len(est) - 2
		if descBudget < 12 {
			descBudget = 12
		}
		line := fmt.Sprintf("%-*s %-*s %s%s",
			labelW, truncateString(a.Label, labelW),
			riskW, a.Risk.Badge(),
			truncateString(a.Desc, descBudget), est)
		rowOf[i] = len(lines)
		if i == m.selectedIdx {
			lines = appendRenderedLines(lines, m.styles.SidebarActive.Render(cursor+line))
		} else {
			lines = appendRenderedLines(lines, m.styles.SidebarItem.Render(cursor+line))
		}

		if i == m.selectedIdx {
			detailBudget := width - 16
			if detailBudget < 20 {
				detailBudget = 20
			}
			if a.WhatFrees != "" {
				lines = appendRenderedLines(lines,
					m.styles.MutedText.Render("      Frees: "+truncateString(a.WhatFrees, detailBudget)))
			}
			if a.WhatKeeps != "" {
				lines = appendRenderedLines(lines,
					m.styles.MutedText.Render("      Keeps: "+truncateString(a.WhatKeeps, detailBudget)))
			}
		}
	}
	return lines, rowOf
}

// renderActionsHub renders the Actions hub as a single block of text.
func (m *Model) renderActionsHub(width int) string {
	lines, _ := m.actionsHubLines(width)
	return strings.Join(lines, "\n")
}

// launchSystemAction performs the action for the given hub index. Destructive
// entries route through the confirm modal (showing risk + frees/keeps);
// navigation/non-destructive entries run or switch immediately.
func (m *Model) launchSystemAction(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.systemActions) {
		return nil
	}
	a := m.systemActions[idx]
	if a.Run != nil {
		return a.Run(m)
	}
	if a.Navigate != nil {
		m.currentSection = *a.Navigate
		m.selectedIdx = 0
		m.currentFocus = domain.FocusWorkspace
		if m.currentSection != domain.SectionEvents {
			m.stopEventStream()
		}
		return m.refreshCurrentSectionCmd()
	}
	if a.Action != 0 {
		m.confirmData = domain.ConfirmModalData{
			Title:       a.Label,
			Message:     a.Desc,
			Action:      a.Action,
			TargetID:    "system",
			TargetName:  a.Label,
			IsDangerous: a.Risk == domain.RiskAggressive,
			Risk:        a.Risk,
			ShowRisk:    true,
			WhatFrees:   a.WhatFrees,
			WhatKeeps:   a.WhatKeeps,
		}
		m.activeModal = domain.ModalConfirm
	}
	return nil
}
