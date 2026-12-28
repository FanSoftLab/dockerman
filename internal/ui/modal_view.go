// modal_view.go

package ui

import (
	"dockerman/internal/docker"
	"dockerman/internal/domain"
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

// NewModalView creates a new modal view renderer with the given styles.
func NewModalView(styles Styles) *ModalView {
	return &ModalView{styles: styles}
}

func (m *ModalView) formatField(key, val string) string {
	return fmt.Sprintf("%s %s", m.styles.FieldKey.Render(key), m.styles.FieldValue.Render(val))
}

// formModalWidth is the target outer width for compact form/confirm dialogs.
// Caps at 64 columns for a tighter, more modern card-like feel.
func formModalWidth(termWidth int) int {
	w := 64
	if termWidth-6 < w {
		w = termWidth - 6
	}
	if w < 36 {
		w = termWidth - 2
	}
	if w < 20 {
		w = 20
	}
	return w
}

// contentModalWidth is for inspect / view-file / list dialogs that need more
// horizontal room but still leave a margin so the UI shows around them.
func contentModalWidth(termWidth int) int {
	w := termWidth - 8
	if w > 100 {
		w = 100
	}
	if w < 40 {
		w = termWidth - 2
	}
	if w < 20 {
		w = 20
	}
	return w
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

	// Size inputs against the compact form modal width, not the full terminal.
	boxW := formModalWidth(termWidth)
	inner := boxW - 4   // ModalBox Padding(1, 2)
	avail := inner - 31 // 2 mark + 28 label + 1 space
	if avail < 16 {
		avail = 16
	}
	if avail > 40 {
		avail = 40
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
			// Bound highlight width so it does not stretch across the dialog.
			line = m.styles.TableRowSelected.Width(inner).Render(line)
		}
		lines = append(lines, line)
	}

	sepW := formModalWidth(termWidth) - 6
	if sepW < 12 {
		sepW = 12
	}
	if sepW > 48 {
		sepW = 48
	}
	sep := m.styles.ModalSeparator.Render(strings.Repeat("─", sepW))
	return fmt.Sprintf("%s\n%s\n\n%s\n\n%s",
		m.styles.ModalTitle.Render(title),
		sep,
		strings.Join(lines, "\n"),
		m.renderKeyHints(hint),
	)
}

