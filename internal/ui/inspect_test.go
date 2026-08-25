package ui

import "dockerman/internal/docker"
import "dockerman/internal/domain"

import (
	"strings"
	"testing"
	"time"
)

// newTestModel builds a Model with the real styles/views but no Docker client,
// so pure rendering paths can be exercised.
func newTestModel() *Model {
	styles := DefaultStyles()
	m := &Model{
		styles:     styles,
		tableView:  NewTableView(styles),
		modalView:  NewModalView(styles),
		termWidth:  120,
		termHeight: 40,
		NavigationState: NavigationState{
			currentSection: domain.SectionContainers,
			currentFocus:   domain.FocusWorkspace,
		},
		ContainerState: ContainerState{
			containerHistory:   domain.NewResourceRing(resourceHistoryCap),
			containerHistoryID: "",
		},
		LogState: LogState{
			logFilter: domain.DefaultLogFilterState(),
		},
		VolumeState: VolumeState{
			orphanSelected: map[int]bool{},
		},
		SystemState: SystemState{
			resourceHistory: domain.NewResourceRing(resourceHistoryCap),
		},
	}
	m.tableView.SetDimensions(100, 30)
	m.diagnosticActions = m.diagnosticActionsList()
	return m
}

func TestDiagnosticActionsList_IsPopulatedAndUnique(t *testing.T) {
	m := newTestModel()
	actions := m.diagnosticActions
	if len(actions) == 0 {
		t.Fatal("the Diagnostics section must have actions, otherwise the list renders empty")
	}
	seen := map[string]bool{}
	for _, a := range actions {
		if a.Key == "" || a.Label == "" {
			t.Errorf("action %+v must have a key and a label", a)
		}
		if seen[a.Key] {
			t.Errorf("duplicate shortcut %q would make one action unreachable", a.Key)
		}
		seen[a.Key] = true
	}
}

func TestRenderDiagnosticsAndEventsSections(t *testing.T) {
	m := newTestModel()

	// The actions hub lives on its own tab now.
	m.diagnosticTab = domain.DiagTabHub
	out := m.renderDiagnosticsSection()
	if !strings.Contains(out, "ACTIONS HUB") {
		t.Error("diagnostics body should include the actions hub")
	}
	if !strings.Contains(out, "Disk Cleanup") {
		t.Error("diagnostics body should list the cleanup action")
	}
	if !strings.Contains(out, "Alerts") || !strings.Contains(out, "History") || !strings.Contains(out, "Storage analyzer") {
		t.Errorf("diagnostics tab bar must list all four tabs: %q", strings.Split(out, "\n")[0])
	}

	// Empty event buffer must render a waiting hint, not panic.
	if got := m.renderEventsSection(); !strings.Contains(got, "Waiting for events") {
		t.Errorf("empty events body = %q", got)
	}

	m.events = []domain.DockerEvent{
		{Type: "container", Action: "start", Actor: "web", Time: time.Now()},
		{Type: "container", Action: "die", Actor: "api", Time: time.Now()},
	}
	got := m.renderEventsSection()
	if !strings.Contains(got, "web") || !strings.Contains(got, "api") {
		t.Errorf("events body should list actors: %q", got)
	}
	m.eventPaused = true
	if !strings.Contains(m.renderEventsSection(), "PAUSED") {
		t.Error("paused stream should be signalled in the header")
	}
}

