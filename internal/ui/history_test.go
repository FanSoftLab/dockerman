// history_test.go — unit tests for the pure  logic: the file
// diff, the environment manager comparisons and the resource-history ring.

package ui

import "dockerman/internal/docker"
import "dockerman/internal/domain"

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 2.2 File diff
// ---------------------------------------------------------------------------

func TestSplitDiffLines(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"a", 1},
		{"a\n", 1},
		{"a\nb\n", 2},
		{"a\r\nb", 2},
		{"a\n\nb", 3},
	}
	for _, c := range cases {
		if got := docker.SplitDiffLines(c.in); len(got) != c.want {
			t.Errorf("docker.SplitDiffLines(%q) = %d lines (%q), want %d", c.in, len(got), got, c.want)
		}
	}
}

func TestComputeLineDiff_Identical(t *testing.T) {
	lines := []string{"A=1", "B=2"}
	res := docker.ComputeLineDiff(lines, lines)
	if !res.Identical() {
		t.Fatalf("identical inputs must produce no changes: %+v", res)
	}
	if len(res.Lines) != 2 {
		t.Errorf("expected 2 equal rows, got %d", len(res.Lines))
	}
	for _, l := range res.Lines {
		if l.Kind != docker.DiffEqual {
			t.Errorf("row %+v should be equal", l)
		}
	}
	if got := res.Summary(); got != "files are identical" {
		t.Errorf("summary = %q", got)
	}
}

func TestComputeLineDiff_ChangeAddRemoveAndKeys(t *testing.T) {
	left := []string{"DB_HOST=localhost", "DB_PORT=5432", "OLD_ONLY=1"}
	right := []string{"DB_HOST=db.internal", "DB_PORT=5432", "NEW_ONLY=2"}

	res := docker.ComputeLineDiff(left, right)
	if res.Identical() {
		t.Fatal("inputs differ, diff must report changes")
	}
	if res.Changed == 0 {
		t.Errorf("DB_HOST replacement should be paired into a change row: %+v", res)
	}

	var changed *docker.DiffLine
	for i := range res.Lines {
		if res.Lines[i].Kind == docker.DiffChange && strings.HasPrefix(res.Lines[i].Left, "DB_HOST") {
			changed = &res.Lines[i]
		}
	}
	if changed == nil {
		t.Fatalf("expected a DB_HOST change row, got %+v", res.Lines)
	}
	if changed.Left != "DB_HOST=localhost" || changed.Right != "DB_HOST=db.internal" {
		t.Errorf("change row pairs the wrong lines: %+v", changed)
	}
	if changed.LeftNum != 1 || changed.RightNum != 1 {
		t.Errorf("change row line numbers = %d/%d, want 1/1", changed.LeftNum, changed.RightNum)
	}

	// The user-facing summary must name what changed.
	sum := res.Summary()
	if !strings.Contains(sum, "changed: DB_HOST") {
		t.Errorf("summary should name the changed key, got %q", sum)
	}
	if !containsAll(res.ChangedKeys, "DB_HOST", "OLD_ONLY", "NEW_ONLY") {
		t.Errorf("changed keys = %v", res.ChangedKeys)
	}

	// Equal lines are preserved so the modal can show context.
	equal := 0
	for _, l := range res.Lines {
		if l.Kind == docker.DiffEqual {
			equal++
		}
	}
	if equal != 1 {
		t.Errorf("expected DB_PORT to stay equal, got %d equal rows", equal)
	}
}

func TestComputeLineDiff_PureInsertAndDelete(t *testing.T) {
	res := docker.ComputeLineDiff(nil, []string{"a", "b"})
	if res.Added != 2 || res.Removed != 0 || res.Changed != 0 {
		t.Errorf("insert-only diff = +%d -%d ~%d", res.Added, res.Removed, res.Changed)
	}
	res = docker.ComputeLineDiff([]string{"a", "b"}, nil)
	if res.Removed != 2 || res.Added != 0 || res.Changed != 0 {
		t.Errorf("delete-only diff = +%d -%d ~%d", res.Added, res.Removed, res.Changed)
	}
	// An extra trailing line on the right is an addition, not a change.
	res = docker.ComputeLineDiff([]string{"a"}, []string{"a", "b"})
	if res.Added != 1 || res.Changed != 0 {
		t.Errorf("append diff = +%d ~%d, want +1 ~0", res.Added, res.Changed)
	}
}

