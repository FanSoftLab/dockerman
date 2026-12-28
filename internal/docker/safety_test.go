package docker_test

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	specs "github.com/opencontainers/image-spec/specs-go/v1"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
	"dockerman/internal/testutil"
)

type fakeClient struct {
	*testutil.MockDockerClient
	archive   []byte
	createErr error
	startErr  error
	exitCode  int
	started   []string

	restartErr error
	volumeErr  error
	mounts     []container.MountPoint
	binds      []string
	removed    []string
	uploaded   []byte
}

func (f *fakeClient) ContainerRestart(context.Context, string, container.StopOptions) error {
	return f.restartErr
}

func (f *fakeClient) VolumeRemove(context.Context, string, bool) error { return f.volumeErr }

func (f *fakeClient) ContainerInspect(ctx context.Context, id string) (container.InspectResponse, error) {
	insp, err := f.MockDockerClient.ContainerInspect(ctx, id)
	insp.Mounts = f.mounts
	return insp, err
}

func (f *fakeClient) ContainerRemove(ctx context.Context, id string, o container.RemoveOptions) error {
	f.removed = append(f.removed, id)
	return f.MockDockerClient.ContainerRemove(ctx, id, o)
}

func (f *fakeClient) CopyToContainer(_ context.Context, _, _ string, r io.Reader, _ docker.CopyToContainerOptions) error {
	var err error
	f.uploaded, err = io.ReadAll(r)
	return err
}

func (f *fakeClient) CopyFromContainer(context.Context, string, string) (io.ReadCloser, docker.ContainerPathStat, error) {
	return io.NopCloser(bytes.NewReader(f.archive)), docker.ContainerPathStat{}, nil
}

func (f *fakeClient) ContainerCreate(ctx context.Context, c *container.Config, h *container.HostConfig, n *network.NetworkingConfig, p *specs.Platform, name string) (container.CreateResponse, error) {
	if f.createErr != nil {
		return container.CreateResponse{}, f.createErr
	}
	f.binds = h.Binds
	return container.CreateResponse{ID: "new"}, nil
}

func (f *fakeClient) ContainerStart(_ context.Context, id string, _ container.StartOptions) error {
	f.started = append(f.started, id)
	if id == "new" {
		return f.startErr
	}
	return nil
}

func (f *fakeClient) ContainerExecAttach(context.Context, string, docker.ExecStartCheck) (types.HijackedResponse, error) {
	return types.HijackedResponse{Reader: bufio.NewReader(strings.NewReader(""))}, nil
}

func (f *fakeClient) ContainerExecInspect(context.Context, string) (container.ExecInspect, error) {
	return container.ExecInspect{ExitCode: f.exitCode}, nil
}

func (f *fakeClient) ImagePull(context.Context, string, docker.ImagePullOptions) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("{\"status\":\"Pulling\"}\n{\"error\":\"toomanyrequests\"}\n")), nil
}

func newFake(t *testing.T) (*fakeClient, *docker.DockerService) {
	t.Helper()
	f := &fakeClient{MockDockerClient: testutil.NewMockDockerClient()}
	s, err := docker.NewDockerService(f)
	if err != nil {
		t.Fatal(err)
	}
	return f, s
}