func TestRenderSystemSection_IncludesAnalyzerAndAlerts(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionSystem
	m.systemStats = domain.SystemStats{
		Connected: true, EngineVer: "25.0.6", StorageDriver: "overlay2",
		DockerRootDir: "/var/lib/docker", CgroupVersion: "2", Architecture: "x86_64",
		RAMUsagePct: 92,
	}
	m.diskUsage = domain.DiskUsageInfo{
		ImagesSize: 14_620_000_000, ImagesReclaimable: 9_518_000_000,
		ContainersSize: 1_234_000, ContainersReclaimable: 0,
		VolumesSize: 2_500_000_000, VolumesReclaimable: 1_200_000_000,
		BuildCacheSize: 3_400_000_000, BuildCacheReclaimable: 3_400_000_000,
		HostTotalBytes: 100_000_000_000, HostUsedBytes: 95_000_000_000, HostFreeBytes: 5_000_000_000,
	}

	// The System workspace is scrollable, so the whole body is asserted through
	// systemBodyLines; renderSystemSection only draws the visible slice.
	full := m.systemBodyLines(100)
	out := strings.Join(full, "\n")
	for _, want := range []string{"HOST LOAD", "CONTAINER LOAD", "DISK USAGE", "DAEMON INFO", "overlay2", "Reclaimable Space:"} {
		if !strings.Contains(out, want) {
			t.Errorf("system section is missing %q", want)
		}
	}
	// The analysis surfaces moved to the Diagnostics tabs: alerts and the
	// per-category storage analyzer must NOT render in System anymore.
	for _, gone := range []string{"RESOURCE ALERTS", "STORAGE ANALYZER", "Host disk at", "Host memory at"} {
		if strings.Contains(out, gone) {
			t.Errorf("system section must not duplicate diagnostics content %q", gone)
		}
	}

	// The alerts render on the Diagnostics Alerts tab instead.
	m.currentSection = domain.SectionDiagnostics
	m.diagnosticTab = domain.DiagTabAlerts
	alerts := m.renderDiagAlerts(100)
	if !strings.Contains(alerts, "Host disk at") || !strings.Contains(alerts, "Host memory at") {
		t.Errorf("diagnostics alerts tab must show threshold alerts: %s", alerts)
	}

	// The per-category analyzer renders on the Storage analyzer tab.
	m.diagnosticTab = domain.DiagTabStorage
	if !strings.Contains(m.renderDiagnosticsSection(), "STORAGE ANALYZER") {
		t.Error("storage tab must show the per-category analyzer")
	}

	// A healthy system should report no alerts instead of an empty block.
	quiet := newTestModel()
	quiet.diskUsage = domain.DiskUsageInfo{HostTotalBytes: 100, HostUsedBytes: 1}
	if !strings.Contains(quiet.renderResourceAlerts(), "No resource alerts") {
		t.Error("a healthy system should say so explicitly")
	}
}

