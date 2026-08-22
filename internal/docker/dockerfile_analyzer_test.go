package docker

import "testing"

func TestParseDockerfile(t *testing.T) {
	content := "FROM alpine:latest\n# comment\nRUN apk add curl\nUSER root\nEXPOSE 80"
	insts := ParseDockerfile(content)
	if len(insts) != 4 {
		t.Fatalf("expected 4 instructions, got %d", len(insts))
	}
	if insts[0].Command != "FROM" || insts[0].Args != "alpine:latest" {
		t.Errorf("bad FROM parse: %+v", insts[0])
	}
}

func TestParseDockerfileContinuation(t *testing.T) {
	content := "RUN apt-get update && \\\n    apt-get install -y foo"
	insts := ParseDockerfile(content)
	if len(insts) != 1 {
		t.Fatalf("expected 1 instruction, got %d", len(insts))
	}
	if insts[0].Args != "apt-get update && apt-get install -y foo" {
		t.Errorf("continuation not joined: %q", insts[0].Args)
	}
}

func TestAnalyzeDockerfileWarnings(t *testing.T) {
	content := "FROM alpine:latest\nRUN echo a\nUSER root\nRUN echo b\nRUN echo c\nRUN echo d\nRUN echo e\nRUN echo f\nRUN echo g\nRUN echo h\nRUN echo i\nRUN echo j\nRUN echo k\nRUN echo l"
	warns := AnalyzeDockerfile(content)
	var sawLatest, sawRoot, sawMany bool
	for _, w := range warns {
		switch {
		case w.Message == "Base image uses the 'latest' tag — pin to an explicit version for reproducible builds.":
			sawLatest = true
		case w.Message == "Container runs as root — prefer a non-root USER for better security.":
			sawRoot = true
		case w.Severity == "info" && w.Message != "":
			sawMany = true
		}
	}
	if !sawLatest {
		t.Error("expected 'latest' tag warning")
	}
	if !sawRoot {
		t.Error("expected root USER warning")
	}
	if !sawMany {
		t.Error("expected many-RUN-layer info warning")
	}
}

func TestAnalyzeDockerfileEmpty(t *testing.T) {
	warns := AnalyzeDockerfile("")
	if len(warns) != 1 || warns[0].Severity != "warn" {
		t.Errorf("expected single warn for empty dockerfile, got %+v", warns)
	}
}

func TestParseFromTag(t *testing.T) {
	cases := map[string]string{
		"alpine:latest":                     "latest",
		"--platform=linux/amd64 nginx:1.25": "1.25",
		"node:18 AS build":                  "18",
		"registry:5000/app:2.3":             "2.3",
	}
	for in, want := range cases {
		if got := parseFromTag(in); got != want {
			t.Errorf("parseFromTag(%q)=%q want %q", in, got, want)
		}
	}
}