func TestComputeLineDiff_TruncatesHugeInput(t *testing.T) {
	big := make([]string, docker.DiffMaxLines+50)
	for i := range big {
		big[i] = "line"
	}
	res := docker.ComputeLineDiff(big, big)
	if !res.Truncated {
		t.Error("input beyond docker.DiffMaxLines must be flagged as truncated")
	}
	if len(res.Lines) > docker.DiffMaxLines {
		t.Errorf("diff kept %d rows, want <= %d", len(res.Lines), docker.DiffMaxLines)
	}
}

func TestDiffLineKey(t *testing.T) {
	cases := map[string]string{
		"DB_HOST=localhost":       "DB_HOST",
		"export API_KEY=abc":      "API_KEY",
		"  timeout: 30":           "timeout",
		"plain text line":         "",
		"# DB_HOST=commented":     "",
		"my.key=1":                "my.key",
		"NO_EQUALS_OR_COLON here": "",
	}
	for in, want := range cases {
		got, ok := docker.DiffLineKey(in)
		if want == "" {
			if ok {
				t.Errorf("docker.DiffLineKey(%q) = %q, want no key", in, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("docker.DiffLineKey(%q) = %q/%v, want %q", in, got, ok, want)
		}
	}
}

func TestPairDiffTargets(t *testing.T) {
	local := []domain.FileItem{{Name: ".."}, {Name: "app.conf"}, {Name: "notes.txt"}}
	local[0].IsDir = true
	container := []domain.FileItem{{Name: "app.conf"}, {Name: "other.conf"}}

	// Same relative path in both panes (focused pane = local).
	l, c, ok := docker.PairDiffTargets(local, container, 1, 1, domain.FocusFilePaneLocal)
	if !ok || l != "app.conf" || c != "app.conf" {
		t.Errorf("same-name pairing = %q/%q/%v", l, c, ok)
	}

	// Focused container pane whose selection also exists locally.
	l, c, ok = docker.PairDiffTargets(local, container, 2, 0, domain.FocusFilePaneContainer)
	if !ok || l != "app.conf" || c != "app.conf" {
		t.Errorf("container-focused pairing = %q/%q/%v", l, c, ok)
	}

	// No shared name: the explicit selection in each pane is compared.
	l, c, ok = docker.PairDiffTargets(local, container, 2, 1, domain.FocusFilePaneLocal)
	if !ok || l != "notes.txt" || c != "other.conf" {
		t.Errorf("cross-selection pairing = %q/%q/%v", l, c, ok)
	}

	// Directories and out-of-range indices are never diffed.
	if _, _, ok := docker.PairDiffTargets(local, container, 0, -1, domain.FocusFilePaneLocal); ok {
		t.Error("a directory selection must not be diffable")
	}
	if _, _, ok := docker.PairDiffTargets(nil, nil, 0, 0, domain.FocusFilePaneLocal); ok {
		t.Error("empty panes must not be diffable")
	}
	if _, _, ok := docker.PairDiffTargets(local, nil, 1, 0, domain.FocusFilePaneLocal); ok {
		t.Error("an empty container pane must not be diffable")
	}
}

// ---------------------------------------------------------------------------
// 2.3 Environment manager
// ---------------------------------------------------------------------------

func TestParseEnvEntriesAndDotEnvRoundTrip(t *testing.T) {
	vars := ParseEnvEntries([]string{"A=1", "B=two=three", "MALFORMED", "", "PATH=/bin"})
	if len(vars) != 4 {
		t.Fatalf("expected 4 entries, got %d (%+v)", len(vars), vars)
	}
	if vars[1].Key != "B" || vars[1].Value != "two=three" {
		t.Errorf("only the first = separates key and value: %+v", vars[1])
	}
	if vars[2].Key != "MALFORMED" || vars[2].Value != "" {
		t.Errorf("entries without = must be kept: %+v", vars[2])
	}

	body := FormatDotEnv(vars)
	again := ParseDotEnv(body)
	if len(again) != 4 {
		t.Fatalf("round trip lost variables: %+v", again)
	}
	if again[0].Key != "A" || again[0].Value != "1" {
		t.Errorf("round trip mangled A: %+v", again[0])
	}
}

func TestParseDotEnv_CommentsQuotesExport(t *testing.T) {
	in := strings.Join([]string{
		"# comment",
		"",
		"   ",
		"A=1",
		`B="quoted value"`,
		"C='single'",
		"export D=4",
		"no_equals_here",
		"=novalue",
	}, "\n")
	got := ParseDotEnv(in)
	want := []EnvVar{{"A", "1"}, {"B", "quoted value"}, {"C", "single"}, {"D", "4"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestCompareEnv_MissingUnusedChanged(t *testing.T) {
	current := []EnvVar{{"SHARED", "same"}, {"DRIFT", "container"}, {"EXTRA", "only-here"}}
	baseline := []EnvVar{{"SHARED", "same"}, {"DRIFT", "baseline"}, {"REQUIRED", "yes"}}

	cmp := CompareEnv(current, baseline)
	if cmp.Empty() {
		t.Fatal("sets differ, comparison must not be empty")
	}
	if len(cmp.Missing) != 1 || cmp.Missing[0].Key != "REQUIRED" {
		t.Errorf("missing (in baseline, not in container) = %+v", cmp.Missing)
	}
	if len(cmp.Unused) != 1 || cmp.Unused[0].Key != "EXTRA" {
		t.Errorf("unused (in container, not in baseline) = %+v", cmp.Unused)
	}
	if len(cmp.Changed) != 1 || cmp.Changed[0].Key != "DRIFT" {
		t.Fatalf("changed = %+v", cmp.Changed)
	}
	if cmp.Changed[0].From != "container" || cmp.Changed[0].To != "baseline" {
		t.Errorf("change direction wrong: %+v", cmp.Changed[0])
	}
	if cmp.Same != 1 {
		t.Errorf("same = %d, want 1", cmp.Same)
	}

	sum := cmp.Summary()
	for _, want := range []string{"1 missing", "1 unused", "1 changed", "DRIFT"} {
		if !strings.Contains(sum, want) {
			t.Errorf("summary %q should mention %q", sum, want)
		}
	}

	// Identical sets report as identical.
	if got := CompareEnv(baseline, baseline); !got.Empty() || !strings.Contains(got.Summary(), "identical") {
		t.Errorf("identical comparison = %+v (%q)", got, got.Summary())
	}
}

func TestCompareEnv_IsDeterministic(t *testing.T) {
	current := []EnvVar{{"Z", "1"}, {"A", "1"}}
	baseline := []EnvVar{{"M", "1"}, {"B", "1"}}
	cmp := CompareEnv(current, baseline)
	if len(cmp.Missing) != 2 || cmp.Missing[0].Key != "B" || cmp.Missing[1].Key != "M" {
		t.Errorf("missing must be sorted by key: %+v", cmp.Missing)
	}
	if len(cmp.Unused) != 2 || cmp.Unused[0].Key != "A" || cmp.Unused[1].Key != "Z" {
		t.Errorf("unused must be sorted by key: %+v", cmp.Unused)
	}
}

func TestSetRemoveAndMergeEnv(t *testing.T) {
	vars := []EnvVar{{"A", "1"}, {"B", "2"}}
	vars = SetEnvVar(vars, "A", "9")
	if v, _ := EnvLookup(vars, "A"); v != "9" {
		t.Errorf("SetEnvVar should update in place, got %q", v)
	}
	vars = SetEnvVar(vars, "C", "3")
	if len(vars) != 3 || vars[2].Key != "C" {
		t.Errorf("new keys must be appended: %+v", vars)
	}
	vars = RemoveEnvVar(vars, "B")
	if _, ok := EnvLookup(vars, "B"); ok {
		t.Error("RemoveEnvVar left the key behind")
	}

	base := []EnvVar{{"A", "1"}, {"B", "2"}}
	merged := MergeEnv(base, []EnvVar{{"B", "override"}, {"NEW", "x"}})
	if len(merged) != 3 || merged[0].Key != "A" || merged[1].Value != "override" || merged[2].Key != "NEW" {
		t.Errorf("merge result = %+v", merged)
	}
	if base[1].Value != "2" {
		t.Error("MergeEnv must not mutate the base slice")
	}
}

func TestSecretMasking(t *testing.T) {
	secrets := []string{"DB_PASSWORD", "API_KEY", "jwt_secret", "AWS_PRIVATE_KEY", "AUTH_TOKEN", "SESSION_ID"}
	for _, k := range secrets {
		if !IsSecretKey(k) {
			t.Errorf("%q should be treated as a secret", k)
		}
		if got := RenderEnvValue(k, "hunter2", false); got != envMask {
			t.Errorf("RenderEnvValue(%q, masked) = %q, want %q", k, got, envMask)
		}
		if got := RenderEnvValue(k, "hunter2", true); got != "hunter2" {
			t.Errorf("RenderEnvValue(%q, revealed) = %q", k, got)
		}
	}
	for _, k := range []string{"PATH", "DB_HOST", "PORT"} {
		if IsSecretKey(k) {
			t.Errorf("%q should not be masked", k)
		}
		if got := RenderEnvValue(k, "value", false); got != "value" {
			t.Errorf("non-secret %q was masked: %q", k, got)
		}
	}
	// An empty secret stays empty rather than pretending to hold a value.
	if got := RenderEnvValue("PASSWORD", "", false); got != "" {
		t.Errorf("empty secret rendered as %q", got)
	}
}

func TestEnvManagerState_PendingChangesIsDiffBeforeRestart(t *testing.T) {
	s := NewEnvManagerState("abc123", "web", []string{"KEEP=1", "DRIFT=old", "GONE=1"})
	if s.Dirty() {
		t.Fatal("a freshly opened manager is not dirty")
	}

	s.Vars = SetEnvVar(s.Vars, "DRIFT", "new")
	s.Vars = RemoveEnvVar(s.Vars, "GONE")
	s.Vars = SetEnvVar(s.Vars, "ADDED", "yes")

	if !s.Dirty() {
		t.Fatal("edited working set must be dirty")
	}
	pending := s.PendingChanges()
	if len(pending.Missing) != 1 || pending.Missing[0].Key != "ADDED" {
		t.Errorf("restart would add ADDED, got %+v", pending.Missing)
	}
	if len(pending.Unused) != 1 || pending.Unused[0].Key != "GONE" {
		t.Errorf("restart would drop GONE, got %+v", pending.Unused)
	}
	if len(pending.Changed) != 1 || pending.Changed[0].Key != "DRIFT" || pending.Changed[0].To != "new" {
		t.Errorf("restart would change DRIFT, got %+v", pending.Changed)
	}

	// The original snapshot is untouched, so [r] can reset.
	if v, _ := EnvLookup(s.Original, "DRIFT"); v != "old" {
		t.Errorf("original env was mutated: %q", v)
	}
}

func TestEnvManagerState_RecompareAndClamp(t *testing.T) {
	s := NewEnvManagerState("id", "web", []string{"A=1"})
	s.Recompare() // no baseline: must not panic and must stay empty
	if !s.Compare.Empty() {
		t.Errorf("comparison without a baseline should stay empty: %+v", s.Compare)
	}

	s.Baseline = []EnvVar{{"A", "1"}, {"B", "2"}}
	s.HasBaseline = true
	s.Recompare()
	if len(s.Compare.Missing) != 1 || s.Compare.Missing[0].Key != "B" {
		t.Errorf("baseline comparison = %+v", s.Compare)
	}

	s.Sel = 99
	s.ClampSel()
	if s.Sel != 0 {
		t.Errorf("clamped selection = %d, want 0", s.Sel)
	}
	s.Vars = nil
	s.Sel = 3
	s.ClampSel()
	if s.Sel != 0 {
		t.Errorf("empty list selection = %d, want 0", s.Sel)
	}
}

func TestEnvFileCommands_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.env")

	vars := []EnvVar{{"A", "1"}, {"DB_PASSWORD", "secret"}}
	msg := WriteEnvFileCmd(path, vars)()
	res, ok := msg.(docker.ActionResultMsg)
	if !ok || res.Err != nil {
		t.Fatalf("write returned %+v", msg)
	}
	if !strings.Contains(res.Message, path) {
		t.Errorf("write message should name the file: %q", res.Message)
	}

	loaded := LoadEnvFileCmd(path, EnvPurposeBaseline)()
	env, ok := loaded.(EnvFileLoadedMsg)
	if !ok || env.Err != nil {
		t.Fatalf("load returned %+v", loaded)
	}
	if env.Purpose != EnvPurposeBaseline || len(env.Vars) != 2 || env.Vars[1].Value != "secret" {
		t.Errorf("loaded %+v", env)
	}

	// Missing files surface an error instead of panicking.
	missing := LoadEnvFileCmd(filepath.Join(dir, "nope.env"), EnvPurposeMerge)().(EnvFileLoadedMsg)
	if missing.Err == nil {
		t.Error("loading a missing file must report an error")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("exported file missing: %v", err)
	}
}

func TestEnvInputModePrompts(t *testing.T) {
	if EnvInputNone.Prompt() != "" {
		t.Error("the list mode has no prompt")
	}
	for _, mode := range []EnvInputMode{EnvInputAdd, EnvInputImportMerge, EnvInputImportReplace, EnvInputExport, EnvInputBaseline} {
		if mode.Prompt() == "" {
			t.Errorf("mode %d must have a prompt", mode)
		}
	}
}

// ---------------------------------------------------------------------------
// 2.4 Resource history
// ---------------------------------------------------------------------------

func TestResourceRing_IsCappedAndOrdered(t *testing.T) {
	r := domain.NewResourceRing(5)
	for i := 0; i < 20; i++ {
		r.Add(domain.ResourceSample{Time: time.Unix(int64(i), 0), CPU: float64(i)})
	}
	if r.Len() != 5 {
		t.Fatalf("ring length = %d, want 5", r.Len())
	}
	got := r.Samples()
	if got[0].CPU != 15 || got[4].CPU != 19 {
		t.Errorf("ring must keep the newest samples in order: %+v", got)
	}
	last, ok := r.Last()
	if !ok || last.CPU != 19 {
		t.Errorf("Last() = %+v/%v", last, ok)
	}
	r.Reset()
	if r.Len() != 0 {
		t.Errorf("Reset left %d samples", r.Len())
	}
	if _, ok := r.Last(); ok {
		t.Error("Last() on an empty ring must report false")
	}
}

func TestResourceRing_ZeroValueUsesDefaultCap(t *testing.T) {
	var r domain.ResourceRing
	if r.Cap() != resourceHistoryCap {
		t.Errorf("zero-value cap = %d, want %d", r.Cap(), resourceHistoryCap)
	}
	for i := 0; i < resourceHistoryCap+25; i++ {
		r.Add(domain.ResourceSample{Time: time.Unix(int64(i), 0)})
	}
	if r.Len() != resourceHistoryCap {
		t.Errorf("ring grew to %d samples, want the %d cap", r.Len(), resourceHistoryCap)
	}
}

func TestAverageOver_WindowsAndNetRate(t *testing.T) {
	now := time.Now()
	samples := []domain.ResourceSample{
		// 20 minutes old: outside every window.
		{Time: now.Add(-20 * time.Minute), CPU: 100, Mem: 100, NetRx: 0},
		// 10 minutes old: inside 15m only.
		{Time: now.Add(-10 * time.Minute), CPU: 50, Mem: 40, NetRx: 1000},
		// 30s and 10s old: inside every window.
		{Time: now.Add(-30 * time.Second), CPU: 10, Mem: 20, NetRx: 2000},
		{Time: now.Add(-10 * time.Second), CPU: 20, Mem: 30, NetRx: 4000, NetTx: 1000},
	}

	oneMin := domain.AverageOver(samples, time.Minute, now)
	if oneMin.Samples != 2 {
		t.Fatalf("1m window kept %d samples, want 2", oneMin.Samples)
	}
	if oneMin.CPU != 15 || oneMin.Mem != 25 {
		t.Errorf("1m averages = %.1f/%.1f, want 15/25", oneMin.CPU, oneMin.Mem)
	}
	// (4000-2000)+(1000-0) bytes over 20s = 150 B/s.
	if oneMin.NetRate < 149 || oneMin.NetRate > 151 {
		t.Errorf("1m net rate = %.2f B/s, want ~150", oneMin.NetRate)
	}

	fifteen := domain.AverageOver(samples, 15*time.Minute, now)
	if fifteen.Samples != 3 {
		t.Errorf("15m window kept %d samples, want 3", fifteen.Samples)
	}
	if oneMin.Label() != "1m" || fifteen.Label() != "15m" {
		t.Errorf("labels = %q/%q", oneMin.Label(), fifteen.Label())
	}

	// No samples in the window => zero samples, so the UI can render "n/a".
	stale := domain.AverageOver(samples[:1], time.Minute, now)
	if stale.Samples != 0 || stale.CPU != 0 {
		t.Errorf("stale window = %+v", stale)
	}
	if got := domain.AverageOver(nil, time.Minute, now); got.Samples != 0 {
		t.Errorf("empty input = %+v", got)
	}
	if got := domain.AverageOver(samples, 0, now); got.Samples != 0 {
		t.Errorf("zero window = %+v", got)
	}

	if all := domain.AveragesFor(samples, now); len(all) != 3 {
		t.Errorf("domain.AveragesFor should cover 1m/5m/15m, got %d windows", len(all))
	}
}

func TestNetRateSeriesHandlesCounterReset(t *testing.T) {
	base := time.Now()
	samples := []domain.ResourceSample{
		{Time: base, NetRx: 1000},
		{Time: base.Add(time.Second), NetRx: 3000},
		// Container restarted: counters went backwards.
		{Time: base.Add(2 * time.Second), NetRx: 100},
	}
	rates := domain.NetRateSeries(samples)
	if len(rates) != 2 {
		t.Fatalf("expected 2 intervals, got %d", len(rates))
	}
	if rates[0] != 2000 {
		t.Errorf("first interval = %.0f B/s, want 2000", rates[0])
	}
	if rates[1] != 0 {
		t.Errorf("counter reset must clamp to 0, got %.0f", rates[1])
	}
	if domain.NetRateSeries(samples[:1]) != nil {
		t.Error("a single sample cannot produce a rate")
	}
}

func TestNormalizeSeries(t *testing.T) {
	norm, peak := domain.NormalizeSeries([]float64{0, 50, 100})
	if peak != 100 {
		t.Errorf("peak = %.1f", peak)
	}
	if norm[0] != 0 || norm[1] != 50 || norm[2] != 100 {
		t.Errorf("normalized = %+v", norm)
	}
	norm, peak = domain.NormalizeSeries([]float64{2, 4})
	if peak != 4 || norm[0] != 50 || norm[1] != 100 {
		t.Errorf("scaled series = %+v (peak %.1f)", norm, peak)
	}
	if norm, peak := domain.NormalizeSeries([]float64{0, 0}); peak != 0 || norm[0] != 0 {
		t.Errorf("all-zero series = %+v (peak %.1f)", norm, peak)
	}
	if norm, _ := domain.NormalizeSeries(nil); len(norm) != 0 {
		t.Errorf("nil series = %+v", norm)
	}
}

func TestContainerSampleFromStats(t *testing.T) {
	now := time.Now()
	s := domain.ContainerSampleFrom(domain.ContainerRealtimeStats{
		CPUPercent: 12.5, MemoryUsage: 512, MemoryLimit: 2048, NetworkRx: 10, NetworkTx: 20,
	}, now)
	if s.CPU != 12.5 || s.Mem != 25 {
		t.Errorf("sample = %+v, want cpu 12.5 mem 25", s)
	}
	if s.NetRx != 10 || s.NetTx != 20 {
		t.Errorf("network counters not carried: %+v", s)
	}
	// A container without a memory limit must not divide by zero.
	if got := domain.ContainerSampleFrom(domain.ContainerRealtimeStats{MemoryUsage: 100}, now); got.Mem != 0 {
		t.Errorf("unlimited memory sample = %+v", got)
	}
}

func TestFormatRateAndAverageFormatting(t *testing.T) {
	if got := domain.FormatRate(0); got != "0 B/s" {
		t.Errorf("domain.FormatRate(0) = %q", got)
	}
	if got := domain.FormatRate(2048); !strings.HasSuffix(got, "/s") {
		t.Errorf("domain.FormatRate(2048) = %q", got)
	}
	if got := formatAvgPct(domain.ResourceAverages{Window: time.Minute}, 0); got != "avg: n/a" {
		t.Errorf("empty window = %q, want 'avg: n/a'", got)
	}
	if got := formatAvgPct(domain.ResourceAverages{Window: time.Minute, Samples: 3}, 12.34); got != "avg: 12.3%" {
		t.Errorf("populated window = %q", got)
	}
	if got := formatAvgRate(domain.ResourceAverages{Window: 5 * time.Minute}); got != "avg: 0 B" {
		t.Errorf("empty rate window = %q", got)
	}
	if got := formatAvgRate(domain.ResourceAverages{Window: 5 * time.Minute, Samples: 2, NetRate: 1024}); !strings.HasPrefix(got, "avg: ") {
		t.Errorf("rate window = %q", got)
	}
}

// ---------------------------------------------------------------------------
// 2.5 Diagnostic report
// ---------------------------------------------------------------------------

func TestDefaultReportFileName(t *testing.T) {
	name := defaultReportFileName(time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC))
	if name != "dockerman-report-20260203-040506.txt" {
		t.Errorf("default report name = %q", name)
	}
}

func TestSaveReportToPathCmd(t *testing.T) {
	dir := t.TempDir()
	m := newTestModel()

	// Nothing generated yet: the save must fail loudly instead of writing an
	// empty file.
	res := m.saveReportToPathCmd(filepath.Join(dir, "empty.txt"))().(docker.ActionResultMsg)
	if res.Err == nil {
		t.Error("saving without a report must error")
	}

	m.diagnosticReport = domain.DiagnosticReport{GeneratedAt: time.Now(), Body: "REPORT BODY"}
	target := filepath.Join(dir, "nested", "report.txt")
	res = m.saveReportToPathCmd(target)().(docker.ActionResultMsg)
	if res.Err != nil {
		t.Fatalf("save failed: %v", res.Err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("report not written: %v", err)
	}
	if string(data) != "REPORT BODY" {
		t.Errorf("report body = %q", data)
	}
	if !strings.Contains(res.Message, target) {
		t.Errorf("result should name the path: %q", res.Message)
	}
}

// containsAll reports whether every want is present in got.
func containsAll(got []string, want ...string) bool {
	set := map[string]bool{}
	for _, g := range got {
		set[g] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

func TestParseProcNetDev(t *testing.T) {
	// Two header lines, one physical interface, plus the virtual interfaces that
	// would double-count container traffic.
	in := strings.Join([]string{
		"Inter-|   Receive                                                |  Transmit",
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed",
		"    lo: 1000       10    0    0    0     0          0         0  2000      20    0    0    0     0       0          0",
		"  eth0: 5000       50    0    0    0     0          0         0  7000      70    0    0    0     0       0          0",
		" wlan0:  500        5    0    0    0     0          0         0   700       7    0    0    0     0       0          0",
		"docker0: 9000      90    0    0    0     0          0         0  9000      90    0    0    0     0       0          0",
		"vethabc: 8000      80    0    0    0     0          0         0  8000      80    0    0    0     0       0          0",
		"",
	}, "\n")

	rx, tx := docker.ParseProcNetDev(in)
	if rx != 5500 {
		t.Errorf("rx = %d, want 5500 (eth0 + wlan0 only)", rx)
	}
	if tx != 7700 {
		t.Errorf("tx = %d, want 7700 (eth0 + wlan0 only)", tx)
	}
	if rx, tx := docker.ParseProcNetDev(""); rx != 0 || tx != 0 {
		t.Errorf("empty input = %d/%d", rx, tx)
	}
	if rx, tx := docker.ParseProcNetDev("garbage: 1 2\n"); rx != 0 || tx != 0 {
		t.Errorf("short rows must be ignored, got %d/%d", rx, tx)
	}
}
