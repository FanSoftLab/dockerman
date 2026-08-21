// model.go
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// userHomeDir returns the current user's home directory, falling back to "."
// when it cannot be determined (used as the default for file-manager and
// save/download paths so relative paths and "~" resolve sensibly).
func userHomeDir() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return "."
}

type TickMsg time.Time

// ListTickMsg drives the slower container-list refresh (every ~10s), separate
// from the 3s stats heartbeat, to avoid hammering the Docker API.
type ListTickMsg time.Time

// Progress animation is now driven by bubbles/spinner (spinner.TickMsg) instead
// of a hand-rolled OpTickMsg.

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
	sortPrefs   SortPrefs
	diskUsage   DiskUsageInfo

	containers []ContainerItem
	images     []ImageItem
	networks   []NetworkItem
	volumes    []VolumeItem
	compose    []ComposeStackItem

	selectedIdx     int
	selectedProcIdx int
	// selectedContainerID is the stable identity of the chosen container. It
	// is preferred over selectedIdx when resolving which container the
	// Details/Logs/Top/Files/Env tabs act on, so the choice does not jump to
	// a different container after a refresh or re-sort.
	selectedContainerID string

	activeLogs         string
	logLines           []string
	logFollow          bool
	logInitialLoad     bool
	logStreamCh        <-chan LogChunkMsg
	logStreamContainer string
	logGen             int
	logStopCh          chan struct{}
	logMu              sync.Mutex
	logGotoMode        bool
	logGotoInput       string
	logSearchMode      bool
	logSearchInput     string
	logSearchQuery     string
	logSearchMatches   []int
	logSearchIdx       int
	logCursorLine      int
	lastClickTime      time.Time
	lastClickX         int
	lastClickY         int
	lastClickPane      FocusArea
	modalInputs        []textinput.Model
	modalTextArea      textarea.Model
	lastModalInit      ModalType
	logsViewport       viewport.Model
	inspectViewport    viewport.Model
	activeProcesses        []ProcessItem
	activeStats            ContainerRealtimeStats
	allContainerCPU        float64
	allContainerMemUsage   uint64
	allContainerMemLimit   uint64
	allContainerRunning    int
	localFiles             []FileItem
	containerFiles     []FileItem
	// containerFileCache caches directory listings by "containerID\x00path" so
	// that toggling back to a previously viewed container/path avoids a fresh
	// `ls` exec round-trip.
	containerFileCache map[string][]FileItem
	localPath          string
	containerPath      string
	selectedLocalIdx   int
	selectedContIdx    int
	inspectTitle       string
	inspectContent     string
	statusNotification string
	// opRunning/opLabel drive the file-operation progress indicator shown in
	// the footer while an upload/download/move/delete is in flight.
	opRunning bool

	opLabel   string

	// opTotal/opDone track multi-step operations (e.g. Disk Cleanup) so the
	// progress indicator stays visible until every step finishes and can show a
	// step counter. For single-step ops opTotal is 1.
	opTotal int

	opDone int

	// opSpinner renders an indeterminate spinner while an operation is in flight
	// (single-step ops, or between steps of a multi-step run). For multi-step runs
	// we additionally show a step counter + a simple determinate bar.
	opSpinner spinner.Model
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
	cleanupForm          CleanupForm

	// Multi-selection for the file manager. Items are indexed by their position
	// in the pane's file slice; operations act on the whole set when non-empty.
	localSelection      map[int]bool
	containerSelection  map[int]bool
	localSelAnchor      int // shift-selection anchor (-1 = none)
	containerSelAnchor  int
	pendingDeletes      []string // container-or-local paths awaiting confirm
	pendingDeleteCont   bool     // true => container paths, false => local paths
	err error
}

func NewModel() *Model {
	styles := DefaultStyles()
	ds, err := DefaultDockerService()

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
		logFollow:       true,
		inspectViewport: inspectVp,
		localPath:       userHomeDir(),
		containerPath:   "/",
		containerFileCache: make(map[string][]FileItem),
		localSelAnchor:    -1,
		containerSelAnchor: -1,
		sortPrefs:         defaultSortPrefs(),
		runForm:         RunContainerForm{ImageName: "", ContainerName: "", PortBindings: "8080:80"},
		createNetForm:   CreateNetworkForm{Name: "my_network", Driver: "bridge"},
		createVolForm:   CreateVolumeForm{Name: "my_volume", Driver: "local"},
		opSpinner:       spinner.New(spinner.WithSpinner(spinner.Dot)),
		err:             err,
	}

	m.loadPrefs()
	return m
}

// prefsPath returns the per-user preferences file location, creating the
// containing directory if needed.
func prefsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "dockerman")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return filepath.Join(dir, "prefs.json"), nil
}

// loadPrefs restores the saved sort preferences and last section.
func (m *Model) loadPrefs() {
	path, err := prefsPath()
	if err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var p struct {
		Sort    SortPrefs `json:"sort"`
		Section Section   `json:"section"`
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return
	}
	m.sortPrefs = p.Sort
	if p.Section >= SectionContainers && p.Section <= SectionSystem {
		m.currentSection = p.Section
	}
}

// savePrefs persists the current sort preferences and active section.
func (m *Model) savePrefs() {
	path, err := prefsPath()
	if err != nil {
		return
	}
	p := struct {
		Sort    SortPrefs `json:"sort"`
		Section Section   `json:"section"`
	}{Sort: m.sortPrefs, Section: m.currentSection}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0644)
}

func (m *Model) Init() tea.Cmd {
	if m.err != nil {
		return nil
	}

	// Always start with Containers section
	m.currentSection = SectionContainers

	return tea.Batch(
		m.dockerService.FetchSystemStatsCmd(),
		m.dockerService.FetchContainersCmd(),
		m.dockerService.FetchImagesCmd(),
		m.dockerService.FetchNetworksCmd(),
		m.dockerService.FetchVolumesCmd(),
		m.dockerService.FetchComposeStacksCmd(),
		m.dockerService.FetchDiskUsageCmd(),
		m.dockerService.FetchAllContainerStatsCmd(),
		m.tickEvery(),
		m.listTickEvery(),
	)
}

func (m *Model) tickEvery() tea.Cmd {
	return tea.Batch(
		tea.Every(3*time.Second, func(t time.Time) tea.Msg {
			return TickMsg(t)
		}),
		tea.Every(5*time.Second, func(t time.Time) tea.Msg {
			return m.dockerService.FetchAllContainerStatsCmd()
		}),
	)
}

func (m *Model) listTickEvery() tea.Cmd {
	return tea.Every(10*time.Second, func(t time.Time) tea.Msg {
		return ListTickMsg(t)
	})
}

// startOp marks a file operation as running, records its label, and returns the
// command that drives the progress indicator (a spinner tick for indeterminate
// single-step operations).
func (m *Model) startOp(label string) tea.Cmd {
	m.opRunning = true
	m.opLabel = label
	m.opTotal = 1
	m.opDone = 0
	return m.opSpinner.Tick
}

func (m *Model) activeContainerID() string {
	if c := m.getSelectedContainer(); c != nil {
		return c.ID
	}
	return ""
}

// syncContainerSelection keeps selectedIdx and selectedContainerID aligned.
// When an explicit container is selected (by ID) the index follows it across
// sorts and refreshes; otherwise the ID is (re)derived from the index.
func (m *Model) syncContainerSelection() {
	if m.selectedContainerID != "" {
		for i, c := range m.containers {
			if c.ID == m.selectedContainerID {
				m.selectedIdx = i
				return
			}
		}
		// Selected container is gone (removed/renamed): fall through to
		// derive the ID from the (clamped) index below.
	}
	if len(m.containers) > 0 && m.selectedIdx >= 0 && m.selectedIdx < len(m.containers) {
		m.selectedContainerID = m.containers[m.selectedIdx].ID
	}
}

