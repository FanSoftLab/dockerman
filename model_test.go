package main

import (
	"testing"
)

func TestNewModel(t *testing.T) {
	model := NewModel()
	if model == nil {
		t.Error("NewModel() returned nil")
	}
	if model.tableView == nil {
		t.Error("Model tableView is nil")
	}
	if model.modalView == nil {
		t.Error("Model modalView is nil")
	}
}

func Test_clampSelection(t *testing.T) {
	model := &Model{}

	// Test with zero length
	model.selectedIdx = 5
	model.clampSelection(0)
	if model.selectedIdx != 0 {
		t.Error("Expected selectedIdx to be 0 when length is 0")
	}

	// Test with length less than selectedIdx
	model.selectedIdx = 5
	model.clampSelection(3)
	if model.selectedIdx != 2 {
		t.Error("Expected selectedIdx to be 2 (length-1)")
	}

	// Test with valid selectedIdx
	model.selectedIdx = 1
	model.clampSelection(5)
	if model.selectedIdx != 1 {
		t.Error("Expected selectedIdx to remain 1")
	}

	// Test with selectedIdx at boundary
	model.selectedIdx = 4
	model.clampSelection(5)
	if model.selectedIdx != 4 {
		t.Error("Expected selectedIdx to remain 4")
	}
}
