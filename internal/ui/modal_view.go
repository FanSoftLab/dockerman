// modal_view.go

package ui

import "dockerman/internal/docker"
import "dockerman/internal/domain"

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
)

type ModalView struct {
	styles Styles
}

func NewModalView(styles Styles) *ModalView {
	return &ModalView{styles: styles}
}

func (m *ModalView) formatField(key, val string) string {
	return fmt.Sprintf("%s %s", m.styles.FieldKey.Render(key), m.styles.FieldValue.Render(val))
}

// textFormContent renders the inner body of a single-line form modal. When
// inputs is nil (e.g. in tests) it builds display inputs from the values;
// otherwise the live textinput.Model slice is rendered so the real cursor is
// shown. activeField specifies which field index is focused (for highlighting).
// Pass -1 to rely on inputs[i].Focused() only (backward compatible).
func (m *ModalView) textFormContent(title string, labels, values []string, inputs []textinput.Model, hint string, termWidth int, activeField ...int) string {
	if inputs == nil {
		inputs = make([]textinput.Model, len(values))
		for i, v := range values {
			ti := textinput.New()
			ti.SetValue(v)
			ti.Width = 50
			inputs[i] = ti
		}
	}

	// Make each input's field width fit the terminal so long forms never
	// overflow the modal box and wrap awkwardly.
	avail := termWidth - 36 // 2 box padding + 2 mark + 28 label + 4 spacing
	if avail < 20 {
		avail = 20
	}
	if avail > 50 {
		avail = 50
	}
	for i := range inputs {
		inputs[i].Width = avail
	}

	af := -1
	if len(activeField) > 0 {
		af = activeField[0]
	}

	var lines []string
	for i, label := range labels {
		mark := "  "
		isFocused := (af == i)
		if i < len(inputs) && (inputs[i].Focused() || isFocused) {
			mark = "> "
		}
		val := ""
		if i < len(inputs) {
			val = inputs[i].View()
		}

		line := fmt.Sprintf("%s%-28s %s", mark, m.styles.FieldKey.Render(label), val)
		if isFocused {
			line = m.styles.TableRowSelected.Render(line)
		}
		lines = append(lines, line)
	}

	return fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render(title),
		strings.Join(lines, "\n"),
		m.renderKeyHints(hint),
	)
}

