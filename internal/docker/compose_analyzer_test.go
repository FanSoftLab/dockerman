package docker

import (
	"strings"
	"testing"
)

const sampleCompose = `
version: "3.8"
services:
  web:
    image: nginx:latest
    ports:
      - "8080:80"
    volumes:
      - data:/usr/share/nginx/html
    depends_on:
      - db
  db:
    image: postgres:15
    volumes:
      - data:/var/lib/postgresql/data
volumes:
  data:
`

func TestAnalyzeComposeFileOK(t *testing.T) {
	warns := AnalyzeComposeFile(sampleCompose)
	if len(warns) != 0 {
		t.Errorf("expected no warnings for valid compose, got %+v", warns)
	}
}

func TestAnalyzeComposeMissingImage(t *testing.T) {
	content := `
services:
  broken:
    build: .
`
	warns := AnalyzeComposeFile(content)
	if len(warns) != 0 {
		t.Errorf("expected no warning when build is present, got %+v", warns)
	}

	content2 := `
services:
  broken:
    ports:
      - "8080:80"
`
	warns = AnalyzeComposeFile(content2)
	found := false
	for _, w := range warns {
		if w.Service == "broken" && w.Severity == "warn" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected missing image/build warning, got %+v", warns)
	}
}

func TestAnalyzeComposeUndefinedDependsOn(t *testing.T) {
	content := `
services:
  web:
    image: nginx
    depends_on:
      - missing
`
	warns := AnalyzeComposeFile(content)
	found := false
	for _, w := range warns {
		if w.Message == "depends_on references undefined service 'missing'." {
			found = true
		}
	}
	if !found {
		t.Errorf("expected undefined depends_on warning, got %+v", warns)
	}
}

func TestAnalyzeComposePortCollision(t *testing.T) {
	content := `
services:
  a:
    image: nginx
    ports:
      - "8080:80"
  b:
    image: nginx
    ports:
      - "8080:80"
`
	warns := AnalyzeComposeFile(content)
	found := false
	for _, w := range warns {
		if strings.Contains(w.Message, "collides with service") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected port collision warning, got %+v", warns)
	}
}

func TestAnalyzeComposeUnusedVolume(t *testing.T) {
	content := `
services:
  web:
    image: nginx
volumes:
  orphan:
`
	warns := AnalyzeComposeFile(content)
	found := false
	for _, w := range warns {
		if strings.Contains(w.Message, "declared but not used") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected unused volume info, got %+v", warns)
	}
}