func (m *ModalView) centerBox(content string, termWidth, termHeight int) string {
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderConfirm(data domain.ConfirmModalData, termWidth, termHeight int) string {
	danger := data.IsDangerous || data.Risk == domain.RiskAggressive
	style := m.modalBox(termWidth)
	if danger {
		style = m.dangerBox(termWidth)
	}

	titleText := data.Title
	if danger {
		titleText = "⚠  " + data.Title
		title := m.styles.ModalDangerTitle.Render(titleText)
		if data.ShowRisk {
			title = fmt.Sprintf("%s  %s", title, m.renderRiskBadge(data.Risk))
		}
		return m.renderDangerConfirm(style, title, data, termWidth, termHeight)
	}

	title := m.styles.ModalTitle.Render(titleText)
	if data.ShowRisk {
		title = fmt.Sprintf("%s  %s", title, m.renderRiskBadge(data.Risk))
	}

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
	if data.Action == domain.ActionOverwriteBatch {
		checkbox := "  [ ] Apply to all"
		if data.ApplyToAll {
			checkbox = "  [x] Apply to all"
		}
		body += "\n" + m.styles.FieldKey.Render(checkbox)
	}

	buttons := m.renderButtonRow([]string{"Confirm", "Cancel"}, data.ActiveButton, false)
	sepW := formModalWidth(termWidth) - 8
	if sepW < 12 {
		sepW = 12
	}
	sep := m.styles.ModalSeparator.Render(strings.Repeat("─", sepW))
	hints := m.renderKeyHints("[ Enter/y ] Confirm  |  [ Esc/n ] Cancel  |  [ ←/→ or Tab ] Switch")
	target := ""
	if data.TargetName != "" {
		target = m.styles.FieldKey.Render("Target: ") + m.styles.AccentText.Render(data.TargetName)
	}
	var parts []string
	parts = append(parts, title)
	if body != "" {
		parts = append(parts, "", body)
	}
	if target != "" {
		parts = append(parts, "", target)
	}
	parts = append(parts, "", sep, "", buttons, "", hints)
	content := strings.Join(parts, "\n")
	return centerModal(style.Render(content), termWidth, termHeight)
}

// renderDangerConfirm lays out a destructive confirmation like Midnight
// Commander: double red border, warning title, emphasized target, red Confirm.
func (m *ModalView) renderDangerConfirm(style lipgloss.Style, title string, data domain.ConfirmModalData, termWidth, termHeight int) string {
	warn := m.styles.ModalDangerTitle.Render("This action cannot be undone.")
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
	if data.Action == domain.ActionOverwriteBatch {
		checkbox := "  [ ] Apply to all"
		if data.ApplyToAll {
			checkbox = "  [x] Apply to all"
		}
		body += "\n" + m.styles.FieldKey.Render(checkbox)
	}

	target := ""
	if data.TargetName != "" {
		target = m.styles.FieldKey.Render("Target: ") +
			lipgloss.NewStyle().Foreground(ColorDanger).Bold(true).Render(data.TargetName)
	}
	sep := lipgloss.NewStyle().Foreground(ColorDanger).Render(strings.Repeat("═", 40))
	buttons := m.renderButtonRow([]string{"Confirm", "Cancel"}, data.ActiveButton, true)
	hints := m.renderKeyHints("[ Enter/y ] Confirm  |  [ Esc/n ] Cancel  |  [ ←/→ or Tab ] Switch")

	var parts []string
	parts = append(parts, title, "", warn)
	if body != "" {
		parts = append(parts, "", body)
	}
	if target != "" {
		parts = append(parts, "", target)
	}
	parts = append(parts, "", sep, "", buttons, "", hints)
	content := strings.Join(parts, "\n")
	return centerModal(style.Render(content), termWidth, termHeight)
}

func riskColor(risk domain.RiskLevel) lipgloss.TerminalColor {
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
// danger=true uses the red danger style (Confirm on destructive dialogs).
func (m *ModalView) renderButton(label string, active, danger bool) string {
	text := " " + label + " "
	switch {
	case active && danger:
		return m.styles.ButtonDanger.Render(text)
	case active:
		return m.styles.ButtonActive.Render(text)
	default:
		return m.styles.Button.Render(text)
	}
}

// renderButtonRow joins labeled buttons with spacing; active index is highlighted.
// When dangerConfirm is true the first button uses the danger style while active.
func (m *ModalView) renderButtonRow(labels []string, active int, dangerConfirm bool) string {
	parts := make([]string, 0, len(labels)*2)
	for i, l := range labels {
		danger := dangerConfirm && i == 0
		parts = append(parts, m.renderButton(l, i == active, danger))
		if i < len(labels)-1 {
			parts = append(parts, "  ")
		}
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, parts...)
}

// tabCycleHint is the hint token for the "[" and "]" tab-cycling keys.
const tabCycleHint = "[ / ]"

// keyHintRe matches bracketed key tokens like [ Enter ], [ctrl+s], [↑/↓].
var keyHintRe = regexp.MustCompile(`\[[^\]]+\]`)

// renderKeyHints styles every [key] token as a chip and keeps the surrounding
// labels muted, so action bars and modal footers read as a keyboard legend.
func (m *ModalView) renderKeyHints(hint string) string {
	return styleKeyHints(m.styles, hint)
}

// styleKeyHints is the shared implementation used by modals and workspace
// action bars so key chips look identical everywhere.
func styleKeyHints(styles Styles, hint string) string {
	if hint == "" {
		return ""
	}
	muted := styles.KeyHint
	chip := styles.KeyChip
	label := styles.ActionsLabel

	// Walk the string, emitting muted text and key chips alternately.
	var b strings.Builder
	last := 0
	for _, loc := range keyHintRe.FindAllStringIndex(hint, -1) {
		if loc[0] > last {
			seg := hint[last:loc[0]]
			// Promote a leading Actions:/Tabs: label.
			styled := false
			for _, prefix := range []string{"Actions:", "Tabs:", "Keys:"} {
				if strings.HasPrefix(seg, prefix) {
					b.WriteString(label.Render(prefix))
					rest := seg[len(prefix):]
					if rest != "" {
						b.WriteString(muted.Render(rest))
					}
					styled = true
					break
				}
			}
			if !styled {
				b.WriteString(muted.Render(seg))
			}
		}
		token := hint[loc[0]:loc[1]]
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(token, "["), "]"))
		if token == tabCycleHint {
			// The bracket keys themselves cannot sit inside a [..] token.
			b.WriteString(chip.Render("[") + muted.Render("/") + chip.Render("]"))
		} else if inner == "" {
			b.WriteString(muted.Render(token))
		} else {
			b.WriteString(chip.Render(inner))
		}
		last = loc[1]
	}
	if last < len(hint) {
		b.WriteString(muted.Render(hint[last:]))
	}
	return b.String()
}

