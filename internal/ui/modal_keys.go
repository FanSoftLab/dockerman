// modal_keys.go — keyboard handling while a modal is open: form fields,
// text areas, and per-modal shortcut dispatch.

package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

func (m *Model) handleFormModalKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "tab", "down":
		if len(m.modalInputs) > 0 {
			m.modalInputs[m.formActiveField].Blur()
			m.formActiveField = (m.formActiveField + 1) % len(m.modalInputs)
			m.modalInputs[m.formActiveField].Focus()
		}
		return nil
	case "up":
		if len(m.modalInputs) > 0 {
			m.modalInputs[m.formActiveField].Blur()
			m.formActiveField = (m.formActiveField - 1 + len(m.modalInputs)) % len(m.modalInputs)
			m.modalInputs[m.formActiveField].Focus()
		}
		return nil
	case "enter":
		m.syncInputsToForm()
		return m.submitModal()
	case "esc":
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.lastModalInit = domain.ModalNone
		return nil
	default:
		if len(m.modalInputs) > 0 {
			var cmd tea.Cmd
			m.modalInputs[m.formActiveField], cmd = m.modalInputs[m.formActiveField].Update(msg)
			m.syncInputsToForm()
			return cmd
		}
		return nil
	}
}

func (m *Model) handleTextAreaModalKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()
	switch key {
	case "ctrl+s":
		// Save: Enter must remain a newline inside the editor.
		return m.submitTextArea()
	case "ctrl+enter":
		// Optional alternate save binding for muscle memory.
		return m.submitTextArea()
	}
	// All other keys (including Enter) go to the textarea so newlines,
	// movement, delete, etc. work as expected.
	var cmd tea.Cmd
	m.modalTextArea, cmd = m.modalTextArea.Update(msg)
	return cmd
}

// focusModalField blurs all inputs and focuses the one at index i. It lazily
// initializes the inputs if the modal was just opened.
func (m *Model) focusModalField(i int) {
	if i < 0 {
		return
	}
	if m.lastModalInit != m.activeModal {
		m.initModalInputs()
	}
	if i >= len(m.modalInputs) {
		return
	}
	for j := range m.modalInputs {
		m.modalInputs[j].Blur()
	}
	m.formActiveField = i
	m.modalInputs[i].Focus()
}

// handleMouseMsg routes mouse input to the appropriate UI region. The
// container/list layout is fixed: terminal row 0 is the app header, row 1 the
// panel borders, row 2 the first content line. For container tabs the content
// starts with the tab bar (row 2) + a blank margin (row 3) + the table header
// (rows 4-5), so data rows begin at terminal row 6. Plain list sections
// (images/networks/volumes/compose) have no tab bar, so their data rows begin
// at row 4.

