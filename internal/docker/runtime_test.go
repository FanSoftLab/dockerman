package docker

import (
	"os"
	"testing"
)

func TestComposeLabelHelpers(t *testing.T) {
	labels := map[string]string{
		"io.podman.compose.project": "myapp",
		"io.podman.compose.service": "web",
	}
	if got := composeProjectFromLabels(labels); got != "myapp" {
		t.Fatalf("project=%q", got)
	}
	if got := composeServiceFromLabels(labels); got != "web" {
		t.Fatalf("service=%q", got)
	}
	dockerLabels := map[string]string{
		"com.docker.compose.project": "dproj",
		"com.docker.compose.service": "api",
	}
	if got := composeProjectFromLabels(dockerLabels); got != "dproj" {
		t.Fatalf("docker project=%q", got)
	}
}

func TestCLIOverride(t *testing.T) {
	// Reset sync.Once is not possible; only test preferredCLI / helpers.
	if preferredCLI(EnginePodman) == "" {
		t.Fatal("empty CLI")
	}
	_ = os.Getenv("DOCKERMAN_ENGINE")
}

func TestComposeArgs(t *testing.T) {
	args := ComposeArgs("-p", "x", "up", "-d")
	if len(args) < 2 || args[0] != "compose" {
		t.Fatalf("args=%v", args)
	}
}
