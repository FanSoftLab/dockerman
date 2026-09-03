package ui

import "dockerman/internal/domain"

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
)

func TestModalView_RenderConfirm(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	// Test with non-dangerous data
	data := domain.ConfirmModalData{
		Title:       "Confirm Action",
		Message:     "Are you sure?",
		Action:      domain.ActionRemoveContainer,
		TargetID:    "test-id",
		TargetName:  "test-name",
		IsDangerous: false,
	}
	result := modalView.RenderConfirm(data, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for confirm modal")
	}

	// Test with dangerous data
	data.IsDangerous = true
	result = modalView.RenderConfirm(data, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for dangerous confirm modal")
	}

	// Test with a risk level (aggressive cleanup) — badge and Frees/Keeps must render.
	riskData := domain.ConfirmModalData{
		Title:      "Clean ALL Build Cache",
		Action:     domain.ActionPruneBuildxAll,
		TargetID:   "buildx-all",
		TargetName: "All build cache",
		Risk:       domain.RiskAggressive,
		ShowRisk:   true,
		WhatFrees:  "ALL build cache, including the source cache.",
		WhatKeeps:  "Nothing.",
	}
	result = modalView.RenderConfirm(riskData, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for risk confirm modal")
	}
	if !strings.Contains(result, "Aggressive") {
		t.Error("Expected risk badge 'Aggressive' in confirm modal output")
	}
	if !strings.Contains(result, "Frees:") || !strings.Contains(result, "Keeps:") {
		t.Error("Expected Frees/Keeps summary in confirm modal output")
	}
}

func TestModalView_RenderRunContainer(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.RunContainerForm{
		ImageName:     "test-image",
		ContainerName: "test-container",
		PortBindings:  "8080:80",
		EnvVars:       "KEY=value",
		VolumeMount:   "/host:/container",
	}

	// Test with no inputs provided (display inputs built from values)
	result := modalView.RenderRunContainer(form, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for run container modal")
	}

	// Test with live inputs (real cursor)
	inputs := buildTestInputs(form.ImageName, form.ContainerName, form.PortBindings, form.EnvVars, form.VolumeMount)
	result = modalView.RenderRunContainer(form, inputs, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for run container modal with live inputs")
	}
}

func TestModalView_RenderCreateNetwork(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.CreateNetworkForm{
		Name:   "test-network",
		Driver: "bridge",
		Subnet: "192.168.0.0/16",
	}

	result := modalView.RenderCreateNetwork(form, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for create network modal")
	}
}

func TestModalView_RenderCreateVolume(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.CreateVolumeForm{
		Name:   "test-volume",
		Driver: "local",
	}

	result := modalView.RenderCreateVolume(form, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for create volume modal")
	}
}

func TestModalView_RenderInspect(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	// Create a simple viewport for testing
	viewport := viewport.New(80, 20)
	viewport.SetContent(`{
  "Id": "test-container",
  "Name": "/test-container"
}`)

	result := modalView.RenderInspect("Container Info", &viewport, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for inspect modal")
	}
}

func TestModalView_RenderLimits(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.LimitsForm{
		ContainerID:   "test-container",
		ContainerName: "test-container",
		CPUInput:      "1.0",
		MemoryInput:   "512MB",
	}

	result := modalView.RenderLimits(form, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for limits modal")
	}

	result = modalView.RenderLimits(form, buildTestInputs(form.CPUInput, form.MemoryInput), 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for limits modal with live inputs")
	}
}

func TestModalView_RenderSaveLog(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.SaveLogForm{
		ContainerID: "test-container",
		Directory:   "/tmp/logs",
		FileName:    "test.log",
	}

	result := modalView.RenderSaveLog(form, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for save log modal")
	}

	result = modalView.RenderSaveLog(form, buildTestInputs(form.Directory, form.FileName), 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for save log modal with live inputs")
	}
}

func TestModalView_RenderPullImage(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.PullImageForm{
		ImageName: "test-image:latest",
	}

	result := modalView.RenderPullImage(form, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for pull image modal")
	}
}

func TestModalView_RenderScaleCompose(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.ScaleComposeForm{
		StackName:   "test-stack",
		ServiceName: "test-service",
		Replicas:    "3",
	}

	result := modalView.RenderScaleCompose(form, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for scale compose modal")
	}

	result = modalView.RenderScaleCompose(form, buildTestInputs(form.StackName, form.ServiceName, form.Replicas), 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for scale compose modal with live inputs")
	}
}

func TestModalView_RenderEditFile(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.EditFileForm{
		FilePath:    "/tmp/test.txt",
		Content:     "test content",
		IsContainer: false,
	}

	var ta textarea.Model
	result := modalView.RenderEditFile(form, ta, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for edit file modal")
	}

	ta2 := textarea.New()
	ta2.SetValue(form.Content)
	result = modalView.RenderEditFile(form, ta2, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for edit file modal with live textarea")
	}
}

func TestModalView_RenderViewFile(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	// Create a simple viewport for testing
	viewport := viewport.New(80, 20)
	viewport.SetContent("test file content")

	modal := domain.ViewFileModal{
		FilePath: "/tmp/test.txt",
		Content:  "test file content",
	}

	result := modalView.RenderViewFile(modal, &viewport, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for view file modal")
	}
}

func TestModalView_RenderMoveFile(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.MoveFileForm{
		OldPath:     "/tmp/old.txt",
		NewName:     "new.txt",
		IsContainer: false,
	}

	result := modalView.RenderMoveFile(form, nil, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for move file modal")
	}
}

func TestModalView_RenderEditEnv(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	form := domain.EditEnvForm{
		ContainerID: "test-container",
		EnvContent:  "KEY1=value1\nKEY2=value2",
		CursorPos:   0,
	}

	var ta textarea.Model
	result := modalView.RenderEditEnv(form, ta, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for edit env modal")
	}
}

func TestModalView_RenderSelectContainer(t *testing.T) {
	styles := DefaultStyles()
	modalView := NewModalView(styles)

	containers := []domain.ContainerItem{
		{ID: "test1", Name: "test1", Image: "test", Status: "running", State: "running"},
		{ID: "test2", Name: "test2", Image: "test", Status: "stopped", State: "exited"},
	}

	// Test with first container selected
	result := modalView.RenderSelectContainer(containers, 0, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for container select modal")
	}

	// Test with second container selected
	result = modalView.RenderSelectContainer(containers, 1, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for container select modal with second container selected")
	}

	// Test with out of bounds selection (should be clamped)
	result = modalView.RenderSelectContainer(containers, 10, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for container select modal with out of bounds selection")
	}
}

func Test_centerModal(t *testing.T) {
	// Test with small content
	result := centerModal("small", 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for centerModal with small content")
	}

	// Test with large content (should be truncated)
	longContent := ""
	for i := 0; i < 100; i++ {
		longContent += "x"
	}
	result = centerModal(longContent, 80, 20)
	if result == "" {
		t.Error("Expected non-empty result for centerModal with large content")
	}
}

// buildTestInputs constructs textinput.Model values for renderer tests.
func buildTestInputs(values ...string) []textinput.Model {
	inputs := make([]textinput.Model, 0, len(values))
	for _, v := range values {
		ti := textinput.New()
		ti.SetValue(v)
		ti.Width = 50
		inputs = append(inputs, ti)
	}
	return inputs
}
