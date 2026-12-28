package docker

import (
	"path/filepath"
	"testing"
)

func TestParseLSOutputKeepsExactNames(t *testing.T) {
	raw := "total 8\n" +
		"-rw-r--r--    1 root     root             5 Jan  1 10:00 a  b\n" +
		"-rw-r--r-- 1 root root 5 Jan 1 10:00 foo -> bar\n" +
		"lrwxrwxrwx 1 root root 5 Jan 1 10:00 link -> target\n" +
		"crw-rw-rw- 1 root root 1, 3 Jan 1 10:00 null\n" +
		"drwxr-xr-x 2 root root 4096 Jan 1 10:00 dir/\n"
	items, err := parseLSOutput(raw, "/")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, it := range items {
		got[it.Name] = true
	}
	for _, want := range []string{"a  b", "foo -> bar", "link", "null", "dir"} {
		if !got[want] {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	if len(items) != 5 {
		t.Errorf("got %d items, want 5", len(items))
	}
}

func TestPruneFilterArgsKeepsEveryFilter(t *testing.T) {
	if got := pruneFilterArgs(" 24h ", "env=dev"); len(got) != 4 || got[1] != "until=24h" || got[3] != "label=env=dev" {
		t.Errorf("got %q", got)
	}
	if got := pruneFilterArgs("", " "); len(got) != 0 {
		t.Errorf("empty filters gave %q", got)
	}
}

func TestSwitchClientMovesCLIHost(t *testing.T) {
	old := RuntimeHost()
	defer setRuntimeHost(old)
	d := &DockerService{}
	d.switchClient(nil, "tcp://other:2375")
	env := engineCLIEnv()
	for _, e := range env {
		if e == "DOCKER_HOST=tcp://other:2375" {
			return
		}
	}
	t.Error("the CLI still targets the previous daemon")
}

func TestUnreadableVolumeHasUnknownSize(t *testing.T) {
	if got := duVolume(filepath.Join(t.TempDir(), "missing")); got != VolumeSizeUnknown {
		t.Errorf("size = %d, want unknown", got)
	}
	if got := duVolume(t.TempDir()); got != 0 {
		t.Errorf("an empty volume has size %d, want 0", got)
	}
}
