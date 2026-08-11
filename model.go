// model.go
package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type TickMsg time.Time

type Model struct {
	dockerService *DockerService
	styles        Styles
	tableView     *TableView
	modalView     *ModalView

	termWidth  int
	termHeight int

	currentSection Section
	currentFocus   FocusArea
	currentTab     ContainerTab

	systemStats SystemStats
	counts      SidebarCounts
	diskUsage   DiskUsageInfo

	containers []ContainerItem
	images     []ImageItem
	networks   []NetworkItem
	volumes    []VolumeItem
	compose    []ComposeStackItem

	selectedIdx     int
	selectedProcIdx int

	activeLogs         string
	logsViewport       viewport.Model
	inspectViewport    viewport.Model
	activeProcesses    []ProcessItem
	activeStats        ContainerRealtimeStats
	localFiles         []FileItem
	containerFiles     []FileItem
	localPath          string
	containerPath      string
	selectedLocalIdx   int
	selectedContIdx    int
	inspectTitle       string
	inspectContent     string
	statusNotification string

	activeModal          ModalType
	confirmData          ConfirmModalData
	runForm              RunContainerForm
	createNetForm        CreateNetworkForm
	createVolForm        CreateVolumeForm
	limitsForm           LimitsForm
	saveLogForm          SaveLogForm
	pullImageForm        PullImageForm
	scaleComposeForm     ScaleComposeForm
	editFileForm         EditFileForm
	viewFileModal        ViewFileModal
	moveFileForm         MoveFileForm
	editEnvForm          EditEnvForm
	modalContainerSelect int
	formActiveField      int

	err error
}

func NewModel() *Model {
	styles := DefaultStyles()
	ds, err := NewDockerService()

	logsVp := viewport.New(80, 20)
	inspectVp := viewport.New(80, 20)

	m := &Model{
		dockerService:   ds,
		styles:          styles,
		tableView:       NewTableView(styles),
		modalView:       NewModalView(styles),
		currentSection:  SectionContainers,
		currentFocus:    FocusWorkspace,
		currentTab:      TabDetails,
		logsViewport:    logsVp,
		inspectViewport: inspectVp,
		localPath:       ".",
		containerPath:   "/",
		runForm:         RunContainerForm{ImageName: "", ContainerName: "", PortBindings: "8080:80"},
		createNetForm:   CreateNetworkForm{Name: "my_network", Driver: "bridge"},
		createVolForm:   CreateVolumeForm{Name: "my_volume", Driver: "local"},
		err:             err,
	}

	return m
}

func (m *Model) Init() tea.Cmd {
	if m.err != nil {
		return nil
	}

	return tea.Batch(
		m.dockerService.FetchSystemStatsCmd(),
		m.dockerService.FetchContainersCmd(),
		m.dockerService.FetchDiskUsageCmd(),
		m.tickEvery(),
	)
}