// refreshSelectedContainerID updates the stable container ID from the current
// index after list navigation. Whenever the active container actually changes we
// drop any file-manager multi-selection, since its index-based sets would now
// point at a different container's file listing.
func (m *Model) refreshSelectedContainerID() {
	prev := m.selectedContainerID
	if m.currentSection == SectionContainers && m.selectedIdx >= 0 && m.selectedIdx < len(m.containers) {
		m.selectedContainerID = m.containers[m.selectedIdx].ID
	}
	if m.selectedContainerID != prev {
		m.clearFileSelections()
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.dockerService == nil {
		return m, nil
	}

	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.termWidth = msg.Width
		m.termHeight = msg.Height

		layout := m.computeLayout()
		wsWidth := layout.WorkspaceWidth
		mainHeight := layout.MainHeight

		m.tableView.SetDimensions(wsWidth-2, mainHeight-6)
		m.logsViewport.Width = wsWidth - 4
		m.logsViewport.Height = mainHeight - 8

		m.inspectViewport.Width = msg.Width - 12
		m.inspectViewport.Height = msg.Height - 10

	case tea.MouseMsg:
		return m.handleMouseMsg(msg)

	case TickMsg:
		// Keep the heartbeat alive, but pause background data fetching while a
		// modal is open so the UI doesn't perform redundant API work.
		if m.dockerService != nil && m.activeModal == ModalNone {
			cmds = append(cmds, m.dockerService.FetchSystemStatsCmd())
			switch m.currentSection {
			case SectionContainers:
				// Container list is refreshed on its own slower timer. On the 3s
				// tick we only refresh live stats/top; logs, env and files are
				// loaded on selection/tab change to avoid viewport jumps.
				if id := m.activeContainerID(); id != "" {
					if m.currentTab == TabDetails {
						cmds = append(cmds, m.dockerService.FetchContainerStatsCmd(id))
					} else if m.currentTab == TabTop {
						cmds = append(cmds, m.dockerService.FetchContainerTopCmd(id))
					}
				}
			case SectionSystem:
				// Disk usage is relatively expensive, so it is refreshed on the
				// slower 10s timer (ListTickMsg) and on section entry instead of
				// on every 3s stats tick.
			default:
				cmds = append(cmds, m.refreshCurrentSectionCmd())
			}
		}
		cmds = append(cmds, m.tickEvery())

	case ListTickMsg:
		// Slower cadence: refresh the (potentially expensive) container list
		// and the system disk-usage snapshot.
		if m.dockerService != nil && m.activeModal == ModalNone {
			if m.currentSection == SectionContainers {
				cmds = append(cmds, m.dockerService.FetchContainersCmd())
			} else if m.currentSection == SectionSystem {
				cmds = append(cmds, m.dockerService.FetchDiskUsageCmd())
			}
		}
		cmds = append(cmds, m.listTickEvery())

	case spinner.TickMsg:
		// Advance the spinner only while an operation is in flight; once it
		// finishes the operation's completion handler clears opRunning so the
		// tick is no longer rescheduled.
		if m.opRunning {
			var cmd tea.Cmd
			m.opSpinner, cmd = m.opSpinner.Update(msg)
			cmds = append(cmds, cmd)
		}

	case ContainerEnvLoadedMsg:
		if msg.Err == nil {
			for i := range m.containers {
				if m.containers[i].ID == msg.ContainerID {
					m.containers[i].Env = msg.Env
					break
				}
			}
		}

	case SystemStatsMsg:
		if msg.Err != nil {
			m.err = msg.Err
		} else {
			m.systemStats = msg.Stats
			// Sidebar counts are derived from already-loaded slices rather
			// than re-fetched on every stats tick (see FetchSystemStatsCmd).
			m.updateCounts()
		}

	case DiskUsageMsg:
		if msg.Err == nil {
			m.diskUsage = msg.DiskUsage
		}

	case ContainersLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading containers: " + msg.Err.Error()
		} else {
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
			m.applySort(SectionContainers)
			m.syncContainerSelection()
			m.clampSelection(len(m.containers))
			m.updateCounts()
		}

	case ImagesLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading images: " + msg.Err.Error()
		} else {
			m.images = msg.Images
			m.applySort(SectionImages)
			m.clampSelection(len(m.images))
			m.updateCounts()
		}

	case NetworksLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading networks: " + msg.Err.Error()
		} else {
			m.networks = msg.Networks
			m.applySort(SectionNetworks)
			m.clampSelection(len(m.networks))
			m.updateCounts()
		}

	case VolumesLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading volumes: " + msg.Err.Error()
		} else {
			m.volumes = msg.Volumes
			m.applySort(SectionVolumes)
			m.clampSelection(len(m.volumes))
			m.updateCounts()
		}

	case ComposeStacksLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error loading compose stacks: " + msg.Err.Error()
		} else {
			m.compose = msg.Stacks
			m.applySort(SectionCompose)
			m.clampSelection(len(m.compose))
			m.updateCounts()
		}

	case ContainerLogsLoadedMsg:
		if msg.Err == nil {
			m.activeLogs = msg.Logs
			m.logLines = splitLogLines(msg.Logs)
			m.setLogsContent()
		}

	case LogStreamStartedMsg:
		m.logStreamCh = msg.Ch
		m.logStreamContainer = msg.ContainerID
		m.logGen = msg.Gen
		m.logLines = nil
		m.activeLogs = ""
		m.setLogsContent()
		cmds = append(cmds, listenLogStream(msg.Ch))

	case LogChunkMsg:
		if msg.Gen != m.logGen {
			return m, tea.Batch(cmds...)
		}
		if msg.Err != nil {
			m.statusNotification = "Log stream error: " + msg.Err.Error()
			return m, tea.Batch(cmds...)
		}
		m.logLines = append(m.logLines, msg.Lines...)
		if len(m.logLines) > 5000 {
			m.logLines = m.logLines[len(m.logLines)-5000:]
		}
		if m.logSearchQuery != "" {
			m.recomputeLogSearch()
		}
		// During initial load, don't auto-scroll to avoid flickering.
		// After first chunk, enable follow if it was set.
		wasInitialLoad := m.logInitialLoad
		m.logInitialLoad = false
		m.setLogsContent()
		if wasInitialLoad && m.logFollow {
			m.logsViewport.GotoBottom()
		}
		cmds = append(cmds, listenLogStream(m.logStreamCh))

	case LogStreamEndedMsg:
		if msg.Gen == m.logGen {
			m.logStreamCh = nil
		}

	case ContainerStatsLoadedMsg:
		if msg.Err == nil {
			m.activeStats = msg.Stats
		}

	case AllContainerStatsLoadedMsg:
		if msg.Err == nil {
			m.allContainerCPU = msg.TotalCPUPercent
			m.allContainerMemUsage = msg.TotalMemoryUsage
			m.allContainerMemLimit = msg.TotalMemoryLimit
			m.allContainerRunning = msg.RunningCount
		}

	case ContainerTopLoadedMsg:
		if msg.Err == nil {
			m.activeProcesses = msg.Processes
			if m.selectedProcIdx >= len(m.activeProcesses) {
				m.selectedProcIdx = len(m.activeProcesses) - 1
			}
			if m.selectedProcIdx < 0 {
				m.selectedProcIdx = 0
			}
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
			if msg.ContainerID != "" {
				m.containerFileCache[containerFileCacheKey(msg.ContainerID, msg.Path)] = msg.Files
			}
		}

	case FileContentLoadedMsg:
		if msg.Err != nil {
			m.statusNotification = "Error reading file: " + msg.Err.Error()
		} else {
			if m.activeModal == ModalEditFile {
				m.editFileForm.Content = msg.Content
				if m.lastModalInit == ModalEditFile {
					m.modalTextArea.SetValue(msg.Content)
				}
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
		// Multi-step operations (e.g. Disk Cleanup) report one result per step.
		// Keep the progress bar alive until every step has reported back.
		if m.opRunning && m.opTotal > 1 {
			m.opDone++
			if m.opDone < m.opTotal {
				if msg.Err != nil {
					m.statusNotification = "Step failed: " + msg.Err.Error()
				} else {
					m.statusNotification = msg.Message
				}
				return m, tea.Batch(cmds...)
			}
		}
		// Any in-flight file operation has now completed; stop the progress
		// animation regardless of success/failure.
		m.opRunning = false
		m.opTotal = 0
		m.opDone = 0
		if msg.Err != nil {
			m.statusNotification = "Action failed: " + msg.Err.Error()
		} else {
			m.statusNotification = msg.Message
			cmds = append(cmds, m.refreshCurrentSectionCmd())
			// Also refresh system stats and disk usage after cleanup/prune operations
			// since they affect the System section data
			cmds = append(cmds, m.dockerService.FetchSystemStatsCmd())
			cmds = append(cmds, m.dockerService.FetchDiskUsageCmd())
			cmds = append(cmds, m.dockerService.FetchAllContainerStatsCmd())
			if m.currentSection == SectionContainers {
				if m.currentTab == TabFiles {
					// Re-fetch both panes so uploads/downloads/moves/deletes
					// are reflected immediately (the container listing cache is
					// bypassed here).
					cmds = append(cmds, m.refreshFilePanesCmd())
				} else {
					cmds = append(cmds, m.loadContainerTabContentCmd())
				}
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
			// Goto-line prompt takes over the keyboard entirely.
			if m.logGotoMode {
				switch msg.String() {
				case "enter":
					if n, err := strconv.Atoi(m.logGotoInput); err == nil {
						m.gotoLogLine(n)
						m.logFollow = false
					}
					m.logGotoMode = false
					m.logGotoInput = ""
				case "esc":
					m.logGotoMode = false
					m.logGotoInput = ""
				case "backspace":
					if len(m.logGotoInput) > 0 {
						m.logGotoInput = m.logGotoInput[:len(m.logGotoInput)-1]
					}
				default:
					if len(msg.Runes) == 1 && msg.Runes[0] >= '0' && msg.Runes[0] <= '9' {
						m.logGotoInput += string(msg.Runes[0])
					}
				}
				return m, tea.Batch(cmds...)
			}

			// Search prompt also takes over the keyboard entirely.
			if m.logSearchMode {
				switch msg.String() {
				case "enter":
					m.runLogSearch()
					m.logSearchMode = false
					m.logSearchInput = ""
				case "esc":
					m.logSearchMode = false
					m.logSearchInput = ""
				case "backspace":
					if len(m.logSearchInput) > 0 {
						m.logSearchInput = m.logSearchInput[:len(m.logSearchInput)-1]
					}
				default:
					if len(msg.Runes) == 1 && msg.Runes[0] >= 32 && msg.Runes[0] != 127 {
						m.logSearchInput += string(msg.Runes[0])
					}
				}
				return m, tea.Batch(cmds...)
			}
			// Esc clears an active search; other keys keep the highlight
			// (and the cursor) so next/prev navigation stays usable.
			if m.logSearchQuery != "" && msg.String() == "esc" {
				m.logSearchQuery = ""
				m.logSearchMatches = nil
				m.logSearchIdx = 0
				m.logCursorLine = 0
				return m, nil
			}

			switch msg.String() {
			case "up", "k":
				if m.logCursorLine > 0 {
					m.logCursorLine--
					m.logFollow = false
				}
			case "down", "j":
				if m.logCursorLine < len(m.logLines)-1 {
					m.logCursorLine++
					m.logFollow = false
				}
			case "home":
				m.logCursorLine = 0
				m.logFollow = false
				m.logsViewport.GotoTop()
			case "end":
				if len(m.logLines) > 0 {
					m.logCursorLine = len(m.logLines) - 1
				} else {
					m.logCursorLine = 0
				}
				m.logFollow = false
				m.logsViewport.GotoBottom()
			case "f":
				m.logFollow = !m.logFollow
				if m.logFollow {
					m.logsViewport.GotoBottom()
				}
				return m, tea.Batch(cmds...)
			case "g":
				m.logGotoMode = true
				m.logGotoInput = ""
				return m, tea.Batch(cmds...)
			case "/":
				m.logSearchMode = true
				m.logSearchInput = ""
				return m, tea.Batch(cmds...)
			case "n":
				m.nextLogSearch(1)
				return m, tea.Batch(cmds...)
			case "N":
				m.nextLogSearch(-1)
				return m, tea.Batch(cmds...)
			}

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
					m.clearFileSelections()
					if m.currentSection != SectionContainers {
						m.stopLogStream()
					} else {
						m.syncContainerSelection()
					}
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
						m.clearFileSelections()
						if m.currentTab == TabFiles {
							m.currentFocus = FocusFilePaneLocal
						}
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
			} else if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				// On the file manager, arrows always navigate the active file
				// pane (container when it is focused, otherwise local), even if
				// the overall focus is the workspace.
				if m.currentFocus == FocusFilePaneContainer {
					if m.selectedContIdx > 0 {
						m.selectedContIdx--
					}
				} else if m.selectedLocalIdx > 0 {
					m.selectedLocalIdx--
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
					m.refreshSelectedContainerID()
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
			} else if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneContainer {
					if m.selectedContIdx < len(m.containerFiles)-1 {
						m.selectedContIdx++
					}
				} else if m.selectedLocalIdx < len(m.localFiles)-1 {
					m.selectedLocalIdx++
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
						m.refreshSelectedContainerID()
						if m.currentSection == SectionContainers {
							cmds = append(cmds, m.loadContainerTabContentCmd())
						}
					}
				}
			}

		case "shift+up", "shift+k":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneContainer {
					if m.containerSelAnchor < 0 {
						m.containerSelAnchor = m.selectedContIdx
					}
					if m.selectedContIdx > 0 {
						m.selectedContIdx--
					}
					setRange(&m.containerSelection, m.containerSelAnchor, m.selectedContIdx, len(m.containerFiles))
				} else {
					if m.localSelAnchor < 0 {
						m.localSelAnchor = m.selectedLocalIdx
					}
					if m.selectedLocalIdx > 0 {
						m.selectedLocalIdx--
					}
					setRange(&m.localSelection, m.localSelAnchor, m.selectedLocalIdx, len(m.localFiles))
				}
			}

		case "shift+down", "shift+j":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneContainer {
					if m.containerSelAnchor < 0 {
						m.containerSelAnchor = m.selectedContIdx
					}
					if m.selectedContIdx < len(m.containerFiles)-1 {
						m.selectedContIdx++
					}
					setRange(&m.containerSelection, m.containerSelAnchor, m.selectedContIdx, len(m.containerFiles))
				} else {
					if m.localSelAnchor < 0 {
						m.localSelAnchor = m.selectedLocalIdx
					}
					if m.selectedLocalIdx < len(m.localFiles)-1 {
						m.selectedLocalIdx++
					}
					setRange(&m.localSelection, m.localSelAnchor, m.selectedLocalIdx, len(m.localFiles))
				}
			}

		case "home", "end", "pgup", "pgdown":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				page := m.termHeight / 3
				if page < 5 {
					page = 5
				}
				move := func(cur, n int) int {
					switch msg.String() {
					case "home":
						return 0
					case "end":
						if n > 0 {
							return n - 1
						}
						return cur
					case "pgup":
						cur -= page
						if cur < 0 {
							cur = 0
						}
						return cur
					case "pgdown":
						cur += page
						if cur > n-1 {
							cur = n - 1
						}
						return cur
					}
					return cur
				}
				if m.currentFocus == FocusFilePaneContainer {
					m.selectedContIdx = move(m.selectedContIdx, len(m.containerFiles))
				} else {
					m.selectedLocalIdx = move(m.selectedLocalIdx, len(m.localFiles))
				}
			}

		case " ":
			// Toggle multi-selection of the item under the active file pane.
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx {
					idx := m.selectedContIdx
					if m.containerSelection == nil {
						m.containerSelection = map[int]bool{}
					}
					m.containerSelection[idx] = !m.containerSelection[idx]
				} else if len(m.localFiles) > m.selectedLocalIdx {
					idx := m.selectedLocalIdx
					if m.localSelection == nil {
						m.localSelection = map[int]bool{}
					}
					m.localSelection[idx] = !m.localSelection[idx]
				}
			}

		case "enter":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					if f.IsDir {
						m.localPath = filepath.Join(m.localPath, f.Name)
						m.selectedLocalIdx = 0
					m.clearFileSelections()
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
						m.containerSelection = nil
						if len(m.containers) > m.selectedIdx {
							c := m.containers[m.selectedIdx]
							cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
						}
					}
				}
			} else if m.currentSection == SectionImages && len(m.images) > m.selectedIdx {
				img := m.images[m.selectedIdx]
				m.runForm = RunContainerForm{ImageName: img.Tag, ContainerName: "", PortBindings: "8080:80"}
				m.formActiveField = 0
				m.activeModal = ModalRunContainer
			} else if m.currentSection == SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.dockerService.ComposeInspectCmd(st.Name))
			}

		case "u":
			if m.currentSection == SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Starting compose stack '%s'", st.Name)))
				cmds = append(cmds, m.dockerService.ComposeUpCmd(st.Name))
			}

		case "v":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				if m.currentFocus == FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
					f := m.localFiles[m.selectedLocalIdx]
					if !f.IsDir {
						if !isTextFile(f.Name) {
							m.statusNotification = "Viewing not supported for binary file: " + f.Name
						} else {
							cmds = append(cmds, m.dockerService.ReadFileContentCmd(filepath.Join(m.localPath, f.Name), false, ""))
						}
					}
				} else if m.currentFocus == FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
					f := m.containerFiles[m.selectedContIdx]
					if !f.IsDir {
						if !isTextFile(f.Name) {
							m.statusNotification = "Viewing not supported for binary file: " + f.Name
						} else {
							c := m.containers[m.selectedIdx]
							cmds = append(cmds, m.dockerService.ReadFileContentCmd(filepath.Join(m.containerPath, f.Name), true, c.ID))
						}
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
				} else if m.currentFocus == FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
					f := m.containerFiles[m.selectedContIdx]
					m.moveFileForm = MoveFileForm{
						OldPath:     filepath.Join(m.containerPath, f.Name),
						NewName:     f.Name,
						IsContainer: true,
					}
					m.activeModal = ModalMoveFile
				}
			}

		case "x":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles && len(m.containers) > m.selectedIdx {
				if m.currentFocus == FocusFilePaneContainer && (len(m.containerSelection) > 0 || len(m.containerFiles) > m.selectedContIdx) {
					idxs := selectedOrCurrent(m.containerSelection, m.selectedContIdx, len(m.containerFiles))
					var paths []string
					var display []string
					for _, idx := range idxs {
						if idx >= 0 && idx < len(m.containerFiles) {
							paths = append(paths, m.containers[m.selectedIdx].ID+":"+filepath.Join(m.containerPath, m.containerFiles[idx].Name))
							display = append(display, m.containerFiles[idx].Name)
						}
					}
					if len(paths) > 0 {
						m.pendingDeletes = paths
						m.pendingDeleteCont = true
						m.confirmData = ConfirmModalData{
							Title:       "Confirm Delete Container Path",
							Message:     fmt.Sprintf("Delete %d item(s): %s?", len(paths), strings.Join(display, ", ")),
							Action:      ActionDeleteSelection,
							TargetName:  strings.Join(display, ", "),
							IsDangerous: true,
						}
						m.activeModal = ModalConfirm
					}
				} else if len(m.localSelection) > 0 || len(m.localFiles) > m.selectedLocalIdx {
					idxs := selectedOrCurrent(m.localSelection, m.selectedLocalIdx, len(m.localFiles))
					var paths []string
					var display []string
					for _, idx := range idxs {
						if idx >= 0 && idx < len(m.localFiles) {
							paths = append(paths, filepath.Join(m.localPath, m.localFiles[idx].Name))
							display = append(display, m.localFiles[idx].Name)
						}
					}
					if len(paths) > 0 {
						m.pendingDeletes = paths
						m.pendingDeleteCont = false
						m.confirmData = ConfirmModalData{
							Title:       "Confirm Delete Local Path",
							Message:     fmt.Sprintf("Delete %d item(s): %s?", len(paths), strings.Join(display, ", ")),
							Action:      ActionDeleteSelection,
							TargetName:  strings.Join(display, ", "),
							IsDangerous: true,
						}
						m.activeModal = ModalConfirm
					}
				}
				m.clearFileSelections()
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

		case "ctrl+r":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
				cmds = append(cmds, m.loadContainerTabContent(true))
			}

		case "e":
			if m.currentSection == SectionContainers && m.currentTab == TabFiles {
			if m.currentFocus == FocusFilePaneLocal && len(m.localFiles) > m.selectedLocalIdx {
				f := m.localFiles[m.selectedLocalIdx]
				if !f.IsDir {
					if !isTextFile(f.Name) {
						m.statusNotification = "Editing not supported for binary file: " + f.Name
					} else {
						m.editFileForm = EditFileForm{
							FilePath:    filepath.Join(m.localPath, f.Name),
							IsContainer: false,
						}
						m.activeModal = ModalEditFile
						cmds = append(cmds, m.dockerService.ReadFileContentCmd(m.editFileForm.FilePath, false, ""))
					}
				}
			} else if m.currentFocus == FocusFilePaneContainer && len(m.containerFiles) > m.selectedContIdx && len(m.containers) > m.selectedIdx {
				f := m.containerFiles[m.selectedContIdx]
				if !f.IsDir {
					if !isTextFile(f.Name) {
						m.statusNotification = "Viewing/editing not supported for binary file: " + f.Name
					} else {
						c := m.containers[m.selectedIdx]
						m.editFileForm = EditFileForm{
							FilePath:    filepath.Join(m.containerPath, f.Name),
							IsContainer: true,
						}
						m.activeModal = ModalEditFile
						cmds = append(cmds, m.dockerService.ReadFileContentCmd(m.editFileForm.FilePath, true, c.ID))
					}
				}
			}
			} else if m.currentSection == SectionContainers && m.currentTab == TabEnv && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.editEnvForm = EditEnvForm{
					ContainerID: c.ID,
					EnvContent:  strings.Join(c.Env, "\n"),
					CursorPos:   0,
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
			} else if m.currentSection == SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.dockerService.ComposeLogsCmd(st.Name))
			}

		case "d":
			if m.currentSection == SectionContainers && m.currentTab == TabLogs && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.saveLogForm = SaveLogForm{
					ContainerID: c.ID,
					Directory:   userHomeDir(),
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
			} else if m.currentSection == SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Stopping compose stack '%s'", st.Name)))
				cmds = append(cmds, m.dockerService.ComposeDownCmd(st.Name))
			}

		case "s":
			if m.currentSection == SectionContainers && m.currentTab == TabEnv && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				m.saveLogForm = SaveLogForm{
					ContainerID: c.ID,
					Directory:   userHomeDir(),
					FileName:    fmt.Sprintf("%s.env", c.Name),
				}
				m.formActiveField = 0
				m.activeModal = ModalSaveLog
			} else if m.currentSection == SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Starting container '%s'", c.Name)))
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
			} else if m.currentSection == SectionImages && len(m.images) > m.selectedIdx {
				img := m.images[m.selectedIdx]
				safe := strings.NewReplacer("/", "_", ":", "_", " ", "_").Replace(img.Tag)
				fileName := normalizeUserPath(filepath.Join(".", safe+".tar"))
				cmds = append(cmds, m.startOp(fmt.Sprintf("Saving image '%s' to %s", img.Tag, fileName)))
				cmds = append(cmds, m.dockerService.SaveImageCmd(img.ID, fileName))
			}

		case "t":
			if m.currentSection == SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Stopping container '%s'", c.Name)))
				cmds = append(cmds, m.dockerService.StopContainerCmd(c.ID))
			}

		case "R":
			if m.currentSection == SectionContainers && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Restarting container '%s'", c.Name)))
				cmds = append(cmds, m.dockerService.RestartContainerCmd(c.ID))
			} else if m.currentSection == SectionCompose && len(m.compose) > m.selectedIdx {
				st := m.compose[m.selectedIdx]
				cmds = append(cmds, m.startOp(fmt.Sprintf("Restarting compose stack '%s'", st.Name)))
				cmds = append(cmds, m.dockerService.ComposeRestartCmd(st.Name))
			}

		case "p":
			if m.currentSection == SectionImages {
				m.pullImageForm = PullImageForm{ImageName: "alpine:latest"}
				m.formActiveField = 0
				m.activeModal = ModalPullImage
			} else if m.currentSection == SectionSystem {
			m.confirmData = ConfirmModalData{
				Title:       "Prune Docker",
				Message:     "Removes stopped containers, unused networks, and images not used for 24+ hours. Your volumes (data) are kept.",
				Action:      ActionPruneSystem,
				TargetID:    "system",
				TargetName:  "Docker resources",
				IsDangerous: false,
				Risk:        RiskSafe,
				ShowRisk:    true,
				WhatFrees:   "Stopped containers, unused networks, and images unused for 24+ hours.",
				WhatKeeps:   "Volumes (your data), running containers, and images still in use.",
			}
			m.activeModal = ModalConfirm
		}

	case "b":
		if m.currentSection == SectionSystem {
			m.confirmData = ConfirmModalData{
				Title:       "Clean Build Cache",
				Message:     "Removes build artifacts while keeping the source cache so rebuilds stay fast.",
				Action:      ActionPruneBuildxSourceCache,
				TargetID:    "buildx-source",
				TargetName:  "Build cache",
				IsDangerous: false,
				Risk:        RiskSafe,
				ShowRisk:    true,
				WhatFrees:   "Build artifacts (exec cache).",
				WhatKeeps:   "Source cache (git, local context) — rebuilds stay fast.",
			}
			m.activeModal = ModalConfirm
		}

	case "B":
		if m.currentSection == SectionSystem {
			m.confirmData = ConfirmModalData{
				Title:       "Clean ALL Build Cache",
				Message:     "Removes ALL build cache, including the source cache. Sources may need to be re-downloaded afterwards.",
				Action:      ActionPruneBuildxAll,
				TargetID:    "buildx-all",
				TargetName:  "All build cache",
				IsDangerous: true,
				Risk:        RiskAggressive,
				ShowRisk:    true,
				WhatFrees:   "ALL build cache, including the source cache.",
				WhatKeeps:   "Nothing — git/local sources may need re-downloading.",
			}
			m.activeModal = ModalConfirm
		}

		case "i":
			cmd := m.triggerInspectForSelected()
			if cmd != nil {
				cmds = append(cmds, cmd)
			}

		case "r":
			// Reverse the sort direction of the current list (or toggle via a
			// column header click with the mouse — see hitTest).
			if m.currentSection != SectionSystem {
				m.toggleSortDir(m.currentSection)
				m.clampSelection(m.getCurrentSectionListLength())
			}

		case "c":
			// On the file manager the same key copies the selected item(s) in the
			// active direction (container→local when the container pane is
			// focused, local→container otherwise). A non-empty multi-selection
			// set is copied in full; otherwise only the current item is copied.
			if m.currentSection == SectionContainers && m.currentTab == TabFiles && len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				if m.currentFocus == FocusFilePaneContainer {
					idxs := selectedOrCurrent(m.containerSelection, m.selectedContIdx, len(m.containerFiles))
					any := false
					// Check first file for local overwrite conflict
					for _, idx := range idxs {
						if idx < 0 || idx >= len(m.containerFiles) {
							continue
						}
						f := m.containerFiles[idx]
						if f.IsDir {
							continue // container→local dir copy is unsupported
						}
						cPath := filepath.Join(m.containerPath, f.Name)
						localDst := filepath.Join(m.localPath, f.Name)
						// Check if local file exists
						if _, err := os.Stat(localDst); err == nil {
							// File exists, show overwrite confirmation
							m.confirmData = ConfirmModalData{
								Title:       "File Exists",
								Message:     fmt.Sprintf("File '%s' already exists in local directory. Overwrite?", f.Name),
								Action:      ActionOverwriteFile,
								TargetName:  f.Name,
								IsDangerous: true,
								SrcPath:     cPath,
								DstPath:     localDst,
								IsContainer: true,
								ContainerID: c.ID,
								IsMove:      false,
							}
							m.activeModal = ModalConfirm
							return m, tea.Batch(cmds...)
						}
						cmds = append(cmds, m.dockerService.DownloadFromContainerCmd(c.ID, cPath, m.localPath))
						any = true
						break // Only copy first file for now, rest will follow after confirmation
					}
					if any && m.activeModal == ModalNone {
						cmds = append(cmds, m.startOp("Copying selected → local"))
					}
				} else {
					idxs := selectedOrCurrent(m.localSelection, m.selectedLocalIdx, len(m.localFiles))
					any := false
					for _, idx := range idxs {
						if idx < 0 || idx >= len(m.localFiles) {
							continue
						}
						f := m.localFiles[idx]
						if f.IsDir {
							continue // local→container dir copy is unsupported
						}
						localSrc := filepath.Join(m.localPath, f.Name)
						// Note: Container file existence check requires async docker exec,
						// so we skip it for now and let Docker overwrite.
						cmds = append(cmds, m.dockerService.UploadToContainerCmd(c.ID, localSrc, m.containerPath))
						any = true
						break // Only copy first file for now
					}
					if any && m.activeModal == ModalNone {
						cmds = append(cmds, m.startOp("Copying selected → container"))
					}
				}
				m.clearFileSelections()
				break
			}
			m.formActiveField = 0
			if m.currentSection == SectionContainers {
				m.activeModal = ModalRunContainer
			} else if m.currentSection == SectionNetworks {
				m.activeModal = ModalCreateNetwork
			} else if m.currentSection == SectionVolumes {
				m.activeModal = ModalCreateVolume
			} else if m.currentSection == SectionSystem {
				m.cleanupForm = CleanupForm{
					ReservedSpace:      "5g",
					BuildCacheMaxAge:   "168h",
					Until:              "24h",
					RunBuildxReserve:   true,
					RunBuildxUntil:     true,
					RunSystemPrune:     true,
					RunContainersPrune: true,
					RunComposeDown:     false,
				}
				m.activeModal = ModalCleanup
			}
		}
	}

	return m, tea.Batch(cmds...)
}

