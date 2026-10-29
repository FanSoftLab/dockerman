// messages_images.go — handlers for every image-domain message, extracted
// verbatim from Update's type switch. One group method keeps the per-case
// bodies untouched while the dispatch stays thin.

package ui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// handleImageMessages applies an image message and returns follow-up commands.
// A fresh cmds slice is correct because these bodies only ever append.
func (m *Model) handleImageMessages(msg tea.Msg) []tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case docker.ImageHistoryMsg:
		if msg.Err != nil {
			m.notifyError("Cannot load image history: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			if m.imageHistoryCache == nil {
				m.imageHistoryCache = map[string][]domain.ImageHistoryEntry{}
			}
			m.imageHistoryCache[msg.ImageID] = msg.History
			if msg.Silent {
				m.imageHistory = msg.History
				break
			}
			m.statusNotification = fmt.Sprintf("Loaded %d history rows", len(msg.History))
			m.showInspectText("Image History: "+msg.ImageID, imageHistoryText(msg.History))
		}

	case docker.ImageLayersMsg:
		if msg.Err != nil {
			m.notifyError("Cannot load image layers: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			if m.imageLayersCache == nil {
				m.imageLayersCache = map[string][]domain.ImageLayer{}
			}
			m.imageLayersCache[msg.ImageID] = msg.Layers
			m.statusNotification = fmt.Sprintf("Loaded %d layers", len(msg.Layers))
			m.showInspectText("Image Layers: "+msg.ImageID, imageLayersText(msg.Layers))
		}

	case docker.ContainersUsingImageMsg:
		if msg.Err != nil {
			m.notifyError("Cannot load containers using image: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			if m.containersUsingCache == nil {
				m.containersUsingCache = map[string][]domain.ContainerItem{}
			}
			m.containersUsingCache[msg.ImageID] = msg.Items
			m.imageContainers = msg.Items
		}

	case docker.ImageTagMsg:
		if msg.Err != nil {
			m.notifyError("Cannot tag image: " + msg.Err.Error() + ". Verify image name and registry access.")
		} else {
			m.statusNotification = "Image tagged"
			cmds = append(cmds, m.dockerService.FetchImagesCmd())
		}

	case docker.ImagePushMsg:
		if msg.Err != nil {
			m.notifyError("Cannot push image: " + msg.Err.Error() + ". Verify registry credentials and network.")
		} else {
			m.statusNotification = "Push complete"
		}

	case docker.ImageSearchMsg:
		if msg.Err != nil {
			m.notifyError("Cannot search images: " + msg.Err.Error() + ". Check registry connectivity.")
		} else {
			m.statusNotification = fmt.Sprintf("Found %d results", len(msg.Results))
			m.imageSearchResults = msg.Results
			m.imageSearchSel = 0
			// Keep the modal open so a result can be selected and pulled.
			m.activeModal = domain.ModalImageSearch
		}

	case docker.ImageUpdateMsg:
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		if msg.Err != nil {
			m.notifyError("Cannot update images: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.statusNotification = msg.Message
			cmds = append(cmds, m.dockerService.FetchImagesCmd())
			cmds = append(cmds, m.dockerService.FetchDiskUsageCmdForce())
		}

	case docker.ImageRemoveMsg:
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		if msg.Err != nil {
			m.notifyError("Cannot prune images: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.statusNotification = msg.Message
			cmds = append(cmds, m.dockerService.FetchImagesCmd())
			cmds = append(cmds, m.dockerService.FetchDiskUsageCmdForce())
		}

	case docker.ImageDetailMsg:
		if msg.Err != nil {
			m.notifyError("Cannot load image detail: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			if m.imageDetailCache == nil {
				m.imageDetailCache = map[string]domain.ImageDetail{}
			}
			m.imageDetailCache[msg.Detail.ID] = msg.Detail
			if msg.Silent {
				m.imageDetail = msg.Detail
				break
			}
			m.showInspectText("Image: "+orNone(msg.Detail.Tag), imageDetailText(msg.Detail))
		}

	case docker.ImageCompareMsg:
		if msg.Err != nil {
			m.notifyError("Cannot compare images: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.statusNotification = msg.Summary
		}

	}
	return cmds
}
