// modal_view_ext.go — renderers for the Phase 1 modals.

package ui

import "dockerman/internal/domain"

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
)

// okMark renders a plain-ASCII pass/fail marker for probe results.
func (m *ModalView) okMark(ok bool) string {
	if ok {
		return m.styles.StatusRunning.Render("OK")
	}
	return m.styles.StatusStopped.Render("!!")
}

// listBody renders a bounded, selection-aware list with a title and hint. It is
// the shared shape for every read-only/multi-select Phase 1 list modal.
func (m *ModalView) listBody(title string, rows []string, selected int, hint string, termHeight int) string {
	if len(rows) == 0 {
		rows = []string{m.styles.MutedText.Render("(nothing to show)")}
	}
	maxRows := termHeight - 10
	if maxRows < 5 {
		maxRows = 5
	}
	// Clamp the window before slicing: a stale selection index must never panic.
	if selected < 0 {
		selected = 0
	}
	if selected > len(rows)-1 {
		selected = len(rows) - 1
	}
	start := 0
	if selected >= maxRows {
		start = selected - maxRows + 1
	}
	if start > len(rows) {
		start = 0
	}
	end := start + maxRows
	if end > len(rows) {
		end = len(rows)
	}
	visible := rows[start:end]
	suffix := ""
	if len(rows) > maxRows {
		suffix = m.styles.MutedText.Render(fmt.Sprintf("\n(%d-%d of %d)", start+1, end, len(rows)))
	}
	return fmt.Sprintf("%s\n\n%s%s\n\n%s",
		m.styles.TableHeader.Render(title),
		strings.Join(visible, "\n"),
		suffix,
		m.renderKeyHints(hint),
	)
}

// rowStyle marks the cursor row.
func (m *ModalView) rowStyle(line string, isSel bool) string {
	if isSel {
		return m.styles.TableRowSelected.Render("> " + line)
	}
	return m.styles.TableRow.Render("  " + line)
}

// ---------------------------------------------------------------------------
// 1.2 container lifecycle forms
// ---------------------------------------------------------------------------

