package domain

import (
	"encoding/json"
	"testing"
)

func TestSection_String(t *testing.T) {
	tests := []struct {
		name     string
		section  Section
		expected string
	}{
		{"Containers", SectionContainers, "Containers"},
		{"Images", SectionImages, "Images"},
		{"Volumes", SectionVolumes, "Volumes"},
		{"Networks", SectionNetworks, "Networks"},
		{"Compose", SectionCompose, "Compose Stacks"},
		{"System", SectionSystem, "System Overview"},
		{"Diagnostics", SectionDiagnostics, "Diagnostics"},
		{"Events", SectionEvents, "Events"},
		{"Unknown", Section(99), "Unknown"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.section.String(); got != tt.expected {
				t.Errorf("Section.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestSectionNavOrder(t *testing.T) {
	order := SectionNavOrder()
	if len(order) != 8 {
		t.Fatalf("SectionNavOrder() length = %d, want 8", len(order))
	}

	expected := []Section{
		SectionContainers, SectionImages, SectionVolumes, SectionNetworks,
		SectionCompose, SectionEvents, SectionSystem, SectionDiagnostics,
	}
	for i, sec := range expected {
		if order[i].Sec != sec {
			t.Errorf("SectionNavOrder()[%d] = %v, want %v", i, order[i].Sec, sec)
		}
	}
}

func TestContainerTab_String(t *testing.T) {
	tests := []struct {
		name     string
		tab      ContainerTab
		expected string
	}{
		{"Details", TabDetails, "Details"},
		{"Logs", TabLogs, "Logs"},
		{"Top", TabTop, "Top"},
		{"Env", TabEnv, "Env"},
		{"Files", TabFiles, "Files"},
		{"Diagnostics", TabDiagnostics, "Diagnostics"},
		{"Unknown", ContainerTab(99), ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.tab.String(); got != tt.expected {
				t.Errorf("ContainerTab.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestContainerTabs(t *testing.T) {
	tabs := ContainerTabs()
	expected := []ContainerTab{TabDetails, TabLogs, TabTop, TabEnv, TabFiles, TabDiagnostics}
	if len(tabs) != len(expected) {
		t.Fatalf("ContainerTabs() length = %d, want %d", len(tabs), len(expected))
	}
	for i, tab := range expected {
		if tabs[i] != tab {
			t.Errorf("ContainerTabs()[%d] = %v, want %v", i, tabs[i], tab)
		}
	}
}

func TestImageTab_String(t *testing.T) {
	tests := []struct {
		name     string
		tab      ImageTab
		expected string
	}{
		{"Details", ImageTabDetails, "Details"},
		{"History", ImageTabHistory, "History"},
		{"Containers", ImageTabContainers, "Containers"},
		{"Unknown", ImageTab(99), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.tab.String(); got != tt.expected {
				t.Errorf("ImageTab.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestImageTabs(t *testing.T) {
	tabs := ImageTabs()
	expected := []ImageTab{ImageTabDetails, ImageTabHistory, ImageTabContainers}
	if len(tabs) != len(expected) {
		t.Fatalf("ImageTabs() length = %d, want %d", len(tabs), len(expected))
	}
	for i, tab := range expected {
		if tabs[i] != tab {
			t.Errorf("ImageTabs()[%d] = %v, want %v", i, tabs[i], tab)
		}
	}
}

func TestVolumeTab_String(t *testing.T) {
	tests := []struct {
		name     string
		tab      VolumeTab
		expected string
	}{
		{"Details", VolumeTabDetails, "Details"},
		{"Files", VolumeTabFiles, "Files"},
		{"Unknown", VolumeTab(99), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.tab.String(); got != tt.expected {
				t.Errorf("VolumeTab.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestVolumeTabs(t *testing.T) {
	tabs := VolumeTabs()
	expected := []VolumeTab{VolumeTabDetails, VolumeTabFiles}
	if len(tabs) != len(expected) {
		t.Fatalf("VolumeTabs() length = %d, want %d", len(tabs), len(expected))
	}
	for i, tab := range expected {
		if tabs[i] != tab {
			t.Errorf("VolumeTabs()[%d] = %v, want %v", i, tabs[i], tab)
		}
	}
}

func TestDiagnosticTab_String(t *testing.T) {
	tests := []struct {
		name     string
		tab      DiagnosticTab
		expected string
	}{
		{"Alerts", DiagTabAlerts, "Alerts"},
		{"History", DiagTabHistory, "History"},
		{"Storage", DiagTabStorage, "Storage analyzer"},
		{"Hub", DiagTabHub, "Actions hub"},
		{"Unknown", DiagnosticTab(99), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.tab.String(); got != tt.expected {
				t.Errorf("DiagnosticTab.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestDiagnosticTabs(t *testing.T) {
	tabs := DiagnosticTabs()
	expected := []DiagnosticTab{DiagTabAlerts, DiagTabHistory, DiagTabStorage, DiagTabHub}
	if len(tabs) != len(expected) {
		t.Fatalf("DiagnosticTabs() length = %d, want %d", len(tabs), len(expected))
	}
	for i, tab := range expected {
		if tabs[i] != tab {
			t.Errorf("DiagnosticTabs()[%d] = %v, want %v", i, tabs[i], tab)
		}
	}
}

func TestComposeTab_String(t *testing.T) {
	tests := []struct {
		name     string
		tab      ComposeTab
		expected string
	}{
		{"Details", ComposeTabDetails, "Details"},
		{"Config", ComposeTabConfig, "Configuration"},
		{"Logs", ComposeTabLogs, "Logs"},
		{"Services", ComposeTabServices, "Services"},
		{"Containers", ComposeTabContainers, "Containers"},
		{"Images", ComposeTabImages, "Images"},
		{"Volumes", ComposeTabVolumes, "Volumes"},
		{"Unknown", ComposeTab(99), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.tab.String(); got != tt.expected {
				t.Errorf("ComposeTab.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestComposeTabs(t *testing.T) {
	tabs := ComposeTabs()
	expected := []ComposeTab{ComposeTabDetails, ComposeTabConfig, ComposeTabLogs, ComposeTabServices, ComposeTabContainers, ComposeTabImages, ComposeTabVolumes}
	if len(tabs) != len(expected) {
		t.Fatalf("ComposeTabs() length = %d, want %d", len(tabs), len(expected))
	}
	for i, tab := range expected {
		if tabs[i] != tab {
			t.Errorf("ComposeTabs()[%d] = %v, want %v", i, tabs[i], tab)
		}
	}
}

func TestToastLevel_String(t *testing.T) {
	tests := []struct {
		name     string
		level    ToastLevel
		expected string
	}{
		{"Info", ToastInfo, "INFO"},
		{"Warn", ToastWarn, "WARN"},
		{"Error", ToastError, "ERROR"},
		{"Success", ToastSuccess, "SUCCESS"},
		{"Unknown", ToastLevel(99), "INFO"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.level.String(); got != tt.expected {
				t.Errorf("ToastLevel.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestRiskLevel_Badge(t *testing.T) {
	tests := []struct {
		name     string
		level    RiskLevel
		expected string
	}{
		{"Safe", RiskSafe, "[Safe]"},
		{"Moderate", RiskModerate, "[Moderate]"},
		{"Aggressive", RiskAggressive, "[Aggressive]"},
		{"Unknown", RiskLevel(99), "[Unknown]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.level.Badge(); got != tt.expected {
				t.Errorf("RiskLevel.Badge() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestSortPrefs_nameColumn(t *testing.T) {
	tests := []struct {
		name     string
		section  Section
		expected int
	}{
		{"Containers", SectionContainers, 1},
		{"Networks", SectionNetworks, 1},
		{"Images", SectionImages, 1},
		{"Volumes", SectionVolumes, 0},
		{"Compose", SectionCompose, 0},
		{"System", SectionSystem, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var sp SortPrefs
			if got := sp.nameColumn(tt.section); got != tt.expected {
				t.Errorf("nameColumn(%v) = %d, want %d", tt.section, got, tt.expected)
			}
		})
	}
}

func TestDefaultSortPrefs(t *testing.T) {
	prefs := defaultSortPrefs()
	if prefs.Containers.Column != 1 || !prefs.Containers.Asc {
		t.Errorf("Containers = %+v, want Column=1 Asc=true", prefs.Containers)
	}
	if prefs.Images.Column != 1 || !prefs.Images.Asc {
		t.Errorf("Images = %+v, want Column=1 Asc=true", prefs.Images)
	}
	if prefs.Networks.Column != 1 || !prefs.Networks.Asc {
		t.Errorf("Networks = %+v, want Column=1 Asc=true", prefs.Networks)
	}
	if prefs.Volumes.Column != 0 || !prefs.Volumes.Asc {
		t.Errorf("Volumes = %+v, want Column=0 Asc=true", prefs.Volumes)
	}
	if prefs.Compose.Column != 0 || !prefs.Compose.Asc {
		t.Errorf("Compose = %+v, want Column=0 Asc=true", prefs.Compose)
	}
	if prefs.Processes.Column != 0 || !prefs.Processes.Asc {
		t.Errorf("Processes = %+v, want Column=0 Asc=true", prefs.Processes)
	}
}

func TestSortPrefs_JSON(t *testing.T) {
	prefs := SortPrefs{
		Containers: SortState{Column: 2, Asc: false},
		Images:     SortState{Column: 1, Asc: true},
	}
	data, err := json.Marshal(prefs)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var parsed SortPrefs
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if parsed.Containers.Column != 2 || parsed.Containers.Asc != false {
		t.Errorf("Containers not round-tripped: %+v", parsed.Containers)
	}
	if parsed.Images.Column != 1 || parsed.Images.Asc != true {
		t.Errorf("Images not round-tripped: %+v", parsed.Images)
	}
}

func TestThresholdsConfig_JSON(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 90,
		BuildCacheBytes:  1024 * 1024 * 1024,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var parsed ThresholdsConfig
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if parsed.DiskUsagePct != 80 || parsed.MemUsagePct != 85 || parsed.DockerStoragePct != 90 || parsed.BuildCacheBytes != 1024*1024*1024 {
		t.Errorf("ThresholdsConfig not round-tripped: %+v", parsed)
	}
}

func TestDefaultThresholds(t *testing.T) {
	cfg := DefaultThresholds()
	if cfg.DiskUsagePct != AlertDiskUsagePct {
		t.Errorf("DiskUsagePct = %.1f, want %.1f", cfg.DiskUsagePct, AlertDiskUsagePct)
	}
	if cfg.MemUsagePct != AlertMemUsagePct {
		t.Errorf("MemUsagePct = %.1f, want %.1f", cfg.MemUsagePct, AlertMemUsagePct)
	}
	if cfg.DockerStoragePct != AlertDockerStoragePct {
		t.Errorf("DockerStoragePct = %.1f, want %.1f", cfg.DockerStoragePct, AlertDockerStoragePct)
	}
	if cfg.BuildCacheBytes != AlertBuildCacheBytes {
		t.Errorf("BuildCacheBytes = %d, want %d", cfg.BuildCacheBytes, AlertBuildCacheBytes)
	}
}

func TestLogFilterState_Defaults(t *testing.T) {
	state := DefaultLogFilterState()
	if !state.Timestamps {
		t.Error("expected Timestamps=true by default")
	}
	if state.TailN != "5000" {
		t.Errorf("TailN = %q, want '5000'", state.TailN)
	}
}

func TestActionType_Constants(t *testing.T) {
	// Ensure all action types are defined (prevents accidental reordering)
	actions := []ActionType{
		ActionRemoveContainer, ActionRemoveImage, ActionRemoveVolume,
		ActionPruneSystem, ActionKillProcess, ActionDeleteSelection,
		ActionOverwriteFile, ActionOverwriteBatch, ActionViewDockerfile,
		ActionViewComposeFile, ActionSaveDockerfile, ActionSaveComposeFile,
		ActionPruneBuildxSourceCache, ActionPruneBuildxAll,
		ActionPauseContainer, ActionUnpauseContainer, ActionRenameContainer,
		ActionCommitContainer, ActionRecreateContainer, ActionExportContainer,
		ActionTagImage, ActionPushImage, ActionRemoveDangling,
		ActionRemoveUnused, ActionBrowseVolume, ActionBackupVolume,
		ActionRestoreVolume, ActionConnectivityTest, ActionGenerateReport,
		ActionComposeRecreate, ActionComposeBuild, ActionComposePull,
		ActionComposeWatch, ActionComposeDown, ActionUpdateImage,
		ActionOpenCleanupForm, ActionUpdateAllImages, ActionRestartAll,
		ActionRemoveStopped, ActionPruneNetworks, ActionPruneOrphanVolumes,
		ActionComposeUpdate, ActionRunCleanupPolicy, ActionManageRuntime,
	}
	// Just verify they're all defined and unique
	seen := make(map[ActionType]bool)
	for _, a := range actions {
		if seen[a] {
			t.Errorf("duplicate ActionType: %v", a)
		}
		seen[a] = true
	}
	if len(seen) != len(actions) {
		t.Errorf("ActionType count mismatch: got %d unique, expected %d", len(seen), len(actions))
	}
}
