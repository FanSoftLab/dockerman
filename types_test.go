package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSection_String(t *testing.T) {
	if SectionContainers.String() != "Containers" {
		t.Error("Expected SectionContainers.String() to return 'Containers'")
	}
	if SectionImages.String() != "Images" {
		t.Error("Expected SectionImages.String() to return 'Images'")
	}
	if SectionNetworks.String() != "Networks" {
		t.Error("Expected SectionNetworks.String() to return 'Networks'")
	}
	if SectionVolumes.String() != "Volumes" {
		t.Error("Expected SectionVolumes.String() to return 'Volumes'")
	}
	if SectionCompose.String() != "Compose Stacks" {
		t.Error("Expected SectionCompose.String() to return 'Compose Stacks'")
	}
	if SectionSystem.String() != "System Overview" {
		t.Error("Expected SectionSystem.String() to return 'System Overview'")
	}
}

func TestFocusArea_String(t *testing.T) {
	// FocusArea doesn't have a String() method, skipping
}

func TestContainerTab_String(t *testing.T) {
	if TabDetails.String() != "Details" {
		t.Error("Expected TabDetails.String() to return 'Details'")
	}
	if TabLogs.String() != "Logs" {
		t.Error("Expected TabLogs.String() to return 'Logs'")
	}
	if TabTop.String() != "Top" {
		t.Error("Expected TabTop.String() to return 'Top'")
	}
	if TabFiles.String() != "Files" {
		t.Error("Expected TabFiles.String() to return 'Files'")
	}
	if TabEnv.String() != "Env" {
		t.Error("Expected TabEnv.String() to return 'Env'")
	}
}

func TestModalType_String(t *testing.T) {
	// ModalType doesn't have a String() method, skipping
}

func TestActionType_String(t *testing.T) {
	// ActionType doesn't have a String() method, skipping
}

func TestParseMemoryBytes(t *testing.T) {
	totalRAM := uint64(4000000000) // 4GB

	// Test empty string
	bytes, err := ParseMemoryBytes("", totalRAM)
	if err != nil {
		t.Error("Expected no error for empty string")
	}
	if bytes != 0 {
		t.Error("Expected 0 bytes for empty string")
	}

	// Test percentage
	bytes, err = ParseMemoryBytes("50%", totalRAM)
	if err != nil {
		t.Error("Expected no error for percentage")
	}
	if bytes != 2000000000 { // 50% of 4GB
		t.Error("Expected 2GB for 50%")
	}

	// Test invalid percentage
	_, err = ParseMemoryBytes("invalid%", totalRAM)
	if err == nil {
		t.Error("Expected error for invalid percentage")
	}

	// Test bytes format
	bytes, err = ParseMemoryBytes("1GB", totalRAM)
	if err != nil {
		t.Error("Expected no error for '1GB'")
	}
	if bytes != 1073741824 { // 1GB in bytes
		t.Error("Expected 1GB in bytes for '1GB'")
	}

	// Test invalid bytes format
	_, err = ParseMemoryBytes("invalid", totalRAM)
	if err == nil {
		t.Error("Expected error for invalid bytes format")
	}
}

func TestParseNanoCPUs(t *testing.T) {
	// Test empty string
	nanoCPUs, err := ParseNanoCPUs("")
	if err != nil {
		t.Error("Expected no error for empty string")
	}
	if nanoCPUs != 0 {
		t.Error("Expected 0 nanoCPUs for empty string")
	}

	// Test percentage
	nanoCPUs, err = ParseNanoCPUs("50%")
	if err != nil {
		t.Error("Expected no error for percentage")
	}
	if nanoCPUs != int64(50*1e7) { // 50% of 1e9
		t.Error("Expected 50% of 1 core in nanoCPUs")
	}

	// Test invalid percentage
	_, err = ParseNanoCPUs("invalid%")
	if err == nil {
		t.Error("Expected error for invalid percentage")
	}

	// Test decimal format
	nanoCPUs, err = ParseNanoCPUs("1.5")
	if err != nil {
		t.Error("Expected no error for '1.5'")
	}
	if nanoCPUs != int64(1.5*1e9) { // 1.5 cores in nanoCPUs
		t.Error("Expected 1.5 cores in nanoCPUs for '1.5'")
	}

	// Test invalid decimal format
	_, err = ParseNanoCPUs("invalid")
	if err == nil {
		t.Error("Expected error for invalid decimal format")
	}
}

func TestExpandPath(t *testing.T) {
	// Test empty string
	if expandPath("") != "" {
		t.Error("Expected empty string for empty input")
	}

	// Test path without tilde
	if expandPath("/tmp/test") != "/tmp/test" {
		t.Error("Expected unchanged path for path without tilde")
	}

	// Note: Testing with actual tilde expansion would require setting HOME env var
	// For simplicity, we're skipping that test here
}

func TestNormalizeUserPath(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Skip("could not determine cwd")
	}

	// Empty string is returned unchanged.
	if normalizeUserPath("") != "" {
		t.Error("Expected empty string for empty input")
	}

	// A path without a tilde or relative component stays absolute.
	if normalizeUserPath("/tmp/test") != "/tmp/test" {
		t.Error("Expected unchanged absolute path")
	}

	// A relative path is resolved against the current working directory.
	got := normalizeUserPath("sub/dir")
	want := filepath.Join(cwd, "sub/dir")
	if got != want {
		t.Errorf("Expected relative path %q to resolve to %q, got %q", "sub/dir", want, got)
	}

	// A leading "./" is still resolved to an absolute path.
	got = normalizeUserPath("./file.txt")
	want = filepath.Join(cwd, "file.txt")
	if got != want {
		t.Errorf("Expected ./file.txt to resolve to %q, got %q", want, got)
	}
}

func TrackModifiedContainerTests(t *testing.T) {
	// Reset modified containers map
	modifiedContainersLock.Lock()
	modifiedContainers = make(map[string]bool)
	modifiedContainersLock.Unlock()

	// Test tracking a container
	TrackModifiedContainer("test-container-id")

	modifiedContainersLock.Lock()
	if !modifiedContainers["test-container-id"] {
		t.Error("Expected container to be tracked")
	}
	modifiedContainersLock.Unlock()
}

func TestResetAllContainerLimits(t *testing.T) {
	// This test would require mocking the DockerClient
	// For simplicity, we're skipping the full test here
	// In a real implementation, we would mock the ContainerUpdate method
}
