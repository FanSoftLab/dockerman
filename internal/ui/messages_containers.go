// messages_containers.go — handlers for container-domain messages, moved
// verbatim from Update's scattered cases into one group handler.

package ui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// handleContainerMessages applies a container message and returns follow-up
// commands.
func (m *Model) handleContainerMessages(msg tea.Msg) []tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case docker.ContainerActionMsg:
		if msg.Err != nil {
			m.notifyError(fmt.Sprintf("%s failed: %s", msg.Action, msg.Err.Error()))
		} else {
			m.statusNotification = msg.Message
		}
		cmds = append(cmds, m.refreshCurrentSectionCmd())

	case docker.ContainerDetailMsg:
		if msg.Err == nil {
			m.containerDetail = msg.Detail
			m.containerDetailID = msg.Detail.ID
		}

	case docker.ContainerTopLoadedMsg:
		if msg.Err == nil {
			m.activeProcesses = msg.Processes
			if m.selectedProcIdx >= len(m.activeProcesses) {
				m.selectedProcIdx = len(m.activeProcesses) - 1
			}
			if m.selectedProcIdx < 0 {
				m.selectedProcIdx = 0
			}
		}

	case docker.ContainersStatsLoadedMsg:
		if msg.Err == nil {
			m.composeContainerStats = msg.Stats
		}

	case docker.AllContainerStatsLoadedMsg:
		if msg.Err == nil {
			m.allContainerCPU = msg.TotalCPUPercent
			m.allContainerMemUsage = msg.TotalMemoryUsage
			m.allContainerMemLimit = msg.TotalMemoryLimit
			m.allContainerRunning = msg.RunningCount
		}

	case docker.ContainerStatsLoadedMsg:
		if msg.Err == nil {
			m.activeStats = msg.Stats
			m.recordContainerSample(msg.ContainerID, msg.Stats)
		}

	case docker.ContainersLoadedMsg:
		if msg.Err != nil {
			m.markListError(domain.SectionContainers, msg.Err.Error())
			m.notifyError("Cannot load containers: " + msg.Err.Error() + ". Check daemon connection.")
		} else {
			m.markListLoaded(domain.SectionContainers)
			// Preserve already-loaded per-container details (e.g. Env) that are
			// not part of the lightweight list payload, keyed by container ID,
			// so a refresh doesn't wipe data the user is currently viewing.
			oldEnv := make(map[string][]string, len(m.containers))
			for _, c := range m.containers {
				oldEnv[c.ID] = c.Env
			}
			m.containers = msg.Containers
			for i := range m.containers {
				if env, ok := oldEnv[m.containers[i].ID]; ok {
					m.containers[i].Env = env
				}
			}
			m.applySort(domain.SectionContainers)
			// selectedIdx is shared across sections. Only clamp/sync when the
			// user is actually on Containers — otherwise a background refresh
			// (e.g. Diagnostics ListTick fetching containers for orphan counts)
			// would clamp the Actions-hub cursor down to len(containers).
			if m.currentSection == domain.SectionContainers {
				m.syncContainerSelection()
				m.clampSelection(len(m.containers))
				if m.reloadTabOnList {
					cmds = append(cmds, m.loadContainerTabContent(true))
				}
			}
			m.reloadTabOnList = false
			m.updateCounts()
			m.markDirty()
		}

	case docker.ContainerEnvLoadedMsg:
		if msg.Err == nil {
			for i := range m.containers {
				if m.containers[i].ID == msg.ContainerID {
					m.containers[i].Env = msg.Env
					break
				}
			}
			m.envManagerEnvLoaded(msg.ContainerID, msg.Env)
		}
	}
	return cmds
}