// formField links a label/placeholder to a string field of a form struct so
// the generic text-input machinery can read and write values without a
// per-modal switch.
type formField struct {
	label       string
	placeholder string
	value       *string
}

func (m *Model) formFields() []formField {
	switch m.activeModal {
	case ModalRunContainer:
		return []formField{
			{"Image Name:*", "e.g. nginx:latest", &m.runForm.ImageName},
			{"Container Name:", "optional", &m.runForm.ContainerName},
			{"Ports (e.g. 8080:80):", "", &m.runForm.PortBindings},
			{"Env Vars (A=1,B=2):", "", &m.runForm.EnvVars},
			{"Volumes (host:cont):", "", &m.runForm.VolumeMount},
		}
	case ModalCreateNetwork:
		return []formField{
			{"Name:*", "my-net", &m.createNetForm.Name},
			{"Driver:", "bridge", &m.createNetForm.Driver},
			{"Subnet:", "172.20.0.0/16", &m.createNetForm.Subnet},
		}
	case ModalCreateVolume:
		return []formField{
			{"Name:*", "my-vol", &m.createVolForm.Name},
			{"Driver:", "local", &m.createVolForm.Driver},
		}
	case ModalLimits:
		return []formField{
			{"CPU Limit (cores):", "1.0", &m.limitsForm.CPUInput},
			{"Memory Limit:", "512M", &m.limitsForm.MemoryInput},
		}
	case ModalSaveLog:
		return []formField{
			{"Directory:*", "~/logs or /abs/path", &m.saveLogForm.Directory},
			{"File Name:*", "container.log", &m.saveLogForm.FileName},
		}
	case ModalPullImage:
		return []formField{
			{"Image Name:*", "nginx:latest", &m.pullImageForm.ImageName},
		}
	case ModalScaleCompose:
		return []formField{
			{"Stack Name:", "", &m.scaleComposeForm.StackName},
			{"Service Name:", "", &m.scaleComposeForm.ServiceName},
			{"Replicas:", "1", &m.scaleComposeForm.Replicas},
		}
	case ModalMoveFile:
		return []formField{
			{"New Name:*", "file.txt", &m.moveFileForm.NewName},
		}
	case ModalCleanup:
		return []formField{
			{"Project Name (compose):", "my-project", &m.cleanupForm.ProjectName},
			{"Reserved Space (buildx):", "5g", &m.cleanupForm.ReservedSpace},
			{"Build Cache Max Age:", "168h", &m.cleanupForm.BuildCacheMaxAge},
			{"Prune Until Filter:", "24h", &m.cleanupForm.Until},
		}
	}
	return nil
}