func (m *ModalView) RenderRenameContainer(form domain.RenameContainerForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"New Name:*"}
	values := []string{form.NewName}
	hint := fmt.Sprintf("[ Enter ] Rename  |  [ Esc ] Cancel   (Current: %s)", truncateString(form.OldName, 24))
	return m.centerBox(m.textFormContent("Rename Container", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderCommitContainer(form domain.CommitContainerForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Repository:*", "Tag:"}
	values := []string{form.Repository, form.Tag}
	hint := fmt.Sprintf("[ Tab ] Switch Field  |  [ Enter ] Commit  |  [ Esc ] Cancel   (Container: %s)", truncateString(form.ContainerName, 20))
	return m.centerBox(m.textFormContent("Commit Container → Image", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

// ---------------------------------------------------------------------------
// 1.5 image lifecycle forms + search results
// ---------------------------------------------------------------------------

func (m *ModalView) RenderImageTag(form domain.ImageTagForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"New Tag (repo:tag):*"}
	values := []string{form.Target}
	hint := fmt.Sprintf("[ Enter ] Tag  |  [ Esc ] Cancel   (Source: %s)", truncateString(form.SourceTag, 28))
	return m.centerBox(m.textFormContent("Tag Image", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderImagePush(form domain.ImagePushForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Reference (registry/repo:tag):*"}
	values := []string{form.Reference}
	hint := "[ Enter ] Push  |  [ Esc ] Cancel   (requires `docker login`)"
	return m.centerBox(m.textFormContent("Push Image", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderImageSearch(form domain.ImageSearchForm, inputs []textinput.Model, results []domain.ImageSearchResult, selected, termWidth, termHeight int) string {
	labels := []string{"Search Term:*"}
	values := []string{form.Term}
	head := m.textFormContent("Search Docker Hub", labels, values, inputs, "", termWidth)

	var rows []string
	for i, r := range results {
		badge := "  "
		if r.Official {
			badge = m.styles.StatusRunning.Render("* ")
		}
		line := fmt.Sprintf("%s%-34s %6d stars  %s", badge, truncateString(r.Name, 32), r.Stars, truncateString(r.Description, 44))
		rows = append(rows, m.rowStyle(line, i == selected))
	}
	body := head
	if len(results) > 0 {
		body += "\n\n" + m.listBody(fmt.Sprintf("RESULTS (%d)", len(results)), rows, selected, "", termHeight)
	}
	hint := "[ Enter ] Search / Pull selected  |  [ ↑/↓ ] Navigate  |  [ Esc ] Close"
	return m.centerBox(body+"\n\n"+m.renderKeyHints(hint), termWidth, termHeight)
}

// ---------------------------------------------------------------------------
// 1.4 connectivity results
// ---------------------------------------------------------------------------

func (m *ModalView) RenderConnectivity(network, source string, results []domain.NetworkConnectivityResult, termWidth, termHeight int) string {
	var dnsRows, probeRows []string
	for _, r := range results {
		line := fmt.Sprintf("%-2s %-38s %-9s %s",
			m.okMark(r.OK),
			truncateString(r.Target, 36),
			r.Kind,
			m.styles.MutedText.Render(truncateString(r.Err, 40)))
		if r.Kind == "dns" {
			dnsRows = append(dnsRows, "  "+line)
		} else {
			probeRows = append(probeRows, "  "+line)
		}
	}

	src := source
	if src == "" {
		src = m.styles.StatusWarning.Render("none available")
	}
	header := fmt.Sprintf("%s %s   %s %s",
		m.styles.FieldKey.Render("Network:"), m.styles.FieldValue.Render(network),
		m.styles.FieldKey.Render("Probed from:"), m.styles.FieldValue.Render(src))

	var b strings.Builder
	b.WriteString(m.styles.TableHeader.Render("NETWORK CONNECTIVITY TEST"))
	b.WriteString("\n\n" + header + "\n")
	if len(probeRows) > 0 {
		b.WriteString("\n" + m.styles.TableHeader.Render("REACHABILITY") + "\n")
		b.WriteString(strings.Join(probeRows, "\n") + "\n")
	}
	if len(dnsRows) > 0 {
		b.WriteString("\n" + m.styles.TableHeader.Render("DNS RESOLUTION") + "\n")
		b.WriteString(strings.Join(dnsRows, "\n") + "\n")
	}
	if len(results) == 0 {
		b.WriteString("\n" + m.styles.MutedText.Render("No probes could be run (no shell-capable container on this network).") + "\n")
	}
	b.WriteString("\n" + m.renderKeyHints("[ Q / Esc ] Close"))
	return m.centerBox(b.String(), termWidth, termHeight)
}

// ---------------------------------------------------------------------------
// 1.3 orphan volumes (multi-select) + read-only volume browser
// ---------------------------------------------------------------------------

func (m *ModalView) RenderOrphanVolumes(vols []domain.VolumeItem, selected int, marked map[int]bool, termWidth, termHeight int) string {
	var rows []string
	var total int64
	for i, v := range vols {
		mark := "[ ]"
		if marked[i] {
			mark = "[x]"
		}
		age := "unknown"
		if !v.LastUsed.IsZero() {
			age = humanizeAge(v.LastUsed)
		}
		if v.UsageBytes > 0 {
			total += v.UsageBytes
		}
		line := fmt.Sprintf("%s %-34s %-10s  age %s", mark, truncateString(v.Name, 32), formatVolumeSize(v.UsageBytes), age)
		rows = append(rows, m.rowStyle(line, i == selected))
	}
	title := fmt.Sprintf("ORPHAN VOLUMES (%d) — not mounted by any container", len(vols))
	if total > 0 {
		title += "  •  " + formatBytes(total) + " reclaimable"
	}
	hint := "[ ↑/↓ ] Navigate  |  [ Space ] Toggle  |  [ a ] All  |  [ r ] Remove selected  |  [ b ] Browse files\n" +
		"[ B ] Backup  |  [ Z ] Restore  |  [ X ] Export  |  [ Esc ] Close"
	return m.centerBox(m.listBody(title, rows, selected, hint, termHeight), termWidth, termHeight)
}

// VolumeBrowseView is everything the volume browser modal renders: the listing
// plus the access mode (host mountpoint or read-only helper container) and the
// note explaining it.
type VolumeBrowseView struct {
	Name     string
	Path     string
	Mode     string
	Note     string
	Hint     string
	Files    []domain.FileItem
	Selected int
}

// RenderVolumeBrowse draws the read-only volume browser.
func (m *ModalView) RenderVolumeBrowse(v VolumeBrowseView, termWidth, termHeight int) string {
	var rows []string
	for i, f := range v.Files {
		kind := "file"
		name := f.Name
		if f.IsDir {
			kind = "dir "
			name += "/"
		}
		size := formatBytes(f.Size)
		if f.IsDir {
			size = "-"
		}
		when := "-"
		if !f.ModTime.IsZero() {
			when = f.ModTime.Format("2006-01-02 15:04")
		}
		line := fmt.Sprintf("%s %-40s %10s  %-16s %s",
			kind, truncateString(name, 38), size, when, f.Mode)
		rows = append(rows, m.rowStyle(line, i == v.Selected))
	}

	mode := v.Mode
	if mode == "" {
		mode = "read-only"
	}
	title := fmt.Sprintf("BROWSE VOLUME %s (%s)\n%s %s", v.Name, mode,
		m.styles.FieldKey.Render("Path:"), m.styles.FieldValue.Render(v.Path))
	if v.Note != "" {
		title += "\n" + m.styles.MutedText.Render(v.Note)
	}
	hint := v.Hint
	if hint == "" {
		hint = "[ up/down ] Navigate  |  [ Enter ] Open  |  [ Esc ] Close   (read-only)"
	}
	return m.centerBox(m.listBody(title, rows, v.Selected, hint, termHeight), termWidth, termHeight)
}

// ---------------------------------------------------------------------------
// 1.6 compose service detail
// ---------------------------------------------------------------------------

func (m *ModalView) RenderComposeService(stack domain.ComposeStackItem, selected, termWidth, termHeight int) string {
	var rows []string
	for i, svc := range stack.Services {
		state := m.styles.StatusStopped.Render(pad(svc.State, 10))
		if svc.State == "running" {
			state = m.styles.StatusRunning.Render(pad(svc.State, 10))
		} else if svc.State == "restarting" || svc.State == "paused" {
			state = m.styles.StatusWarning.Render(pad(svc.State, 10))
		}
		line := fmt.Sprintf("%-20s %s %-28s %s",
			truncateString(svc.Name, 19), state, truncateString(svc.Image, 27), truncateString(svc.Ports, 18))
		rows = append(rows, m.rowStyle(line, i == selected))
	}

	var detail strings.Builder
	if selected >= 0 && selected < len(stack.Services) {
		svc := stack.Services[selected]
		detail.WriteString("\n" + m.styles.TableHeader.Render("SERVICE DETAIL: "+svc.Name) + "\n")
		detail.WriteString(m.formatField("  Image:", orNone(svc.Image)) + "\n")
		detail.WriteString(m.formatField("  State:", orNone(svc.State)) + "\n")
		detail.WriteString(m.formatField("  Health:", orNone(svc.Health)) + "\n")
		detail.WriteString(m.formatField("  Depends On:", orNone(strings.Join(svc.DependsOn, ", "))) + "\n")
		detail.WriteString(m.formatField("  Networks:", orNone(strings.Join(svc.Networks, ", "))) + "\n")
		detail.WriteString(m.formatField("  Volumes:", orNone(strings.Join(svc.Volumes, ", "))) + "\n")
		detail.WriteString(m.formatField("  Env keys:", orNone(strings.Join(svc.Env, ", "))) + "\n")
	}

	title := fmt.Sprintf("COMPOSE STACK %s  •  %s  •  %d/%d running",
		stack.Name, orNone(stack.Health), stack.RunningCount, stack.TotalContainers)
	if stack.ConfigPath != "" {
		title += "\n" + m.styles.MutedText.Render(stack.ConfigPath)
	}
	hint := "[ ↑/↓ ] Select service  |  [ Esc ] Close"
	body := m.listBody(title, rows, selected, "", termHeight/2) + detail.String() + "\n" + m.renderKeyHints(hint)
	return m.centerBox(body, termWidth, termHeight)
}

// ---------------------------------------------------------------------------
// 1.7 / 1.8 filter forms
// ---------------------------------------------------------------------------

func (m *ModalView) RenderLogFilter(form domain.LogFilterForm, inputs []textinput.Model, activeField, termWidth, termHeight int) string {
	labels := []string{"Tail N lines:", "Since (ts or 10m):", "Until (ts):", "Level (error/warn/info/debug):", "Regex:"}
	values := []string{form.TailN, form.Since, form.Until, form.Level, form.Regex}
	hint := "[ Tab / ↑↓ ] Move  |  [ /e ] error  [ /w ] warn  [ /j ] json  |  [ Enter ] Apply  |  [ Esc ] Cancel"
	body := m.textFormContent("Log Filter", labels, values, inputs, hint, termWidth, activeField)
	note := m.styles.MutedText.Render("\nShortcuts: type /e, /w or /j in the Level field for error, warn or JSON mode.")
	return m.centerBox(body+note, termWidth, termHeight)
}

func (m *ModalView) RenderEventsFilter(form domain.EventsFilterForm, inputs []textinput.Model, activeField, termWidth, termHeight int) string {
	labels := []string{"Container:", "Image:", "Network:", "Volume:", "Service:", "Type (container/image/...):"}
	values := []string{form.Container, form.Image, form.Network, form.Volume, form.Service, form.Type}
	hint := "[ Tab / ↑↓ ] Move  |  [ Enter ] Apply & restart stream  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Docker Events Filter", labels, values, inputs, hint, termWidth, activeField), termWidth, termHeight)
}

// ---------------------------------------------------------------------------
// Diagnostic report
// ---------------------------------------------------------------------------

func (m *ModalView) RenderDiagnosticReport(report domain.DiagnosticReport, vp *viewport.Model, termWidth, termHeight int) string {
	vp.Width = termWidth - 12
	vp.Height = termHeight - 10
	vp.SetContent(report.Body)
	title := "DIAGNOSTIC REPORT"
	if !report.GeneratedAt.IsZero() {
		title += "  •  " + report.GeneratedAt.Format("2006-01-02 15:04:05")
	}
	sb := NewScrollbar(vp, DefaultScrollbarStyles(m.styles))
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render(title),
		sb.ScrollbarViewWithGap(" "),
		m.renderKeyHints("[ s ] Save to file…  |  [ S ] Quick save to home  |  [ Q / Esc ] Close  |  [ ↑/↓ ] Scroll"),
	)
	box := m.styles.ModalBox.Width(termWidth - 2).Height(termHeight - 2)
	return centerModal(box.Render(content), termWidth, termHeight)
}

// ---------------------------------------------------------------------------
// small formatting helpers
// ---------------------------------------------------------------------------

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// pad right-pads (or truncates) s to n display cells, rune-safely.
func pad(s string, n int) string {
	r := []rune(s)
	if len(r) >= n {
		return string(r[:n])
	}
	return s + strings.Repeat(" ", n-len(r))
}

// ensure lipgloss stays referenced even if a renderer above stops using it.
var _ = lipgloss.JoinVertical