func TestRenderContainerDiagnostics(t *testing.T) {
	m := newTestModel()
	// Before the detail arrives the block must show a hint, not blank output.
	if got := m.renderContainerDiagnostics("abc123"); !strings.Contains(got, "loading") {
		t.Errorf("expected a loading hint, got %q", got)
	}

	m.containerDetailID = "abc123456789"
	m.containerDetail = domain.ContainerDetail{
		ID: "abc123456789", Name: "web", Healthcheck: "healthy",
		RestartCount: 3, ExitCode: 137, OOMKilled: true,
		RestartPolicy: "unless-stopped", ReadOnly: true, Privileged: false,
		CPULimit: "1.50 cores", MemLimit: "512 MB", PIDsLimit: 100,
		Runtime: "runc", SecurityOpt: []string{"no-new-privileges"},
		Capabilities: []string{"+NET_ADMIN"},
		OpenPorts: []domain.ContainerPort{
			{PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
			{PrivatePort: 9000, Type: "tcp"},
		},
		Mounts:      []string{"/srv/data -> /data (bind, rw)"},
		Connections: []domain.NetConn{{Proto: "tcp", LocalAddr: "0.0.0.0", LocalPort: 80, State: "LISTEN"}},
	}
	out := m.renderContainerDiagnostics("abc123456789")
	for _, want := range []string{"CONTAINER DIAGNOSTICS", "healthy", "137", "unless-stopped", "runc", "8080→80/tcp", "no-new-privileges", "NET_ADMIN", "100", "/srv/data -> /data"} {
		if !strings.Contains(out, want) {
			t.Errorf("diagnostics block missing %q\n%s", want, out)
		}
	}
}

func TestNewModalRenderers_DoNotPanicAndShowContent(t *testing.T) {
	mv := NewModalView(DefaultStyles())
	w, h := 120, 40

	if got := mv.RenderRenameContainer(domain.RenameContainerForm{OldName: "web", NewName: "web2"}, nil, w, h); !strings.Contains(got, "Rename Container") {
		t.Error("rename modal missing title")
	}
	if got := mv.RenderCommitContainer(domain.CommitContainerForm{ContainerName: "web", Repository: "web", Tag: "v1"}, nil, w, h); !strings.Contains(got, "Commit Container") {
		t.Error("commit modal missing title")
	}
	if got := mv.RenderImageTag(domain.ImageTagForm{SourceTag: "nginx:latest", Target: "mine:v1"}, nil, w, h); !strings.Contains(got, "Tag Image") {
		t.Error("tag modal missing title")
	}
	if got := mv.RenderImagePush(domain.ImagePushForm{Reference: "repo/app:1"}, nil, w, h); !strings.Contains(got, "Push Image") {
		t.Error("push modal missing title")
	}

	// Search with and without results.
	if got := mv.RenderImageSearch(domain.ImageSearchForm{Term: "nginx"}, nil, nil, 0, w, h); !strings.Contains(got, "Search Docker Hub") {
		t.Error("search modal missing title")
	}
	results := []domain.ImageSearchResult{
		{Name: "nginx", Description: "official nginx", Stars: 20000, Official: true},
		{Name: "bitnami/nginx", Description: "packaged", Stars: 100},
	}
	if got := mv.RenderImageSearch(domain.ImageSearchForm{Term: "nginx"}, nil, results, 1, w, h); !strings.Contains(got, "bitnami/nginx") {
		t.Error("search modal should list results")
	}

	// Connectivity: results and the no-source degradation path.
	conn := []domain.NetworkConnectivityResult{
		{Target: "api (172.20.0.3:8080)", Address: "172.20.0.3:8080", Kind: "tcp", OK: true},
		{Target: "api", Address: "172.20.0.3", Kind: "dns", OK: false, Err: "not found"},
	}
	got := mv.RenderConnectivity("frontend", "web", conn, w, h)
	if !strings.Contains(got, "REACHABILITY") || !strings.Contains(got, "DNS RESOLUTION") {
		t.Error("connectivity modal should group reachability and DNS")
	}
	if got := mv.RenderConnectivity("frontend", "", nil, w, h); !strings.Contains(got, "none available") {
		t.Error("connectivity modal should explain the missing probe source")
	}

	// Orphan volumes: empty, and with a marked selection.
	if got := mv.RenderOrphanVolumes(nil, 0, nil, w, h); !strings.Contains(got, "ORPHAN VOLUMES") {
		t.Error("orphan modal missing title")
	}
	vols := []domain.VolumeItem{
		{Name: "old-data", UsageBytes: 2048, IsOrphan: true, LastUsed: time.Now().Add(-72 * time.Hour)},
		{Name: "unknown-size", UsageBytes: docker.VolumeSizeUnknown, IsOrphan: true},
	}
	got = mv.RenderOrphanVolumes(vols, 1, map[int]bool{0: true}, w, h)
	if !strings.Contains(got, "[x]") || !strings.Contains(got, "n/a") {
		t.Errorf("orphan modal should show marks and n/a sizes:\n%s", got)
	}
	// A stale cursor beyond the list must not panic.
	_ = mv.RenderOrphanVolumes(vols, 99, nil, w, h)

	// Volume browser.
	files := []domain.FileItem{{Name: "..", IsDir: true}, {Name: "db.sqlite", Size: 4096, ModTime: time.Now()}}
	browse := VolumeBrowseView{
		Name:     "old-data",
		Path:     "old-data:/",
		Mode:     "read-only via helper container",
		Note:     "read-only listing via a temporary alpine container (host mountpoint not readable)",
		Hint:     "[ Enter ] Open  |  [ v ] View  |  [ Esc ] Close",
		Files:    files,
		Selected: 1,
	}
	if got := mv.RenderVolumeBrowse(browse, w, h); !strings.Contains(got, "read-only") {
		t.Error("volume browser must advertise read-only mode")
	}
	if got := mv.RenderVolumeBrowse(browse, w, h); !strings.Contains(got, "db.sqlite") {
		t.Error("volume browser must list the volume's files")
	}

	// Compose service detail, including an empty stack.
	stack := domain.ComposeStackItem{
		Name: "shop", Health: "degraded", RunningCount: 1, TotalContainers: 2,
		ConfigPath: "/opt/shop/compose.yaml",
		Services: []domain.ComposeService{
			{Name: "api", State: "running", Image: "myorg/api:1", DependsOn: []string{"db"}},
			{Name: "db", State: "stopped", Image: "postgres:16"},
		},
	}
	got = mv.RenderComposeService(stack, 1, w, h)
	if !strings.Contains(got, "SERVICE DETAIL: db") || !strings.Contains(got, "postgres:16") {
		t.Errorf("compose service modal should detail the selection:\n%s", got)
	}
	_ = mv.RenderComposeService(domain.ComposeStackItem{Name: "empty"}, 0, w, h)

	// Filter forms.
	if got := mv.RenderLogFilter(domain.LogFilterForm{TailN: "500", Level: "warn"}, nil, 0, w, h); !strings.Contains(got, "Log Filter") {
		t.Error("log filter modal missing title")
	}
	if got := mv.RenderEventsFilter(domain.EventsFilterForm{Container: "web"}, nil, 0, w, h); !strings.Contains(got, "Docker Events Filter") {
		t.Error("events filter modal missing title")
	}
}

func TestModelView_DispatchesEveryPhase1Modal(t *testing.T) {
	// Every Phase 1 modal must be reachable from View(); a missing case would
	// silently render the plain layout instead of the modal.
	modals := []domain.ModalType{
		domain.ModalRenameContainer, domain.ModalCommitContainer, domain.ModalImageTag, domain.ModalImagePush,
		domain.ModalImageSearch, domain.ModalConnectivity, domain.ModalOrphanVolumes, domain.ModalVolumeBrowse,
		domain.ModalComposeService, domain.ModalLogFilter, domain.ModalEventsFilter, domain.ModalDiagnosticReport,
	}
	for _, mt := range modals {
		m := newTestModel()
		m.activeModal = mt
		m.composeServiceView = &domain.ComposeStackItem{Name: "shop", Services: []domain.ComposeService{{Name: "api"}}}
		m.diagnosticReport = domain.DiagnosticReport{Body: "report body", GeneratedAt: time.Now()}
		out := m.View()
		if strings.TrimSpace(out) == "" {
			t.Errorf("modal %d rendered nothing", mt)
		}
		if strings.Contains(out, "DIAGNOSTICS — RESOURCE DASHBOARD") {
			t.Errorf("modal %d fell through to the section layout", mt)
		}
	}
}

func TestRefreshLogView_FiltersAndFormats(t *testing.T) {
	m := newTestModel()
	m.logLines = []string{
		"2024-01-01T00:00:00Z INFO started",
		"2024-01-01T00:00:01Z WARN slow response",
		"2024-01-01T00:00:02Z ERROR connection refused",
		`2024-01-01T00:00:03Z {"level":"error","msg":"json boom"}`,
	}

	// No filter: everything is visible.
	m.refreshLogView()
	if len(m.logView) != 4 {
		t.Fatalf("unfiltered view = %d lines, want 4", len(m.logView))
	}

	// Level threshold keeps warn+error only.
	m.logFilter.Level = "warn"
	m.refreshLogView()
	if len(m.logView) != 3 {
		t.Errorf("warn threshold = %d lines, want 3 (warn + 2 errors)", len(m.logView))
	}

	// Regex narrows further.
	m.logFilter.Regex = "refused"
	m.refreshLogView()
	if len(m.logView) != 1 || !strings.Contains(m.logView[0], "refused") {
		t.Errorf("regex filter = %v", m.logView)
	}

	// Dim-non-match keeps context instead of hiding it.
	m.logFilter.DimNonMatch = true
	m.refreshLogView()
	if len(m.logView) != 4 {
		t.Errorf("dim mode should keep every line, got %d", len(m.logView))
	}
	dimmed := 0
	for _, d := range m.logViewDim {
		if d {
			dimmed++
		}
	}
	if dimmed != 3 {
		t.Errorf("expected 3 dimmed context lines, got %d", dimmed)
	}

	// JSON mode pretty-prints the structured line.
	m.logFilter = domain.DefaultLogFilterState()
	m.logFilter.JSONMode = true
	m.refreshLogView()
	if !strings.Contains(m.logView[3], "\n") {
		t.Errorf("json line should be indented: %q", m.logView[3])
	}

	// The rate is derived from the embedded timestamps.
	if m.logFilter.RatePerSec <= 0 {
		t.Errorf("expected a positive log rate, got %v", m.logFilter.RatePerSec)
	}

	// Rendering the (possibly filtered) view must not panic on a stale cursor.
	m.logCursorLine = 99
	m.refreshLogView()
	_ = m.renderLogLines()
}

func TestLogFilterSummary(t *testing.T) {
	m := newTestModel()
	if got := m.logFilterSummary(); got != "" {
		t.Errorf("default state should have no summary, got %q", got)
	}
	m.logFilter.Paused = true
	m.logFilter.Level = "error"
	m.logFilter.JSONMode = true
	m.logAllMode = true
	got := m.logFilterSummary()
	for _, want := range []string{"PAUSED", "level>=error", "json", "ALL CONTAINERS"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary %q missing %q", got, want)
		}
	}
}