func buildModalInputs(fields []formField) []textinput.Model {
	inputs := make([]textinput.Model, 0, len(fields))
	for _, f := range fields {
		ti := textinput.New()
		ti.SetValue(*f.value)
		ti.Placeholder = f.placeholder
		ti.Width = 50
		inputs = append(inputs, ti)
	}
	if len(inputs) > 0 {
		inputs[0].Focus()
	}
	return inputs
}

func newModalTextArea(content string) textarea.Model {
	ta := textarea.New()
	ta.SetValue(content)
	ta.SetWidth(70)
	ta.SetHeight(18)
	ta.Focus()
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("ctrl+enter"), key.WithKeys("shift+enter"))
	return ta
}

func (m *Model) isTextInputModal() bool {
	switch m.activeModal {
	case ModalRunContainer, ModalCreateNetwork, ModalCreateVolume, ModalLimits,
		ModalSaveLog, ModalPullImage, ModalScaleCompose, ModalMoveFile:
		return true
	}
	return false
}

func (m *Model) isTextAreaModal() bool {
	return m.activeModal == ModalEditEnv || m.activeModal == ModalEditFile
}

func (m *Model) initModalInputs() {
	m.formActiveField = 0
	m.lastModalInit = m.activeModal
	if fields := m.formFields(); fields != nil {
		m.modalInputs = buildModalInputs(fields)
		m.modalTextArea = textarea.Model{}
		return
	}
	if m.isTextAreaModal() {
		content := ""
		if m.activeModal == ModalEditEnv {
			content = m.editEnvForm.EnvContent
		} else if m.activeModal == ModalEditFile {
			content = m.editFileForm.Content
		}
		m.modalTextArea = newModalTextArea(content)
		m.modalInputs = nil
	}
}

func (m *Model) syncInputsToForm() {
	fields := m.formFields()
	for i := range fields {
		if i < len(m.modalInputs) {
			*fields[i].value = m.modalInputs[i].Value()
		}
	}
}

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
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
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
	case "enter", "ctrl+enter":
		return m.submitTextArea()
	}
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
func (m *Model) handleMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	// Mouse wheel (and any non-left button) is forwarded to the active
	// scrollable viewport so logs / inspect panes can be scrolled with the
	// wheel. This also prevents a stray container selection while scrolling.
	if msg.Button != tea.MouseButtonLeft {
		switch {
		case m.activeModal == ModalInspect || m.activeModal == ModalViewFile:
			m.inspectViewport, _ = m.inspectViewport.Update(msg)
		case m.currentSection == SectionContainers && m.currentTab == TabLogs && m.currentFocus == FocusWorkspace:
			m.logsViewport, _ = m.logsViewport.Update(msg)
		}
		return m, tea.Batch(cmds...)
	}
	if msg.Action != tea.MouseActionPress {
		return m, tea.Batch(cmds...)
	}

	x, y := msg.X, msg.Y
	layout := m.computeLayout()

	if m.activeModal != ModalNone {
		modalCmd := m.handleModalMouse(x, y)
		return m, tea.Batch(append(cmds, modalCmd)...)
	}

	// Sidebar: each section occupies two terminal rows (item + blank line),
	// starting at terminal row 2. The sidebar box is SidebarWidth-2 wide, so its
	// content spans columns [0, SidebarWidth-2).
	if x < layout.SidebarWidth-2 {
		secIdx := (y - 2) / 2
		if secIdx >= 0 && secIdx <= 5 {
			m.currentSection = Section(secIdx)
			m.currentFocus = FocusSidebar
			m.selectedIdx = 0
			cmds = append(cmds, m.refreshCurrentSectionCmd())
		}
		return m, tea.Batch(cmds...)
	}

	wx := x - layout.SidebarWidth // workspace box x (sidebar box is SidebarWidth-2 wide + 2 for border+padding)
	// Workspace box has border(1) + padding(1) = 2 chars before content.
	// Tab bar is rendered at workspace content x=0, so adjust wx by -2.
	contentX := wx - 2
	if contentX < 0 {
		contentX = 0
	}

	if m.currentSection == SectionContainers {
		// Container tabs sit on terminal row 2.
		if y == 2 {
			prev := m.currentTab
			m.handleContainerTabClick(contentX)
			if m.currentTab != prev {
				m.refreshSelectedContainerID()
				m.clearFileSelections()
				if m.currentTab == TabFiles {
					m.currentFocus = FocusFilePaneLocal
				}
				cmds = append(cmds, m.loadContainerTabContentCmd())
			}
			return m, tea.Batch(cmds...)
		}
		switch m.currentTab {
		case TabDetails:
			if idx := m.visibleListIndex(len(m.containers), y, 6, m.selectedIdx); idx >= 0 {
				m.currentFocus = FocusWorkspace
				m.selectedIdx = idx
				m.refreshSelectedContainerID()
				m.clampSelection(len(m.containers))
				cmds = append(cmds, m.loadContainerTabContentCmd())
			}
		case TabTop:
			if idx := m.visibleListIndex(len(m.activeProcesses), y, 6, m.selectedProcIdx); idx >= 0 {
				m.currentFocus = FocusWorkspace
				m.selectedProcIdx = idx
			}
		case TabFiles:
			paneWidth := (layout.WorkspaceWidth - 4) / 2
			if contentX < paneWidth {
				m.currentFocus = FocusFilePaneLocal
				if idx := m.visibleListIndex(len(m.localFiles), y, 8, m.selectedLocalIdx); idx >= 0 {
					m.selectedLocalIdx = idx
					// Check for double-click on directory
					if m.isDoubleClick(x, y, FocusFilePaneLocal) && idx < len(m.localFiles) && m.localFiles[idx].IsDir {
						f := m.localFiles[idx]
						if f.Name == ".." {
							m.localPath = filepath.Dir(m.localPath)
						} else {
							m.localPath = filepath.Join(m.localPath, f.Name)
						}
						m.selectedLocalIdx = 0
						m.clearFileSelections()
						cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
					}
				}
			} else {
				m.currentFocus = FocusFilePaneContainer
				if idx := m.visibleListIndex(len(m.containerFiles), y, 8, m.selectedContIdx); idx >= 0 {
					m.selectedContIdx = idx
					// Check for double-click on directory
					if m.isDoubleClick(x, y, FocusFilePaneContainer) && idx < len(m.containerFiles) && m.containerFiles[idx].IsDir && len(m.containers) > m.selectedIdx {
						f := m.containerFiles[idx]
						c := m.containers[m.selectedIdx]
						if f.Name == ".." {
							m.containerPath = filepath.Dir(m.containerPath)
						} else {
							m.containerPath = filepath.Join(m.containerPath, f.Name)
						}
						m.selectedContIdx = 0
						m.containerSelection = nil
						cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
					}
				}
			}
		default:
			m.currentFocus = FocusWorkspace
		}
		return m, tea.Batch(cmds...)
	}

	// Plain list sections: table header occupies rows 2-3, data rows from 4.
	n := 0
	switch m.currentSection {
	case SectionImages:
		n = len(m.images)
	case SectionNetworks:
		n = len(m.networks)
	case SectionVolumes:
		n = len(m.volumes)
	case SectionCompose:
		n = len(m.compose)
	}
	if idx := m.visibleListIndex(n, y, 4, m.selectedIdx); idx >= 0 {
		m.currentFocus = FocusWorkspace
		m.selectedIdx = idx
	}
	return m, tea.Batch(cmds...)
}

// visibleListIndex maps a terminal row inside a table to the corresponding
// item index, accounting for the list's current scroll offset. dataTop is the
// terminal row of the first visible data row. It returns -1 when the click is
// above the data area or outside the list bounds.
func (m *Model) visibleListIndex(total, y, dataTop, selectedIdx int) int {
	if total <= 0 || y < dataTop {
		return -1
	}
	maxLines := m.tableView.height - 2
	if maxLines < 1 {
		maxLines = 10
	}
	startIdx := calculateScrollOffset(selectedIdx, total, maxLines)
	idx := startIdx + (y - dataTop)
	if idx < 0 || idx >= total {
		return -1
	}
	return idx
}

// isDoubleClick detects a double-click within 300ms on the same pane and position.
func (m *Model) isDoubleClick(x, y int, pane FocusArea) bool {
	now := time.Now()
	if now.Sub(m.lastClickTime) < 300*time.Millisecond &&
		m.lastClickX == x && m.lastClickY == y && m.lastClickPane == pane {
		m.lastClickTime = time.Time{} // reset to avoid triple-click
		return true
	}
	m.lastClickTime = now
	m.lastClickX = x
	m.lastClickY = y
	m.lastClickPane = pane
	return false
}

// handleContainerTabClick selects the container tab whose rendered label
// contains the workspace-content-relative x coordinate.
func (m *Model) handleContainerTabClick(wx int) {
	if wx < 0 {
		return
	}
	tabs := []ContainerTab{TabDetails, TabLogs, TabTop, TabFiles, TabEnv}
	pos := 0
	for _, t := range tabs {
		var w int
		if t == m.currentTab {
			w = lipgloss.Width(m.styles.TabActive.Render(t.String()))
		} else {
			w = lipgloss.Width(m.styles.TabInactive.Render(t.String()))
		}
		if wx >= pos && wx < pos+w {
			m.currentTab = t
			return
		}
		pos += w + 1
	}
}

// handleModalMouse handles clicks inside an open modal. Confirm modals get
// distinct Confirm/Cancel halves; text-input modals focus the clicked field.
func (m *Model) handleModalMouse(x, y int) tea.Cmd {
	switch m.activeModal {
	case ModalConfirm:
		if x < m.termWidth/2 {
			m.confirmData.ActiveButton = 0
			m.activeModal = ModalNone
			return m.executeConfirmAction()
		} else {
			m.confirmData.ActiveButton = 1
			m.activeModal = ModalNone
		}
	case ModalRunContainer, ModalCreateNetwork, ModalCreateVolume, ModalLimits,
		ModalSaveLog, ModalPullImage, ModalScaleCompose, ModalMoveFile:
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		n := len(m.modalInputs)
		if n == 0 {
			return nil
		}
		// The form content is vertically centered. It is composed of: a title
		// line, a blank line, the N field lines, a blank line and the hint
		// line, i.e. N+4 lines total.
		boxTop := (m.termHeight - (n + 4)) / 2
		fieldTop := boxTop + 2
		if y >= fieldTop && y < fieldTop+n {
			m.focusModalField(y - fieldTop)
		}
	case ModalCleanup:
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		n := len(m.modalInputs) // 4 text fields
		if n == 0 {
			return nil
		}
		// Form has: title(1) + blank(1) + 4 text fields + blank(1) + "Options:" label(1) + 5 checkboxes + blank(1) + hint(1) = 15 lines
		boxTop := (m.termHeight - 15) / 2
		fieldTop := boxTop + 2
		// Text fields (0-3)
		if y >= fieldTop && y < fieldTop+n {
			m.focusModalField(y - fieldTop)
		}
		// Checkboxes (4-8) - they start at fieldTop + 4 (text fields) + 1 (blank) + 1 (Options label) = fieldTop + 6
		checkboxTop := fieldTop + 6
		if y >= checkboxTop && y < checkboxTop+5 {
			m.formActiveField = 4 + (y - checkboxTop)
		}
	case ModalEditFile, ModalEditEnv:
		// Focus the textarea so keyboard editing works after a mouse click.
		if m.lastModalInit != m.activeModal {
			m.initModalInputs()
		}
		m.modalTextArea.Focus()
	}
	return nil
}

