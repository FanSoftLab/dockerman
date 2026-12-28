package docker

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func dirNames(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func TestWriteWholeKeepsOldFileOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "backup.tar")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("interrupted")
	err := writeWhole(path, 0o600, func(w io.Writer) error {
		_, _ = io.WriteString(w, "half")
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "old" || dirNames(t, dir) != "backup.tar" {
		t.Errorf("content %q, files %q", got, dirNames(t, dir))
	}
	if err := writeWhole(path, 0o600, func(w io.Writer) error { _, err := io.WriteString(w, "new"); return err }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("content %q", got)
	}
}

// The script runs in a container, so its two mount points become directories.
func TestArchiveScript(t *testing.T) {
	data, backup, bin := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "a"), []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, "v.tar.gz"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	script := strings.NewReplacer("/backup/", backup+"/", "/data", data).Replace(archiveScript("v.tar.gz", ".v.partial"))

	// A tar that never ends, to interrupt it.
	slow := "#!/bin/sh\necho half > \"$2\"\nexec sleep 30\n"
	if err := os.WriteFile(filepath.Join(bin, "tar"), []byte(slow), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if strings.Contains(dirNames(t, backup), "partial") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	start := time.Now()
	_ = cmd.Process.Signal(syscall.SIGINT)
	if err := cmd.Wait(); err == nil || time.Since(start) > 10*time.Second {
		t.Errorf("err = %v after %v", err, time.Since(start))
	}
	if got, _ := os.ReadFile(filepath.Join(backup, "v.tar.gz")); string(got) != "old" || dirNames(t, backup) != "v.tar.gz" {
		t.Errorf("content %q, files %q", got, dirNames(t, backup))
	}

	if out, err := exec.Command("sh", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	out, err := exec.Command("tar", "tzf", filepath.Join(backup, "v.tar.gz")).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "./a") || dirNames(t, backup) != "v.tar.gz" {
		t.Errorf("%v, archive %q, files %q", err, out, dirNames(t, backup))
	}
}

func TestInterruptedArchiveStopsHelper(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"$*\" | head -n1 >> '" + log + "'\n[ \"$1\" = run ] || exit 0\ntrap 'kill $!; exit 130' INT\nsleep 30 & wait\n"
	if err := os.WriteFile(filepath.Join(bin, CLI()), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	if _, err := archiveVolume(ctx, "db", t.TempDir(), "db.tar.gz"); err == nil {
		t.Error("an interrupted archive reported success")
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "\nstop -t 2 dockerman-archive-") {
		t.Errorf("calls = %q", calls)
	}
}

func TestOutputTailKeepsTheEnd(t *testing.T) {
	var tail OutputTail
	for range 5000 {
		_, _ = tail.Write([]byte("line\n"))
	}
	_, _ = tail.Write([]byte("last\n"))
	if got := tail.Lines(2); len(got) != 2 || got[1] != "last" {
		t.Errorf("lines = %q", got)
	}
	if len(tail.text) > outputTailBytes {
		t.Errorf("kept %d bytes", len(tail.text))
	}
}
