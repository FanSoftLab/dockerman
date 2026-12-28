// modal_dispatch.go — modal rendering for every open modal type.

package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"dockerman/internal/domain"
)

// renderActiveModal returns the modal box content (not full-screen) for the
// currently open modal, or "" when none is open.
func (m *Model) renderActiveModal() string {
	switch m.activeModal {
	case domain.ModalConfirm:
		return m.modalView.RenderConfirm(m.confirmData, m.termWidth, m.termHeight)
	case domain.ModalRunContainer:
		return m.modalView.RenderRunContainer(m.runForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalCreateNetwork:
		return m.modalView.RenderCreateNetwork(m.createNetForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalCreateVolume:
		return m.modalView.RenderCreateVolume(m.createVolForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalInspect:
		return m.modalView.RenderInspect(m.inspectTitle, &m.inspectViewport, m.termWidth, m.termHeight)
	case domain.ModalLimits:
		return m.modalView.RenderLimits(m.limitsForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalSaveLog:
		return m.modalView.RenderSaveLog(m.saveLogForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalPullImage:
		return m.modalView.RenderPullImage(m.pullImageForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalDockerfile:
		return m.modalView.RenderDockerfilePrompt(m.dockerfilePath, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalAlerts:
		return m.modalView.RenderAlerts(m.alertFields, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalScaleCompose:
		return m.modalView.RenderScaleCompose(m.scaleComposeForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalEditFile:
		return m.modalView.RenderEditFile(m.editFileForm, m.modalTextArea, m.termWidth, m.termHeight)
	case domain.ModalViewFile:
		return m.modalView.RenderViewFile(m.viewFileModal, &m.inspectViewport, m.termWidth, m.termHeight)
	case domain.ModalMoveFile:
		return m.modalView.RenderMoveFile(m.moveFileForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalEditEnv:
		return m.modalView.RenderEditEnv(m.editEnvForm, m.modalTextArea, m.termWidth, m.termHeight)
	case domain.ModalSelectContainer:
		return m.modalView.RenderSelectContainer(m.containers, m.modalContainerSelect, m.termWidth, m.termHeight)
	case domain.ModalCleanup:
		return m.modalView.RenderCleanup(m.cleanupForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)

	case domain.ModalRenameContainer:
		return m.modalView.RenderRenameContainer(m.renameForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalCommitContainer:
		return m.modalView.RenderCommitContainer(m.commitForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalImageTag:
		return m.modalView.RenderImageTag(m.imageTagForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalImagePush:
		return m.modalView.RenderImagePush(m.imagePushForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalImageSearch:
		return m.modalView.RenderImageSearch(m.imageSearchForm, m.modalInputs, m.imageSearchResults, m.imageSearchSel, m.termWidth, m.termHeight)
	case domain.ModalConnectivity:
		return m.modalView.RenderConnectivity(m.connectivityNetwork, m.connectivitySource, m.connectivityResults, m.termWidth, m.termHeight)
	case domain.ModalOrphanVolumes:
		return m.modalView.RenderOrphanVolumes(m.orphanVolumes, m.orphanSel, m.orphanSelected, m.termWidth, m.termHeight)
	case domain.ModalComposeService:
		if m.composeServiceView != nil {
			return m.modalView.RenderComposeService(*m.composeServiceView, m.composeServiceSel, m.termWidth, m.termHeight)
		}
	case domain.ModalLogFilter:
		return m.modalView.RenderLogFilter(m.logFilterForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)
	case domain.ModalEventsFilter:
		return m.modalView.RenderEventsFilter(m.eventsFilterForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)
	case domain.ModalDiagnosticReport:
		return m.modalView.RenderDiagnosticReport(m.diagnosticReport, &m.inspectViewport, m.termWidth, m.termHeight)
	case domain.ModalDiff:
		return m.modalView.RenderDiff(m.diffData, m.termWidth, m.termHeight)
	case domain.ModalEnvManager:
		return m.modalView.RenderEnvManager(m.envManager, m.termWidth, m.termHeight)
	case domain.ModalContexts:
		return m.modalView.RenderContexts(m.contexts, m.contextSel, m.termWidth, m.termHeight)
	case domain.ModalTasks:
		return m.modalView.RenderTasks(m.ops, m.taskSel, m.termWidth, m.termHeight)
	case domain.ModalCleanupPolicy:
		return m.modalView.RenderCleanupPolicy(m.cleanupPolicies, m.cleanupPolicySel, m.diskUsage, m.termWidth, m.termHeight)
	case domain.ModalHelp:
		return m.modalView.RenderHelp(m.inspectTitle, &m.inspectViewport, m.termWidth, m.termHeight)
	}
	return ""
}

// composeModal overlays a centered modal box onto base (the already-rendered
// main layout) without wiping the underlying interface. The area around the
// dialog keeps showing the live UI so the modal reads as a floating panel.
func (m *Model) composeModal(base, modal string) string {
	if modal == "" || m.termWidth <= 0 || m.termHeight <= 0 {
		return base
	}

	baseLines := strings.Split(base, "\n")
	for len(baseLines) < m.termHeight {
		baseLines = append(baseLines, "")
	}
	if len(baseLines) > m.termHeight {
		baseLines = baseLines[:m.termHeight]
	}

	// Soft-dim the backdrop so the modal stands out while the UI remains visible.
	// Pad every line to termWidth so replaceDisplayRange can address any column.
	dim := lipgloss.NewStyle().Foreground(ColorMuted).Faint(true)
	for i, line := range baseLines {
		plain := plainVisible(line)
		runes := []rune(plain)
		if len(runes) > m.termWidth {
			runes = runes[:m.termWidth]
		}
		for len(runes) < m.termWidth {
			runes = append(runes, ' ')
		}
		baseLines[i] = dim.Render(string(runes))
	}

	mw := lipgloss.Width(modal)
	mh := lipgloss.Height(modal)
	if mw > m.termWidth {
		mw = m.termWidth
	}
	if mh > m.termHeight {
		mh = m.termHeight
	}
	left := (m.termWidth - mw) / 2
	top := (m.termHeight - mh) / 2
	if left < 0 {
		left = 0
	}
	if top < 0 {
		top = 0
	}

	modalLines := strings.Split(modal, "\n")
	for i := 0; i < len(modalLines) && top+i < len(baseLines); i++ {
		ml := modalLines[i]
		w := lipgloss.Width(ml)
		if w <= 0 {
			w = mw
			ml = strings.Repeat(" ", w)
		}
		end := left + w
		if end > m.termWidth {
			end = m.termWidth
		}
		baseLines[top+i] = replaceDisplayRange(baseLines[top+i], left, end, ml)
	}
	return strings.Join(baseLines, "\n")
}

// plainVisible strips ANSI escapes, returning only the visible characters.
func plainVisible(s string) string {
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(runes); {
		if n := isANSIEscape(runes, i); n > 0 {
			i += n
			continue
		}
		b.WriteRune(runes[i])
		i++
	}
	return b.String()
}
