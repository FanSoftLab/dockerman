package main

import (
	"testing"
)

func TestTableView_RenderContainers(t *testing.T) {
	styles := DefaultStyles()
	tableView := NewTableView(styles)

	// Test with empty list
	result := tableView.RenderContainers([]ContainerItem{}, 0)
	if result == "" {
		t.Error("Expected non-empty result for empty container list")
	}

	// Test with single item
	items := []ContainerItem{
		{ID: "test1", Name: "test1", Image: "test", Status: "running", State: "running"},
	}
	result = tableView.RenderContainers(items, 0)
	if result == "" {
		t.Error("Expected non-empty result for single container")
	}

	// Test with selected item
	result = tableView.RenderContainers(items, 0)
	if result == "" {
		t.Error("Expected non-empty result for selected container")
	}

	// Test with out of bounds selected item (should be clamped)
	result = tableView.RenderContainers(items, 10)
	if result == "" {
		t.Error("Expected non-empty result for out of bounds selection")
	}
}

func TestTableView_RenderImages(t *testing.T) {
	styles := DefaultStyles()
	tableView := NewTableView(styles)

	// Test with empty list
	result := tableView.RenderImages([]ImageItem{}, 0)
	if result == "" {
		t.Error("Expected non-empty result for empty image list")
	}

	// Test with single item
	items := []ImageItem{
		{ID: "test1", Tag: "test:latest", Size: "10MB", CreatedAt: "2023-01-01"},
	}
	result = tableView.RenderImages(items, 0)
	if result == "" {
		t.Error("Expected non-empty result for single image")
	}
}

func TestTableView_RenderNetworks(t *testing.T) {
	styles := DefaultStyles()
	tableView := NewTableView(styles)

	// Test with empty list
	result := tableView.RenderNetworks([]NetworkItem{}, 0)
	if result == "" {
		t.Error("Expected non-empty result for empty network list")
	}

	// Test with single item
	items := []NetworkItem{
		{ID: "test1", Name: "test-net", Driver: "bridge", Scope: "local"},
	}
	result = tableView.RenderNetworks(items, 0)
	if result == "" {
		t.Error("Expected non-empty result for single network")
	}
}

func TestTableView_RenderVolumes(t *testing.T) {
	styles := DefaultStyles()
	tableView := NewTableView(styles)

	// Test with empty list
	result := tableView.RenderVolumes([]VolumeItem{}, 0)
	if result == "" {
		t.Error("Expected non-empty result for empty volume list")
	}

	// Test with single item
	items := []VolumeItem{
		{Name: "test-vol", Driver: "local", Scope: "local"},
	}
	result = tableView.RenderVolumes(items, 0)
	if result == "" {
		t.Error("Expected non-empty result for single volume")
	}
}

func TestTableView_RenderCompose(t *testing.T) {
	styles := DefaultStyles()
	tableView := NewTableView(styles)

	// Test with empty list
	result := tableView.RenderCompose([]ComposeStackItem{}, 0)
	if result == "" {
		t.Error("Expected non-empty result for empty compose list")
	}

	// Test with single item
	items := []ComposeStackItem{
		{Name: "test-stack", TotalContainers: 2, RunningCount: 1},
	}
	result = tableView.RenderCompose(items, 0)
	if result == "" {
		t.Error("Expected non-empty result for single compose stack")
	}
}

func TestTableView_RenderFiles(t *testing.T) {
	styles := DefaultStyles()
	tableView := NewTableView(styles)

	// Test with empty list
	result := tableView.RenderFiles([]FileItem{}, 0, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for empty file list")
	}

	// Test with single file
	items := []FileItem{
		{Name: "test.txt", Size: 100, IsDir: false, Mode: "-rw-r--r--"},
	}
	result = tableView.RenderFiles(items, 0, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for single file")
	}

	// Test with single directory
	items = []FileItem{
		{Name: "testdir", Size: 0, IsDir: true, Mode: "drwxr-xr-x"},
	}
	result = tableView.RenderFiles(items, 0, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for single directory")
	}

	// Test with parent directory
	items = []FileItem{
		{Name: "..", Size: 0, IsDir: true, Mode: "drwxr-xr-x"},
	}
	result = tableView.RenderFiles(items, 0, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for parent directory")
	}
}
