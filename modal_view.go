// modal_view.go
package main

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
// shown.
func (m *ModalView) textFormContent(title string, labels, values []string, inputs []textinput.Model, hint string, termWidth int) string {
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

	var lines []string
	for i, label := range labels {
		mark := "  "
		if i < len(inputs) && inputs[i].Focused() {
			mark = "> "
		}
		val := ""
		if i < len(inputs) {
			val = inputs[i].View()
		}
		lines = append(lines, fmt.Sprintf("%s%-28s %s", mark, m.styles.FieldKey.Render(label), val))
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

func (m *ModalView) RenderConfirm(data ConfirmModalData, termWidth, termHeight int) string {
	style := m.modalBox(termWidth)
	if data.IsDangerous {
		style = m.dangerBox(termWidth)
	}

	buttons := m.renderButtonRow([]string{"Confirm", "Cancel"}, data.ActiveButton)
	content := fmt.Sprintf("%s\n\n%s\n\nTarget: %s\n\n%s",
		m.styles.TableHeader.Render(data.Title),
		data.Message,
		m.styles.AccentText.Render(data.TargetName),
		buttons,
	)

	return centerModal(style.Render(content), termWidth, termHeight)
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

func (m *ModalView) RenderRunContainer(form RunContainerForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Image Name:*", "Container Name:", "Ports (e.g. 8080:80):", "Env Vars (A=1,B=2):", "Volumes (host:cont):"}
	values := []string{form.ImageName, form.ContainerName, form.PortBindings, form.EnvVars, form.VolumeMount}
	hint := "[ Tab / Down ] Next Field  |  [ Enter ] Submit  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Run New Container", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderCreateNetwork(form CreateNetworkForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Network Name:*", "Driver (bridge/overlay):", "Subnet (e.g. 172.28.0.0/16):"}
	values := []string{form.Name, form.Driver, form.Subnet}
	hint := "[ Tab / Down ] Next Field  |  [ Enter ] Create  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Create Network", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderCreateVolume(form CreateVolumeForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Volume Name:*", "Driver:"}
	values := []string{form.Name, form.Driver}
	hint := "[ Tab / Down ] Next Field  |  [ Enter ] Create  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Create Volume", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderLimits(form LimitsForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"CPU Limit (cores):", "Memory Limit:"}
	values := []string{form.CPUInput, form.MemoryInput}
	name := form.ContainerName
	if len(name) > 24 {
		name = name[:24] + "..."
	}
	hint := fmt.Sprintf("[ Tab ] Switch Field  |  [ Enter ] Apply  |  [ Esc ] Cancel   (Container: %s)", name)
	return m.centerBox(m.textFormContent("Set Container Limits", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderSaveLog(form SaveLogForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Directory:*", "File Name:*"}
	values := []string{form.Directory, form.FileName}
	hint := "[ Tab ] Switch Field  |  [ Enter ] Save  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Save Container Logs", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderPullImage(form PullImageForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Image Name:*"}
	values := []string{form.ImageName}
	hint := "[ Enter ] Pull  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Pull Image", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderScaleCompose(form ScaleComposeForm, inputs []textinput.Model, termWidth, termHeight int) string {
	labels := []string{"Stack Name:", "Service Name:", "Replicas:"}
	values := []string{form.StackName, form.ServiceName, form.Replicas}
	hint := "[ Tab ] Switch Field  |  [ Enter ] Scale  |  [ Esc ] Cancel"
	return m.centerBox(m.textFormContent("Scale Compose Service", labels, values, inputs, hint, termWidth), termWidth, termHeight)
}

func (m *ModalView) RenderMoveFile(form MoveFileForm, inputs []textinput.Model, termWidth, termHeight int) string {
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

func (m *ModalView) RenderEditFile(form EditFileForm, ta textarea.Model, termWidth, termHeight int) string {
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

func (m *ModalView) RenderEditEnv(form EditEnvForm, ta textarea.Model, termWidth, termHeight int) string {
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

func (m *ModalView) RenderViewFile(modal ViewFileModal, vp viewport.Model, termWidth, termHeight int) string {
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

func (m *ModalView) RenderSelectContainer(containers []ContainerItem, selected, termWidth, termHeight int) string {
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

func (m *ModalView) RenderCleanup(form CleanupForm, activeField, termWidth, termHeight int) string {
	check := func(on bool) string {
		if on {
			return "[x]"
		}
		return "[ ]"
	}
	lines := []string{
		m.styles.FieldKey.Render("Project Name (compose down):") + " " + m.styles.FieldValue.Render(form.ProjectName),
		m.styles.FieldKey.Render("Reserved Space (buildx):") + " " + m.styles.FieldValue.Render(form.ReservedSpace),
		m.styles.FieldKey.Render("Build Cache Max Age:") + " " + m.styles.FieldValue.Render(form.BuildCacheMaxAge),
		m.styles.FieldKey.Render("Prune Until Filter:") + " " + m.styles.FieldValue.Render(form.Until),
		"",
		check(form.RunBuildxReserve) + " Buildx Prune (reserved-space)",
		check(form.RunBuildxUntil) + " Buildx Prune (until filter)",
		check(form.RunSystemPrune) + " System Prune",
		check(form.RunContainersPrune) + " Containers Prune",
		check(form.RunComposeDown) + " Compose Down",
	}
	content := fmt.Sprintf("%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render("Disk Cleanup"),
		strings.Join(lines, "\n"),
		m.renderKeyHints("[ Tab / ↑↓ ] Move  |  [ Space ] Toggle  |  [ Enter ] Run  |  [ Esc ] Cancel"),
	)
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
