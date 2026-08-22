package docker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseMemoryBytes(t *testing.T) {
	totalRAM := uint64(4000000000) // 4GB

	bytes, err := ParseMemoryBytes("", totalRAM)
	if err != nil {
		t.Error("Expected no error for empty string")
	}
	if bytes != 0 {
		t.Error("Expected 0 bytes for empty string")
	}

	bytes, err = ParseMemoryBytes("50%", totalRAM)
	if err != nil {
		t.Error("Expected no error for percentage")
	}
	if bytes != 2000000000 {
		t.Error("Expected 2GB for 50%")
	}

	_, err = ParseMemoryBytes("invalid%", totalRAM)
	if err == nil {
		t.Error("Expected error for invalid percentage")
	}

	bytes, err = ParseMemoryBytes("1GB", totalRAM)
	if err != nil {
		t.Error("Expected no error for '1GB'")
	}
	if bytes != 1073741824 {
		t.Error("Expected 1GB in bytes for '1GB'")
	}

	_, err = ParseMemoryBytes("invalid", totalRAM)
	if err == nil {
		t.Error("Expected error for invalid bytes format")
	}
}

func TestParseNanoCPUs(t *testing.T) {
	nanoCPUs, err := ParseNanoCPUs("")
	if err != nil {
		t.Error("Expected no error for empty string")
	}
	if nanoCPUs != 0 {
		t.Error("Expected 0 nanoCPUs for empty string")
	}

	nanoCPUs, err = ParseNanoCPUs("50%")
	if err != nil {
		t.Error("Expected no error for percentage")
	}
	if nanoCPUs != int64(50*1e7) {
		t.Error("Expected 50% of 1 core in nanoCPUs")
	}

	_, err = ParseNanoCPUs("invalid%")
	if err == nil {
		t.Error("Expected error for invalid percentage")
	}

	nanoCPUs, err = ParseNanoCPUs("1.5")
	if err != nil {
		t.Error("Expected no error for '1.5'")
	}
	if nanoCPUs != int64(1.5*1e9) {
		t.Error("Expected 1.5 cores in nanoCPUs for '1.5'")
	}

	_, err = ParseNanoCPUs("invalid")
	if err == nil {
		t.Error("Expected error for invalid decimal format")
	}
}

func TestExpandPath(t *testing.T) {
	if expandPath("") != "" {
		t.Error("Expected empty string for empty input")
	}
	if expandPath("/tmp/test") != "/tmp/test" {
		t.Error("Expected unchanged path for path without tilde")
	}
}

func TestNormalizeUserPath(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Skip("could not determine cwd")
	}

	if normalizeUserPath("") != "" {
		t.Error("Expected empty string for empty input")
	}
	if normalizeUserPath("/tmp/test") != "/tmp/test" {
		t.Error("Expected unchanged absolute path")
	}

	got := normalizeUserPath("sub/dir")
	want := filepath.Join(cwd, "sub/dir")
	if got != want {
		t.Errorf("Expected relative path %q to resolve to %q, got %q", "sub/dir", want, got)
	}

	got = normalizeUserPath("./file.txt")
	want = filepath.Join(cwd, "file.txt")
	if got != want {
		t.Errorf("Expected ./file.txt to resolve to %q, got %q", want, got)
	}
}

func TrackModifiedContainerTests(t *testing.T) {
	modifiedContainersLock.Lock()
	modifiedContainers = make(map[string]bool)
	modifiedContainersLock.Unlock()

	TrackModifiedContainer("test-container-id")

	modifiedContainersLock.Lock()
	if !modifiedContainers["test-container-id"] {
		t.Error("Expected container to be tracked")
	}
	modifiedContainersLock.Unlock()
}

func TestResetAllContainerLimits(t *testing.T) {
	// Requires mocking the DockerClient; skipped here.
}