// executeConfirmAction performs the action stored in confirmData (mirrors the
// Enter/Confirm path of handleModalKeys for the ModalConfirm case). It is the
// single source of truth for confirm-modal actions: both the keyboard (Enter/y)
// and the mouse (click Confirm) paths route through it so a missing case here
// would break every confirm action.
func (m *Model) executeConfirmAction() tea.Cmd {
	var cmds []tea.Cmd
	switch m.confirmData.Action {
	case ActionRemoveContainer:
		cmds = append(cmds, m.startOp("Removing container "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.RemoveContainerCmd(m.confirmData.TargetID))
	case ActionRemoveImage:
		cmds = append(cmds, m.startOp("Removing image "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.RemoveImageCmd(m.confirmData.TargetID))
	case ActionRemoveVolume:
		cmds = append(cmds, m.startOp("Removing volume "+m.confirmData.TargetName))
		cmds = append(cmds, m.dockerService.RemoveVolumeCmd(m.confirmData.TargetID))
	case ActionPruneSystem:
		cmds = append(cmds, m.startOp("Pruning Docker resources"))
		cmds = append(cmds, m.dockerService.PruneSystemCmd())
	case ActionKillProcess:
		if len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			cmds = append(cmds, m.startOp("Killing process "+m.confirmData.TargetName))
			cmds = append(cmds, m.dockerService.KillContainerProcessCmd(c.ID, m.confirmData.TargetID))
		}
	case ActionOverwriteFile:
		return m.executeOverwriteAction()
	case ActionDeleteSelection:
		cmds = append(cmds, m.startOp("Deleting selection"))
		cmds = append(cmds, m.deletePendingCmd())
		m.pendingDeletes = nil
	case ActionPruneBuildxSourceCache:
		cmds = append(cmds, m.startOp("Cleaning build cache"))
		cmds = append(cmds, m.dockerService.PruneBuildxSourceCacheCmd())
	case ActionPruneBuildxAll:
		cmds = append(cmds, m.startOp("Cleaning all build cache"))
		cmds = append(cmds, m.dockerService.PruneBuildxAllCmd())
	}
	return tea.Batch(cmds...)
}

// executeOverwriteAction performs the file operation after user confirms overwrite.
func (m *Model) executeOverwriteAction() tea.Cmd {
	var cmds []tea.Cmd
	src := m.confirmData.SrcPath
	dst := m.confirmData.DstPath
	isContainer := m.confirmData.IsContainer
	isMove := m.confirmData.IsMove
	containerID := m.confirmData.ContainerID

	if isContainer && containerID != "" && len(m.containers) > m.selectedIdx {
		c := m.containers[m.selectedIdx]
		if isMove {
			cmd := m.dockerService.RenameContainerPathCmd(c.ID, src, filepath.Base(dst))
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Moving %s → %s", filepath.Base(src), filepath.Base(dst))))
			cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
		} else {
			// Copy container -> local or local -> container
			if m.confirmData.IsMove { // This is actually copy for container
				cmd := m.dockerService.DownloadFromContainerCmd(c.ID, src, filepath.Dir(dst))
				cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Copying %s → local", filepath.Base(src))))
			} else {
				cmd := m.dockerService.UploadToContainerCmd(c.ID, src, filepath.Dir(dst))
				cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Copying %s → container", filepath.Base(src))))
			}
		}
	} else {
		// Local file operations
		if isMove {
			cmd := m.dockerService.RenameLocalPathCmd(src, filepath.Base(dst))
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Moving %s → %s", filepath.Base(src), filepath.Base(dst))))
			cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
		} else {
			// For local copy, we'd need a copy command - for now just use rename as move
			cmd := m.dockerService.RenameLocalPathCmd(src, filepath.Base(dst))
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Moving %s → %s", filepath.Base(src), filepath.Base(dst))))
			cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) submitModal() tea.Cmd {
	var cmds []tea.Cmd
	switch m.activeModal {
	case ModalRunContainer:
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
		return m.dockerService.RunContainerCmd(m.runForm)
	case ModalCreateNetwork:
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
		return m.dockerService.CreateNetworkCmd(m.createNetForm)
	case ModalCreateVolume:
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
		return m.dockerService.CreateVolumeCmd(m.createVolForm)
	case ModalLimits:
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
		return m.dockerService.UpdateContainerLimitsCmd(m.limitsForm, m.systemStats.TotalMemory)
	case ModalSaveLog:
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
		expandedDir := normalizeUserPath(m.saveLogForm.Directory)
		expandedFile := normalizeUserPath(m.saveLogForm.FileName)
		fullPath := filepath.Join(expandedDir, expandedFile)
		return m.dockerService.SaveContainerLogsToFileCmd(m.saveLogForm.ContainerID, fullPath)
	case ModalPullImage:
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
		cmds = append(cmds, m.startOp(fmt.Sprintf("Pulling image '%s'", m.pullImageForm.ImageName)))
		cmds = append(cmds, m.dockerService.PullImageCmd(m.pullImageForm))
		return tea.Batch(cmds...)
	case ModalScaleCompose:
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
		cmds = append(cmds, m.startOp(fmt.Sprintf("Scaling service '%s' to %s replicas", m.scaleComposeForm.ServiceName, m.scaleComposeForm.Replicas)))
		cmds = append(cmds, m.dockerService.ScaleComposeServiceCmd(m.scaleComposeForm))
		return tea.Batch(cmds...)
	case ModalMoveFile:
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.lastModalInit = ModalNone
		oldName := filepath.Base(m.moveFileForm.OldPath)
		newName := m.moveFileForm.NewName
		if m.moveFileForm.IsContainer && len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			cmd := m.dockerService.RenameContainerPathCmd(c.ID, m.moveFileForm.OldPath, newName)
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Renaming %s → %s", oldName, newName)))
			cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
		} else {
			// Check if destination file already exists (local move)
			dstPath := normalizeUserPath(filepath.Join(filepath.Dir(m.moveFileForm.OldPath), newName))
			if _, err := os.Stat(dstPath); err == nil {
				// File exists, show overwrite confirmation
				m.confirmData = ConfirmModalData{
					Title:       "File Exists",
					Message:     fmt.Sprintf("File '%s' already exists. Overwrite?", newName),
					Action:      ActionOverwriteFile,
					TargetName:  newName,
					IsDangerous: true,
					SrcPath:     normalizeUserPath(m.moveFileForm.OldPath),
					DstPath:     dstPath,
					IsContainer: false,
					IsMove:      true,
				}
				m.activeModal = ModalConfirm
				return nil
			}
			cmd := m.dockerService.RenameLocalPathCmd(normalizeUserPath(m.moveFileForm.OldPath), newName)
			cmds = append(cmds, cmd, m.startOp(fmt.Sprintf("Moving %s → %s", oldName, newName)))
			cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
		}
		return tea.Batch(cmds...)
	}
	return nil
}

func (m *Model) submitTextArea() tea.Cmd {
	switch m.activeModal {
	case ModalEditEnv:
		m.activeModal = ModalNone
		m.modalTextArea = textarea.Model{}
		m.lastModalInit = ModalNone
		content := m.modalTextArea.Value()
		if len(m.containers) > m.selectedIdx {
			c := m.containers[m.selectedIdx]
			fileName := fmt.Sprintf("%s.env", c.Name)
			if err := os.WriteFile(fileName, []byte(strings.TrimSpace(content)), 0644); err != nil {
				return func() tea.Msg { return ActionResultMsg{Err: fmt.Errorf("failed to save env: %w", err)} }
			}
			return func() tea.Msg { return ActionResultMsg{Message: "Environment saved to " + fileName} }
		}
		return func() tea.Msg { return ActionResultMsg{Message: "No container selected; environment not saved"} }
	case ModalEditFile:
		m.activeModal = ModalNone
		m.modalTextArea = textarea.Model{}
		m.lastModalInit = ModalNone
		cID := ""
		if m.editFileForm.IsContainer && len(m.containers) > m.selectedIdx {
			cID = m.containers[m.selectedIdx].ID
		}
		return m.dockerService.SaveFileContentCmd(m.editFileForm.FilePath, m.modalTextArea.Value(), m.editFileForm.IsContainer, cID)
	}
	return nil
}

func (m *Model) handleModalKeys(msg tea.KeyMsg) tea.Cmd {
	key := msg.String()

	if key == "esc" {
		m.activeModal = ModalNone
		m.modalInputs = nil
		m.modalTextArea = textarea.Model{}
		m.lastModalInit = ModalNone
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
	case ModalConfirm:
		switch key {
		case "left", "h", "right", "l":
			if m.confirmData.ActiveButton == 0 {
				m.confirmData.ActiveButton = 1
			} else {
				m.confirmData.ActiveButton = 0
			}
		case "n":
			m.confirmData.ActiveButton = 1
			m.activeModal = ModalNone
		case "enter", "y":
			if m.confirmData.ActiveButton == 1 {
				m.activeModal = ModalNone
				return nil
			}
			m.activeModal = ModalNone
			return m.executeConfirmAction()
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
			if m.selectedIdx >= 0 && m.selectedIdx < len(m.containers) {
				m.selectedContainerID = m.containers[m.selectedIdx].ID
			}
			m.activeModal = ModalNone
			return m.loadContainerTabContentCmd()
		}

	case ModalCleanup:
		// Handle ALL navigation for cleanup modal (text fields 0-3 + checkboxes 4-8)
		// This avoids the issue where handleFormModalKeys only cycles through modalInputs (4 fields)
		switch key {
		case "tab", "down":
			if m.formActiveField < 4 && len(m.modalInputs) > 0 {
				m.modalInputs[m.formActiveField].Blur()
			}
			m.formActiveField = (m.formActiveField + 1) % 9
			if m.formActiveField <= 3 {
				m.focusModalField(m.formActiveField)
			}
		case "up":
			if m.formActiveField < 4 && len(m.modalInputs) > 0 {
				m.modalInputs[m.formActiveField].Blur()
			}
			m.formActiveField = (m.formActiveField + 8) % 9
			if m.formActiveField <= 3 {
				m.focusModalField(m.formActiveField)
			}
		case "enter":
			if m.formActiveField <= 3 {
				m.syncInputsToForm()
			}
			return m.executeCleanup()
		case "esc":
			m.activeModal = ModalNone
			m.modalInputs = nil
			m.lastModalInit = ModalNone
			return nil
		case " ":
			if m.formActiveField >= 4 {
				m.toggleCleanupField()
			} else if len(m.modalInputs) > 0 {
				m.updateFormField(&m.cleanupForm.ProjectName, &m.cleanupForm.ReservedSpace, &m.cleanupForm.BuildCacheMaxAge, &m.cleanupForm.Until, nil, " ", false)
			}
		default:
			if len([]rune(key)) == 1 && m.formActiveField <= 3 {
				if len(m.modalInputs) > 0 {
					var cmd tea.Cmd
					m.modalInputs[m.formActiveField], cmd = m.modalInputs[m.formActiveField].Update(msg)
					m.syncInputsToForm()
					return cmd
				}
			}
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
		switch key {
		case "enter":
			// Persist the edited environment variables to a <container>.env file
			// on disk (the in-memory copy is overwritten by the next refresh).
			m.activeModal = ModalNone
			if len(m.containers) > m.selectedIdx {
				c := m.containers[m.selectedIdx]
				fileName := fmt.Sprintf("%s.env", c.Name)
				if err := os.WriteFile(fileName, []byte(strings.TrimSpace(m.editEnvForm.EnvContent)), 0644); err != nil {
					return func() tea.Msg {
						return ActionResultMsg{Err: fmt.Errorf("failed to save env: %w", err)}
					}
				}
				return func() tea.Msg {
					return ActionResultMsg{Message: "Environment saved to " + fileName}
				}
			}
			return func() tea.Msg {
				return ActionResultMsg{Message: "No container selected; environment not saved"}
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
			if len([]rune(key)) == 1 {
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
			return m.dockerService.RenameLocalPathCmd(normalizeUserPath(m.moveFileForm.OldPath), m.moveFileForm.NewName)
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
			expandedDir := normalizeUserPath(m.saveLogForm.Directory)
			expandedFileName := normalizeUserPath(m.saveLogForm.FileName)
			fullPath := filepath.Join(expandedDir, expandedFileName)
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
			cmds := []tea.Cmd{
				m.startOp(fmt.Sprintf("Pulling image '%s'", m.pullImageForm.ImageName)),
				m.dockerService.PullImageCmd(m.pullImageForm),
			}
			return tea.Batch(cmds...)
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

func (m *Model) toggleCleanupField() {
	switch m.formActiveField {
	case 4:
		m.cleanupForm.RunBuildxReserve = !m.cleanupForm.RunBuildxReserve
	case 5:
		m.cleanupForm.RunBuildxUntil = !m.cleanupForm.RunBuildxUntil
	case 6:
		m.cleanupForm.RunSystemPrune = !m.cleanupForm.RunSystemPrune
	case 7:
		m.cleanupForm.RunContainersPrune = !m.cleanupForm.RunContainersPrune
	case 8:
		m.cleanupForm.RunComposeDown = !m.cleanupForm.RunComposeDown
	}
}

func (m *Model) executeCleanup() tea.Cmd {
	m.activeModal = ModalNone
	f := m.cleanupForm
	var cmds []tea.Cmd

	if f.RunBuildxReserve {
		cmds = append(cmds, m.dockerService.BuildxPruneReserveCmd(f.ReservedSpace))
	}
	if f.RunBuildxUntil {
		cmds = append(cmds, m.dockerService.BuildxPruneUntilCmd(f.BuildCacheMaxAge))
	}
	if f.RunSystemPrune {
		cmds = append(cmds, m.dockerService.SystemPruneUntilCmd(f.Until))
	}
	if f.RunContainersPrune {
		cmds = append(cmds, m.dockerService.ContainersPruneUntilCmd(f.Until))
	}
	if f.RunComposeDown {
		cmds = append(cmds, m.dockerService.ComposeDownPruneCmd(f.ProjectName, f.Until))
	}

	if len(cmds) == 0 {
		m.opTotal = 0
		m.opDone = 0
		return func() tea.Msg {
			return ActionResultMsg{Message: "No cleanup tasks selected"}
		}
	}

	// Drive a single progress indicator across all selected cleanup steps.
	m.opRunning = true
	m.opLabel = "Disk Cleanup"
	m.opTotal = len(cmds)
	m.opDone = 0
	return tea.Batch(append([]tea.Cmd{m.opSpinner.Tick}, cmds...)...)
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

// getSelectedContainer safely returns the currently selected container,
// or nil if no container is selected or the index is out of bounds.
func (m *Model) getSelectedContainer() *ContainerItem {
	if len(m.containers) == 0 {
		return nil
	}
	idx := m.containerIndexBySelection()
	if idx < 0 || idx >= len(m.containers) {
		return nil
	}
	return &m.containers[idx]
}

// containerIndexBySelection resolves the container acting as the current
// selection. It prefers the stable selectedContainerID so the choice does not
// drift after a refresh or re-sort, falling back to the raw index.
func (m *Model) containerIndexBySelection() int {
	if m.selectedContainerID != "" {
		for i, c := range m.containers {
			if c.ID == m.selectedContainerID {
				return i
			}
		}
	}
	return m.selectedIdx
}

// containerFileCacheKey builds the cache key for a container directory listing.
func containerFileCacheKey(containerID, path string) string {
	return containerID + "\x00" + path
}

func (m *Model) loadContainerTabContentCmd() tea.Cmd {
	return m.loadContainerTabContent(false)
}

// loadContainerTabContent loads the content for the active container tab. When
// force is false and a container directory listing is already cached for the
// current (containerID, path), it is served from cache to avoid a redundant
// `ls` exec round-trip (e.g. when toggling back to a previously viewed
// container). force=true (ctrl+r) always re-fetches.
func (m *Model) loadContainerTabContent(force bool) tea.Cmd {
	idx := m.containerIndexBySelection()
	if len(m.containers) == 0 || idx >= len(m.containers) {
		return nil
	}
	c := m.containers[idx]

	if m.currentSection != SectionContainers {
		return nil
	}
	// Only stop an active log stream when we are switching away from Logs;
	// other tabs should still be loaded below.
	if m.currentTab != TabLogs {
		m.stopLogStream()
	}

	switch m.currentTab {
	case TabDetails:
		return m.dockerService.FetchContainerStatsCmd(c.ID)
	case TabLogs:
		return m.startLogStream(c.ID, c.Name)
	case TabTop:
		return m.dockerService.FetchContainerTopCmd(c.ID)
	case TabFiles:
		var cmds []tea.Cmd
		if !force {
			if cached, ok := m.containerFileCache[containerFileCacheKey(c.ID, m.containerPath)]; ok {
				m.containerFiles = cached
				if len(m.localFiles) == 0 {
					cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
				}
				return tea.Batch(cmds...)
			}
		}
		// The container listing depends on the selected container + path, so it
		// must be refreshed here. The local pane is host-side and only changes
		// on local navigation (which already re-fetches it), so avoid scanning
		// the host filesystem on every container selection / tab switch.
		cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
		if len(m.localFiles) == 0 {
			cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
		}
		return tea.Batch(cmds...)
	case TabEnv:
		return m.dockerService.FetchContainerEnvCmd(c.ID)
	}
	return nil
}

// stopLogStream closes the active log stream's stop channel (if any), which
// signals the reader goroutine to cancel its Docker request and exit.
func (m *Model) stopLogStream() {
	m.logMu.Lock()
	ch := m.logStopCh
	m.logStopCh = nil
	m.logMu.Unlock()

	if ch != nil {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
}

func (m *Model) startLogStream(id, name string) tea.Cmd {
	m.stopLogStream()
	m.logGen++
	m.logInitialLoad = true
	gen := m.logGen
	stop := make(chan struct{})
	m.logMu.Lock()
	m.logStopCh = stop
	m.logMu.Unlock()
	return m.dockerService.StreamContainerLogsCmd(id, name, stop, gen)
}

// setLogsContent re-renders the gutter + colorized log lines into the viewport
// and jumps to the bottom when following (unless initial load).
func (m *Model) setLogsContent() {
	content := m.renderLogLines()
	m.logsViewport.SetContent(content)
	m.activeLogs = content
	if m.logFollow && !m.logInitialLoad {
		m.logsViewport.GotoBottom()
	}
}

// setStatus sets a temporary status notification message.
func (m *Model) setStatus(msg string) tea.Cmd {
	return func() tea.Msg {
		m.statusNotification = msg
		return nil
	}
}

// isTextFile reports whether a file is likely to have a plain-text
// representation that can be shown/edited in the editor. Binary types (images,
// video, archives, executables, etc.) are rejected so the user gets a clear
// "type not supported" message instead of garbage in the editor.
func isTextFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".txt", ".md", ".markdown", ".go", ".py", ".js", ".ts", ".tsx", ".jsx",
		".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg", ".env",
		".log", ".csv", ".tsv", ".xml", ".html", ".htm", ".css", ".scss",
		".sql", ".c", ".h", ".cpp", ".hpp", ".cc", ".rs", ".java", ".kt",
		".rb", ".php", ".pl", ".lua", ".sh", ".bash", ".zsh", ".ps1", ".bat",
		".gitignore", ".dockerignore", ".editorconfig", ".makefile", "":
		return true
	}
	if base := filepath.Base(name); base == "Dockerfile" || strings.HasPrefix(base, "Dockerfile.") || base == "Makefile" || base == "LICENSE" || base == "README" || base == "COPYING" {
		return true
	}
	return false
}

// clearFileSelections resets the multi-selection state for both panes.
func (m *Model) clearFileSelections() {
	m.localSelection = nil
	m.containerSelection = nil
	m.localSelAnchor = -1
	m.containerSelAnchor = -1
}

// setRange marks every index in [from,to] (clamped) as selected in the given map.
func setRange(sel *map[int]bool, from, to, n int) {
	if *sel == nil {
		*sel = map[int]bool{}
	}
	if from < 0 {
		from = 0
	}
	if to < 0 {
		to = 0
	}
	if from > to {
		from, to = to, from
	}
	for i := from; i <= to && i < n; i++ {
		(*sel)[i] = true
	}
}

// selectedOrCurrent returns the indices to act on: the multi-selection set when
// non-empty, otherwise a single-element slice with the current index.
func selectedOrCurrent(sel map[int]bool, current, n int) []int {
	if len(sel) == 0 {
		if current >= 0 && current < n {
			return []int{current}
		}
		return nil
	}
	idxs := make([]int, 0, len(sel))
	for i := 0; i < n; i++ {
		if sel[i] {
			idxs = append(idxs, i)
		}
	}
	sort.Ints(idxs)
	return idxs
}

// deletePendingCmd builds a batched command that deletes every path stored in
// m.pendingDeletes (local or container paths, based on m.pendingDeleteCont).
func (m *Model) deletePendingCmd() tea.Cmd {
	var cmds []tea.Cmd
	if m.pendingDeleteCont {
		for _, p := range m.pendingDeletes {
			parts := strings.SplitN(p, ":", 2)
			if len(parts) == 2 {
				cmds = append(cmds, m.dockerService.DeleteContainerPathCmd(parts[0], parts[1]))
			}
		}
	} else {
		for _, p := range m.pendingDeletes {
			cmds = append(cmds, m.dockerService.DeleteLocalPathCmd(p))
		}
	}
	cmds = append(cmds, m.startOp(fmt.Sprintf("Deleting %d item(s)", len(m.pendingDeletes))))
	return tea.Batch(cmds...)
}

// refreshFilePanesCmd re-fetches both the container and local directory listings
// for the file manager, so panes reflect the result of an upload/download/
// move/delete operation.
func (m *Model) refreshFilePanesCmd() tea.Cmd {
	var cmds []tea.Cmd
	if len(m.containers) > m.selectedIdx {
		c := m.containers[m.selectedIdx]
		cmds = append(cmds, m.dockerService.ListContainerDirCmd(c.ID, m.containerPath))
	}
	cmds = append(cmds, m.dockerService.FetchLocalFilesCmd(m.localPath))
	return tea.Batch(cmds...)
}

// renderStepBar draws a simple, display-safe determinate bar for multi-step
// operations using ASCII characters (no multi-byte glyphs) so it never distorts
// the terminal layout when the footer truncates it to width.
func (m *Model) renderStepBar() string {
	const width = 16
	total := m.opTotal
	if total <= 0 {
		total = 1
	}
	filled := width * m.opDone / total
	if filled > width {
		filled = width
	}
	return m.styles.Progress.Render("[" + strings.Repeat("#", filled) + strings.Repeat("-", width-filled) + "]")
}

func (m *Model) renderLogLines() string {
	var b strings.Builder
	// Build a set of matched line indices so every search hit is highlighted as a
	// whole line (number + text), with the active match using a brighter style.
	matched := make(map[int]bool)
	curMatch := -1
	if m.logSearchQuery != "" && len(m.logSearchMatches) > 0 {
		for _, idx := range m.logSearchMatches {
			matched[idx] = true
		}
		curMatch = m.logSearchMatches[m.logSearchIdx]
	}
	for i, line := range m.logLines {
		gutter := fmt.Sprintf("%5d ", i+1)
		full := gutter + colorizeLogLine(line, m.styles)
		switch {
		case i == curMatch:
			// Active match: brightest highlight.
			b.WriteString(m.styles.LogSearchHit.Render(full))
		case matched[i]:
			// Any other search match: whole-line highlight so it stands out.
			b.WriteString(m.styles.LogSearchHit.Render(full))
		case i == m.logCursorLine:
			b.WriteString(m.styles.LogCursor.Render(full))
		default:
			b.WriteString(m.styles.LogGutter.Render(gutter))
			if m.logSearchQuery != "" {
				b.WriteString(m.renderLogLineWithSearch(line, m.logSearchQuery))
			} else {
				b.WriteString(colorizeLogLine(line, m.styles))
			}
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// logLineRow returns the cumulative number of wrapped viewport rows above the
// given logical line index. The gutter (gutterW chars) is rendered once per
// logical line and the whole "gutter + text" string is wrapped by the viewport
// at its own width, so the row count is ceil((gutterW + textWidth) / vpWidth).
func (m *Model) logLineRow(lineIdx int) int {
	vw := m.logsViewport.Width
	if vw < 1 {
		vw = 1
	}
	row := 0
	for i := 0; i < lineIdx && i < len(m.logLines); i++ {
		total := gutterW + lipgloss.Width(m.logLines[i])
		rows := (total + vw - 1) / vw
		if rows < 1 {
			rows = 1
		}
		row += rows
	}
	return row
}

func (m *Model) gotoLogLine(n int) {
	if n < 1 || n > len(m.logLines) {
		return
	}
	height := m.logsViewport.Height
	if height < 1 {
		height = 1
	}
	target := m.logLineRow(n - 1)
	maxRow := m.logLineRow(len(m.logLines))
	// Center the target line vertically for easier reading.
	target -= height / 2
	if target > maxRow-height {
		target = maxRow - height
	}
	if target < 0 {
		target = 0
	}
	m.logsViewport.YOffset = target
}

// recomputeLogSearch rebuilds the list of matching line indices for the active
// query over the current log buffer, clamping the active match index. The
// viewport is left untouched so streaming updates don't yank the user's scroll.
func (m *Model) recomputeLogSearch() {
	if m.logSearchQuery == "" {
		m.logSearchMatches = nil
		return
	}
	q := m.logSearchQuery
	m.logSearchMatches = nil
	for i, line := range m.logLines {
		if strings.Contains(strings.ToLower(line), q) {
			m.logSearchMatches = append(m.logSearchMatches, i)
		}
	}
	if m.logSearchIdx >= len(m.logSearchMatches) {
		m.logSearchIdx = 0
	}
}

// runLogSearch commits the typed query, recomputes matches and jumps to the
// first one (if any), turning off follow mode.
func (m *Model) runLogSearch() {
	m.logSearchQuery = strings.ToLower(m.logSearchInput)
	m.logSearchIdx = 0
	m.recomputeLogSearch()
	if len(m.logSearchMatches) > 0 {
		m.logFollow = false
		m.gotoLogLine(m.logSearchMatches[0] + 1)
	}
}

// nextLogSearch moves to the next (dir=+1) or previous (dir=-1) match and jumps.
func (m *Model) nextLogSearch(dir int) {
	if len(m.logSearchMatches) == 0 {
		return
	}
	m.logSearchIdx += dir
	if m.logSearchIdx < 0 {
		m.logSearchIdx = len(m.logSearchMatches) - 1
	}
	if m.logSearchIdx >= len(m.logSearchMatches) {
		m.logSearchIdx = 0
	}
	m.logFollow = false
	m.gotoLogLine(m.logSearchMatches[m.logSearchIdx] + 1)
}

// renderLogLineWithSearch colorizes a log line for severity and wraps every
// case-insensitive occurrence of query in the search-highlight style.
func (m *Model) renderLogLineWithSearch(line, query string) string {
	lower := strings.ToLower(line)
	ql := len(query)
	if ql == 0 {
		return colorizeLogLine(line, m.styles)
	}
	var b strings.Builder
	start := 0
	for {
		idx := strings.Index(lower[start:], query)
		if idx < 0 {
			b.WriteString(colorizeLogLine(line[start:], m.styles))
			break
		}
		abs := start + idx
		if idx > 0 {
			b.WriteString(colorizeLogLine(line[start:abs], m.styles))
		}
		b.WriteString(m.styles.LogSearchHit.Render(line[abs : abs+ql]))
		start = abs + ql
	}
	return b.String()
}

func listenLogStream(ch <-chan LogChunkMsg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return LogStreamEndedMsg{}
		}
		return msg
	}
}

const gutterW = 6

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
	case SectionCompose:
		if len(m.compose) > m.selectedIdx {
			st := m.compose[m.selectedIdx]
			return m.dockerService.ComposeInspectCmd(st.Name)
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

// updateCounts derives the sidebar counters from the slices already loaded
// into the model. This avoids re-querying the Docker API on every 3s stats
// tick just to recompute the numbers.
func (m *Model) updateCounts() {
	m.counts = SidebarCounts{
		Containers: len(m.containers),
		Images:     len(m.images),
		Networks:   len(m.networks),
		Volumes:    len(m.volumes),
		Compose:    len(m.compose),
		System:     0,
	}
}

// applySort reorders the slice for the given section according to its saved
// SortState. Sorting on load (rather than letting the API order drift) keeps
// the highlight stable across refreshes.
func (m *Model) applySort(sec Section) {
	switch sec {
	case SectionContainers:
		m.sortContainers()
	case SectionImages:
		m.sortImages()
	case SectionNetworks:
		m.sortNetworks()
	case SectionVolumes:
		m.sortVolumes()
	case SectionCompose:
		m.sortCompose()
	case SectionSystem:
		// No list to sort.
	}
}

func (m *Model) toggleSortDir(sec Section) {
	switch sec {
	case SectionContainers:
		m.sortPrefs.Containers.Asc = !m.sortPrefs.Containers.Asc
		m.sortContainers()
	case SectionImages:
		m.sortPrefs.Images.Asc = !m.sortPrefs.Images.Asc
		m.sortImages()
	case SectionNetworks:
		m.sortPrefs.Networks.Asc = !m.sortPrefs.Networks.Asc
		m.sortNetworks()
	case SectionVolumes:
		m.sortPrefs.Volumes.Asc = !m.sortPrefs.Volumes.Asc
		m.sortVolumes()
	case SectionCompose:
		m.sortPrefs.Compose.Asc = !m.sortPrefs.Compose.Asc
		m.sortCompose()
	}
}

// tableColumnNames provides human-readable names for each sort column, aligned
// by index with the table renderers.
var tableColumnNames = map[Section][]string{
	SectionContainers: {"ID", "Name", "Image", "State", "Ports", "IP"},
	SectionImages:     {"ID", "Tag", "Size", "Created"},
	SectionNetworks:   {"ID", "Name", "Driver", "Scope", "Subnet", "Gateway"},
	SectionVolumes:    {"Name", "Driver", "Scope", "Mount"},
	SectionCompose:    {"Name", "Running"},
}

// sortStateFor returns a pointer to the SortState for the given section, or nil
// if the section is not sortable.
func (m *Model) sortStateFor(sec Section) *SortState {
	switch sec {
	case SectionContainers:
		return &m.sortPrefs.Containers
	case SectionImages:
		return &m.sortPrefs.Images
	case SectionNetworks:
		return &m.sortPrefs.Networks
	case SectionVolumes:
		return &m.sortPrefs.Volumes
	case SectionCompose:
		return &m.sortPrefs.Compose
	}
	return nil
}

func strLess(a, b string, asc bool) bool {
	if asc {
		return a < b
	}
	return a > b
}

func (m *Model) sortContainers() {
	st := m.sortPrefs.Containers
	sort.SliceStable(m.containers, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 0:
			a, b = m.containers[i].ID, m.containers[j].ID
		case 2:
			a, b = m.containers[i].Image, m.containers[j].Image
		case 3:
			a, b = m.containers[i].State, m.containers[j].State
		case 4:
			a, b = m.containers[i].Ports, m.containers[j].Ports
		case 5:
			a, b = m.containers[i].IPAddress, m.containers[j].IPAddress
		default:
			a, b = m.containers[i].Name, m.containers[j].Name
		}
		return strLess(a, b, st.Asc)
	})
}

func (m *Model) sortImages() {
	st := m.sortPrefs.Images
	sort.SliceStable(m.images, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 0:
			a, b = m.images[i].ID, m.images[j].ID
		case 2:
			a, b = m.images[i].Size, m.images[j].Size
		case 3:
			a, b = m.images[i].CreatedAt, m.images[j].CreatedAt
		default:
			a, b = m.images[i].Tag, m.images[j].Tag
		}
		return strLess(a, b, st.Asc)
	})
}

func (m *Model) sortNetworks() {
	st := m.sortPrefs.Networks
	sort.SliceStable(m.networks, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 0:
			a, b = m.networks[i].ID, m.networks[j].ID
		case 2:
			a, b = m.networks[i].Driver, m.networks[j].Driver
		case 3:
			a, b = m.networks[i].Scope, m.networks[j].Scope
		case 4:
			a, b = m.networks[i].Subnet, m.networks[j].Subnet
		case 5:
			a, b = m.networks[i].Gateway, m.networks[j].Gateway
		default:
			a, b = m.networks[i].Name, m.networks[j].Name
		}
		return strLess(a, b, st.Asc)
	})
}

func (m *Model) sortVolumes() {
	st := m.sortPrefs.Volumes
	sort.SliceStable(m.volumes, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 1:
			a, b = m.volumes[i].Driver, m.volumes[j].Driver
		case 2:
			a, b = m.volumes[i].Scope, m.volumes[j].Scope
		case 3:
			a, b = m.volumes[i].MountPoint, m.volumes[j].MountPoint
		case 4:
			a, b = m.volumes[i].CreatedAt, m.volumes[j].CreatedAt
		default:
			a, b = m.volumes[i].Name, m.volumes[j].Name
		}
		return strLess(a, b, st.Asc)
	})
}

func (m *Model) sortCompose() {
	st := m.sortPrefs.Compose
	sort.SliceStable(m.compose, func(i, j int) bool {
		var a, b string
		switch st.Column {
		case 1:
			a, b = fmt.Sprintf("%d", m.compose[i].RunningCount), fmt.Sprintf("%d", m.compose[j].RunningCount)
		default:
			a, b = m.compose[i].Name, m.compose[j].Name
		}
		return strLess(a, b, st.Asc)
	})
}

// Helper functions for cursor positioning in EditEnvForm
func (m *Model) getLineStart(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	// Convert to runes to handle Unicode correctly
	runes := []rune(text)
	if pos > len(runes) {
		pos = len(runes)
	}
	// Find start of current line (after last newline or start of string)
	for i := pos - 1; i >= 0; i-- {
		if runes[i] == '\n' {
			return i + 1
		}
	}
	return 0
}

func (m *Model) getLineEnd(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	// Convert to runes to handle Unicode correctly
	runes := []rune(text)
	if pos > len(runes) {
		pos = len(runes)
	}
	// Find end of current line (before next newline or end of string)
	for i := pos; i < len(runes); i++ {
		if runes[i] == '\n' {
			return i
		}
	}
	return len(runes)
}

func (m *Model) getCursorPosUp(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	// Convert to runes to handle Unicode correctly
	runes := []rune(text)
	if pos > len(runes) {
		pos = len(runes)
	}
	// Get current line start
	lineStart := m.getLineStart(text, pos)
	// Get previous line start
	if lineStart == 0 {
		return 0 // Already at first line
	}
	// Find start of previous line
	prevLineStart := m.getLineStart(text, lineStart-1)
	// Calculate column position in current line
	column := pos - lineStart
	// Return position in previous line at same column, or end of previous line if shorter
	prevLineEnd := m.getLineEnd(text, prevLineStart)
	targetPos := prevLineStart + column
	if targetPos > prevLineEnd {
		return prevLineEnd
	}
	return targetPos
}

func (m *Model) getCursorPosDown(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	// Convert to runes to handle Unicode correctly
	runes := []rune(text)
	if pos > len(runes) {
		pos = len(runes)
	}
	// Get current line start
	lineStart := m.getLineStart(text, pos)
	// Get current line end
	lineEnd := m.getLineEnd(text, lineStart)
	// Calculate column position in current line
	column := pos - lineStart
	// Find start of next line
	nextLineStart := lineEnd + 1
	if nextLineStart >= len(runes) {
		return len(runes) // Already at last line
	}
	// Find end of next line
	nextLineEnd := m.getLineEnd(text, nextLineStart)
	// Return position in next line at same column, or end of next line if shorter
	targetPos := nextLineStart + column
	if targetPos > nextLineEnd {
		return nextLineEnd
	}
	return targetPos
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
			return m.modalView.RenderRunContainer(m.runForm, m.modalInputs, m.termWidth, m.termHeight)
		case ModalCreateNetwork:
			return m.modalView.RenderCreateNetwork(m.createNetForm, m.modalInputs, m.termWidth, m.termHeight)
		case ModalCreateVolume:
			return m.modalView.RenderCreateVolume(m.createVolForm, m.modalInputs, m.termWidth, m.termHeight)
		case ModalInspect:
			return m.modalView.RenderInspect(m.inspectTitle, m.inspectViewport, m.termWidth, m.termHeight)
		case ModalLimits:
			return m.modalView.RenderLimits(m.limitsForm, m.modalInputs, m.termWidth, m.termHeight)
		case ModalSaveLog:
			return m.modalView.RenderSaveLog(m.saveLogForm, m.modalInputs, m.termWidth, m.termHeight)
		case ModalPullImage:
			return m.modalView.RenderPullImage(m.pullImageForm, m.modalInputs, m.termWidth, m.termHeight)
		case ModalScaleCompose:
			return m.modalView.RenderScaleCompose(m.scaleComposeForm, m.modalInputs, m.termWidth, m.termHeight)
		case ModalEditFile:
			return m.modalView.RenderEditFile(m.editFileForm, m.modalTextArea, m.termWidth, m.termHeight)
		case ModalViewFile:
			return m.modalView.RenderViewFile(m.viewFileModal, m.inspectViewport, m.termWidth, m.termHeight)
		case ModalMoveFile:
			return m.modalView.RenderMoveFile(m.moveFileForm, m.modalInputs, m.termWidth, m.termHeight)
		case ModalEditEnv:
			return m.modalView.RenderEditEnv(m.editEnvForm, m.modalTextArea, m.termWidth, m.termHeight)
		case ModalSelectContainer:
			return m.modalView.RenderSelectContainer(m.containers, m.modalContainerSelect, m.termWidth, m.termHeight)
		case ModalCleanup:
			return m.modalView.RenderCleanup(m.cleanupForm, m.modalInputs, m.formActiveField, m.termWidth, m.termHeight)
		}
	}

	return layout
}

