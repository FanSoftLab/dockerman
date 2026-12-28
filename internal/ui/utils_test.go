package ui

import "dockerman/internal/docker"
import "dockerman/internal/domain"

import (
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"
	"gopkg.in/yaml.v3"
)

// aliases keep the YAML-form test readable without importing yaml everywhere.
type yamlNode = yaml.Node

var yamlUnmarshal = yaml.Unmarshal

func TestSectionString_Phase1Sections(t *testing.T) {
	if domain.SectionDiagnostics != 6 {
		t.Errorf("domain.SectionDiagnostics must stay 6 (prefs compatibility), got %d", domain.SectionDiagnostics)
	}
	if domain.SectionEvents != 7 {
		t.Errorf("domain.SectionEvents must stay 7 (prefs compatibility), got %d", domain.SectionEvents)
	}
	if domain.SectionDiagnostics.String() != "Diagnostics" {
		t.Errorf("got %q, want Diagnostics", domain.SectionDiagnostics.String())
	}
	if domain.SectionEvents.String() != "Events" {
		t.Errorf("got %q, want Events", domain.SectionEvents.String())
	}
	// After the IA reorder (Volumes <-> Networks swapped), the numeric values
	// are Containers=0, Images=1, Volumes=2, Networks=3, Compose=4, System=5.
	// Section is persisted by name (see loadPrefs/savePrefs), so prefs stay
	// compatible despite the swap.
	for want, sec := range []domain.Section{domain.SectionContainers, domain.SectionImages, domain.SectionVolumes, domain.SectionNetworks, domain.SectionCompose, domain.SectionSystem} {
		if int(sec) != want {
			t.Errorf("section %v changed value: got %d want %d", sec, int(sec), want)
		}
	}
}