func TestBuildEventsOptionsAndSummary(t *testing.T) {
	m := newTestModel()
	if got := m.eventFilterSummary(); got != "" {
		t.Errorf("no filters should summarise to empty, got %q", got)
	}
	m.eventFilterOpts = docker.EventsFilterOpts{Container: "web", Type: "container"}
	opts := m.buildEventsOptions()
	if !opts.Filters.ExactMatch("container", "web") {
		t.Error("container filter was not applied to EventsOptions")
	}
	if !opts.Filters.ExactMatch("type", "container") {
		t.Error("type filter was not applied to EventsOptions")
	}
	if got := m.eventFilterSummary(); !strings.Contains(got, "container=web") {
		t.Errorf("summary %q should mention the container filter", got)
	}
}

func TestSidebarIncludesPhase1Sections(t *testing.T) {
	m := newTestModel()
	m.events = []domain.DockerEvent{{Type: "container", Action: "start"}}
	m.updateCounts()
	out := m.renderSidebar()
	if !strings.Contains(out, "[6] Events") || !strings.Contains(out, "[7] System") || !strings.Contains(out, "[8] Diagnostics") {
		t.Errorf("sidebar must expose the last three sections in nav order:\n%s", out)
	}
	if m.counts.Events != 1 {
		t.Errorf("event count = %d, want 1", m.counts.Events)
	}
	if m.counts.Diagnostics != len(m.diagnosticActions) {
		t.Errorf("diagnostics count = %d, want %d", m.counts.Diagnostics, len(m.diagnosticActions))
	}
}