func (m *Model) renderHeader() string {
	connStatus := m.styles.StatusRunning.Render("● Connected")
	if !m.systemStats.Connected {
		connStatus = m.styles.StatusStopped.Render("○ Disconnected")
	}

	active := ""
	if m.currentSection == SectionContainers && len(m.containers) > 0 {
		idx := m.containerIndexBySelection()
		if idx >= 0 && idx < len(m.containers) {
			active = m.styles.AccentText.Render("  |  Active: " + m.containers[idx].Name)
		}
	}

	title := m.styles.Header.Width(m.termWidth - 2).Render(fmt.Sprintf("DOCKERMAN 1.0  |  Host: %s  |  Engine: %s  |  %s%s",
		m.systemStats.HostName, m.systemStats.EngineVer, connStatus, active))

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

	layout := m.computeLayout()
	sidebarWidth := layout.SidebarWidth
	mainHeight := layout.MainHeight

	var items []string
	for _, s := range sections {
		// System is not a countable entity list, so it shows no count (a "(0)"
		// or "(1)" there would be meaningless).
		label := s.label
		if s.sec != SectionSystem {
			label = fmt.Sprintf("%-13s (%d)", s.label, s.count)
		}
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
	layout := m.computeLayout()
	wsWidth := layout.WorkspaceWidth
	mainHeight := layout.MainHeight

	// Set tableView dimensions so tables stretch to fill workspace width.
	m.tableView.SetDimensions(wsWidth, mainHeight-2)

	var body string
	var contextMenu string

	switch m.currentSection {
	case SectionContainers:
		contextMenu = m.renderContainerContextMenu()
		body = m.renderContainersSection()
	case SectionImages:
		contextMenu = m.styles.AccentText.Render("Actions: [Enter] Run | [p] Pull | [s] Save | [d] Remove | [i] Inspect")
		body = m.tableView.RenderImages(m.images, m.selectedIdx)
	case SectionNetworks:
		contextMenu = m.styles.AccentText.Render("Actions: [c] Create | [d] Remove | [i] Inspect")
		body = m.tableView.RenderNetworks(m.networks, m.selectedIdx)
	case SectionVolumes:
		contextMenu = m.styles.AccentText.Render("Actions: [c] Create | [d] Remove | [i] Inspect")
		body = m.tableView.RenderVolumes(m.volumes, m.selectedIdx)
	case SectionCompose:
		contextMenu = m.styles.AccentText.Render("Actions: [Enter] Inspect | [u] Up | [d] Down | [R] Restart | [s] Scale | [l] Logs")
		body = m.tableView.RenderCompose(m.compose, m.selectedIdx)
	case SectionSystem:
		contextMenu = m.styles.AccentText.Render(
			"Actions:\n" +
				"  [c] Disk Cleanup 🟡 — Full configurable cleanup\n" +
				"  [p] Prune Docker 🟢 — Unused containers, networks & images (keeps volumes)\n" +
				"  [b] Clean Build Cache 🟢 — Build artifacts only (keeps source cache)\n" +
				"  [B] Clean ALL Build Cache 🔴 — Removes all Buildx cache (sources may re-download)",
		)
		body = m.renderSystemSection()
	}

	style := m.styles.Workspace
	if m.currentFocus == FocusWorkspace || m.currentFocus == FocusFilePaneLocal || m.currentFocus == FocusFilePaneContainer {
		style = m.styles.WorkspaceFocused
	}

	fullWorkspace := lipgloss.JoinVertical(lipgloss.Left, body, "", contextMenu)
	return style.Width(wsWidth + 2).Height(mainHeight - 2).Render(fullWorkspace)
}

func (m *Model) renderContainerContextMenu() string {
	switch m.currentTab {
	case TabDetails:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [c] Run | [s] Start | [t] Stop | [R] Restart | [e] Shell | [l] Limits | [d] Remove | [i] Inspect")
	case TabLogs:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [f] Toggle Follow | [g] Goto Line | [/] Search | [n/N] Next/Prev | [d] Save Logs to File | [↑/↓] Scroll Logs")
	case TabTop:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [x] Kill Process | [↑/↓] Select Process")
	case TabFiles:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [Tab] Switch Pane | [Enter] Open | [Space] Select | [c] Copy | [v] View | [e] Edit | [m] Move/Rename | [x] Delete")
	case TabEnv:
		return m.styles.AccentText.Render("Actions: [o] Select Container | [e] Edit Variables | [s] Save to .env")
	default:
		return ""
	}
}

func (m *Model) renderContainersSection() string {
	layout := m.computeLayout()
	wsWidth := layout.WorkspaceWidth
	mainHeight := layout.MainHeight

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
		divider := ""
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

			sel := m.containers[m.selectedIdx]
			cid := sel.ID
			if len(cid) > 12 {
				cid = cid[:12]
			}
			stateStyle := m.styles.StatusStopped
			if sel.State == "running" {
				stateStyle = m.styles.StatusRunning
			} else if sel.State == "restarting" || sel.State == "paused" {
				stateStyle = m.styles.StatusWarning
			}
			divider = m.styles.MutedText.Render(strings.Repeat("─", max(20, wsWidth-6)))

			selectedBlock := []string{
				m.styles.AccentText.Render(fmt.Sprintf("● SELECTED: %s (%s)", sel.Name, cid)),
			}
			containerBlock := []string{
				m.styles.TableHeader.Render(fmt.Sprintf("CONTAINER (%s):", sel.Name)),
				fmt.Sprintf("  %s %s   %s %s", m.styles.FieldKey.Render("State:"), stateStyle.Render(sel.State), m.styles.FieldKey.Render("Status:"), m.styles.FieldValue.Render(truncateString(sel.Status, 40))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Image:"), m.styles.FieldValue.Render(truncateString(sel.Image, 40))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Created:"), m.styles.FieldValue.Render(sel.CreatedAt)),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Ports:"), m.styles.FieldValue.Render(truncateString(sel.Ports, 40))),
			}
			statsBlock := []string{
				m.styles.TableHeader.Render(fmt.Sprintf("REAL-TIME STATS (%s):", sel.Name)),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("CPU Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f%%", st.CPUPercent))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Memory Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f MB / %.2f MB (%.2f%%)", memMB, limitMB, memPct))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Network I/O:"), m.styles.FieldValue.Render(fmt.Sprintf("Rx %.2f MB / Tx %.2f MB", rxMB, txMB))),
				fmt.Sprintf("  %s %s", m.styles.FieldKey.Render("Block I/O:"), m.styles.FieldValue.Render(fmt.Sprintf("Read %d B / Write %d B", st.BlockRead, st.BlockWrite))),
			}

			var sb strings.Builder
			sb.WriteString(strings.Join(selectedBlock, "\n"))
			sb.WriteString("\n")
			sb.WriteString(divider)
			sb.WriteString("\n")
			sb.WriteString(strings.Join(containerBlock, "\n"))
			sb.WriteString("\n")
			sb.WriteString(divider)
			sb.WriteString("\n")
			sb.WriteString(strings.Join(statsBlock, "\n"))
			statsContent = sb.String()
		}
		content = lipgloss.JoinVertical(lipgloss.Left, tableContent, "", divider, statsContent)

	case TabLogs:
		if len(m.logLines) > 0 {
			follow := m.styles.MutedText.Render("follow:off")
			if m.logFollow {
				follow = m.styles.StatusRunning.Render("follow:on")
			}
			status := fmt.Sprintf("%s | lines:%d", follow, len(m.logLines))
			if m.logGotoMode {
				status = fmt.Sprintf("GOTO LINE: %s", m.logGotoInput)
			} else if m.logSearchMode {
				status = fmt.Sprintf("SEARCH: %s", m.logSearchInput)
			} else if m.logSearchQuery != "" {
				total := len(m.logSearchMatches)
				cur := 0
				if total > 0 {
					cur = m.logSearchIdx + 1
				}
				status = fmt.Sprintf("match %d/%d | /%s  (n/N to move)", cur, total, m.logSearchQuery)
			}
			content = m.styles.LogsBox.Render(
				lipgloss.JoinVertical(lipgloss.Left, m.logsViewport.View(), m.styles.MutedText.Render(status)),
			)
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

		// Each pane has a border (1) + padding (1) on each side = 4 chars
		// horizontal overhead. Truncate the path labels to the available inner
		// width so a long path cannot wrap and break the two-pane layout.
		paneWidth := (wsWidth - 4) / 2
		if paneWidth < 20 {
			paneWidth = 20
		}
		innerWidth := paneWidth - 4
		if innerWidth < 16 {
			innerWidth = 16
		}

		pathMax := innerWidth - len("Local Path: ") - 1
		if pathMax < 6 {
			pathMax = 6
		}
		localPath := truncateString(m.localPath, pathMax)
		contPath := truncateString(m.containerPath, pathMax)

		maxLines := mainHeight - 13
		if maxLines < 5 {
			maxLines = 5
		}

		localPane := localStyle.Width(paneWidth).Render(fmt.Sprintf("%s %s\n%s", m.styles.FieldKey.Render("Local Path:"), m.styles.FieldValue.Render(localPath), m.tableView.RenderFiles(m.localFiles, m.selectedLocalIdx, m.localSelection, innerWidth, maxLines)))
		containerPane := contStyle.Width(paneWidth).Render(fmt.Sprintf("%s %s\n%s", m.styles.FieldKey.Render("Container Path:"), m.styles.FieldValue.Render(contPath), m.tableView.RenderFiles(m.containerFiles, m.selectedContIdx, m.containerSelection, innerWidth, maxLines)))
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
	hostLoad := fmt.Sprintf(
		"%s %s\n%s %s",
		m.styles.FieldKey.Render("Host CPU Load:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%%", m.systemStats.CPUUsagePct)),
		m.styles.FieldKey.Render("Host Memory:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% of %d MB", m.systemStats.RAMUsagePct, m.systemStats.TotalMemory/(1024*1024))),
	)

	// Aggregate container stats
	containerLoad := ""
	if m.allContainerRunning > 0 {
		memPct := 0.0
		if m.allContainerMemLimit > 0 {
			memPct = float64(m.allContainerMemUsage) / float64(m.allContainerMemLimit) * 100
		}
		hostCPUPct := m.systemStats.CPUUsagePct
		containerCPUPctOfHost := 0.0
		if hostCPUPct > 0 {
			containerCPUPctOfHost = (m.allContainerCPU / hostCPUPct) * 100
		}

		containerLoad = fmt.Sprintf(
			"%s %s\n%s %s\n%s %s\n%s %s",
			m.styles.FieldKey.Render("Containers (running):"), m.styles.FieldValue.Render(fmt.Sprintf("%d", m.allContainerRunning)),
			m.styles.FieldKey.Render("Total Container CPU:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% (%.1f%% of host)", m.allContainerCPU, containerCPUPctOfHost)),
			m.styles.FieldKey.Render("Total Container Memory:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%% (%d MB / %d MB)", memPct, m.allContainerMemUsage/(1024*1024), m.allContainerMemLimit/(1024*1024))),
			m.styles.FieldKey.Render("Container CPU % of Total:"), m.styles.FieldValue.Render(fmt.Sprintf("%.1f%%", containerCPUPctOfHost)),
		)
	} else {
		containerLoad = m.styles.MutedText.Render("No running containers")
	}

	// Host disk usage
	diskUsage := m.diskUsage
	hostTotalGB := float64(diskUsage.HostTotalBytes) / (1024 * 1024 * 1024)
	hostUsedGB := float64(diskUsage.HostUsedBytes) / (1024 * 1024 * 1024)
	hostFreeGB := float64(diskUsage.HostFreeBytes) / (1024 * 1024 * 1024)
	hostUsedPct := 0.0
	if diskUsage.HostTotalBytes > 0 {
		hostUsedPct = float64(diskUsage.HostUsedBytes) / float64(diskUsage.HostTotalBytes) * 100
	}

	// Total Docker disk usage
	dockerTotalMB := (diskUsage.LayersSize + diskUsage.ImagesSize + diskUsage.ContainersSize + diskUsage.VolumesSize) / (1024 * 1024)
	dockerTotalGB := float64(dockerTotalMB) / 1024
	dockerPctOfHost := 0.0
	if diskUsage.HostTotalBytes > 0 {
		dockerPctOfHost = float64(diskUsage.LayersSize+diskUsage.ImagesSize+diskUsage.ContainersSize+diskUsage.VolumesSize) / float64(diskUsage.HostTotalBytes) * 100
	}

	diskLines := []string{
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Host Disk Total:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f GB", hostTotalGB))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Host Disk Used:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f GB (%.1f%%)", hostUsedGB, hostUsedPct))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Host Disk Free:"), m.styles.FieldValue.Render(fmt.Sprintf("%.2f GB", hostFreeGB))),
		"",
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Docker Total Usage:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB (%.2f GB, %.1f%% of host)", dockerTotalMB, dockerTotalGB, dockerPctOfHost))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Layers:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.LayersSize/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Images:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.ImagesSize/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Containers:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.ContainersSize/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("  Volumes:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.VolumesSize/(1024*1024)))),
		fmt.Sprintf("%s %s", m.styles.FieldKey.Render("Reclaimable Space:"), m.styles.FieldValue.Render(fmt.Sprintf("%d MB", diskUsage.ReclaimableSpace/(1024*1024)))),
	}

	return fmt.Sprintf(
		"%s\n\n%s\n\n%s\n\n%s",
		m.styles.TableHeader.Render("SYSTEM RESOURCE & DISK USAGE OVERVIEW"),
		hostLoad,
		containerLoad,
		strings.Join(diskLines, "\n"),
	)
}

