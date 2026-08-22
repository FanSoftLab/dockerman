package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/volume"
	"gopkg.in/yaml.v3"
)

// aliases keep the YAML-form test readable without importing yaml everywhere.
type yamlNode = yaml.Node

var yamlUnmarshal = yaml.Unmarshal

func TestSectionString_Phase1Sections(t *testing.T) {
	if SectionDiagnostics != 6 {
		t.Errorf("SectionDiagnostics must stay 6 (prefs compatibility), got %d", SectionDiagnostics)
	}
	if SectionEvents != 7 {
		t.Errorf("SectionEvents must stay 7 (prefs compatibility), got %d", SectionEvents)
	}
	if SectionDiagnostics.String() != "Diagnostics" {
		t.Errorf("got %q, want Diagnostics", SectionDiagnostics.String())
	}
	if SectionEvents.String() != "Events" {
		t.Errorf("got %q, want Events", SectionEvents.String())
	}
	// The pre-existing sections must keep their numeric values so a saved
	// prefs.json still selects the same section.
	for want, sec := range []Section{SectionContainers, SectionImages, SectionNetworks, SectionVolumes, SectionCompose, SectionSystem} {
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
		if got := parseDockerSize(c.in); got != c.want {
			t.Errorf("parseDockerSize(%q) = %d, want %d", c.in, got, c.want)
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

	got := parseSystemDFOutput(out)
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
		if got := logLevelOf(line); got != want {
			t.Errorf("logLevelOf(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestLogLineMatchesFilter(t *testing.T) {
	// A "warn" threshold keeps warnings and errors but drops info/debug.
	if !logLineMatchesFilter("ERROR boom", "warn", nil) {
		t.Error("error line should pass a warn threshold")
	}
	if logLineMatchesFilter("INFO fine", "warn", nil) {
		t.Error("info line should not pass a warn threshold")
	}
	if logLineMatchesFilter("plain", "info", nil) {
		t.Error("unclassified line should not pass a level threshold")
	}
	if !logLineMatchesFilter("plain", "", nil) {
		t.Error("no filter should pass everything")
	}

	re := compileLogRegex("time(out)?")
	if re == nil {
		t.Fatal("expected a compiled regex")
	}
	if !logLineMatchesFilter("connection TIMEOUT", "", re) {
		t.Error("regex must be case-insensitive")
	}
	if logLineMatchesFilter("all good", "", re) {
		t.Error("non-matching line should be filtered out")
	}
	// An invalid pattern must not hide the whole buffer.
	if compileLogRegex("([") != nil {
		t.Error("invalid regex should compile to nil (no filtering)")
	}
	if compileLogRegex("  ") != nil {
		t.Error("blank regex should compile to nil")
	}
}

func TestPrettyJSONLine(t *testing.T) {
	in := `2024-01-01T00:00:00Z {"level":"info","msg":"hi"}`
	out := prettyJSONLine(in)
	if !strings.Contains(out, "2024-01-01T00:00:00Z") {
		t.Error("timestamp prefix must be preserved")
	}
	if !strings.Contains(out, "\n") {
		t.Errorf("expected indented JSON, got %q", out)
	}
	plain := "not json at all"
	if prettyJSONLine(plain) != plain {
		t.Error("non-JSON lines must be returned unchanged")
	}
	broken := `{"level":`
	if prettyJSONLine(broken) != broken {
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
	if got := computeLogRate(lines); got < 0.99 || got > 1.01 {
		t.Errorf("computeLogRate = %v, want ~1", got)
	}
	if got := computeLogRate([]string{"no timestamps here"}); got != 0 {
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
	containers := []types.Container{
		{
			Names:   []string{"/web"},
			Created: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC).Unix(),
			Mounts:  []types.MountPoint{{Type: "volume", Name: "used-vol"}},
		},
		{
			Names:   []string{"/api"},
			Created: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Unix(),
			Mounts: []types.MountPoint{
				{Type: "volume", Name: "used-vol"},
				{Type: "bind", Name: ""},
			},
		},
	}

	items := buildVolumeItems(vols, containers)
	if len(items) != 2 {
		t.Fatalf("expected 2 volumes, got %d", len(items))
	}

	byName := map[string]VolumeItem{}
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
	if len(OrphanVolumes(items)) != 1 {
		t.Errorf("OrphanVolumes = %d, want 1", len(OrphanVolumes(items)))
	}
}

func TestFormatVolumeSizeAndUsedByLabel(t *testing.T) {
	if got := formatVolumeSize(VolumeSizeUnknown); got != "n/a" {
		t.Errorf("unmeasurable size should render as n/a, got %q", got)
	}
	if got := formatVolumeSize(0); got == "n/a" {
		t.Error("a real zero must not render as n/a")
	}
	if got := volumeUsedByLabel(VolumeItem{}); !strings.Contains(got, "ORPHAN") {
		t.Errorf("empty used-by should flag ORPHAN, got %q", got)
	}
	if got := volumeUsedByLabel(VolumeItem{UsedByContainers: []string{"a"}}); got != "a" {
		t.Errorf("got %q, want a", got)
	}
	if got := volumeUsedByLabel(VolumeItem{UsedByContainers: []string{"a", "b", "c"}}); got != "a +2" {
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

	info, err := parseComposeFile(path)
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
	if got := composeProjectName(projectDir); got != "mystack" {
		t.Errorf("composeProjectName = %q, want mystack", got)
	}
	if found, ok := composeFileIn(projectDir); !ok || found != path {
		t.Errorf("composeFileIn = (%q,%v), want (%q,true)", found, ok, path)
	}
	if _, ok := composeFileIn(dir); ok {
		t.Error("composeFileIn must not find a compose file in an empty dir")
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
		st := &ComposeStackItem{TotalContainers: c.total, RunningCount: c.running}
		if got := composeHealth(st); got != c.want {
			t.Errorf("composeHealth(%d/%d) = %q, want %q", c.running, c.total, got, c.want)
		}
	}
}

func TestValidRestartPolicy(t *testing.T) {
	for _, ok := range []string{"no", "on-failure", "always", "unless-stopped"} {
		if !validRestartPolicy(ok) {
			t.Errorf("%q should be a valid restart policy", ok)
		}
	}
	for _, bad := range []string{"", "sometimes", "ALWAYS"} {
		if validRestartPolicy(bad) {
			t.Errorf("%q should not be a valid restart policy", bad)
		}
	}
}

func TestLogsOptionsFor(t *testing.T) {
	opts := logsOptionsFor(LogFilterState{Timestamps: true, TailN: "100", Since: "10m"}, true)
	if !opts.Follow || !opts.Timestamps || opts.Tail != "100" || opts.Since != "10m" {
		t.Errorf("unexpected options: %+v", opts)
	}
	// An empty tail must fall back to the historical default rather than
	// streaming the entire log.
	if got := logsOptionsFor(LogFilterState{}, false); got.Tail != "5000" || got.Follow {
		t.Errorf("default tail/follow wrong: %+v", got)
	}
}

func TestDefaultLogFilterState(t *testing.T) {
	f := DefaultLogFilterState()
	if !f.Timestamps || f.TailN != "5000" {
		t.Errorf("defaults must match pre-Phase-1 behaviour, got %+v", f)
	}
}

func TestTcpProbeScriptTargetsTheAddress(t *testing.T) {
	script := tcpProbeScript("172.20.0.5", 8080)
	if !strings.Contains(script, "/dev/tcp/172.20.0.5/8080") {
		t.Errorf("script must keep the /dev/tcp probe: %s", script)
	}
	if !strings.Contains(script, "nc -z") {
		t.Errorf("script should try nc first: %s", script)
	}
}

func TestShellQuote(t *testing.T) {
	if got := shellQuote("my vol.tar.gz"); got != "'my vol.tar.gz'" {
		t.Errorf("got %q", got)
	}
	if got := shellQuote("it's"); !strings.Contains(got, `'\''`) {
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
		if got := healthFromStatus(in); got != want {
			t.Errorf("healthFromStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatContainerPorts(t *testing.T) {
	ports := []types.Port{
		{PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
		{PublicPort: 8080, PrivatePort: 80, Type: "tcp"}, // IPv4+IPv6 duplicate
		{PrivatePort: 9000, Type: "tcp"},
	}
	got := formatContainerPorts(ports)
	if got != "8080->80/tcp, 9000/tcp" {
		t.Errorf("formatContainerPorts = %q", got)
	}
	if formatContainerPorts(nil) != "" {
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
		return flattenYAMLStrings(n.F)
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
