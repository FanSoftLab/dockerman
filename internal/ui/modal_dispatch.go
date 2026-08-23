// modal_dispatch.go — full-screen rendering for every open modal type.

package ui

import (
	"dockerman/internal/domain"
)

// renderActiveModal renders the full-screen replacement for the currently
// open modal, or "" when none is open so the caller falls through to the main
// layout.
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
		return m.modalView.RenderInspect(m.inspectTitle, m.inspectViewport, m.termWidth, m.termHeight)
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
	case domain.ModalOperation:
		return m.modalView.RenderOperation(m.opLabel, m.opViewport, m.termWidth, m.termHeight)
	case domain.ModalScaleCompose:
		return m.modalView.RenderScaleCompose(m.scaleComposeForm, m.modalInputs, m.termWidth, m.termHeight)
	case domain.ModalEditFile:
		return m.modalView.RenderEditFile(m.editFileForm, m.modalTextArea, m.termWidth, m.termHeight)
	case domain.ModalViewFile:
		return m.modalView.RenderViewFile(m.viewFileModal, m.inspectViewport, m.termWidth, m.termHeight)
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
	case domain.ModalVolumeBrowse:
		return m.modalView.RenderVolumeBrowse(VolumeBrowseView{
			Name:     m.volumeBrowseName,
			Path:     m.volumeBrowsePath,
			Mode:     m.volumeBrowseModeLabel(),
			Note:     m.volumeBrowseNote,
			Hint:     m.volumeBrowseHint(),
			Files:    m.volumeBrowseFiles,
			Selected: m.volumeBrowseSel,
		}, m.termWidth, m.termHeight)
	case domain.ModalComposeService:
		if m.composeServiceView != nil {
			return m.modalView.RenderComposeService(*m.composeServiceView, m.composeServiceSel, m.termWidth, m.termHeight)
		}
	case domain.ModalLogFilter:
		return m.modalView.RenderLogFilter(m.logFilterForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)
	case domain.ModalEventsFilter:
		return m.modalView.RenderEventsFilter(m.eventsFilterForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)
	case domain.ModalDiagnosticReport:
		return m.modalView.RenderDiagnosticReport(m.diagnosticReport, m.inspectViewport, m.termWidth, m.termHeight)

	case domain.ModalDiff:
		return m.modalView.RenderDiff(m.diffData, m.termWidth, m.termHeight)
	case domain.ModalEnvManager:
		return m.modalView.RenderEnvManager(m.envManager, m.termWidth, m.termHeight)

	case domain.ModalContexts:
		return m.modalView.RenderContexts(m.contexts, m.contextSel, m.termWidth, m.termHeight)
	case domain.ModalCleanupPolicy:
		return m.modalView.RenderCleanupPolicy(m.cleanupPolicies, m.cleanupPolicySel, m.diskUsage, m.termWidth, m.termHeight)
	}
	return ""
}