func TestFooterAdvertisesEightSections(t *testing.T) {
	m := newTestModel()
	if got := m.renderFooter(); !strings.Contains(got, "[1-8]") {
		t.Errorf("footer should advertise 8 sections: %q", got)
	}
}

func TestGetCurrentSectionListLength_NewSections(t *testing.T) {
	m := newTestModel()
	m.currentSection = domain.SectionDiagnostics
	if got := m.getCurrentSectionListLength(); got != len(m.diagnosticActions) {
		t.Errorf("diagnostics length = %d, want %d", got, len(m.diagnosticActions))
	}
	m.currentSection = domain.SectionEvents
	m.events = []domain.DockerEvent{{}, {}}
	if got := m.getCurrentSectionListLength(); got != 2 {
		t.Errorf("events length = %d, want 2", got)
	}
	// Sorting must be a no-op for the new sections rather than a panic.
	m.applySort(domain.SectionDiagnostics)
	m.applySort(domain.SectionEvents)
	m.toggleSortDir(domain.SectionDiagnostics)
	m.toggleSortDir(domain.SectionEvents)
	if m.sortStateFor(domain.SectionDiagnostics) != nil || m.sortStateFor(domain.SectionEvents) != nil {
		t.Error("new sections must not be sortable")
	}
}

func TestMarkedOrphanNames(t *testing.T) {
	m := newTestModel()
	m.volumes = []domain.VolumeItem{
		{Name: "keep", UsedByContainers: []string{"web"}},
		{Name: "drop-a", IsOrphan: true},
		{Name: "drop-b", IsOrphan: true},
	}
	m.openOrphanVolumesModal()
	if m.activeModal != domain.ModalOrphanVolumes {
		t.Fatal("expected the orphan modal to open")
	}
	if len(m.orphanVolumes) != 2 {
		t.Fatalf("expected 2 orphans, got %d", len(m.orphanVolumes))
	}
	m.orphanSelected[1] = true
	names := m.markedOrphanNames()
	if len(names) != 1 || names[0] != "drop-b" {
		t.Errorf("markedOrphanNames = %v, want [drop-b]", names)
	}
}

