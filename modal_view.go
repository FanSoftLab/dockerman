// modal_view.go
package main

import (
	"fmt"
	"path/filepath"
	"strings"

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

func (m *ModalView) RenderConfirm(data ConfirmModalData, termWidth, termHeight int) string {
	style := m.styles.ModalBox
	if data.IsDangerous {
		style = m.styles.ModalDangerBox
	}

	content := fmt.Sprintf("%s\n\n%s\n\nTarget: %s\n\n[ Y / Enter ] Confirm  |  [ N / Esc ] Cancel",
		m.styles.TableHeader.Render(data.Title),
		data.Message,
		m.styles.AccentText.Render(data.TargetName),
	)

	return centerModal(style.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderRunContainer(form RunContainerForm, activeField, termWidth, termHeight int) string {
	fields := []struct {
		label string
		value string
	}{
		{"Image Name:*", form.ImageName},
		{"Container Name:", form.ContainerName},
		{"Ports (e.g. 8080:80):", form.PortBindings},
		{"Env Vars (A=1,B=2):", form.EnvVars},
		{"Volumes (host:cont):", form.VolumeMount},
	}

	var formLines []string
	for i, f := range fields {
		prefix := "  "
		valDisplay := f.value
		if i == activeField {
			prefix = "> "
			valDisplay += "█"
		}
		line := fmt.Sprintf("%s%-20s [%s]", prefix, m.styles.FieldKey.Render(f.label), m.styles.FieldValue.Render(valDisplay))
		formLines = append(formLines, line)
	}

	content := fmt.Sprintf("%s\n\n%s\n\n[ Tab / Down ] Next Field  |  [ Enter ] Submit  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Run New Container"),
		strings.Join(formLines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderCreateNetwork(form CreateNetworkForm, activeField, termWidth, termHeight int) string {
	fields := []struct {
		label string
		value string
	}{
		{"Network Name:*", form.Name},
		{"Driver (bridge/overlay):", form.Driver},
		{"Subnet (e.g. 172.28.0.0/16):", form.Subnet},
	}

	var formLines []string
	for i, f := range fields {
		prefix := "  "
		valDisplay := f.value
		if i == activeField {
			prefix = "> "
			valDisplay += "█"
		}
		line := fmt.Sprintf("%s%-25s [%s]", prefix, m.styles.FieldKey.Render(f.label), m.styles.FieldValue.Render(valDisplay))
		formLines = append(formLines, line)
	}

	content := fmt.Sprintf("%s\n\n%s\n\n[ Tab / Down ] Next Field  |  [ Enter ] Create  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Create Network"),
		strings.Join(formLines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderCreateVolume(form CreateVolumeForm, activeField, termWidth, termHeight int) string {
	fields := []struct {
		label string
		value string
	}{
		{"Volume Name:*", form.Name},
		{"Driver:", form.Driver},
	}

	var formLines []string
	for i, f := range fields {
		prefix := "  "
		valDisplay := f.value
		if i == activeField {
			prefix = "> "
			valDisplay += "█"
		}
		line := fmt.Sprintf("%s%-20s [%s]", prefix, m.styles.FieldKey.Render(f.label), m.styles.FieldValue.Render(valDisplay))
		formLines = append(formLines, line)
	}

	content := fmt.Sprintf("%s\n\n%s\n\n[ Tab / Down ] Next Field  |  [ Enter ] Create  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Create Volume"),
		strings.Join(formLines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderInspect(title string, vp viewport.Model, termWidth, termHeight int) string {
	content := fmt.Sprintf("%s\n\n%s\n\n[ ↑/↓/PgUp/PgDn ] Scroll  |  [ Esc / q ] Close Inspector",
		m.styles.TableHeader.Render("Inspect: "+title),
		vp.View(),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderLimits(form LimitsForm, activeField, termWidth, termHeight int) string {
	f1Prefix, f2Prefix := "  ", "  "
	cpuVal, memVal := form.CPUInput, form.MemoryInput
	if activeField == 0 {
		f1Prefix = "> "
		cpuVal += "█"
	} else {
		f2Prefix = "> "
		memVal += "█"
	}

	content := fmt.Sprintf(
		"%s\n\n%s: %s\n\n"+
			"%s%s: [%s]\n"+
			"%s%s: [%s]\n\n"+
			"[ Tab / Arrows ] Switch  |  [ Enter ] Save Limits  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Update Resource Limits"),
		m.styles.FieldKey.Render("Target Container"),
		m.styles.FieldValue.Render(form.ContainerName),
		f1Prefix, m.styles.FieldKey.Render("CPU Cores/Pct (e.g. 0.5, 1.5, 150%)"), m.styles.FieldValue.Render(cpuVal),
		f2Prefix, m.styles.FieldKey.Render("Memory Size (e.g. 512MB, 2GB, 50%)"), m.styles.FieldValue.Render(memVal),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderSaveLog(form SaveLogForm, activeField, termWidth, termHeight int) string {
	dPrefix, fPrefix := "  ", "  "
	dirVal, fileVal := form.Directory, form.FileName
	if activeField == 0 {
		dPrefix = "> "
		dirVal += "█"
	} else {
		fPrefix = "> "
		fileVal += "█"
	}

	fullPath := filepath.Join(form.Directory, form.FileName)

	content := fmt.Sprintf(
		"%s\n\n"+
			"%s%s: [%s]\n"+
			"%s%s: [%s]\n\n"+
			"%s: %s\n\n"+
			"[ Tab / Arrows ] Switch Field  |  [ Enter ] Save Log File  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Save Container Logs"),
		dPrefix, m.styles.FieldKey.Render("Directory Path"), m.styles.FieldValue.Render(dirVal),
		fPrefix, m.styles.FieldKey.Render("Log File Name"), m.styles.FieldValue.Render(fileVal),
		m.styles.FieldKey.Render("Target Path"), m.styles.FieldValue.Render(fullPath),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderPullImage(form PullImageForm, termWidth, termHeight int) string {
	content := fmt.Sprintf(
		"%s\n\n%s: [%s]\n\n[ Enter ] Start Pull  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Pull Docker Image"),
		m.styles.FieldKey.Render("Image Tag"),
		m.styles.FieldValue.Render(form.ImageName+"█"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderScaleCompose(form ScaleComposeForm, activeField, termWidth, termHeight int) string {
	sPrefix, rPrefix := "  ", "  "
	svcVal, repVal := form.ServiceName, form.Replicas
	if activeField == 0 {
		sPrefix = "> "
		svcVal += "█"
	} else {
		rPrefix = "> "
		repVal += "█"
	}

	content := fmt.Sprintf(
		"%s\n\n%s: %s\n\n"+
			"%s%s: [%s]\n"+
			"%s%s: [%s]\n\n"+
			"[ Tab / Arrows ] Switch  |  [ Enter ] Scale  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Scale Compose Service"),
		m.styles.FieldKey.Render("Stack"),
		m.styles.FieldValue.Render(form.StackName),
		sPrefix, m.styles.FieldKey.Render("Service Name"), m.styles.FieldValue.Render(svcVal),
		rPrefix, m.styles.FieldKey.Render("Replicas Count"), m.styles.FieldValue.Render(repVal),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderEditFile(form EditFileForm, termWidth, termHeight int) string {
	lines := strings.Split(form.Content, "\n")
	if len(lines) > termHeight-12 {
		lines = append(lines[:termHeight-12], "... (preview truncated)")
	}

	content := fmt.Sprintf(
		"%s\n\n%s: %s\n\n%s█\n\n[ Enter ] Save File Content  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("File Text Editor"),
		m.styles.FieldKey.Render("Editing File"),
		m.styles.FieldValue.Render(form.FilePath),
		strings.Join(lines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderViewFile(modal ViewFileModal, vp viewport.Model, termWidth, termHeight int) string {
	content := fmt.Sprintf(
		"%s\n\n%s: %s\n\n%s\n\n[ ↑/↓/PgUp/PgDn ] Scroll  |  [ Esc / q ] Close Viewer",
		m.styles.TableHeader.Render("View File Content"),
		m.styles.FieldKey.Render("Path"),
		m.styles.FieldValue.Render(modal.FilePath),
		vp.View(),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderMoveFile(form MoveFileForm, termWidth, termHeight int) string {
	content := fmt.Sprintf(
		"%s\n\n%s: %s\n%s: [%s]\n\n[ Enter ] Rename / Move  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Move / Rename File"),
		m.styles.FieldKey.Render("Original Path"),
		m.styles.FieldValue.Render(form.OldPath),
		m.styles.FieldKey.Render("New Name"),
		m.styles.FieldValue.Render(form.NewName+"█"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderEditEnv(form EditEnvForm, termWidth, termHeight int) string {
	lines := strings.Split(form.EnvContent, "\n")
	if len(lines) > termHeight-12 {
		lines = append(lines[:termHeight-12], "... (truncated)")
	}

	envBody := strings.Join(lines, "\n")
	if envBody != "" {
		envBody += "█"
	} else {
		envBody = "█"
	}

	content := fmt.Sprintf(
		"%s\n\n%s: %s\n\n%s\n\n[ Enter ] Save Variables  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Edit Environment Variables"),
		m.styles.FieldKey.Render("Target Container"),
		m.styles.FieldValue.Render(form.ContainerID),
		envBody,
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderSelectContainer(containers []ContainerItem, selectedIdx, termWidth, termHeight int) string {
	var lines []string
	for i, c := range containers {
		prefix := "  "
		if i == selectedIdx {
			prefix = "> "
		}
		item := fmt.Sprintf("%s%-14s %-20s (%s)", prefix, c.ID, c.Name, c.State)
		if i == selectedIdx {
			lines = append(lines, m.styles.AccentText.Render(item))
		} else {
			lines = append(lines, item)
		}
	}

	if len(lines) == 0 {
		lines = append(lines, "No containers available.")
	}

	content := fmt.Sprintf(
		"%s\n\n%s\n\n[ Up/Down ] Select Container  |  [ Enter ] Confirm  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Select Target Container"),
		strings.Join(lines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func centerModal(modalStr string, termWidth, termHeight int) string {
	return lipgloss.Place(
		termWidth,
		termHeight,
		lipgloss.Center,
		lipgloss.Center,
		modalStr,
	)
}
