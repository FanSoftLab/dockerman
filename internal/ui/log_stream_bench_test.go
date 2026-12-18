package ui

import (
	"fmt"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

func streamBenchModel() *Model {
	m := newTestModel()
	m.dockerService = &docker.DockerService{}
	m.currentSection = domain.SectionContainers
	m.currentTab = domain.TabLogs
	m.currentFocus = domain.FocusWorkspace
	m.containers = benchContainers
	m.termWidth, m.termHeight = 140, 45
	m.logGen = 1
	var lines []string
	for i := 0; i < 5000; i++ {
		lines = append(lines, fmt.Sprintf("2026-10-25T20:00:%02dZ INFO  request handled svc=%02d path=/api/v1/items/with/a/long/path id=%04d took=%dms extra=%s", i%60, i%16, i, i%9, "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"))
	}
	m.handleLogMessages(docker.LogChunkMsg{Gen: 1, Lines: lines})
	m.handleLogMessages(logRenderTickMsg{gen: 1})
	m.logInitialLoad = false
	m.markDirty()
	_ = m.View()
	return m
}

// BenchmarkStreamChunkFrame: one 20-line chunk arrives and a frame renders.
func BenchmarkStreamChunkFrame(b *testing.B) {
	m := streamBenchModel()
	chunk := make([]string, 20)
	for i := range chunk {
		chunk[i] = "2026-10-25T20:00:00Z INFO new line in a live stream"
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.handleLogMessages(docker.LogChunkMsg{Gen: 1, Lines: chunk})
		m.markDirty()
		_ = m.View()
	}
}

// BenchmarkLogKeyFrame: the user presses ↑ and a frame renders.
func BenchmarkLogKeyFrame(b *testing.B) {
	m := streamBenchModel()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		k := tea.KeyMsg{Type: tea.KeyUp}
		if i%2000 >= 1000 {
			k = tea.KeyMsg{Type: tea.KeyDown}
		}
		m.Update(k)
		m.markDirty()
		_ = m.View()
	}
}