func TestParseDockerSize(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"0B", 0},
		{"", 0},
		{"-", 0},
		{"512B", 512},
		{"1.5kB", 1500},
		{"2MB", 2 * 1000 * 1000},
		{"14.62GB", 14620000000},
		{"9.518GB (65%)", 9518000000},
		{"1KiB", 1024},
		{"2MiB", 2 * 1024 * 1024},
		{"1024", 1024},
		{"nonsense", 0},
	}
	for _, c := range cases {
		if got := docker.ParseDockerSize(c.in); got != c.want {
			t.Errorf("docker.ParseDockerSize(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestParseSystemDFOutput(t *testing.T) {
	out := strings.Join([]string{
		"TYPE\tSIZE\tRECLAIMABLE",
		"Images\t14.62GB\t9.518GB (65%)",
		"Containers\t1.234MB\t0B (0%)",
		"Local Volumes\t2.5GB\t1.2GB (48%)",
		"Build Cache\t3.4GB\t3.4GB",
		"",
	}, "\n")

	got := docker.ParseSystemDFOutput(out)
	if len(got) != 4 {
		t.Fatalf("expected 4 categories, got %d: %+v", len(got), got)
	}
	if got["Images"].Size != 14620000000 {
		t.Errorf("Images size = %d", got["Images"].Size)
	}
	if got["Images"].Reclaimable != 9518000000 {
		t.Errorf("Images reclaimable = %d", got["Images"].Reclaimable)
	}
	if got["Containers"].Reclaimable != 0 {
		t.Errorf("Containers reclaimable = %d, want 0", got["Containers"].Reclaimable)
	}
	// "Local Volumes" and "Build Cache" contain a space: the parser must not
	// split on whitespace.
	if got["Local Volumes"].Size != 2500000000 {
		t.Errorf("Local Volumes size = %d", got["Local Volumes"].Size)
	}
	if got["Build Cache"].Size != 3400000000 || got["Build Cache"].Reclaimable != 3400000000 {
		t.Errorf("Build Cache = %+v", got["Build Cache"])
	}
}

func TestLogLevelOf(t *testing.T) {
	cases := map[string]string{
		"2024-01-01T00:00:00Z ERROR could not connect": "error",
		"level=warn something odd":                     "warn",
		"INFO starting up":                             "info",
		"DEBUG payload=1":                              "debug",
		"plain message":                                "",
		"panic: runtime error":                         "error",
	}
	for line, want := range cases {
		if got := docker.LogLevelOf(line); got != want {
			t.Errorf("docker.LogLevelOf(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestLogLineMatchesFilter(t *testing.T) {
	// A "warn" threshold keeps warnings and errors but drops info/debug.
	if !docker.LogLineMatchesFilter("ERROR boom", "warn", nil) {
		t.Error("error line should pass a warn threshold")
	}
	if docker.LogLineMatchesFilter("INFO fine", "warn", nil) {
		t.Error("info line should not pass a warn threshold")
	}
	if docker.LogLineMatchesFilter("plain", "info", nil) {
		t.Error("unclassified line should not pass a level threshold")
	}
	if !docker.LogLineMatchesFilter("plain", "", nil) {
		t.Error("no filter should pass everything")
	}

	re := docker.CompileLogRegex("time(out)?")
	if re == nil {
		t.Fatal("expected a compiled regex")
	}
	if !docker.LogLineMatchesFilter("connection TIMEOUT", "", re) {
		t.Error("regex must be case-insensitive")
	}
	if docker.LogLineMatchesFilter("all good", "", re) {
		t.Error("non-matching line should be filtered out")
	}
	// An invalid pattern must not hide the whole buffer.
	if docker.CompileLogRegex("([") != nil {
		t.Error("invalid regex should compile to nil (no filtering)")
	}
	if docker.CompileLogRegex("  ") != nil {
		t.Error("blank regex should compile to nil")
	}
}

func TestPrettyJSONLine(t *testing.T) {
	in := `2024-01-01T00:00:00Z {"level":"info","msg":"hi"}`
	out := docker.PrettyJSONLine(in)
	if !strings.Contains(out, "2024-01-01T00:00:00Z") {
		t.Error("timestamp prefix must be preserved")
	}
	if !strings.Contains(out, "\n") {
		t.Errorf("expected indented JSON, got %q", out)
	}
	plain := "not json at all"
	if docker.PrettyJSONLine(plain) != plain {
		t.Error("non-JSON lines must be returned unchanged")
	}
	broken := `{"level":`
	if docker.PrettyJSONLine(broken) != broken {
		t.Error("invalid JSON must be returned unchanged")
	}
}

func TestComputeLogRate(t *testing.T) {
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	var lines []string
	for i := 0; i < 11; i++ {
		lines = append(lines, base.Add(time.Duration(i)*time.Second).Format(time.RFC3339Nano)+" msg")
	}
	// 11 timestamps spanning 10s => 10 intervals => 1 line/second.
	if got := docker.ComputeLogRate(lines); got < 0.99 || got > 1.01 {
		t.Errorf("computeLogRate = %v, want ~1", got)
	}
	if got := docker.ComputeLogRate([]string{"no timestamps here"}); got != 0 {
		t.Errorf("computeLogRate with no timestamps = %v, want 0", got)
	}
}

func TestNormalizeLogLevelInput(t *testing.T) {
	cases := []struct {
		in       string
		level    string
		jsonMode bool
	}{
		{"/e", "error", false},
		{"/w", "warn", false},
		{"/j", "", true},
		{"error", "error", false},
		{"", "", false},
		{"DEBUG", "debug", false},
	}
	for _, c := range cases {
		level, jsonMode := normalizeLogLevelInput(c.in)
		if level != c.level || jsonMode != c.jsonMode {
			t.Errorf("normalizeLogLevelInput(%q) = (%q,%v), want (%q,%v)", c.in, level, jsonMode, c.level, c.jsonMode)
		}
	}
}

func TestBuildVolumeItems_OrphanDetection(t *testing.T) {
	vols := []*volume.Volume{
		// UsageData short-circuits the host `du` call, keeping the test hermetic.
		{Name: "used-vol", Driver: "local", Mountpoint: "", UsageData: &volume.UsageData{Size: 1024}},
		{Name: "orphan-vol", Driver: "local", Mountpoint: "", UsageData: &volume.UsageData{Size: 2048}},
	}
	containers := []container.Summary{
		{
			Names:   []string{"/web"},
			Created: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC).Unix(),
			Mounts:  []container.MountPoint{{Type: "volume", Name: "used-vol"}},
		},
		{
			Names:   []string{"/api"},
			Created: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Unix(),
			Mounts: []container.MountPoint{
				{Type: "volume", Name: "used-vol"},
				{Type: "bind", Name: ""},
			},
		},
	}

	items := docker.BuildVolumeItems(vols, containers)
	if len(items) != 2 {
		t.Fatalf("expected 2 volumes, got %d", len(items))
	}

	byName := map[string]domain.VolumeItem{}
	for _, it := range items {
		byName[it.Name] = it
	}

	used := byName["used-vol"]
	if used.IsOrphan {
		t.Error("used-vol is mounted by two containers and must not be an orphan")
	}
	if len(used.UsedByContainers) != 2 {
		t.Errorf("UsedByContainers = %v, want [api web]", used.UsedByContainers)
	}
	if used.UsageBytes != 1024 {
		t.Errorf("UsageBytes = %d, want 1024", used.UsageBytes)
	}
	// LastUsed tracks the oldest container using the volume.
	if !used.LastUsed.Equal(time.Unix(containers[1].Created, 0)) {
		t.Errorf("LastUsed = %v, want the oldest container's creation time", used.LastUsed)
	}

	orphan := byName["orphan-vol"]
	if !orphan.IsOrphan {
		t.Error("orphan-vol is mounted by nobody and must be flagged as an orphan")
	}
	if len(docker.OrphanVolumes(items)) != 1 {
		t.Errorf("docker.OrphanVolumes = %d, want 1", len(docker.OrphanVolumes(items)))
	}
}

func TestFormatVolumeSizeAndUsedByLabel(t *testing.T) {
	if got := formatVolumeSize(docker.VolumeSizeUnknown); got != "n/a" {
		t.Errorf("unmeasurable size should render as n/a, got %q", got)
	}
	if got := formatVolumeSize(0); got == "n/a" {
		t.Error("a real zero must not render as n/a")
	}
	if got := volumeUsedByLabel(domain.VolumeItem{}); !strings.Contains(got, "ORPHAN") {
		t.Errorf("empty used-by should flag ORPHAN, got %q", got)
	}
	if got := volumeUsedByLabel(domain.VolumeItem{UsedByContainers: []string{"a"}}); got != "a" {
		t.Errorf("got %q, want a", got)
	}
	if got := volumeUsedByLabel(domain.VolumeItem{UsedByContainers: []string{"a", "b", "c"}}); got != "a +2" {
		t.Errorf("got %q, want 'a +2'", got)
	}
}

func TestAsciiBar(t *testing.T) {
	if got := asciiBar(5, 10, 10); got != "[█████░░░░░]" {
		t.Errorf("asciiBar(5,10,10) = %q", got)
	}
	if got := asciiBar(0, 0, 4); got != "[····]" {
		t.Errorf("zero total should render a placeholder, got %q", got)
	}
	// Out-of-range values must be clamped instead of panicking.
	if got := asciiBar(20, 10, 4); got != "[████]" {
		t.Errorf("over-full bar = %q", got)
	}
}

func TestSanitizeImageRepo(t *testing.T) {
	cases := map[string]string{
		"My Container":     "my-container",
		"/web_1":           "web_1",
		"weird!!":          "weird",
		"":                 "committed-image",
		"UPPER.lower-mix1": "upper.lower-mix1",
	}
	for in, want := range cases {
		if got := sanitizeImageRepo(in); got != want {
			t.Errorf("sanitizeImageRepo(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestComposeHealth(t *testing.T) {
	cases := []struct {
		total, running int
		want           string
	}{
		{0, 0, "no containers"},
		{3, 3, "healthy"},
		{3, 0, "down"},
		{3, 1, "degraded"},
	}
	for _, c := range cases {
		st := &domain.ComposeStackItem{TotalContainers: c.total, RunningCount: c.running}
		if got := docker.ComposeHealth(st); got != c.want {
			t.Errorf("docker.ComposeHealth(%d/%d) = %q, want %q", c.running, c.total, got, c.want)
		}
	}
}

func TestValidRestartPolicy(t *testing.T) {
	for _, ok := range []string{"no", "on-failure", "always", "unless-stopped"} {
		if !docker.ValidRestartPolicy(ok) {
			t.Errorf("%q should be a valid restart policy", ok)
		}
	}
	for _, bad := range []string{"", "sometimes", "ALWAYS"} {
		if docker.ValidRestartPolicy(bad) {
			t.Errorf("%q should not be a valid restart policy", bad)
		}
	}
}

func TestLogsOptionsFor(t *testing.T) {
	opts := docker.LogsOptionsFor(domain.LogFilterState{Timestamps: true, TailN: "100", Since: "10m"}, true)
	if !opts.Follow || !opts.Timestamps || opts.Tail != "100" || opts.Since != "10m" {
		t.Errorf("unexpected options: %+v", opts)
	}
	// An empty tail must fall back to the historical default rather than
	// streaming the entire log.
	if got := docker.LogsOptionsFor(domain.LogFilterState{}, false); got.Tail != "5000" || got.Follow {
		t.Errorf("default tail/follow wrong: %+v", got)
	}
}

func TestDefaultLogFilterState(t *testing.T) {
	f := domain.DefaultLogFilterState()
	if !f.Timestamps || f.TailN != "5000" {
		t.Errorf("defaults must match pre-Phase-1 behaviour, got %+v", f)
	}
}

func TestTcpProbeScriptTargetsTheAddress(t *testing.T) {
	script := docker.TcpProbeScript("172.20.0.5", 8080)
	if !strings.Contains(script, "/dev/tcp/172.20.0.5/8080") {
		t.Errorf("script must keep the /dev/tcp probe: %s", script)
	}
	if !strings.Contains(script, "nc -z") {
		t.Errorf("script should try nc first: %s", script)
	}
}

func TestShellQuote(t *testing.T) {
	if got := docker.ShellQuote("my vol.tar.gz"); got != "'my vol.tar.gz'" {
		t.Errorf("got %q", got)
	}
	if got := docker.ShellQuote("it's"); !strings.Contains(got, `'\''`) {
		t.Errorf("single quotes must be escaped, got %q", got)
	}
}

func TestHumanizeAge(t *testing.T) {
	if got := humanizeAge(time.Time{}); got != "unknown" {
		t.Errorf("zero time = %q, want unknown", got)
	}
	if got := humanizeAge(time.Now().Add(-90 * time.Minute)); got != "1h" {
		t.Errorf("got %q, want 1h", got)
	}
	if got := humanizeAge(time.Now().Add(-50 * time.Hour)); got != "2d" {
		t.Errorf("got %q, want 2d", got)
	}
}

func TestHealthFromStatus(t *testing.T) {
	cases := map[string]string{
		"Up 2 hours (healthy)":            "healthy",
		"Up 5 minutes (unhealthy)":        "unhealthy",
		"Up 3 seconds (health: starting)": "health: starting",
		"Up 2 hours":                      "",
		"Exited (137) 4 minutes ago":      "",
	}
	for in, want := range cases {
		if got := docker.HealthFromStatus(in); got != want {
			t.Errorf("docker.HealthFromStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatContainerPorts(t *testing.T) {
	ports := []container.Port{
		{PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
		{PublicPort: 8080, PrivatePort: 80, Type: "tcp"}, // IPv4+IPv6 duplicate
		{PrivatePort: 9000, Type: "tcp"},
	}
	got := docker.FormatContainerPorts(ports)
	if got != "8080->80/tcp, 9000/tcp" {
		t.Errorf("formatContainerPorts = %q", got)
	}
	if docker.FormatContainerPorts(nil) != "" {
		t.Error("no ports should render as an empty string")
	}
}

func TestFlattenYAMLStrings_AcceptsAllComposeForms(t *testing.T) {
	parse := func(doc string) []string {
		var n struct {
			F yamlNode `yaml:"f"`
		}
		if err := yamlUnmarshal([]byte(doc), &n); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		return docker.FlattenYAMLStrings(n.F)
	}
	if got := parse("f: single\n"); len(got) != 1 || got[0] != "single" {
		t.Errorf("scalar form = %v", got)
	}
	if got := parse("f:\n  - a\n  - b\n"); len(got) != 2 {
		t.Errorf("sequence form = %v", got)
	}
	if got := parse("f:\n  k1: v1\n  k2: v2\n"); len(got) != 2 || got[0] != "k1" {
		t.Errorf("mapping form should keep keys only, got %v", got)
	}
	if got := parse("f:\n  - target: 80\n    published: 8080\n"); len(got) != 1 || !strings.Contains(got[0], "target=80") {
		t.Errorf("long form sequence = %v", got)
	}
}