func TestImageTextFormatters(t *testing.T) {
	if got := imageHistoryText(nil); !strings.Contains(got, "No history") {
		t.Errorf("empty history = %q", got)
	}
	hist := []domain.ImageHistoryEntry{{ID: "sha256:aaaaaaaaaaaaaaaaaaaa", Created: "2024-01-01 00:00", SizeStr: "10 MB", CreatedBy: "RUN apk add"}}
	if got := imageHistoryText(hist); !strings.Contains(got, "RUN apk add") {
		t.Errorf("history text = %q", got)
	}

	if got := imageLayersText(nil); !strings.Contains(got, "No layers") {
		t.Errorf("empty layers = %q", got)
	}
	layers := []domain.ImageLayer{{ID: "sha256:bbbb", Size: 100, SizeStr: "100 B"}, {ID: "sha256:cccc", Size: 50, SizeStr: "50 B"}}
	if got := imageLayersText(layers); !strings.Contains(got, "2 layers") {
		t.Errorf("layers text = %q", got)
	}

	detail := domain.ImageDetail{ID: "sha256:dddd", Tag: "nginx:latest", Digest: "sha256:eeee", Platforms: "linux/amd64", History: hist}
	got := imageDetailText(detail)
	for _, want := range []string{"nginx:latest", "linux/amd64", "HISTORY"} {
		if !strings.Contains(got, want) {
			t.Errorf("image detail missing %q", want)
		}
	}
}

func TestDiagnosticActionCopy_HasFreesAndKeeps(t *testing.T) {
	du := domain.DiskUsageInfo{ImagesReclaimable: 1 << 30, ContainersReclaimable: 1 << 20, VolumesReclaimable: 1 << 20, BuildCacheSize: 1 << 30, BuildCacheReclaimable: 1 << 30}
	m := newTestModel()
	for _, a := range m.diagnosticActions {
		// Navigate-only entries (e.g. "Disk Cleanup" -> System) carry no
		// frees/keeps copy, so skip them.
		if a.Navigate != nil || a.Kind == domain.ActionGenerateReport {
			continue
		}
		frees, keeps := diagnosticActionCopy(a.Kind, du)
		if frees == "" || keeps == "" {
			t.Errorf("action %q must explain what it frees and keeps", a.Label)
		}
	}
}