func (m *Model) handleModalKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()

	if key == "esc" {
		// A sub-prompt of the env manager cancels itself first, so Esc does not
		// throw away the whole working set.
		if m.activeModal == domain.ModalEnvManager && m.envManager.Mode != EnvInputNone {
			m.envManager.Mode = EnvInputNone
			m.envManager.Input = ""
			return nil
		}
		prev := m.activeModal
		m.activeModal = domain.ModalNone
		m.modalInputs = nil
		m.modalTextArea = textarea.Model{}
		m.lastModalInit = domain.ModalNone
		m.returnToVolumeBrowse(prev)
		return nil
	}

	if m.isTextInputModal() {
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		return m.handleFormModalKeys(msg)
	}
	if m.isTextAreaModal() {
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		return m.handleTextAreaModalKeys(msg)
	}

	switch m.activeModal {
	case domain.ModalConfirm:
		switch key {
		case "left", "h", "right", "l", "tab", "shift+tab":
			if m.confirmData.ActiveButton == 0 {
				m.confirmData.ActiveButton = 1
			} else {
				m.confirmData.ActiveButton = 0
			}
		case "n":
			m.confirmData.ActiveButton = 1
			m.activeModal = domain.ModalNone
		case "y":
			// Absolute confirm verb: works regardless of which button is
			// focused, so Esc/←-then-Enter stays the safe cancel path.
			m.activeModal = domain.ModalNone
			return m.executeConfirmAction()
		case "enter":
			// Enter activates the focused button.
			if m.confirmData.ActiveButton == 1 {
				m.activeModal = domain.ModalNone
				return nil
			}
			m.activeModal = domain.ModalNone
			return m.executeConfirmAction()
		case " ":
			// Toggle "Apply to all" for batch overwrite
			if m.confirmData.Action == domain.ActionOverwriteBatch {
				m.confirmData.ApplyToAll = !m.confirmData.ApplyToAll
			}
		}

	case domain.ModalSelectContainer:
		switch key {
		case "up", "k":
			if m.modalContainerSelect > 0 {
				m.modalContainerSelect--
			}
		case "down", "j":
			if m.modalContainerSelect < len(m.containers)-1 {
				m.modalContainerSelect++
			}
		case "enter":
			m.selectedIdx = m.modalContainerSelect
			if m.selectedIdx >= 0 && m.selectedIdx < len(m.containers) {
				m.selectedContainerID = m.containers[m.selectedIdx].ID
			}
			m.activeModal = domain.ModalNone
			return m.loadContainerTabContentCmd()
		}

	case domain.ModalCleanup:
		// Text fields 0..4; checkboxes follow. Buildx scopes hidden without buildx.
		const textN = 5
		totalN := 12 // 5 text + 6 base scopes + compose
		if docker.SupportsBuildx() {
			totalN = 14 // + 2 buildx scopes
		}
		switch key {
		case "tab", "down":
			if m.formActiveField < textN && len(m.modalInputs) > 0 {
				m.modalInputs[m.formActiveField].Blur()
			}
			m.formActiveField = (m.formActiveField + 1) % totalN
			if m.formActiveField < textN {
				m.focusModalField(m.formActiveField)
			}
		case "up":
			if m.formActiveField < textN && len(m.modalInputs) > 0 {
				m.modalInputs[m.formActiveField].Blur()
			}
			m.formActiveField = (m.formActiveField + totalN - 1) % totalN
			if m.formActiveField < textN {
				m.focusModalField(m.formActiveField)
			}
		case "enter":
			if m.formActiveField < textN {
				m.syncInputsToForm()
			}
			return m.executeCleanup()
		case "esc":
			m.activeModal = domain.ModalNone
			m.modalInputs = nil
			m.lastModalInit = domain.ModalNone
			return nil
		case " ":
			if m.formActiveField >= textN {
				m.toggleCleanupField()
			} else if len(m.modalInputs) > 0 {
				m.updateFormField(&m.cleanupForm.Until, &m.cleanupForm.BuildCacheMaxAge, &m.cleanupForm.LabelFilter, &m.cleanupForm.ReservedSpace, &m.cleanupForm.ProjectName, " ", false)
			}
		default:
			if len([]rune(key)) == 1 && m.formActiveField < textN {
				if len(m.modalInputs) > 0 {
					var cmd tea.Cmd
					m.modalInputs[m.formActiveField], cmd = m.modalInputs[m.formActiveField].Update(msg)
					m.syncInputsToForm()
					return cmd
				}
			}
		}

	case domain.ModalInspect, domain.ModalViewFile:
		if key == "q" || key == "esc" {
			prev := m.activeModal
			m.activeModal = domain.ModalNone
			m.returnToVolumeBrowse(prev)
			return nil
		}
		if key == "s" || key == "S" {
			// Save Dockerfile or Compose file
			return m.openSaveDockerfileComposePrompt()
		}
		var vpCmd tea.Cmd
		m.inspectViewport, vpCmd = m.inspectViewport.Update(msg)
		return vpCmd

	case domain.ModalHelp:
		if key == "q" || key == "esc" || key == "?" {
			m.activeModal = domain.ModalNone
			return nil
		}
		if key == "ctrl+k" {
			m.activeModal = domain.ModalNone
			m.togglePalette()
			return nil
		}
		var vpCmd tea.Cmd
		m.inspectViewport, vpCmd = m.inspectViewport.Update(msg)
		return vpCmd

	case domain.ModalConnectivity:
		if key == "q" || key == "esc" {
			m.activeModal = domain.ModalNone
		}
		return nil

	case domain.ModalDiagnosticReport:
		switch key {
		case "q", "esc":
			m.activeModal = domain.ModalNone
			return nil
		case "s":
			// Ask for the destination path (default ~/dockerman-diagnostic-*.txt)
			// instead of writing silently.
			return m.openSaveReportPrompt()
		case "S":
			// Quick save straight to the default path.
			m.activeModal = domain.ModalNone
			return m.saveDiagnosticReportCmd()
		}
		var vpCmd tea.Cmd
		m.inspectViewport, vpCmd = m.inspectViewport.Update(msg)
		return vpCmd

	case domain.ModalDiff:
		return m.handleDiffKeys(key)

	case domain.ModalEnvManager:
		return m.handleEnvManagerKeys(msg)

	case domain.ModalOrphanVolumes:
		switch key {
		case "up", "k":
			if m.orphanSel > 0 {
				m.orphanSel--
			}
		case "down", "j":
			if m.orphanSel < len(m.orphanVolumes)-1 {
				m.orphanSel++
			}
		case " ":
			if m.orphanSelected == nil {
				m.orphanSelected = map[int]bool{}
			}
			m.orphanSelected[m.orphanSel] = !m.orphanSelected[m.orphanSel]
		case "a":
			if m.orphanSelected == nil {
				m.orphanSelected = map[int]bool{}
			}
			// Toggle the whole set: select all, or clear when already complete.
			allMarked := len(m.orphanSelected) > 0
			for i := range m.orphanVolumes {
				if !m.orphanSelected[i] {
					allMarked = false
					break
				}
			}
			for i := range m.orphanVolumes {
				m.orphanSelected[i] = !allMarked
			}
		case "b":
			// Browse is reachable from the orphan list as well as the Volumes
			// section, so a volume can be inspected before it is removed.
			// It lands on the Files workspace tab like every other entry point.
			if m.orphanSel >= 0 && m.orphanSel < len(m.orphanVolumes) {
				name := m.orphanVolumes[m.orphanSel].Name
				m.activeModal = domain.ModalNone
				m.switchSection(domain.SectionVolumes)
				m.currentFocus = domain.FocusWorkspace
				for i := range m.volumes {
					if m.volumes[i].Name == name {
						m.selectedIdx = i
						break
					}
				}
				m.volumeTab = domain.VolumeTabFiles
				return m.loadVolumeTabContentCmd()
			}
			m.statusNotification = "No orphan volume selected"
			return nil
		case "B", "Z", "X":
			if cmd := m.orphanVolumeDataAction(key); cmd != nil {
				return cmd
			}
			return nil
		case "r", "enter":
			names := m.markedOrphanNames()
			if len(names) == 0 {
				m.statusNotification = "No orphan volumes selected"
				return nil
			}
			m.openConfirm(domain.ConfirmModalData{
				Title:       "Remove Orphan Volumes",
				Message:     fmt.Sprintf("Remove %d orphan volume(s)? This deletes their data permanently.", len(names)),
				Action:      domain.ActionRemoveVolume,
				TargetID:    strings.Join(names, ","),
				TargetName:  fmt.Sprintf("%d orphan volume(s)", len(names)),
				IsDangerous: true,
				Risk:        domain.RiskAggressive,
				ShowRisk:    true,
				WhatFrees:   "Volumes that no container mounts, and all data inside them.",
				WhatKeeps:   "Every volume still mounted by a container.",
			})
		}
		return nil

	case domain.ModalComposeService:
		switch key {
		case "q", "esc":
			m.activeModal = domain.ModalNone
			m.composeServiceView = nil
		case "up", "k":
			if m.composeServiceSel > 0 {
				m.composeServiceSel--
			}
		case "down", "j":
			if m.composeServiceView != nil && m.composeServiceSel < len(m.composeServiceView.Services)-1 {
				m.composeServiceSel++
			}
		}
		return nil

	case domain.ModalContexts:
		switch key {
		case "q", "esc":
			m.activeModal = domain.ModalNone
		case "up", "k":
			if m.contextSel > 0 {
				m.contextSel--
			}
		case "down", "j":
			if m.contextSel < len(m.contexts)-1 {
				m.contextSel++
			}
		case "r":
			return m.dockerService.ListDockerContextsCmd()
		case "enter":
			if m.contextSel >= 0 && m.contextSel < len(m.contexts) {
				m.activeModal = domain.ModalNone
				m.statusNotification = "Switching to context " + m.contexts[m.contextSel].Name
				return m.dockerService.ConnectContextCmd(m.contexts[m.contextSel].Name)
			}
		}
		return nil

	case domain.ModalCleanupPolicy:
		switch key {
		case "q", "esc":
			m.activeModal = domain.ModalNone
		case "up", "k":
			if m.cleanupPolicySel > 0 {
				m.cleanupPolicySel--
			}
		case "down", "j":
			if m.cleanupPolicySel < len(m.cleanupPolicies)-1 {
				m.cleanupPolicySel++
			}
		case " ":
			if m.cleanupPolicySel >= 0 && m.cleanupPolicySel < len(m.cleanupPolicies) {
				m.cleanupPolicies[m.cleanupPolicySel].Enabled = !m.cleanupPolicies[m.cleanupPolicySel].Enabled
				m.savePrefs()
			}
		case "s":
			if m.cleanupPolicySel >= 0 && m.cleanupPolicySel < len(m.cleanupPolicies) {
				p := &m.cleanupPolicies[m.cleanupPolicySel]
				p.Scheduled = !p.Scheduled
				m.savePrefs()
				if p.Scheduled && !p.Enabled {
					m.statusNotification = "Schedule set for '" + p.Name + "', but the policy is disabled. Press Space to enable it"
				} else if p.Scheduled {
					m.statusNotification = "Scheduled cleanup ENABLED for '" + p.Name + "' (runs automatically)"
				} else {
					m.statusNotification = "Scheduled cleanup disabled for '" + p.Name + "'"
				}
			}
		case "r":
			if m.cleanupPolicySel >= 0 && m.cleanupPolicySel < len(m.cleanupPolicies) {
				p := m.cleanupPolicies[m.cleanupPolicySel]
				est := domain.EstimateCleanupBytes(m.diskUsage, p)
				m.openConfirm(domain.ConfirmModalData{
					Title:       "Run cleanup policy: " + p.Name,
					Message:     fmt.Sprintf("Reclaimable space: up to %s.\n\nThis will prune resources per the policy. This action cannot be undone.", humanBytes(est)),
					Action:      domain.ActionRunCleanupPolicy,
					TargetID:    p.ID,
					TargetName:  p.Name,
					IsDangerous: true,
					Risk:        domain.RiskAggressive,
					ShowRisk:    true,
					WhatFrees:   "Resources matched by the policy (up to " + humanBytes(est) + ").",
					WhatKeeps:   "Everything else, including images within the age and count limits of the policy.",
				})
			}
		}
		return nil

	case domain.ModalImageSearch:
		// The search term is a text field, but the results list below it needs
		// its own navigation, so this modal handles keys itself.
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		switch key {
		case "esc":
			m.closeFormModal()
			return nil
		case "up":
			if m.imageSearchSel > 0 {
				m.imageSearchSel--
			}
			return nil
		case "down":
			if m.imageSearchSel < len(m.imageSearchResults)-1 {
				m.imageSearchSel++
			}
			return nil
		case "enter":
			m.syncInputsToForm()
			if len(m.imageSearchResults) > 0 && m.imageSearchSel < len(m.imageSearchResults) {
				// Enter on a result pulls it.
				ref := m.imageSearchResults[m.imageSearchSel].Name
				m.closeFormModal()
				m.imageSearchResults = nil
				return tea.Batch(
					m.startOp("Pulling "+ref),
					m.dockerService.PullImageCmd(domain.PullImageForm{ImageName: ref}),
				)
			}
			term := strings.TrimSpace(m.imageSearchForm.Term)
			if term == "" {
				return nil
			}
			m.imageSearchSel = 0
			return tea.Batch(m.startOp("Searching Docker Hub for "+term), m.dockerService.ImageSearchCmd(term))
		default:
			if len(m.modalInputs) > 0 {
				var cmd tea.Cmd
				m.modalInputs[m.formActiveField], cmd = m.modalInputs[m.formActiveField].Update(msg)
				m.syncInputsToForm()
				return cmd
			}
			return nil
		}

	case domain.ModalEditEnv:
		switch key {
		case "enter":
			// Persist the edited environment variables to a <container>.env file
			// on disk (the in-memory copy is overwritten by the next refresh).
			m.activeModal = domain.ModalNone
			if len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				fileName := fmt.Sprintf("%s.env", c.Name)
				if err := writePrivateFile(fileName, []byte(strings.TrimSpace(m.editEnvForm.EnvContent))); err != nil {
					return func() tea.Msg {
						return docker.ActionResultMsg{Err: fmt.Errorf("failed to save env: %w", err)}
					}
				}
				return func() tea.Msg {
					return docker.ActionResultMsg{Message: "Environment saved to " + fileName}
				}
			}
			return func() tea.Msg {
				return docker.ActionResultMsg{Message: "No container selected; environment not saved"}
			}
		case "ctrl+enter":
			// Insert newline at cursor position
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos > len(content) {
				m.editEnvForm.CursorPos = len(content)
			}
			before := string(content[:m.editEnvForm.CursorPos])
			after := string(content[m.editEnvForm.CursorPos:])
			m.editEnvForm.EnvContent = before + "\n" + after
			m.editEnvForm.CursorPos++
		case "backspace":
			// Delete character before cursor
			if m.editEnvForm.CursorPos > 0 {
				content := []rune(m.editEnvForm.EnvContent)
				if m.editEnvForm.CursorPos > len(content) {
					m.editEnvForm.CursorPos = len(content)
				}
				before := string(content[:m.editEnvForm.CursorPos-1])
				after := string(content[m.editEnvForm.CursorPos:])
				m.editEnvForm.EnvContent = before + after
				m.editEnvForm.CursorPos--
			}
		case "delete":
			// Delete character at cursor
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos < len(content) {
				before := string(content[:m.editEnvForm.CursorPos])
				after := string(content[m.editEnvForm.CursorPos+1:])
				m.editEnvForm.EnvContent = before + after
			}
		case "left":
			// Move cursor left
			if m.editEnvForm.CursorPos > 0 {
				m.editEnvForm.CursorPos--
			}
		case "right":
			// Move cursor right
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos < len(content) {
				m.editEnvForm.CursorPos++
			}
		case "up":
			// Move cursor up one line
			m.editEnvForm.CursorPos = m.getCursorPosUp(m.editEnvForm.EnvContent, m.editEnvForm.CursorPos)
		case "down":
			// Move cursor down one line
			m.editEnvForm.CursorPos = m.getCursorPosDown(m.editEnvForm.EnvContent, m.editEnvForm.CursorPos)
		case "home":
			// Move cursor to beginning of line
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos > len(content) {
				m.editEnvForm.CursorPos = len(content)
			}
			// Find beginning of current line
			lineStart := m.getLineStart(m.editEnvForm.EnvContent, m.editEnvForm.CursorPos)
			m.editEnvForm.CursorPos = lineStart
		case "end":
			// Move cursor to end of line
			content := []rune(m.editEnvForm.EnvContent)
			if m.editEnvForm.CursorPos > len(content) {
				m.editEnvForm.CursorPos = len(content)
			}
			// Find end of current line
			lineEnd := m.getLineEnd(m.editEnvForm.EnvContent, m.editEnvForm.CursorPos)
			m.editEnvForm.CursorPos = lineEnd
		default:
			if isTextInputMsg(msg) {
				// Insert character at cursor position
				content := []rune(m.editEnvForm.EnvContent)
				if m.editEnvForm.CursorPos > len(content) {
					m.editEnvForm.CursorPos = len(content)
				}
				before := string(content[:m.editEnvForm.CursorPos])
				after := string(content[m.editEnvForm.CursorPos:])
				m.editEnvForm.EnvContent = before + key + after
				m.editEnvForm.CursorPos++
			}
		}

	case domain.ModalEditFile:
		if key == "enter" {
			m.activeModal = domain.ModalNone
			cID := ""
			if m.editFileForm.IsContainer && len(m.containers) > m.selectedIdx {
				cID = m.containers[m.selectedIdx].ID
			}
			return m.dockerService.SaveFileContentCmd(m.editFileForm.FilePath, m.editFileForm.Content, m.editFileForm.IsContainer, cID)
		} else if key == "backspace" {
			if len(m.editFileForm.Content) > 0 {
				m.editFileForm.Content = m.editFileForm.Content[:len(m.editFileForm.Content)-1]
			}
		} else if isTextInputMsg(msg) {
			m.editFileForm.Content += key
		}

	case domain.ModalMoveFile:
		if key == "enter" {
			m.activeModal = domain.ModalNone
			return m.dockerService.RenameLocalPathCmd(normalizeUserPath(m.moveFileForm.OldPath), m.moveFileForm.NewName)
		} else if key == "backspace" {
			if len(m.moveFileForm.NewName) > 0 {
				m.moveFileForm.NewName = m.moveFileForm.NewName[:len(m.moveFileForm.NewName)-1]
			}
		} else if isTextInputMsg(msg) {
			m.moveFileForm.NewName += key
		}

	case domain.ModalLimits:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.UpdateContainerLimitsCmd(m.limitsForm, m.systemStats.TotalMemory)
		case "backspace":
			m.updateFormField(&m.limitsForm.CPUInput, &m.limitsForm.MemoryInput, nil, nil, nil, "", true)
		default:
			if isTextInputMsg(msg) {
				m.updateFormField(&m.limitsForm.CPUInput, &m.limitsForm.MemoryInput, nil, nil, nil, key, false)
			}
		}

	case domain.ModalSaveLog:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = domain.ModalNone
			expandedDir := normalizeUserPath(m.saveLogForm.Directory)
			expandedFileName := normalizeUserPath(m.saveLogForm.FileName)
			fullPath := filepath.Join(expandedDir, expandedFileName)

			// Check if this is a Dockerfile/Compose file save
			if strings.HasPrefix(m.pendingViewOp, "save_") {
				saveType := "dockerfile"
				if strings.Contains(m.pendingViewOp, "compose") || strings.Contains(m.pendingViewOp, ".yml") {
					saveType = "compose"
				}
				m.pendingViewOp = ""
				if saveType == "compose" {
					return m.dockerService.SaveComposeFileCmd(m.inspectContent, fullPath)
				}
				return m.dockerService.SaveDockerfileCmd(m.inspectContent, fullPath)
			}

			// Original log/.env/report save logic
			switch m.saveLogForm.Kind {
			case saveKindEnv:
				return WriteEnvFileCmd(fullPath, m.envVarsForSave(m.saveLogForm.ContainerID))
			case saveKindReport:
				return m.saveReportToPathCmd(fullPath)
			}
			return m.dockerService.SaveContainerLogsToFileCmd(m.saveLogForm.ContainerID, fullPath)
		case "backspace":
			m.updateFormField(&m.saveLogForm.Directory, &m.saveLogForm.FileName, nil, nil, nil, "", true)
		default:
			if isTextInputMsg(msg) {
				m.updateFormField(&m.saveLogForm.Directory, &m.saveLogForm.FileName, nil, nil, nil, key, false)
			}
		}

	case domain.ModalPullImage:
		switch key {
		case "enter":
			m.activeModal = domain.ModalNone
			cmds := []tea.Cmd{
				m.startOp(fmt.Sprintf("Pulling image '%s'", m.pullImageForm.ImageName)),
				m.dockerService.PullImageCmd(m.pullImageForm),
			}
			return tea.Batch(cmds...)
		case "backspace":
			m.updateFormField(&m.pullImageForm.ImageName, nil, nil, nil, nil, "", true)
		default:
			if isTextInputMsg(msg) {
				m.updateFormField(&m.pullImageForm.ImageName, nil, nil, nil, nil, key, false)
			}
		}

	case domain.ModalScaleCompose:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.ScaleComposeServiceCmd(m.scaleComposeForm)
		case "backspace":
			m.updateFormField(&m.scaleComposeForm.ServiceName, &m.scaleComposeForm.Replicas, nil, nil, nil, "", true)
		default:
			if isTextInputMsg(msg) {
				m.updateFormField(&m.scaleComposeForm.ServiceName, &m.scaleComposeForm.Replicas, nil, nil, nil, key, false)
			}
		}

	case domain.ModalRunContainer:
		switch key {
		case "tab", "down":
			m.formActiveField = (m.formActiveField + 1) % 5
		case "up":
			m.formActiveField = (m.formActiveField + 4) % 5
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.RunContainerCmd(m.runForm)
		case "backspace":
			m.updateFormField(&m.runForm.ImageName, &m.runForm.ContainerName, &m.runForm.PortBindings, &m.runForm.EnvVars, &m.runForm.VolumeMount, "", true)
		default:
			char := key
			if key == "space" {
				char = " "
			}
			if len([]rune(char)) == 1 {
				m.updateFormField(&m.runForm.ImageName, &m.runForm.ContainerName, &m.runForm.PortBindings, &m.runForm.EnvVars, &m.runForm.VolumeMount, char, false)
			}
		}

	case domain.ModalCreateNetwork:
		switch key {
		case "tab", "down":
			m.formActiveField = (m.formActiveField + 1) % 3
		case "up":
			m.formActiveField = (m.formActiveField + 2) % 3
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.CreateNetworkCmd(m.createNetForm)
		case "backspace":
			m.updateFormField(&m.createNetForm.Name, &m.createNetForm.Driver, &m.createNetForm.Subnet, nil, nil, "", true)
		default:
			char := key
			if key == "space" {
				char = " "
			}
			if len([]rune(char)) == 1 {
				m.updateFormField(&m.createNetForm.Name, &m.createNetForm.Driver, &m.createNetForm.Subnet, nil, nil, char, false)
			}
		}

	case domain.ModalCreateVolume:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = domain.ModalNone
			return m.dockerService.CreateVolumeCmd(m.createVolForm)
		case "backspace":
			m.updateFormField(&m.createVolForm.Name, &m.createVolForm.Driver, nil, nil, nil, "", true)
		default:
			char := key
			if key == "space" {
				char = " "
			}
			if len([]rune(char)) == 1 {
				m.updateFormField(&m.createVolForm.Name, &m.createVolForm.Driver, nil, nil, nil, char, false)
			}
		}
	}

	return nil
}
