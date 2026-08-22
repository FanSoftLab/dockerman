package domain

import "testing"

func TestEstimateCleanupBytes(t *testing.T) {
	du := DiskUsageInfo{
		ReclaimableSpace:      1000,
		ImagesReclaimable:     2000,
		VolumesReclaimable:    500,
		BuildCacheReclaimable: 3000,
	}
	cases := []struct {
		name string
		pol  CleanupPolicy
		want int64
	}{
		{"system", CleanupPolicy{Scopes: []CleanupScope{ScopeSystem}}, 1000},
		{"images", CleanupPolicy{Scopes: []CleanupScope{ScopeImages}}, 2000},
		{"buildx", CleanupPolicy{Scopes: []CleanupScope{ScopeBuildx}}, 3000},
		{"multi", CleanupPolicy{Scopes: []CleanupScope{ScopeSystem, ScopeImages, ScopeBuildx}}, 6000},
		{"none", CleanupPolicy{}, 0},
	}
	for _, c := range cases {
		if got := EstimateCleanupBytes(du, c.pol); got != c.want {
			t.Errorf("%s: got %d want %d", c.name, got, c.want)
		}
	}
}

func TestDefaultCleanupPoliciesDisabled(t *testing.T) {
	ps := DefaultCleanupPolicies()
	if len(ps) == 0 {
		t.Fatal("expected default policies")
	}
	for _, p := range ps {
		if p.Enabled {
			t.Errorf("policy %s should default to disabled", p.ID)
		}
		if p.Scheduled {
			t.Errorf("policy %s should default to not scheduled", p.ID)
		}
	}
}

func TestPolicySummary(t *testing.T) {
	p := CleanupPolicy{Scopes: []CleanupScope{ScopeSystem, ScopeBuildx}}
	if PolicySummary(p) == "" {
		t.Error("expected non-empty summary")
	}
}