func archive(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, h := range headers {
		h.Mode = 0o755
		if h.Typeflag == tar.TypeReg {
			h.Size = 4
		}
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = w.Write([]byte("EVIL"))
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDownloadStaysInsideTargetDirectory(t *testing.T) {
	base := t.TempDir()
	dl, victim := filepath.Join(base, "dl"), filepath.Join(base, "victim")
	if err := os.Mkdir(dl, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(victim, []byte("good"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, s := newFake(t)
	get := func(h ...tar.Header) docker.ActionResultMsg {
		f.archive = archive(t, h...)
		return s.DownloadDirectoryFromContainerCmd("abcdefabcdef", "/d", dl)().(docker.ActionResultMsg)
	}

	if m := get(tar.Header{Name: "d/", Typeflag: tar.TypeDir}, tar.Header{Name: "d/x", Typeflag: tar.TypeSymlink, Linkname: victim}); m.Err != nil {
		t.Fatal(m.Err)
	}
	if m := get(tar.Header{Name: "d/", Typeflag: tar.TypeDir}, tar.Header{Name: "d/x", Typeflag: tar.TypeReg}); m.Err != nil {
		t.Fatal(m.Err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "good" {
		t.Errorf("a planted symlink let the download write outside: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dl, "d", "x")); string(b) != "EVIL" {
		t.Errorf("the file itself was not downloaded: %q", b)
	}
	if m := get(tar.Header{Name: "p", Typeflag: tar.TypeSymlink, Linkname: base}, tar.Header{Name: "p/victim", Typeflag: tar.TypeReg}); m.Err == nil {
		t.Error("a write through a symlinked directory must fail")
	}
	if m := get(tar.Header{Name: "../esc", Typeflag: tar.TypeReg}); m.Err == nil {
		t.Error("a ../ entry must fail")
	}
	if b, _ := os.ReadFile(victim); string(b) != "good" {
		t.Errorf("the outside file changed: %q", b)
	}
}

func TestRemoveStoppedKeepsLiveContainers(t *testing.T) {
	for state, want := range map[string]bool{"running": false, "paused": false, "restarting": false, "exited": true, "created": true, "dead": true} {
		f, s := newFake(t)
		for _, c := range f.Containers {
			c.State = state
		}
		s.RemoveStoppedContainersCmd(context.Background())()
		if got := slices.Contains(f.GetCalls(), "ContainerRemove"); got != want {
			t.Errorf("state %s: removed=%v, want %v", state, got, want)
		}
	}
}

func TestRecreateKeepsOldContainerOnFailure(t *testing.T) {
	f, s := newFake(t)
	f.createErr = errors.New("no such image")
	if m := s.ContainerRecreateCmd("abc123def456")().(docker.ContainerActionMsg); m.Err == nil {
		t.Fatal("expected an error")
	}
	if calls := f.GetCalls(); slices.Contains(calls, "ContainerStop") || slices.Contains(calls, "ContainerRemove") {
		t.Errorf("the old container was touched: %v", calls)
	}

	f, s = newFake(t)
	f.startErr = errors.New("port is already allocated")
	if m := s.ContainerRecreateCmd("abc123def456")().(docker.ContainerActionMsg); m.Err == nil {
		t.Fatal("expected an error")
	}
	if _, ok := f.Containers["abc123def456"]; !ok {
		t.Error("the old container was removed")
	}
	if !slices.Equal(f.started, []string{"new", "abc123def456"}) {
		t.Errorf("started %v, want the old container started again", f.started)
	}
}

func TestPullErrorsInsideStreamAreReported(t *testing.T) {
	_, s := newFake(t)
	if m := s.UpdateAllImagesCmd(context.Background())().(docker.ActionResultMsg); m.Err == nil {
		t.Errorf("failed pulls reported as success: %s", m.Message)
	}
}

func TestContainerDeleteReportsExitCode(t *testing.T) {
	f, s := newFake(t)
	f.exitCode = 1
	if m := s.DeleteContainerPathCmd("abc123def456", "/x")().(docker.ActionResultMsg); m.Err == nil {
		t.Errorf("a failed rm reported as success: %s", m.Message)
	}
}

func TestReadFileReportsTruncation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.txt")
	_, s := newFake(t)
	for size, want := range map[int]bool{1 << 20: false, 1<<20 + 1: true} {
		if err := os.WriteFile(p, bytes.Repeat([]byte("a"), size), 0o600); err != nil {
			t.Fatal(err)
		}
		if m := s.ReadFileContentCmd(p, false, "")().(docker.FileContentLoadedMsg); m.Truncated != want {
			t.Errorf("size %d: truncated=%v, want %v", size, m.Truncated, want)
		}
	}
}

func TestDiskUsageIsCachedUntilForced(t *testing.T) {
	f, s := newFake(t)
	count := func() (n int) {
		for _, c := range f.GetCalls() {
			if c == "DiskUsage" {
				n++
			}
		}
		return n
	}
	s.FetchDiskUsageCmd()()
	s.FetchDiskUsageCmd()()
	if n := count(); n != 1 {
		t.Errorf("two refreshes made %d requests, want 1", n)
	}
	s.FetchDiskUsageCmdForce()()
	if n := count(); n != 2 {
		t.Errorf("a forced refresh made %d requests in total, want 2", n)
	}
}

func TestBulkActionsReportFailures(t *testing.T) {
	f, s := newFake(t)
	f.restartErr = errors.New("cannot stop")
	if m := s.RestartAllContainersCmd()().(docker.ActionResultMsg); m.Err == nil || !strings.Contains(m.Err.Error(), "2 failed") {
		t.Errorf("Restart All: %+v", m)
	}
	f.volumeErr = errors.New("volume is in use")
	if m := s.PruneOrphanVolumesCmd(context.Background())().(docker.ActionResultMsg); m.Err == nil || !strings.Contains(m.Err.Error(), "2 failed") {
		t.Errorf("Prune Orphan Volumes: %+v", m)
	}
	if m := s.ImageUpdateCmd(context.Background(), "nginx:latest")().(docker.ImageUpdateMsg); m.Err == nil {
		t.Errorf("Update Image: %+v", m)
	}
}

func TestExecActionsReportExitCode(t *testing.T) {
	f, s := newFake(t)
	f.exitCode = 1
	for name, cmd := range map[string]tea.Cmd{
		"rename": s.RenameContainerPathCmd("abc123def456", "/a", "b"),
		"kill":   s.KillContainerProcessCmd("abc123def456", "7"),
	} {
		if m := cmd().(docker.ActionResultMsg); m.Err == nil {
			t.Errorf("%s: a failure reported as success: %s", name, m.Message)
		}
	}
}

func TestSaveKeepsOwnerAndMode(t *testing.T) {
	f, s := newFake(t)
	f.archive = archive(t, tar.Header{Name: "run.sh", Typeflag: tar.TypeReg, Mode: 0o755, Uid: 101, Gid: 102})
	if m := s.SaveFileContentCmd("/run.sh", "new", true, "abc123def456")().(docker.ActionResultMsg); m.Err != nil {
		t.Fatal(m.Err)
	}
	h, err := tar.NewReader(bytes.NewReader(f.uploaded)).Next()
	if err != nil {
		t.Fatal(err)
	}
	if h.Mode != 0o755 || h.Uid != 101 || h.Gid != 102 {
		t.Errorf("mode=%o uid=%d gid=%d, want 755 101 102", h.Mode, h.Uid, h.Gid)
	}

	f.uploaded = nil
	f.archive = archive(t, tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	if m := s.SaveFileContentCmd("/link", "new", true, "abc123def456")().(docker.ActionResultMsg); m.Err == nil || f.uploaded != nil {
		t.Error("a save must not replace a link with a file")
	}
}

func TestRecreateKeepsAnonymousVolumes(t *testing.T) {
	f, s := newFake(t)
	f.mounts = []container.MountPoint{
		{Type: "volume", Name: "anon", Destination: "/data", RW: true},
		{Type: "bind", Destination: "/etc/app"},
	}
	if m := s.ContainerRecreateCmd("abc123def456")().(docker.ContainerActionMsg); m.Err != nil {
		t.Fatal(m.Err)
	}
	if !slices.Equal(f.binds, []string{"anon:/data"}) {
		t.Errorf("binds = %q", f.binds)
	}
	if _, ok := f.Containers["abc123def456"]; ok {
		t.Error("the old container must go after the new one runs")
	}
}

func TestCloneRemovesCopyThatCannotStart(t *testing.T) {
	f, s := newFake(t)
	f.startErr = errors.New("port is already allocated")
	if m := s.ContainerCloneCmd("abc123def456")().(docker.ContainerActionMsg); m.Err == nil {
		t.Fatal("expected an error")
	}
	if !slices.Equal(f.removed, []string{"new"}) {
		t.Errorf("removed %v, want only the clone", f.removed)
	}
}

func TestLimitsRejectOutOfRangeValues(t *testing.T) {
	for _, in := range []string{"1e300%", "-5%", "NaN%", "Inf%"} {
		if v, err := docker.ParseMemoryBytes(in, 1<<30); err == nil {
			t.Errorf("memory %q gave %d", in, v)
		}
		if v, err := docker.ParseNanoCPUs(in); err == nil {
			t.Errorf("CPU %q gave %d", in, v)
		}
	}
	if v, err := docker.ParseNanoCPUs("1.5"); err != nil || v != 1_500_000_000 {
		t.Errorf("1.5 cores = %d, %v", v, err)
	}
}

func TestLimitsResetOnTheDaemonThatChanged(t *testing.T) {
	first, s1 := newFake(t)
	second, s2 := newFake(t)
	if m := s1.UpdateContainerLimitsCmd(domain.LimitsForm{ContainerID: "limits-test", CPUInput: "1"}, 1<<30)().(docker.ActionResultMsg); m.Err != nil {
		t.Fatal(m.Err)
	}
	s2.ResetLimits() // the service is on another daemon now
	count := func(f *fakeClient) (n int) {
		for _, c := range f.GetCalls() {
			if c == "ContainerUpdate" {
				n++
			}
		}
		return n
	}
	if count(first) != 2 || count(second) != 0 {
		t.Errorf("updates: first=%d second=%d, want 2 and 0", count(first), count(second))
	}
}