func (m *Model) tickEvery() tea.Cmd {
	return tea.Every(3*time.Second, func(t time.Time) tea.Msg {
		return TickMsg(t)
	})
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.termWidth = msg.Width
		m.termHeight = msg.Height

		sidebarWidth := 26
		if sidebarWidth > msg.Width/3 {
			sidebarWidth = msg.Width / 3
		}
		if sidebarWidth < 15 {
			sidebarWidth = 15
		}

		wsWidth := msg.Width - sidebarWidth - 2
		if wsWidth < 20 {
			wsWidth = 20
		}

		mainHeight := msg.Height - 3
		if mainHeight < 5 {
			mainHeight = 5
		}

		m.tableView.SetDimensions(wsWidth-2, mainHeight-6)
		m.logsViewport.Width = wsWidth - 4
		m.logsViewport.Height = mainHeight - 8

		m.inspectViewport.Width = msg.Width - 12
		m.inspectViewport.Height = msg.Height - 10

	case TickMsg:
		if m.dockerService != nil {
			cmds = append(cmds, m.dockerService.FetchSystemStatsCmd(), m.refreshCurrentSectionCmd())
			if m.currentSection == SectionContainers {
				cmds = append(cmds, m.loadContainerTabContentCmd())
			}
		}
		cmds = append(cmds, m.tickEvery())

	case SystemStatsMsg:
		if msg.Err != nil {
			m.err = msg.Err
		} else {
			m.systemStats = msg.Stats
			m.counts = msg.Counts
		}

	case DiskUsageMsg:
		if msg.Err == nil {
			m.diskUsage = msg.DiskUsage
		}

	case ContainersLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading containers: " + msg.Err.Error()
		} else {
			m.containers = msg.Containers
			m.clampSelection(len(m.containers))
		}

	case ImagesLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading images: " + msg.Err.Error()
		} else {
			m.images = msg.Images
			m.clampSelection(len(m.images))
		}

	case NetworksLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading networks: " + msg.Err.Error()
		} else {
			m.networks = msg.Networks
			m.clampSelection(len(m.networks))
		}

	case VolumesLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading volumes: " + msg.Err.Error()
		} else {
			m.volumes = msg.Volumes
			m.clampSelection(len(m.volumes))
		}

	case ComposeStacksLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading compose stacks: " + msg.Err.Error()
		} else {
			m.compose = msg.Stacks
			m.clampSelection(len(m.compose))
		}

	case ContainerLogsLoadedMsg:
		if msg.Err == nil {
			m.activeLogs = msg.Logs
			m.logsViewport.SetContent(m.activeLogs)
			m.logsViewport.GotoBottom()
		}

	case ContainerStatsLoadedMsg:
		if msg.Err == nil {
			m.activeStats = msg.Stats
		}

	case ContainerTopLoadedMsg:
		if msg.Err == nil {
			m.activeProcesses = msg.Processes
		}

	case LocalFilesLoadedMsg:
		if msg.Err == nil {
			m.localPath = msg.Path
			m.localFiles = msg.Files
		}

	case ContainerFilesLoadedMsg:
		if msg.Err == nil {
			m.containerPath = msg.Path
			m.containerFiles = msg.Files
		}

	case FileContentLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error reading file: " + msg.Err.Error()
		} else {
			if m.activeModal == ModalEditFile {
				m.editFileForm.Content = msg.Content
			} else {
				m.viewFileModal = ViewFileModal{
					FilePath: msg.FilePath,
					Content:  msg.Content,
				}
				m.inspectViewport.SetContent(msg.Content)
				m.inspectViewport.GotoTop()
				m.activeModal = ModalViewFile
			}
		}

	case InspectLoadedMsg:
		if msg.Err == nil {
			m.inspectTitle = msg.Title
			m.inspectContent = msg.Content
			m.inspectViewport.SetContent(msg.Content)
			m.inspectViewport.GotoTop()
			m.activeModal = ModalInspect
		} else {
			m.statusNotification = "Inspect failed: " + msg.Err.Error()
		}

	case ActionResultMsg:
		if msg.Err != nil {
			m.statusNotification = "Action failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Message
			cmds = append(cmds, m.refreshCurrentSectionCmd())
			if m.currentSection == SectionContainers {
				cmds = append(cmds, m.loadContainerTabContentCmd())
			}
		}

	case tea.KeyMsg:
		if m.activeModal != ModalNone {
			cmd := m.handleModalKeys(msg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}

		if m.currentSection == SectionContainers && m.currentTab == TabLogs && m.currentFocus == FocusWorkspace {
			var vpCmd tea.Cmd
			m.logsViewport, vpCmd = m.logsViewport.Update(msg)
			if vpCmd != nil {
				cmds = append(cmds, vpCmd)
			}
		}

		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit

		case "tab":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneLocal {
					m.currentFocus = FocusFilePaneContainer
				} else {
					m.currentFocus = FocusFilePaneLocal
				}
			} else {
				if m.currentFocus == FocusSidebar {
					m.currentFocus = FocusWorkspace
				} else {
					m.currentFocus = FocusSidebar
				}
			}

		case "1", "2", "3", "4", "5", "6":
			if len(msg.Runes) > 0 {
				idx := int(msg.Runes[0] - '1')
				if idx >= 0 && idx <= 5 {
					m.currentSection = Section(idx)
					m.selectedIdx = 0
					m.currentFocus = FocusWorkspace
					cmds = append(cmds, m.refreshCurrentSectionCmd())
				}
			}

		case "alt+1", "alt+2", "alt+3", "alt+4", "alt+5":
			if m.currentSection == SectionContainers {
				strKey := msg.String()
				if len(strKey) > 0 {
					tabIdx := int(strKey[len(strKey)-1] - '1')
					if tabIdx >= 0 && tabIdx <= 4 {
						m.currentTab = ContainerTab(tabIdx)
						cmds = append(cmds, m.loadContainerTabContentCmd())
					}
				}
			}

		case "o":
			if m.currentSection == SectionContainers && len(m.containers) > 0 {
				m.modalContainerSelect = m.selectedIdx
				m.activeModal = ModalSelectContainer
			}

		case "up", "k":
			if m.currentFocus == FocusSidebar {
				if m.currentSection > SectionContainers {
					m.currentSection--
					m.selectedIdx = 0
					cmds = append(cmds, m.refreshCurrentSectionCmd())
				}
			} else if m.currentFocus == FocusFilePaneLocal {
				if m.selectedLocalIdx > 0 {
					m.selectedLocalIdx--
				}
			} else if m.currentFocus == FocusFilePaneContainer {
				if m.selectedContIdx > 0 {
					m.selectedContIdx--
				}
			} else {
				if m.currentSection == SectionContainers && m.currentTab == TabTop {
					if m.selectedProcIdx > 0 {
						m.selectedProcIdx--
					}
				} else if m.selectedIdx > 0 {
					m.selectedIdx--
					if m.currentSection == SectionContainers {
						cmds = append(cmds, m.loadContainerTabContentCmd())
					}
				}
			}

		case "down", "j":
			if m.currentFocus == FocusSidebar {
				if m.currentSection < SectionSystem {
					m.currentSection++
					m.selectedIdx = 0
					cmds = append(cmds, m.refreshCurrentSectionCmd())
				}
			} else if m.currentFocus == FocusFilePaneLocal {
				if m.selectedLocalIdx < len(m.localFiles)-1 {
					m.selectedLocalIdx++
				}
			} else if m.currentFocus == FocusFilePaneContainer {
				if m.selectedContIdx < len(m.containerFiles)-1 {
					m.selectedContIdx++
				}
			} else {
				if m.currentSection == SectionContainers && m.currentTab == TabTop {
					if m.selectedProcIdx < len(m.activeProcesses)-1 {
						m.selectedProcIdx++
					}
				} else {
					maxLen := m.getCurrentSectionListLength()
					if m.selectedIdx < maxLen-1 {
						m.selectedIdx++
						if m.currentSection == SectionContainers {
							cmds = append(cmds, m.loadContainerTabContentCmd())
						}
					}
				}
			}

		case "enter":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					if f.IsDir {
						m.localPath = filepath.Join(m.localPath, f.Name)
						m.selectedLocalIdx = 0
						cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
					}
				} else if m.currentFocus == FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx {
					f := m.containerFiles[m.selectedContIdx]
					if f.IsDir {
						if f.Name == ".." {
							m.containerPath = filepath.Dir(m.containerPath)
						} else {
							m.containerPath = filepath.Join(m.containerPath, f.Name)
						}
						m.selectedContIdx = 0
						if len(m.containers) > m.selectedIdx {
							c := m.containers[m.selectedIdx]
							cmds = append(cmds, m.dockerService.FetchContainerFilesCmd(c.ID, m.containerPath))
						}
					}
				}
			}

		case "u":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				if len(m.localFiles) > m.selectedLocalIdx {
					lf := m.localFiles[m.selectedLocalIdx]
					localFile := filepath.Join(m.localPath, lf.Name)
					cmds = append(cmds, m.dockerService.UploadToContainerCmd(c.ID, localFile, m.containerPath))
				}
			}

		case "v":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					if !f.IsDir {
						cmds = append(cmds, m.dockerService.ReadFileContentCmd(filepath.Join(m.localPath, f.Name), false, ""))
					}
				} else if m.currentFocus == FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
					f := m.containerFiles[m.selectedContIdx]
					if !f.IsDir {
						c := m.containers[m.selectedIdx]
						cmds = append(cmds, m.dockerService.ReadFileContentCmd(filepath.Join(m.containerPath, f.Name), true, c.ID))
					}
				}
			}

		case "m":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					m.moveFileForm = MoveFileForm{
						OldPath:     filepath.Join(m.localPath, f.Name),
						NewName:     f.Name,
						IsContainer: false,
					}
					m.activeModal = ModalMoveFile
				}
			}

		case "x":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					m.confirmData = ConfirmModalData{
						Title:       "Confirm Delete Local Path",
						Message:     "Are you sure you want to delete local file/dir?",
						Action:      ActionDeleteLocalFile,
						TargetID:    filepath.Join(m.localPath, f.Name),
						TargetName:  f.Name,
						IsDangerous: true,
					}
					m.activeModal = ModalConfirm
				} else if m.currentFocus == FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
					f := m.containerFiles[m.selectedContIdx]
					c := m.containers[m.selectedIdx]
					m.confirmData = ConfirmModalData{
						Title:       "Confirm Delete Container Path",
						Message:     "Are you sure you want to delete container file/dir?",
						Action:      ActionDeleteContainerFile,
						TargetID:    c.ID + ":" + filepath.Join(m.containerPath, f.Name),
						TargetName:  f.Name,
						IsDangerous: true,
					}
					m.activeModal = ModalConfirm
				}
			} else if m.currentSection == SectionContainers && m.currentTab == TabTop && len(m.activeProcesses) > m.selectedProcIdx {
				proc := m.activeProcesses[m.selectedProcIdx]
				m.confirmData = ConfirmModalData{
					Title:       "Kill Process",
					Message:     fmt.Sprintf("Are you sure you want to kill process PID %s (%s)?", proc.PID, proc.Command),
					Action:      ActionKillProcess,
					TargetID:    proc.PID,
					TargetName:  proc.Command,
					IsDangerous: true,
				}
				m.activeModal = ModalConfirm
			}

		case "e":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					if !f.IsDir {
						m.editFileForm = EditFileForm{
							FilePath:    filepath.Join(m.localPath, f.Name),
							IsContainer: false,
						}
						m.activeModal = ModalEditFile
						cmds = append(cmds, m.dockerService.ReadFileContentCmd(m.editFileForm.FilePath, false, ""))
					}
				} else if m.currentFocus == FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
					f := m.containerFiles[m.selectedContIdx]
					if !f.IsDir {
						c := m.containers[m.selectedIdx]
						m.editFileForm = EditFileForm{
							FilePath:    filepath.Join(m.containerPath, f.Name),
							IsContainer: true,
						}
						m.activeModal = ModalEditFile
						cmds = append(cmds, m.dockerService.ReadFileContentCmd(m.editFileForm.FilePath, true, c.ID))
					}
				}
			} else if m.currentSection == SectionContainers && m.currentTab == TabEnv && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.editEnvForm = EditEnvForm{
					ContainerID: c.ID,
					EnvContent:  strings.Join(c.Env, "\n"),
				}
				m.activeModal = ModalEditEnv
			} else if m.currentSection == SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.dockerService.ExecContainerTTYCmd(c.ID))
			}

		case "l":
			if m.currentSection == SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.limitsForm = LimitsForm{
					ContainerID:   c.ID,
					ContainerName: c.Name,
					CPUInput:      "1.0",
					MemoryInput:   "512MB",
				}
				m.formActiveField = 0
				m.activeModal = ModalLimits
			}

		case "d":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				if len(m.containerFiles) > m.selectedContIdx {
					cf := m.containerFiles[m.selectedContIdx]
					cPath := filepath.Join(m.containerPath, cf.Name)
					cmds = append(cmds, m.dockerService.DownloadFromContainerCmd(c.ID, cPath, m.localPath))
				}
			} else if m.currentSection == SectionContainers && m.currentTab == TabLogs && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.saveLogForm = SaveLogForm{
					ContainerID: c.ID,
					Directory:   "./logs",
					FileName:    fmt.Sprintf("%s.log", c.Name),
				}
				m.formActiveField = 0
				m.activeModal = ModalSaveLog
			} else if m.currentSection == SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.confirmData = ConfirmModalData{
					Title:       "Confirm Container Removal",
					Message:     "Are you sure you want to forcibly remove this container?",
					Action:      ActionRemoveContainer,
					TargetID:    c.ID,
					TargetName:  c.Name,
					IsDangerous: true,
				}
				m.activeModal = ModalConfirm
			} else if m.currentSection == SectionImages && len(m.images) > m.selectedIdx {
				img := m.images[m.selectedIdx]
				m.confirmData = ConfirmModalData{
					Title:       "Confirm Image Removal",
					Message:     "Are you sure you want to forcibly remove this image?",
					Action:      ActionRemoveImage,
					TargetID:    img.ID,
					TargetName:  img.Tag,
					IsDangerous: true,
				}
				m.activeModal = ModalConfirm
			} else if m.currentSection == SectionVolumes && len(m.volumes) > m.selectedIdx {
				vol := m.volumes[m.selectedIdx]
				m.confirmData = ConfirmModalData{
					Title:       "Confirm Volume Removal",
					Message:     "Are you sure you want to forcibly remove this volume?",
					Action:      ActionRemoveVolume,
					TargetID:    vol.Name,
					TargetName:  vol.Name,
					IsDangerous: true,
				}
				m.activeModal = ModalConfirm
			}

		case "s":
			if m.currentSection == SectionContainers && m.currentTab == TabEnv && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.saveLogForm = SaveLogForm{
					ContainerID: c.ID,
					Directory:   ".",
					FileName:    fmt.Sprintf("%s.env", c.Name),
				}
				m.formActiveField = 0
				m.activeModal = ModalSaveLog
			} else if m.currentSection == SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.dockerService.StartContainerCmd(c.ID))
			} else if m.currentSection == SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				m.scaleComposeForm = ScaleComposeForm{
					StackName:   st.Name,
					ServiceName: "app",
					Replicas:    "3",
				}
				m.formActiveField = 0
				m.activeModal = ModalScaleCompose
			}

		case "t":
			if m.currentSection == SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.dockerService.StopContainerCmd(c.ID))
			}

		case "p":
			if m.currentSection == SectionImages {
				m.pullImageForm = PullImageForm{ImageName: "alpine:latest"}
				m.formActiveField = 0
				m.activeModal = ModalPullImage
			} else if m.currentSection == SectionSystem {
				m.confirmData = ConfirmModalData{
					Title:       "Prune System",
					Message:     "This will remove all stopped containers and unused networks.",
					Action:      ActionPruneSystem,
					TargetID:    "system",
					TargetName:  "System Prune",
					IsDangerous: true,
				}
				m.activeModal = ModalConfirm
			}

		case "i":
			cmd := m.triggerInspectForSelected()
			if cmd != nil {
				cmds = append(cmds, cmd)
			}

		case "c":
			m.formActiveField = 0
			if m.currentSection == SectionContainers {
				m.activeModal = ModalRunContainer
			} else if m.currentSection == SectionNetworks {
				m.activeModal = ModalCreateNetwork
			} else if m.currentSection == SectionVolumes {
				m.activeModal = ModalCreateVolume
			}
		}
	}

	return m, tea.Batch(cmds...)
}