// styleActionBar styles a multi-line workspace action block (Actions: / Tabs:).
func styleActionBar(styles Styles, text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = styleKeyHints(styles, line)
	}
	return strings.Join(lines, "\n")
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
	title := "Save Container Logs"
	switch form.Kind {
	case saveKindEnv:
		title = "Export Environment (.env)"
	case saveKindReport:
		title = "Save Diagnostic Report"
	case saveKindDockerfile:
		title = "Save Dockerfile"
	case saveKindCompose:
		title = "Save Compose File"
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
	// Floating editor panel — not a full-screen takeover — so the underlying
	// UI stays visible around the dialog.
	boxW := contentModalWidth(termWidth)
	editorW := boxW - 4
	editorH := termHeight - 14
	if editorH > 22 {
		editorH = 22
	}
	if editorW < 20 {
		editorW = 20
	}
	if editorH < 5 {
		editorH = 5
	}
	ta.SetWidth(editorW)
	ta.SetHeight(editorH)
	content := ta.View()
	hint := "[ Ctrl+S ] Save  |  [ Enter ] New Line  |  [ Tab ] Tab (⇥)  |  [ Esc ] Cancel"
	body := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.ModalTitle.Render("Edit File: "+form.FilePath),
		content,
		m.renderKeyHints(hint),
	)
	box := m.styles.ModalBox.Width(boxW)
	return centerModal(box.Render(body), termWidth, termHeight)
}

func (m *ModalView) RenderEditEnv(form domain.EditEnvForm, ta textarea.Model, termWidth, termHeight int) string {
	ta = ensureTextarea(ta, form.EnvContent)
	boxW := contentModalWidth(termWidth)
	editorW := boxW - 4
	editorH := termHeight - 14
	if editorH > 22 {
		editorH = 22
	}
	if editorW < 20 {
		editorW = 20
	}
	if editorH < 5 {
		editorH = 5
	}
	ta.SetWidth(editorW)
	ta.SetHeight(editorH)
	content := ta.View()
	hint := "[ Ctrl+S ] Save  |  [ Enter ] New Line  |  [ Esc ] Cancel"
	body := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.ModalTitle.Render("Edit Environment Variables"),
		content,
		m.renderKeyHints(hint),
	)
	box := m.styles.ModalBox.Width(boxW)
	return centerModal(box.Render(body), termWidth, termHeight)
}

