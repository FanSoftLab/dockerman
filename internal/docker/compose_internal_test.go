package docker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseComposeFileAndProjectName(t *testing.T) {
	dir := t.TempDir()
	projectDir := filepath.Join(dir, "MyStack")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(projectDir, "compose.yaml")
	yaml := `services:
  web:
    image: nginx:alpine
    ports:
      - "8080:80"
    depends_on:
      - api
    environment:
      LOG_LEVEL: debug
      PORT: "8080"
    volumes:
      - web-data:/data
    networks:
      frontend:
  api:
    image: myorg/api:1.2
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := ParseComposeFile(path)
	if err != nil {
		t.Fatalf("parseComposeFile: %v", err)
	}
	if len(info.services) != 2 || info.services[0] != "api" || info.services[1] != "web" {
		t.Fatalf("services = %v, want sorted [api web]", info.services)
	}
	web := info.serviceDetail["web"]
	if web.image != "nginx:alpine" {
		t.Errorf("web image = %q", web.image)
	}
	if len(web.dependsOn) != 1 || web.dependsOn[0] != "api" {
		t.Errorf("web depends_on = %v", web.dependsOn)
	}
	if len(web.env) != 2 {
		t.Errorf("web env keys = %v, want 2 keys", web.env)
	}
	if len(web.volumes) != 1 || web.volumes[0] != "web-data:/data" {
		t.Errorf("web volumes = %v", web.volumes)
	}
	if len(web.networks) != 1 || web.networks[0] != "frontend" {
		t.Errorf("web networks = %v", web.networks)
	}
	if len(web.ports) != 1 || web.ports[0] != "8080:80" {
		t.Errorf("web ports = %v", web.ports)
	}

	// Compose derives the project name from the containing directory.
	if got := ComposeProjectName(projectDir); got != "mystack" {
		t.Errorf("composeProjectName = %q, want mystack", got)
	}
	if found, ok := ComposeFileIn(projectDir); !ok || found != path {
		t.Errorf("composeFileIn = (%q,%v), want (%q,true)", found, ok, path)
	}
	if _, ok := ComposeFileIn(dir); ok {
		t.Error("composeFileIn must not find a compose file in an empty dir")
	}
}