func (m *Model) handleModalKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()

	if key == "esc" {
		m.activeModal = ModalNone
		return nil
	}

	switch m.activeModal {
	case ModalConfirm:
		if key == "enter" || key == "y" {
			m.activeModal = ModalNone
			switch m.confirmData.Action {
			case ActionRemoveContainer:
				return m.dockerService.RemoveContainerCmd(m.confirmData.TargetID)
			case ActionRemoveImage:
				return m.dockerService.RemoveImageCmd(m.confirmData.TargetID)
			case ActionRemoveVolume:
				return m.dockerService.RemoveVolumeCmd(m.confirmData.TargetID)
			case ActionPruneSystem:
				return m.dockerService.PruneSystemCmd()
			case ActionDeleteLocalFile:
				return m.dockerService.DeleteLocalPathCmd(m.confirmData.TargetID)
			case ActionDeleteContainerFile:
				parts := strings.SplitN(m.confirmData.TargetID, ":", 2)
				if len(parts) == 2 {
					return m.dockerService.DeleteContainerPathCmd(parts[0], parts[1])
				}
			case ActionKillProcess:
				if len(m.containers) > m.selectedIdx {
					c := m.containers[m.selectedIdx]
					return m.dockerService.KillContainerProcessCmd(c.ID, m.confirmData.TargetID)
				}
			}
		} else if key == "n" {
			m.activeModal = ModalNone
		}

	case ModalSelectContainer:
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
			m.activeModal = ModalNone
			return m.loadContainerTabContentCmd()
		}

	case ModalInspect, ModalViewFile:
		if key == "q" || key == "esc" {
			m.activeModal = ModalNone
			return nil
		}
		var vpCmd tea.Cmd
		m.inspectViewport, vpCmd = m.inspectViewport.Update(msg)
		return vpCmd

	case ModalEditEnv:
		if key == "enter" {
			m.activeModal = ModalNone
			if len(m.containers) > m.selectedIdx {
				m.containers[m.selectedIdx].Env = strings.Split(m.editEnvForm.EnvContent, "\n")
			}
			return func() tea.Msg {
				return ActionResultMsg{Message: "Environment variables updated locally"}
			}
		} else if key == "backspace" {
			if len(m.editEnvForm.EnvContent) > 0 {
				m.editEnvForm.EnvContent = m.editEnvForm.EnvContent[:len(m.editEnvForm.EnvContent)-1]
			}
		} else if len([]rune(key)) == 1 {
			m.editEnvForm.EnvContent += key
		}

	case ModalEditFile:
		if key == "enter" {
			m.activeModal = ModalNone
			cID := ""
			if m.editFileForm.IsContainer && len(m.containers) > m.selectedIdx {
				cID = m.containers[m.selectedIdx].ID
			}
			return m.dockerService.SaveFileContentCmd(m.editFileForm.FilePath, m.editFileForm.Content, m.editFileForm.IsContainer, cID)
		} else if key == "backspace" {
			if len(m.editFileForm.Content) > 0 {
				m.editFileForm.Content = m.editFileForm.Content[:len(m.editFileForm.Content)-1]
			}
		} else if len([]rune(key)) == 1 {
			m.editFileForm.Content += key
		}

	case ModalMoveFile:
		if key == "enter" {
			m.activeModal = ModalNone
			return m.dockerService.RenameLocalPathCmd(m.moveFileForm.OldPath, m.moveFileForm.NewName)
		} else if key == "backspace" {
			if len(m.moveFileForm.NewName) > 0 {
				m.moveFileForm.NewName = m.moveFileForm.NewName[:len(m.moveFileForm.NewName)-1]
			}
		} else if len([]rune(key)) == 1 {
			m.moveFileForm.NewName += key
		}

	case ModalLimits:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = ModalNone
			return m.dockerService.UpdateContainerLimitsCmd(m.limitsForm, m.systemStats.TotalMemory)
		case "backspace":
			m.updateFormField(&m.limitsForm.CPUInput, &m.limitsForm.MemoryInput, nil, nil, nil, "", true)
		default:
			if len([]rune(key)) == 1 {
				m.updateFormField(&m.limitsForm.CPUInput, &m.limitsForm.MemoryInput, nil, nil, nil, key, false)
			}
		}

	case ModalSaveLog:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = ModalNone
			fullPath := filepath.Join(m.saveLogForm.Directory, m.saveLogForm.FileName)
			return m.dockerService.SaveContainerLogsToFileCmd(m.saveLogForm.ContainerID, fullPath)
		case "backspace":
			m.updateFormField(&m.saveLogForm.Directory, &m.saveLogForm.FileName, nil, nil, nil, "", true)
		default:
			if len([]rune(key)) == 1 {
				m.updateFormField(&m.saveLogForm.Directory, &m.saveLogForm.FileName, nil, nil, nil, key, false)
			}
		}

	case ModalPullImage:
		switch key {
		case "enter":
			m.activeModal = ModalNone
			return m.dockerService.PullImageCmd(m.pullImageForm)
		case "backspace":
			m.updateFormField(&m.pullImageForm.ImageName, nil, nil, nil, nil, "", true)
		default:
			if len([]rune(key)) == 1 {
				m.updateFormField(&m.pullImageForm.ImageName, nil, nil, nil, nil, key, false)
			}
		}

	case ModalScaleCompose:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = ModalNone
			return m.dockerService.ScaleComposeServiceCmd(m.scaleComposeForm)
		case "backspace":
			m.updateFormField(&m.scaleComposeForm.ServiceName, &m.scaleComposeForm.Replicas, nil, nil, nil, "", true)
		default:
			if len([]rune(key)) == 1 {
				m.updateFormField(&m.scaleComposeForm.ServiceName, &m.scaleComposeForm.Replicas, nil, nil, nil, key, false)
			}
		}

	case ModalRunContainer:
		switch key {
		case "tab", "down":
			m.formActiveField = (m.formActiveField + 1) % 5
		case "up":
			m.formActiveField = (m.formActiveField + 4) % 5
		case "enter":
			m.activeModal = ModalNone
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

	case ModalCreateNetwork:
		switch key {
		case "tab", "down":
			m.formActiveField = (m.formActiveField + 1) % 3
		case "up":
			m.formActiveField = (m.formActiveField + 2) % 3
		case "enter":
			m.activeModal = ModalNone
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

	case ModalCreateVolume:
		switch key {
		case "tab", "down", "up":
			m.formActiveField = (m.formActiveField + 1) % 2
		case "enter":
			m.activeModal = ModalNone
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

func (m *Model) updateFormField(f1, f2, f3, f4, f5 *string, char string, backspace bool) {
	var target *string
	switch m.formActiveField {
	case 0:
		target = f1
	case 1:
		target = f2
	case 2:
		target = f3
	case 3:
		target = f4
	case 4:
		target = f5
	}

	if target == nil {
		return
	}

	if backspace {
		runes := []rune(*target)
		if len(runes) > 0 {
			*target = string(runes[:len(runes)-1])
		}
	} else {
		*target += char
	}
}

func (m *Model) refreshCurrentSectionCmd() tea.Cmd {
	switch m.currentSection {
	case SectionContainers:
		return m.dockerService.FetchContainersCmd()
	case SectionImages:
		return m.dockerService.FetchImagesCmd()
	case SectionNetworks:
		return m.dockerService.FetchNetworksCmd()
	case SectionVolumes:
		return m.dockerService.FetchVolumesCmd()
	case SectionCompose:
		return m.dockerService.FetchComposeStacksCmd()
	case SectionSystem:
		return m.dockerService.FetchDiskUsageCmd()
	}
	return nil
}

func (m *Model) loadContainerTabContentCmd() tea.Cmd {
	if len(m.containers) == 0 || m.selectedIdx >= len(m.containers) {
		return nil
	}
	c := m.containers[m.selectedIdx]

	switch m.currentTab {
	case TabDetails:
		return m.dockerService.FetchContainerStatsCmd(c.ID)
	case TabLogs:
		return m.dockerService.FetchContainerLogsCmd(c.ID, c.Name)
	case TabTop:
		return m.dockerService.FetchContainerTopCmd(c.ID)
	case TabFiles:
		return tea.Batch(
			m.dockerService.FetchLocalFilesCmd(m.localPath),
			m.dockerService.FetchContainerFilesCmd(c.ID, m.containerPath),
		)
	case TabEnv:
		return nil
	}
	return nil
}

func (m *Model) triggerInspectForSelected() tea.Cmd {
	switch m.currentSection {
	case SectionContainers:
		if len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			return m.dockerService.InspectObjectCmd("Container: "+c.Name, "container", c.ID)
		}
	case SectionImages:
		if len(m.images) > m.selectedIdx {
			img := m.images[m.selectedIdx]
			return m.dockerService.InspectObjectCmd("Image: "+img.Tag, "image", img.ID)
		}
	case SectionNetworks:
		if len(m.networks) > m.selectedIdx {
			net := m.networks[m.selectedIdx]
			return m.dockerService.InspectObjectCmd("Network: "+net.Name, "network", net.ID)
		}
	case SectionVolumes:
		if len(m.volumes) > m.selectedIdx {
			vol := m.volumes[m.selectedIdx]
			return m.dockerService.InspectObjectCmd("Volume: "+vol.Name, "volume", vol.Name)
		}
	}
	return nil
}

func (m *Model) getCurrentSectionListLength() int {
	switch m.currentSection {
	case SectionContainers:
		return len(m.containers)
	case SectionImages:
		return len(m.images)
	case SectionNetworks:
		return len(m.networks)
	case SectionVolumes:
		return len(m.volumes)
	case SectionCompose:
		return len(m.compose)
	case SectionSystem:
		return 1
	}
	return 0
}

func (m *Model) clampSelection(length int) {
	if length == 0 {
		m.selectedIdx = 0
		return
	}
	if m.selectedIdx >= length {
		m.selectedIdx = length - 1
	}
}

func (m *Model) View() string {
	if m.err != nil {
		return fmt.Sprintf("\n  Error: %v\n\n  Press q to exit.\n", m.err)
	}

	headerView := m.renderHeader()
	sidebarView := m.renderSidebar()
	workspaceView := m.renderWorkspace()
	footerView := m.renderFooter()

	mainContent := lipgloss.JoinHorizontal(lipgloss.Top, sidebarView, workspaceView)
	layout := lipgloss.JoinVertical(lipgloss.Left, headerView, mainContent, footerView)

	if m.activeModal != ModalNone {
		switch m.activeModal {
		case ModalConfirm:
			return m.modalView.RenderConfirm(m.confirmData, m.termWidth, m.termHeight)
		case ModalRunContainer:
			return m.modalView.RenderRunContainer(m.runForm, m.formActiveField, m.termWidth, m.termHeight)
		case ModalCreateNetwork:
			return m.modalView.RenderCreateNetwork(m.createNetForm, m.formActiveField, m.termWidth, m.termHeight)
		case ModalCreateVolume:
			return m.modalView.RenderCreateVolume(m.createVolForm, m.formActiveField, m.termWidth, m.termHeight)
		case ModalInspect:
			return m.modalView.RenderInspect(m.inspectTitle, m.inspectViewport, m.termWidth, m.termHeight)
		case ModalLimits:
			return m.modalView.RenderLimits(m.limitsForm, m.formActiveField, m.termWidth, m.termHeight)
		case ModalSaveLog:
			return m.modalView.RenderSaveLog(m.saveLogForm, m.formActiveField, m.termWidth, m.termHeight)
		case ModalPullImage:
			return m.modalView.RenderPullImage(m.pullImageForm, m.termWidth, m.termHeight)
		case ModalScaleCompose:
			return m.modalView.RenderScaleCompose(m.scaleComposeForm, m.formActiveField, m.termWidth, m.termHeight)
		case ModalEditFile:
			return m.modalView.RenderEditFile(m.editFileForm, m.termWidth, m.termHeight)
		case ModalViewFile:
			return m.modalView.RenderViewFile(m.viewFileModal, m.inspectViewport, m.termWidth, m.termHeight)
		case ModalMoveFile:
			return m.modalView.RenderMoveFile(m.moveFileForm, m.termWidth, m.termHeight)
		case ModalEditEnv:
			return m.modalView.RenderEditEnv(m.editEnvForm, m.termWidth, m.termHeight)
		case ModalSelectContainer:
			return m.modalView.RenderSelectContainer(m.containers, m.modalContainerSelect, m.termWidth, m.termHeight)
		}
	}

	return layout
}

func (m *Model) renderHeader() string {
	connStatus := m.styles.StatusRunning.Render("● Connected")
	if !m.systemStats.Connected {
		connStatus = m.styles.StatusStopped.Render("○ Disconnected")
	}

	title := m.styles.Header.Width(m.termWidth - 2).Render(fmt.Sprintf("DOCKERMAN 1.0  |  Host: %s  |  Engine: %s  |  %s",
		m.systemStats.HostName, m.systemStats.EngineVer, connStatus))

	return title
}

func (m *Model) renderSidebar() string {
	sections := []struct {
		sec   Section
		label string
		count int
	}{
		{SectionContainers, "[1] Containers", m.counts.Containers},
		{SectionImages, "[2] Images", m.counts.Images},
		{SectionNetworks, "[3] Networks", m.counts.Networks},
		{SectionVolumes, "[4] Volumes", m.counts.Volumes},
		{SectionCompose, "[5] Compose", m.counts.Compose},
		{SectionSystem, "[6] System", m.counts.System},
	}

	sidebarWidth := 26
	if sidebarWidth > m.termWidth/3 {
		sidebarWidth = m.termWidth / 3
	}
	if sidebarWidth < 15 {
		sidebarWidth = 15
	}

	mainHeight := m.termHeight - 3
	if mainHeight < 5 {
		mainHeight = 5
	}

	var items []string
	for _, s := range sections {
		label := fmt.Sprintf("%-13s (%d)", s.label, s.count)
		if s.sec == m.currentSection {
			items = append(items, m.styles.SidebarActive.Render("> "+label))
		} else {
			items = append(items, m.styles.SidebarItem.Render("  "+label))
		}
	}

	style := m.styles.Sidebar
	if m.currentFocus == FocusSidebar {
		style = m.styles.SidebarFocused
	}

	return style.Width(sidebarWidth - 2).Height(mainHeight - 2).Render(strings.Join(items, "\n\n"))
}

func (m *Model) renderWorkspace() string {
	sidebarWidth := 26
	if sidebarWidth > m.termWidth/3 {
		sidebarWidth = m.termWidth / 3
	}
	if sidebarWidth < 15 {
		sidebarWidth = 15
	}

	wsWidth := m.termWidth - sidebarWidth - 2
	if wsWidth < 20 {
		wsWidth = 20
	}

	mainHeight := m.termHeight - 3
	if mainHeight < 5 {
		mainHeight = 5
	}

	var body string
	var contextMenu string

	switch m.currentSection {
	case SectionContainers:
		contextMenu = m.renderContainerContextMenu()
		body = m.renderContainersSection()
	case SectionImages:
		contextMenu = m.styles.AccentText.Render("Actions: [c] Run | [p] Pull | [d] Remove | [i] Inspect")
		body = m.tableView.RenderImages(m.images, m.selectedIdx)
	case SectionNetworks:
		contextMenu = m.styles.AccentText.Render("Actions: [c] Create | [d] Remove | [i] Inspect")
		body = m.tableView.RenderNetworks(m.networks, m.selectedIdx)
	case SectionVolumes:
		contextMenu = m.styles.AccentText.Render("Actions: [c] Create | [d] Remove | [i] Inspect")
		body = m.tableView.RenderVolumes(m.volumes, m.selectedIdx)
	case SectionCompose:
		contextMenu = m.styles.AccentText.Render("Actions: [s] Scale Service")
		body = m.tableView.RenderCompose(m.compose, m.selectedIdx)
	case SectionSystem:
		contextMenu = m.styles.AccentText.Render("Actions: [p] Prune System")
		body = m.renderSystemSection()
	}

	style := m.styles.Workspace
	if m.currentFocus == FocusWorkspace || m.currentFocus == FocusFilePaneLocal || m.currentFocus == FocusFilePaneContainer {
		style = m.styles.WorkspaceFocused
	}

	fullWorkspace := lipgloss.JoinVertical(lipgloss.Left, body, "", contextMenu)
	return style.Width(wsWidth - 2).Height(mainHeight - 2).Render(fullWorkspace)
}

func (m *Model) renderContainerContextMenu() string {
	switch m.currentTab {
	case TabDetails:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [c] Run | [s] Start | [t] Stop | [e] Shell | [l] Limits | [d] Remove | [i] Inspect")
	case TabLogs:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [d] Save Logs to File | [↑/↓] Scroll Logs")
	case TabTop:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [x] Kill Process | [↑/↓] Select Process")
	case TabFiles:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [Tab] Switch Pane | [Enter] Open | [u] Upload | [d] Download | [v] View | [e] Edit | [m] Move | [x] Delete")
	case TabEnv:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [e] Edit Variables | [s] Save to .env")
	default:
		return ""
	}
}

func (m *Model) renderContainersSection() string {
	sidebarWidth := 26
	if sidebarWidth > m.termWidth/3 {
		sidebarWidth = m.termWidth / 3
	}
	if sidebarWidth < 15 {
		sidebarWidth = 15
	}
	wsWidth := m.termWidth - sidebarWidth - 6

	tabs := []ContainerTab{TabDetails, TabLogs, TabTop, TabFiles, TabEnv}
	var tabRenders []string

	for _, t := range tabs {
		if t == m.currentTab {
			tabRenders = append(tabRenders, m.styles.TabActive.Render(t.String()))
		} else {
			tabRenders = append(tabRenders, m.styles.TabInactive.Render(t.String()))
		}
	}

	tabBar := m.styles.TabBar.Width(wsWidth).Render(strings.Join(tabRenders, " "))

	var content string
	switch m.currentTab {
	case TabDetails:
		tableContent := m.tableView.RenderContainers(m.containers, m.selectedIdx)
		statsContent := ""
		if len(m.containers) > m.selectedIdx {
			st := m.activeStats
			memMB := float64(st.MemoryUsage) / (1024 * 1024)
			limitMB := float64(st.MemoryLimit) / (1024 * 1024)
			memPct := 0.0
			if limitMB > 0 {
				memPct = (memMB / limitMB) * 100
			}
			rxMB := float64(st.NetworkRx) / (1024 * 1024)
			txMB := float64(st.NetworkTx) / (1024 * 1024)

			statsLines := []string{
				m.styles.TableHeader.Render(fmt.Sprintf("REAL-TIME STATS (%s):", m.containers[m.selectedIdx].Name)),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("CPU Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", st.CPUPercent))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Memory Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f MB / %.2f MB (%.2f%%)", memMB, limitMB, memPct))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Network I/O:"), m.styles.FieldValue.Render(fmt.Sprintf("Rx %.2f MB / Tx %.2f MB", rxMB, txMB))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Block I/O:"), m.styles.FieldValue.Render(fmt.Sprintf("Read %d B / Write %d B", st.BlockRead, st.BlockWrite))),
			}

			statsContent = strings.Join(statsLines, "\n")
		}
		content = lipgloss.JoinVertical(lipgloss.Left, tableContent, "", statsContent)

	case TabLogs:
		if m.activeLogs != "" {
			content = m.styles.LogsBox.Render(m.logsViewport.View())
		} else {
			content = m.styles.MutedText.Render("Select a container to view logs...")
		}

	case TabTop:
		content = m.tableView.RenderProcesses(m.activeProcesses, m.selectedProcIdx)

	case TabFiles:
		localStyle := m.styles.InactivePane
		if m.currentFocus == FocusFilePaneLocal {
			localStyle = m.styles.ActivePane
		}
		contStyle := m.styles.InactivePane
		if m.currentFocus == FocusFilePaneContainer {
			contStyle = m.styles.ActivePane
		}

		paneWidth := (wsWidth - 4) / 2
		if paneWidth < 20 {
			paneWidth = 20
		}

		maxLines := m.termHeight - 12
		if maxLines < 5 {
			maxLines = 5
		}

		localPane := localStyle.Width(paneWidth).Render(fmt.Sprintf("%s %s\n%s", m.styles.FieldKey.Render("Local Path:"), m.styles.FieldValue.Render(m.localPath), m.tableView.RenderFiles(m.localFiles, m.selectedLocalIdx, paneWidth-2, maxLines)))
		containerPane := contStyle.Width(paneWidth).Render(fmt.Sprintf("%s %s\n%s", m.styles.FieldKey.Render("Container Path:"), m.styles.FieldValue.Render(m.containerPath), m.tableView.RenderFiles(m.containerFiles, m.selectedContIdx, paneWidth-2, maxLines)))
		content = lipgloss.JoinHorizontal(lipgloss.Top, localPane, containerPane)

	case TabEnv:
		if len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			content = fmt.Sprintf("%s %s\n\n", m.styles.FieldKey.Render("ENVIRONMENT VARIABLES FOR"), m.styles.FieldValue.Render(c.Name))
			if len(c.Env) == 0 {
				content += m.styles.MutedText.Render("No environment variables found.")
			} else {
				for _, envVar := range c.Env {
					parts := strings.SplitN(envVar, "=", 2)
					if len(parts) == 2 {
						content += fmt.Sprintf("%s=%s\n", m.styles.FieldKey.Render(parts[0]), m.styles.FieldValue.Render(parts[1]))
					} else {
						content += fmt.Sprintf("%s\n", m.styles.CleanText.Render(envVar))
					}
				}
			}
		} else {
			content = "No container selected."
		}
	}

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, content)
}