func (m *ModalView) RenderViewFile(modal domain.ViewFileModal, vp *viewport.Model, termWidth, termHeight int) string {
	boxW := contentModalWidth(termWidth)
	vp.Width = boxW - 8
	if vp.Width < 20 {
		vp.Width = 20
	}
	vp.Height = termHeight - 12
	if vp.Height < 5 {
		vp.Height = 5
	}
	// Preserve YOffset across redraws: SetContent keeps offset when possible.
	prev := vp.YOffset
	vp.SetContent(modal.Content)
	if prev > 0 {
		vp.SetYOffset(prev)
	}
	sb := NewScrollbar(vp, DefaultScrollbarStyles(m.styles))
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.ModalTitle.Render("View File: "+modal.FilePath),
		sb.ScrollbarViewWithGap(" "),
		m.renderKeyHints("[ Q / Esc ] Close  |  [ ↑/↓ ] Scroll"),
	)
	box := m.styles.ModalBox.Width(boxW)
	return centerModal(box.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderInspect(title string, vp *viewport.Model, termWidth, termHeight int) string {
	boxW := contentModalWidth(termWidth)
	vp.Width = boxW - 8
	if vp.Width < 20 {
		vp.Width = 20
	}
	vp.Height = termHeight - 12
	if vp.Height < 5 {
		vp.Height = 5
	}
	sb := NewScrollbar(vp, DefaultScrollbarStyles(m.styles))
	// Show save hint for Dockerfile/Compose file views
	saveHint := ""
	if strings.Contains(strings.ToLower(title), "dockerfile") || strings.Contains(strings.ToLower(title), "compose") {
		saveHint = "  |  [ S ] Save to file"
	}
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.ModalTitle.Render(title),
		sb.ScrollbarViewWithGap(" "),
		m.renderKeyHints("[ Q / Esc ] Close  |  [ ↑/↓ ] Scroll"+saveHint),
	)
	return centerModal(m.contentBox(termWidth).Render(content), termWidth, termHeight)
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
		m.styles.ModalTitle.Render("Select Container"),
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

	labels := []string{
		"Until filter (optional, e.g. 24h):",
		"Build cache max age (optional):",
		"Label filter (optional, key=value):",
		"Reserved space (buildx):",
		"Compose project name:",
	}
	values := []string{form.Until, form.BuildCacheMaxAge, form.LabelFilter, form.ReservedSpace, form.ProjectName}

	formContent := m.textFormContent("Disk Cleanup — filters optional", labels, values, inputs, "", termWidth, activeField)

	checkboxLines := []string{
		"",
		m.styles.MutedText.Render("Empty filters = no age/label limit. Toggle scopes below, Enter to run."),
		"",
		m.styles.FieldKey.Render("Scopes:"),
	}
	checkboxOpts := []struct {
		checked bool
		label   string
		adv     bool
	}{
		{form.RunSystemPrune, "System prune (containers + networks + images, no volumes)", false},
		{form.RunContainersPrune, "Containers prune (stopped only)", false},
		{form.RunImagesPrune, "Images prune", false},
		{form.DanglingOnly, "  └ images: dangling only (off = all unused)", false},
		{form.RunNetworksPrune, "Networks prune", false},
		{form.RunVolumesPrune, "Volumes prune (all unused, named too - deletes data)", false},
	}
	if docker.SupportsBuildx() {
		checkboxOpts = append(checkboxOpts,
			struct {
				checked bool
				label   string
				adv     bool
			}{form.RunBuildxUntil, "Buildx prune (uses build-cache max age if set)", false},
			struct {
				checked bool
				label   string
				adv     bool
			}{form.RunBuildxReserve, "Buildx prune (keep reserved space)", false},
		)
	}
	checkboxOpts = append(checkboxOpts, struct {
		checked bool
		label   string
		adv     bool
	}{form.RunComposeDown, "Compose down + volumes + local images", true})
	const textFields = 5
	for i, opt := range checkboxOpts {
		if opt.adv {
			checkboxLines = append(checkboxLines, "")
			checkboxLines = append(checkboxLines, m.styles.FieldKey.Render("Advanced (affects running environment):"))
		}
		fieldIdx := textFields + i
		label := opt.label
		if opt.adv {
			label = opt.label + "  " + m.renderRiskBadge(domain.RiskAggressive)
		}
		line := fmt.Sprintf("%s %s", check(opt.checked), m.styles.FieldValue.Render(label))
		if activeField == fieldIdx {
			line = m.styles.TableRowSelected.Render("> " + line)
		}
		checkboxLines = append(checkboxLines, line)
	}

	hint := m.renderKeyHints("[ Tab / ↑↓ ] Move  |  [ Space ] Toggle  |  [ Enter ] Run  |  [ Esc ] Cancel")
	content := formContent + "\n" + strings.Join(checkboxLines, "\n") + "\n\n" + hint
	return centerModal(m.modalBox(termWidth).Render(content), termWidth, termHeight)
}

func (m *ModalView) modalBox(termWidth int) lipgloss.Style {
	return m.styles.ModalBox.Width(formModalWidth(termWidth))
}

func (m *ModalView) dangerBox(termWidth int) lipgloss.Style {
	return m.styles.ModalDangerBox.Width(formModalWidth(termWidth))
}

// contentBox is a wider modal frame for inspect / file view / long lists.
func (m *ModalView) contentBox(termWidth int) lipgloss.Style {
	return m.styles.ModalBox.Width(contentModalWidth(termWidth))
}

// centerModal returns the modal box content as-is. Centering and compositing
// onto the underlying UI is done by Model.composeModal so the interface stays
// visible around the dialog instead of being replaced by a blank screen.
func centerModal(content string, termWidth, termHeight int) string {
	return content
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
		m.styles.ModalTitle.Render("Docker Contexts"),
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
		m.styles.ModalTitle.Render("Cleanup Policies"),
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