func (m *ModalView) centerBox(content string, termWidth, termHeight int) string {
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderConfirm(data domain.ConfirmModalData, termWidth, termHeight int) string {
	style := m.modalBox(termWidth)
	if data.IsDangerous || data.Risk == domain.RiskAggressive {
		style = m.dangerBox(termWidth)
	}

	title := m.styles.TableHeader.Render(data.Title)
	if data.ShowRisk {
		title = fmt.Sprintf("%s  %s", title, m.renderRiskBadge(data.Risk))
	}

	// Prefer the user-facing Frees/Keeps summary over raw command text.
	body := data.Message
	if data.WhatFrees != "" || data.WhatKeeps != "" {
		body = ""
		if data.WhatFrees != "" {
			body += m.styles.FieldKey.Render("Frees: ") + data.WhatFrees + "\n"
		}
		if data.WhatKeeps != "" {
			body += m.styles.FieldKey.Render("Keeps: ") + data.WhatKeeps
		}
	}

	buttons := m.renderButtonRow([]string{"Confirm", "Cancel"}, data.ActiveButton)
	content := fmt.Sprintf("%s\n\n%s\n\nTarget: %s\n\n%s",
		title,
		body,
		m.styles.AccentText.Render(data.TargetName),
		buttons,
	)

	return centerModal(style.Render(content), termWidth, termHeight)
}

// riskColor maps a risk level to its display color (matches the app palette).
func riskColor(risk domain.RiskLevel) lipgloss.Color {
	switch risk {
	case domain.RiskSafe:
		return ColorRunning
	case domain.RiskModerate:
		return ColorWarning
	case domain.RiskAggressive:
		return ColorStopped
	default:
		return ColorMuted
	}
}

// renderRiskBadge renders a colored risk badge for a given level.
func (m *ModalView) renderRiskBadge(risk domain.RiskLevel) string {
	return lipgloss.NewStyle().Foreground(riskColor(risk)).Render(risk.Badge())
}

// renderButton draws a single modal action button, highlighted when active.
func (m *ModalView) renderButton(label string, active bool) string {
	if active {
		return m.styles.ButtonActive.Render(" " + label + " ")
	}
	return m.styles.Button.Render(" " + label + " ")
}

// renderButtonRow joins labeled buttons with the given index marked active.
func (m *ModalView) renderButtonRow(labels []string, active int) string {
	btns := make([]string, len(labels))
	for i, l := range labels {
		btns[i] = m.renderButton(l, i == active)
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, btns...)
}

// renderKeyHints wraps every [ ... ] key token in the hint as a styled chip.
var keyHintRe = regexp.MustCompile(`\[[^\]]+\]`)

func (m *ModalView) renderKeyHints(hint string) string {
	return keyHintRe.ReplaceAllStringFunc(hint, func(s string) string {
		return m.styles.KeyHint.Render(s)
	})
}

func (m *ModalView) RenderRunContainer(form domain.RunContainerForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Image Name:*", "Container Name:", "Ports (e.g. 8080:80):", "Env Vars (A=1,B=2):", "Volumes (host:cont):"}
	values := []string{form.ImageName, form.ContainerName, form.PortBindings, form.EnvVars, form.VolumeMount}
	hint := "[ Tab / Down ] Next Field  |  [ Enter ] Submit  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Run New Container", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderCreateNetwork(form domain.CreateNetworkForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Network Name:*", "Driver (bridge/overlay):", "Subnet (e.g. 172.28.0.0/16):"}
	values := []string{form.Name, form.Driver, form.Subnet}
	hint := "[ Tab / Down ] Next Field  |  [ Enter ] Create  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Create Network", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderCreateVolume(form domain.CreateVolumeForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Volume Name:*", "Driver:"}
	values := []string{form.Name, form.Driver}
	hint := "[ Tab / Down ] Next Field  |  [ Enter ] Create  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Create Volume", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderLimits(form domain.LimitsForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"CPU Limit (cores):", "Memory Limit:", "PIDs Limit:", "Restart Policy:"}
	values := []string{form.CPUInput, form.MemoryInput, form.PIDsInput, form.RestartPolicy}
	name := form.ContainerName
	if len(name) > 24 {
		name = name[:24] + "..."
	}
	hint := fmt.Sprintf("[ Tab ] Switch Field  |  [ Enter ] Apply  |  [ Esc ] Cancel   (Container: %s)", name)
	note := m.styles.MutedText.Render("\nLeave Restart Policy empty to keep it; setting it restarts the container.")
	return m.centerBox(m.textFormContent("Set Container Limits", labels, values, inputs, hint, termWidth)+note, termWidth, termHeight)
}

func (m *ModalView) RenderSaveLog(form domain.SaveLogForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Directory:*", "File Name:*"}
	values := []string{form.Directory, form.FileName}
	hint := "[ Tab ] Switch Field  |  [ Enter ] Save  |  [ Esc ] Cancel"
	// One form, three destinations (logs / .env export / diagnostic report).
	title := "Save Container Logs"
	switch form.Kind {
	case saveKindEnv:
		title = "Export Environment (.env)"
	case saveKindReport:
		title = "Save Diagnostic Report"
	}
	return m.centerBox(m.textFormContent(title, labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderPullImage(form domain.PullImageForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Image Name:*"}
	values := []string{form.ImageName}
	hint := "[ Enter ] Pull  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Pull Image", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderScaleCompose(form domain.ScaleComposeForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Stack Name:", "Service Name:", "Replicas:"}
	values := []string{form.StackName, form.ServiceName, form.Replicas}
	hint := "[ Tab ] Switch Field  |  [ Enter ] Scale  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Scale Compose Service", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderMoveFile(form domain.MoveFileForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"New Name:*"}
	values := []string{form.NewName}
	hint := "[ Enter ] Rename  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Rename/Move File", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

// ensureTextarea returns ta unchanged when it is a properly initialized
// textarea. The zero-value textarea.Model has an uninitialized internal style
// that panics on View(), so for that case we build a real one seeded with value.
func ensureTextarea(ta textarea.Model, value string) textarea.Model {
	if reflect.DeepEqual(ta, textarea.Model{}) {
		ta = textarea.New()
		ta.SetValue(value)
	}
	return ta
}

func (m *ModalView) RenderEditFile(form domain.EditFileForm, ta textarea.Model, termWidth, termHeight int) string {
	ta = ensureTextarea(ta, form.Content)
	if termWidth > 8 {
		ta.SetWidth(termWidth - 6)
	}
	if termHeight > 10 {
		ta.SetHeight(termHeight - 10)
	}
	content := ta.View()
	if ta.Value() == "" {
		content = form.Content
	}
	hint := "[ Enter ] Save  |  [ Ctrl+Enter ] New Line  |  [ Esc ] Cancel"
	body := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render("Edit File: "+form.FilePath),
		content,
		m.renderKeyHints(hint),
	)
	box := m.styles.ModalBox.Width(termWidth - 2).Height(termHeight - 2)
	return centerModal(box.Render(body), termWidth, termHeight)
}

func (m *ModalView) RenderEditEnv(form domain.EditEnvForm, ta textarea.Model, termWidth, termHeight int) string {
	content := ensureTextarea(ta, form.EnvContent).View()
	if ta.Value() == "" {
		content = form.EnvContent
	}
	hint := "[ Enter ] Save  |  [ Ctrl+Enter ] New Line  |  [ Esc ] Cancel"
	body := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render("Edit Environment Variables"),
		content,
		m.renderKeyHints(hint),
	)
	return centerModal(m.modalBox(termWidth).Render(body), termWidth, termHeight)
}

func (m *ModalView) RenderViewFile(modal domain.ViewFileModal, vp viewport.Model, termWidth, termHeight int) string {
	vp.Width = termWidth - 6
	vp.Height = termHeight - 10
	vp.SetContent(modal.Content)
	vp.GotoTop()
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render("View File: "+modal.FilePath),
		vp.View(),
		m.renderKeyHints("[ Q / Esc ] Close"),
	)
	box := m.styles.ModalBox.Width(termWidth - 2).Height(termHeight - 2)
	return centerModal(box.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderInspect(title string, vp viewport.Model, termWidth, termHeight int) string {
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render(title),
		vp.View(),
		m.renderKeyHints("[ Q / Esc ] Close"),
	)
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderSelectContainer(containers []domain.ContainerItem, selected, termWidth, termHeight int) string {
	var lines []string
	for i, c := range containers {
		mark := "  "
		style := m.styles.TableRow
		if i == selected {
			mark = "> "
			style = m.styles.TableRowSelected
		}
		lines = append(lines, style.Render(fmt.Sprintf("%s%s  %s  %s", mark, c.Name, c.ID, c.State)))
	}
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render("Select Container"),
		strings.Join(lines, "\n"),
		m.renderKeyHints("[ ↑/↓ ] Navigate  |  [ Enter ] Select  |  [ Esc ] Cancel"),
	)
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderCleanup(form domain.CleanupForm, inputs []textinput.Model, activeField, termWidth, termHeight int) string {
	check := func(on bool) string {
		if on {
			return "[x]"
		}
		return "[ ]"
	}

	labels := []string{"Project Name (compose):", "Reserved Space (buildx):", "Build Cache Max Age:", "Prune Until Filter:"}
	values := []string{form.ProjectName, form.ReservedSpace, form.BuildCacheMaxAge, form.Until}

	// Build form without hint (will add hint at bottom)
	formContent := m.textFormContent("Disk Cleanup", labels, values, inputs, "", termWidth, activeField)

	// Append checkbox options with highlighting
	checkboxLines := []string{
		"",
		m.styles.FieldKey.Render("Options:"),
	}
	checkboxOpts := []struct {
		checked bool
		label   string
	}{
		{form.RunBuildxReserve, "Buildx Prune (reserved-space)"},
		{form.RunBuildxUntil, "Buildx Prune (until filter)"},
		{form.RunSystemPrune, "System Prune"},
		{form.RunContainersPrune, "Containers Prune"},
		{form.RunComposeDown, "Compose Down"},
	}
	for i, opt := range checkboxOpts {
		// Compose Down is the riskiest option and affects running environments,
		// so it is grouped under an "Advanced" header rather than the base list.
		if i == len(checkboxOpts)-1 {
			checkboxLines = append(checkboxLines, "")
			checkboxLines = append(checkboxLines, m.styles.FieldKey.Render("Advanced (affects running environment):"))
		}
		fieldIdx := 4 + i
		label := opt.label
		if i == len(checkboxOpts)-1 {
			label = opt.label + "  " + m.renderRiskBadge(domain.RiskAggressive)
		}
		line := fmt.Sprintf("%s %s", check(opt.checked), m.styles.FieldValue.Render(label))
		if activeField == fieldIdx {
			line = m.styles.TableRowSelected.Render("> " + line)
		}
		checkboxLines = append(checkboxLines, line)
	}

	// Add hint at the bottom
	hint := m.renderKeyHints("[ Tab / ↑↓ ] Move  |  [ Space ] Toggle checkbox  |  [ Enter ] Run  |  [ Esc ] Cancel")

	content := formContent + "\n" + strings.Join(checkboxLines, "\n") + "\n\n" + hint
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

func (m *ModalView) modalBox(termWidth int) lipgloss.Style {
	return m.styles.ModalBox
}

func (m *ModalView) dangerBox(termWidth int) lipgloss.Style {
	return m.styles.ModalDangerBox
}

func centerModal(content string, termWidth, termHeight int) string {
	if termWidth == 0 || termHeight == 0 {
		return content
	}
	return lipgloss.Place(termWidth, termHeight, lipgloss.Center, lipgloss.Center, content)
}

// RenderContexts lists the available Docker contexts and highlights the
// selected one. Enter reconnects to the selected context.
func (m *ModalView) RenderContexts(contexts []docker.ContextInfo, sel int, termWidth, termHeight int) string {
	var lines []string
	if len(contexts) == 0 {
		lines = append(lines, m.styles.FieldValue.Render("(no docker contexts found)"))
	}
	for i, c := range contexts {
		mark := "  "
		style := m.styles.TableRow
		if i == sel {
			mark = "> "
			style = m.styles.TableRowSelected
		}
		cur := ""
		if c.Current {
			cur = "  (current)"
		}
		lines = append(lines, style.Render(fmt.Sprintf("%s%s  [%s]  %s%s", mark, c.Name, c.Type, c.Endpoint, cur)))
	}
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render("Docker Contexts"),
		strings.Join(lines, "\n"),
		m.renderKeyHints("[ ↑/↓ ] Navigate  |  [ Enter ] Switch context  |  [ r ] Refresh  |  [ Esc ] Close"),
	)
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

// RenderCleanupPolicy lists the persisted cleanup policies with their enabled/
// scheduled state and a live dry-run reclaim estimate, and offers run/schedule
// actions. Nothing is deleted from this view without an explicit confirm.
func (m *ModalView) RenderCleanupPolicy(policies []domain.CleanupPolicy, sel int, du domain.DiskUsageInfo, termWidth, termHeight int) string {
	var lines []string
	if len(policies) == 0 {
		lines = append(lines, m.styles.FieldValue.Render("(no cleanup policies defined)"))
	}
	for i, p := range policies {
		mark := "  "
		style := m.styles.TableRow
		if i == sel {
			mark = "> "
			style = m.styles.TableRowSelected
		}
		est := domain.EstimateCleanupBytes(du, p)
		flags := ""
		if p.Enabled {
			flags += " [enabled]"
		}
		if p.Scheduled {
			flags += " [scheduled]"
		}
		lines = append(lines, style.Render(fmt.Sprintf("%s%s%s  ~%s reclaimable", mark, p.Name, flags, humanBytes(est))))
	}
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render("Cleanup Policies"),
		strings.Join(lines, "\n"),
		m.renderKeyHints("[ ↑/↓ ] Navigate  |  [ Space ] Enable/Disable  |  [ r ] Run now (dry-run + confirm)  |  [ s ] Toggle schedule  |  [ Esc ] Close"),
	)
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

// RenderDockerfilePrompt asks for a Dockerfile path to analyze (3.2).
func (m *ModalView) RenderDockerfilePrompt(path string, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Dockerfile path:*"}
	values := []string{path}
	content := m.textFormContent("Dockerfile Analysis", labels, values, inputs,
		"[ Tab / ↑↓ ] Move  |  [ Enter ] Analyze  |  [ Esc ] Cancel", termWidth, 0)
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

// RenderAlerts edits the resource-alert thresholds (3.4).
func (m *ModalView) RenderAlerts(fields [4]string, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Disk usage % (alert):", "Memory usage % (alert):", "Docker storage % (alert):", "Build cache limit (GB):"}
	values := []string{fields[0], fields[1], fields[2], fields[3]}
	content := m.textFormContent("Alert Thresholds", labels, values, inputs,
		"[ Tab / ↑↓ ] Move  |  [ Enter ] Save  |  [ Esc ] Cancel", termWidth, 0)
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

// RenderOperation renders a modal for long-running operations with scrollable output.
// The vp viewport contains the operation output, title is the operation name.
func (m *ModalView) RenderOperation(title string, vp viewport.Model, termWidth, termHeight int) string {
	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("#FAFAFA")).
		Background(lipgloss.Color("#7D56F4")).
		Padding(0, 1)
	header := titleStyle.Render(title)

	vpStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#7D56F4")).
		Padding(0, 1).
		Width(termWidth - 4).
		Height(termHeight - 6)

	hintStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#626262")).
		Italic(true)
	hint := hintStyle.Render("[ ↑/↓/PgUp/PgDn ] Scroll  |  [ q / Esc ] Close")

	body := lipgloss.JoinVertical(lipgloss.Left, header, "", vpStyle.Render(vp.View()), "", hint)
	return centerModal(m.modalBox(termWidth).Render(body), termWidth, termHeight)
}