func (m *Model) renderSystemSection() string {
	return fmt.Sprintf(
		"%s\n\n"+
			"%s %s\n"+
			"%s %s\n"+
			"%s %s\n"+
			"%s %s\n"+
			"%s %s\n\n"+
			"%s",
		m.styles.TableHeader.Render("SYSTEM RESOURCE & DISK USAGE OVERVIEW"),
		m.styles.FieldKey.Render("Total Disk Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", m.diskUsage.LayersSize/(1024*1024))),
		m.styles.FieldKey.Render("Images Size:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", m.diskUsage.ImagesSize/(1024*1024))),
		m.styles.FieldKey.Render("Containers Size:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", m.diskUsage.ContainersSize/(1024*1024))),
		m.styles.FieldKey.Render("Volumes Size:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", m.diskUsage.VolumesSize/(1024*1024))),
		m.styles.FieldKey.Render("Reclaimable Space:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", m.diskUsage.ReclaimableSpace/(1024*1024))),
		m.styles.AccentText.Render("Press [p] to Prune Unused Docker Objects"),
	)
}

func (m *Model) renderFooter() string {
	status := m.statusNotification
	if status == "" {
		status = "Ready"
	}

	shortcuts := "[Tab] Focus | [1-6] Section | [Alt+1..5] Tabs | [q] Quit"
	return m.styles.Footer.Width(m.termWidth - 2).Render(fmt.Sprintf("%s | Status: %s", shortcuts, status))
}
