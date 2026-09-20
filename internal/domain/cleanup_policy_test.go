package domain

import (
	"encoding/json"
	"testing"
)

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

func TestEstimateCleanupBytes_Volumes(t *testing.T) {
	du := DiskUsageInfo{
		ReclaimableSpace:      1000,
		ImagesReclaimable:     2000,
		VolumesReclaimable:    500,
		BuildCacheReclaimable: 3000,
	}
	pol := CleanupPolicy{Scopes: []CleanupScope{ScopeVolumes}}
	if got := EstimateCleanupBytes(du, pol); got != 500 {
		t.Errorf("volumes scope: got %d want 500", got)
	}
}

func TestEstimateCleanupBytes_AllScopes(t *testing.T) {
	du := DiskUsageInfo{
		ReclaimableSpace:      1000,
		ImagesReclaimable:     2000,
		VolumesReclaimable:    500,
		BuildCacheReclaimable: 3000,
	}
	pol := CleanupPolicy{Scopes: []CleanupScope{ScopeSystem, ScopeImages, ScopeVolumes, ScopeBuildx}}
	if got := EstimateCleanupBytes(du, pol); got != 6500 {
		t.Errorf("all scopes: got %d want 6500", got)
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

func TestDefaultCleanupPolicies_Content(t *testing.T) {
	ps := DefaultCleanupPolicies()
	if len(ps) != 3 {
		t.Fatalf("expected 3 default policies, got %d", len(ps))
	}
	// Check IDs
	ids := map[string]bool{}
	for _, p := range ps {
		ids[p.ID] = true
	}
	expectedIDs := []string{"system-prune", "buildx-rotate", "image-keep-last"}
	for _, id := range expectedIDs {
		if !ids[id] {
			t.Errorf("missing default policy ID: %s", id)
		}
	}
}

func TestPolicySummary(t *testing.T) {
	p := CleanupPolicy{Scopes: []CleanupScope{ScopeSystem, ScopeBuildx}}
	summary := PolicySummary(p)
	if summary == "" {
		t.Error("expected non-empty summary")
	}
	if summary != "system, buildx" {
		t.Errorf("PolicySummary = %q, want 'system, buildx'", summary)
	}
}

func TestPolicySummary_Empty(t *testing.T) {
	p := CleanupPolicy{}
	if PolicySummary(p) != "" {
		t.Errorf("PolicySummary(empty) = %q, want empty string", PolicySummary(p))
	}
}

func TestPolicySummary_SingleScope(t *testing.T) {
	p := CleanupPolicy{Scopes: []CleanupScope{ScopeImages}}
	if PolicySummary(p) != "images" {
		t.Errorf("PolicySummary(single) = %q, want 'images'", PolicySummary(p))
	}
}

func TestCleanupPolicy_HasScope(t *testing.T) {
	p := CleanupPolicy{Scopes: []CleanupScope{ScopeSystem, ScopeImages}}
	if !p.HasScope(ScopeSystem) {
		t.Error("HasScope(ScopeSystem) should return true")
	}
	if !p.HasScope(ScopeImages) {
		t.Error("HasScope(ScopeImages) should return true")
	}
	if p.HasScope(ScopeBuildx) {
		t.Error("HasScope(ScopeBuildx) should return false")
	}
	if p.HasScope(ScopeVolumes) {
		t.Error("HasScope(ScopeVolumes) should return false")
	}
}

func TestCleanupPolicy_HasScope_Empty(t *testing.T) {
	p := CleanupPolicy{}
	if p.HasScope(ScopeSystem) {
		t.Error("HasScope on empty policy should return false")
	}
}

func TestCleanupScope_Constants(t *testing.T) {
	if ScopeImages != "images" {
		t.Errorf("ScopeImages = %q, want 'images'", ScopeImages)
	}
	if ScopeSystem != "system" {
		t.Errorf("ScopeSystem = %q, want 'system'", ScopeSystem)
	}
	if ScopeBuildx != "buildx" {
		t.Errorf("ScopeBuildx = %q, want 'buildx'", ScopeBuildx)
	}
	if ScopeVolumes != "volumes" {
		t.Errorf("ScopeVolumes = %q, want 'volumes'", ScopeVolumes)
	}
}

func TestCleanupPolicy_JSON(t *testing.T) {
	p := CleanupPolicy{
		ID:               "test-policy",
		Name:             "Test Policy",
		Enabled:          true,
		Scopes:           []CleanupScope{ScopeSystem, ScopeImages},
		ImagesOlderThan:  "168h",
		KeepLastImages:   5,
		BuildCacheMaxAge: "72h",
		Scheduled:        false,
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var parsed CleanupPolicy
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if parsed.ID != p.ID || parsed.Name != p.Name || parsed.Enabled != p.Enabled {
		t.Errorf("CleanupPolicy not round-tripped: %+v", parsed)
	}
	if len(parsed.Scopes) != 2 || !parsed.HasScope(ScopeSystem) || !parsed.HasScope(ScopeImages) {
		t.Errorf("Scopes not round-tripped: %+v", parsed.Scopes)
	}
}
