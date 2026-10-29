package ui

import (
	"fmt"
	"testing"
	"time"

	"dockerman/internal/domain"
)

var benchContainers = func() []domain.ContainerItem {
	items := make([]domain.ContainerItem, 40)
	for i := range items {
		items[i] = domain.ContainerItem{
			ID:    fmt.Sprintf("abc123def456%02d", i),
			Name:  fmt.Sprintf("service-name-%02d", i),
			Image: "nginx:latest",
			State: "running",
			Ports: "8080/tcp",
		}
	}
	return items
}()

var benchFiles = func() []domain.FileItem {
	items := make([]domain.FileItem, 40)
	for i := range items {
		items[i] = domain.FileItem{
			Name:  fmt.Sprintf("file_or_dir_name_%02d.txt", i),
			Size:  int64(i * 1024),
			IsDir: i%5 == 0,
			Mode:  "-rw-r--r--",
		}
	}
	return items
}()

func BenchmarkRenderContainers(b *testing.B) {
	styles := DefaultStyles()
	tv := NewTableView(styles)
	tv.SetDimensions(120, 40)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = tv.RenderContainers(benchContainers, 10)
	}
}

func BenchmarkRenderFiles(b *testing.B) {
	styles := DefaultStyles()
	tv := NewTableView(styles)
	sel := map[int]bool{5: true, 10: true, 15: true}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = tv.RenderFiles(benchFiles, 10, sel, 60, 28)
	}
}

func BenchmarkTruncateString(b *testing.B) {
	short := "service-name-01"
	long := "this-is-a-reasonably-long-container-name-here-xyz"
	b.ReportAllocs()
	b.Run("nontrunc", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = truncateString(short, 30)
		}
	})
	b.Run("trunc", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = truncateString(long, 20)
		}
	})
}

// BenchmarkView measures a full-frame render on the Containers workspace:
// table + details + resource history + footer carrying an alert banner. This
// is the per-message hot path of the whole UI.
func BenchmarkView(b *testing.B) {
	m := newTestModel()
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabDetails
	m.containers = benchContainers
	m.selectedIdx = 10
	for i := range 60 {
		m.containerHistory.Add(domain.ResourceSample{
			Time: time.Unix(int64(1700000000+i*3), 0),
			CPU:  float64(i%40) + 5,
			Mem:  float64(20 + i%30),
		})
	}
	m.activeStats = domain.ContainerRealtimeStats{
		CPUPercent: 12.5, MemoryUsage: 256 << 20, MemoryLimit: 1024 << 20,
		NetworkRx: 1 << 20, NetworkTx: 512 << 10,
	}
	m.activeAlerts = []domain.ResourceAlert{{
		Label: "Disk", Message: "usage 91%", Level: domain.AlertWarn,
	}}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

// BenchmarkViewLogs measures a full-frame render on the Logs tab with a full
// buffer: the styled content was re-styled and re-bound on every frame, so
// both the render and the viewport re-wrap ran per keypress/tick before the
// memoized cache.
func BenchmarkViewLogs(b *testing.B) {
	m := newTestModel()
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabLogs
	m.containers = benchContainers
	m.selectedIdx = 0
	m.termWidth, m.termHeight = 120, 40
	for i := 0; i < 5000; i++ {
		m.logLines = append(m.logLines, fmt.Sprintf(
			"2026-10-25T20:00:%02dZ INFO  request handled svc=%02d path=/api/v1/items id=%04d took=%dms",
			i%60, i%16, i, i%9))
	}
	m.refreshLogView()
	m.activeLogs = "warm"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

// BenchmarkViewLogsCursorMove measures the per-keypress cost of scrolling a
// full log: the cursor moves and the whole frame re-renders. This was the
// dominant "logs are laggy" path before per-line row caching.
func BenchmarkViewLogsCursorMove(b *testing.B) {
	m := newTestModel()
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabLogs
	m.currentFocus = domain.FocusWorkspace
	m.containers = benchContainers
	m.termWidth, m.termHeight = 120, 40
	for i := 0; i < 5000; i++ {
		m.logLines = append(m.logLines, fmt.Sprintf(
			"2026-10-25T20:00:%02dZ INFO  request handled svc=%02d path=/api/v1/items id=%04d took=%dms",
			i%60, i%16, i, i%9))
	}
	m.refreshLogView()
	m.logCursorLine = 1000
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.logCursorLine = 1000 + (i % 500)
		_ = m.View()
	}
}

// BenchmarkComposeLogsCursorMove mirrors the container benchmark for the
// Compose → Logs pane, which previously re-styled and re-wrapped the whole
// buffer with zero memoization on every frame.
func BenchmarkComposeLogsCursorMove(b *testing.B) {
	m := newTestModel()
	m.currentSection = domain.SectionCompose
	m.composeTab = domain.ComposeTabLogs
	m.currentFocus = domain.FocusWorkspace
	m.termWidth, m.termHeight = 120, 40
	m.compose = []domain.ComposeStackItem{{Name: "stack", ConfigPath: "/tmp/x.yml"}}
	m.selectedIdx = 0
	for i := 0; i < 5000; i++ {
		m.composeLogLines = append(m.composeLogLines, fmt.Sprintf(
			"2026-10-25T20:00:%02dZ INFO  request handled svc=%02d path=/api/v1/items id=%04d took=%dms",
			i%60, i%16, i, i%9))
	}
	m.refreshComposeLogView()
	m.composeLogCursorLine = 1000
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.composeLogCursorLine = 1000 + (i % 500)
		_ = m.renderComposeLogs(m.termWidth-10, m.termHeight)
	}
}
