package ui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// actionBarAutoMinHeight is the terminal height below which the action bar
// starts compact, unless the user toggled it with '.'.
const actionBarAutoMinHeight = 32

// actionGroup is one labelled row of the workspace action bar, for example
// "Actions:" followed by its "[k] Label" items.
type actionGroup struct {
	label string
	items []string
}

var (
	// actionLabelRe matches a group label at the start of a segment.
	actionLabelRe = regexp.MustCompile(`^([A-Z][A-Za-z]*):\s*`)
	// actionSplitRe splits a line into items at " | " or at a run of 2+ spaces.
	actionSplitRe = regexp.MustCompile(`\s+\|\s+|\s{2,}`)
)

// parseActionBar turns the free-form action text into labelled groups. A
// segment that starts with "Label:" opens a new group; an indented line with
// no label continues the previous group.
func parseActionBar(text string) []actionGroup {
	var groups []actionGroup
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		for _, seg := range actionSplitRe.Split(trimmed, -1) {
			seg = strings.TrimSpace(strings.Trim(seg, "|"))
			if seg == "" {
				continue
			}
			if loc := actionLabelRe.FindStringSubmatchIndex(seg); loc != nil && !strings.HasPrefix(seg, "[") {
				groups = append(groups, actionGroup{label: seg[loc[2]:loc[3]] + ":"})
				seg = strings.TrimSpace(seg[loc[1]:])
				if seg == "" {
					continue
				}
			}
			if len(groups) == 0 {
				groups = append(groups, actionGroup{})
			}
			g := &groups[len(groups)-1]
			g.items = append(g.items, seg)
		}
	}
	return groups
}

// flowActionBar styles the action text and wraps it to width. Lines break
// only between items, never inside one, and wrapped items line up under the
// first item of their group.
func flowActionBar(styles Styles, text string, width int) string {
	groups := parseActionBar(text)
	if len(groups) == 0 {
		return ""
	}
	labelW := 0
	for _, g := range groups {
		if w := lipgloss.Width(g.label); w > labelW {
			labelW = w
		}
	}
	if labelW > 0 {
		labelW++ // one space after the longest label
	}
	if width < labelW+10 {
		width = labelW + 10
	}
	const gap = "  "
	indent := strings.Repeat(" ", labelW)

	var out []string
	for _, g := range groups {
		head := styles.ActionsLabel.Render(g.label) + strings.Repeat(" ", labelW-lipgloss.Width(g.label))
		line, lineW := head, labelW
		first := true
		for _, it := range g.items {
			styled := styleKeyHints(styles, it)
			w := lipgloss.Width(styled)
			if !first && lineW+len(gap)+w > width {
				out = append(out, line)
				line, lineW, first = indent, labelW, true
			}
			if !first {
				line += gap
				lineW += len(gap)
			}
			line += styled
			lineW += w
			first = false
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
