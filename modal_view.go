package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type ModalView struct {
	styles Styles
}

func NewModalView(styles Styles) *ModalView {
	return &ModalView{styles: styles}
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
		if i == activeField {
			prefix = "> "
		}
		line := fmt.Sprintf("%s%-20s [%s]", prefix, f.label, f.value)
		if i == activeField {
			line = m.styles.AccentText.Render(line)
		}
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
		if i == activeField {
			prefix = "> "
		}
		line := fmt.Sprintf("%s%-25s [%s]", prefix, f.label, f.value)
		if i == activeField {
			line = m.styles.AccentText.Render(line)
		}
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
		if i == activeField {
			prefix = "> "
		}
		line := fmt.Sprintf("%s%-20s [%s]", prefix, f.label, f.value)
		if i == activeField {
			line = m.styles.AccentText.Render(line)
		}
		formLines = append(formLines, line)
	}

	content := fmt.Sprintf("%s\n\n%s\n\n[ Tab / Down ] Next Field  |  [ Enter ] Create  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Create Volume"),
		strings.Join(formLines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderInspect(title, jsonContent string, termWidth, termHeight int) string {
	lines := strings.Split(jsonContent, "\n")
	if len(lines) > termHeight-10 {
		lines = append(lines[:termHeight-10], "... (truncated)")
	}

	content := fmt.Sprintf("%s\n\n%s\n\n[ Esc / q ] Close Inspector",
		m.styles.TableHeader.Render("Inspect: "+title),
		strings.Join(lines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderLimits(form LimitsForm, activeField, termWidth, termHeight int) string {
	f1Prefix, f2Prefix := "  ", "  "
	if activeField == 0 {
		f1Prefix = "> "
	} else {
		f2Prefix = "> "
	}

	content := fmt.Sprintf(
		"%s\n\nTarget Container: %s\n\n"+
			"%sCPU Cores/Pct (e.g. 0.5, 1.5, 150%%): [%s]\n"+
			"%sMemory Size (e.g. 512MB, 2GB, 50%%): [%s]\n\n"+
			"[ Tab / Arrows ] Switch  |  [ Enter ] Save Limits  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Update Resource Limits"),
		m.styles.AccentText.Render(form.ContainerName),
		f1Prefix, form.CPUInput,
		f2Prefix, form.MemoryInput,
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderSaveLog(form SaveLogForm, activeField, termWidth, termHeight int) string {
	dPrefix, fPrefix := "  ", "  "
	if activeField == 0 {
		dPrefix = "> "
	} else {
		fPrefix = "> "
	}

	fullPath := filepath.Join(form.Directory, form.FileName)

	content := fmt.Sprintf(
		"%s\n\n"+
			"%sDirectory Path: [%s]\n"+
			"%sLog File Name: [%s]\n\n"+
			"Target Path: %s\n\n"+
			"[ Tab / Arrows ] Switch Field  |  [ Enter ] Save Log File  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Save Container Logs"),
		dPrefix, form.Directory,
		fPrefix, form.FileName,
		m.styles.AccentText.Render(fullPath),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderPullImage(form PullImageForm, termWidth, termHeight int) string {
	content := fmt.Sprintf(
		"%s\n\nImage Tag: [%s]\n\n[ Enter ] Start Pull  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Pull Docker Image"),
		form.ImageName,
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderScaleCompose(form ScaleComposeForm, activeField, termWidth, termHeight int) string {
	sPrefix, rPrefix := "  ", "  "
	if activeField == 0 {
		sPrefix = "> "
	} else {
		rPrefix = "> "
	}

	content := fmt.Sprintf(
		"%s\n\nStack: %s\n\n"+
			"%sService Name: [%s]\n"+
			"%sReplicas Count: [%s]\n\n"+
			"[ Tab / Arrows ] Switch  |  [ Enter ] Scale  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Scale Compose Service"),
		m.styles.AccentText.Render(form.StackName),
		sPrefix, form.ServiceName,
		rPrefix, form.Replicas,
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderEditFile(form EditFileForm, termWidth, termHeight int) string {
	lines := strings.Split(form.Content, "\n")
	if len(lines) > termHeight-12 {
		lines = append(lines[:termHeight-12], "... (preview truncated)")
	}

	content := fmt.Sprintf(
		"%s\n\nEditing File: %s\n\n%s\n\n[ Enter ] Save File Content  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("File Text Editor"),
		m.styles.AccentText.Render(form.FilePath),
		strings.Join(lines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderViewFile(modal ViewFileModal, termWidth, termHeight int) string {
	lines := strings.Split(modal.Content, "\n")
	if len(lines) > termHeight-10 {
		lines = append(lines[:termHeight-10], "... (truncated)")
	}

	content := fmt.Sprintf(
		"%s\n\nPath: %s\n\n%s\n\n[ Esc / q ] Close Viewer",
		m.styles.TableHeader.Render("View File Content"),
		m.styles.AccentText.Render(modal.FilePath),
		strings.Join(lines, "\n"),
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderMoveFile(form MoveFileForm, termWidth, termHeight int) string {
	content := fmt.Sprintf(
		"%s\n\nOriginal Path: %s\nNew Name: [%s]\n\n[ Enter ] Rename / Move  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Move / Rename File"),
		m.styles.MutedText.Render(form.OldPath),
		form.NewName,
	)

	return centerModal(m.styles.ModalBox.Render(content), termWidth, termHeight)
}

func (m *ModalView) RenderEditEnv(form EditEnvForm, termWidth, termHeight int) string {
	lines := strings.Split(form.EnvContent, "\n")
	if len(lines) > termHeight-12 {
		lines = append(lines[:termHeight-12], "... (truncated)")
	}

	content := fmt.Sprintf(
		"%s\n\nEditing Environment Variables for Container: %s\n\n%s\n\n[ Enter ] Save Variables  |  [ Esc ] Cancel",
		m.styles.TableHeader.Render("Edit Environment Variables"),
		m.styles.AccentText.Render(form.ContainerID),
		strings.Join(lines, "\n"),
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