func (m *Model) sortIndicator() string {
	st := m.sortStateFor(m.currentSection)
	if st == nil {
		return ""
	}
	names := tableColumnNames[m.currentSection]
	colName := "?"
	if st.Column >= 0 && st.Column < len(names) {
		colName = names[st.Column]
	}
	dir := "↓"
	if st.Asc {
		dir = "↑"
	}
	return fmt.Sprintf(" | Sort: %s %s", colName, dir)
}

func (m *Model) renderFooter() string {
	if m.opRunning {
		var indicator string
		if m.opTotal > 1 {
			indicator = m.renderStepBar()
		} else {
			indicator = m.opSpinner.View()
		}
		line := fmt.Sprintf("%s %s", indicator, m.opLabel)
		if m.opTotal > 1 {
			line += fmt.Sprintf(" (step %d/%d)", m.opDone+1, m.opTotal)
		}
		return m.styles.Footer.Width(m.termWidth - 2).Render(line)
	}

	status := m.statusNotification
	if status == "" {
		status = "Ready"
	}

	shortcuts := "[Tab] Focus | [1-6] Section | [Alt+1..5] Tabs | [q] Quit"
	return m.styles.Footer.Width(m.termWidth - 2).Render(fmt.Sprintf("%s%s | Status: %s", shortcuts, m.sortIndicator(), status))
}
