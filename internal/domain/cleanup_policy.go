package domain

import "strings"

// CleanupScope selects which Docker resources a policy may prune.
type CleanupScope string

const (
	ScopeImages  CleanupScope = "images"
	ScopeSystem  CleanupScope = "system"
	ScopeBuildx  CleanupScope = "buildx"
	ScopeVolumes CleanupScope = "volumes"
)

// CleanupPolicy describes an automatic-cleanup rule. It is persisted in
// prefs.json. A policy runs after a confirm prompt, or automatically when the
// user set both Enabled and Scheduled.
type CleanupPolicy struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Enabled          bool           `json:"enabled"`
	Scopes           []CleanupScope `json:"scopes"`
	ImagesOlderThan  string         `json:"imagesOlderThan"` // e.g. "168h"
	KeepLastImages   int            `json:"keepLastImages"`
	BuildCacheMaxAge string         `json:"buildCacheMaxAge"` // e.g. "168h"
	// Scheduled runs the policy automatically, without a confirm. It defaults
	// to OFF and has no effect unless Enabled is also set (see RunsOnSchedule).
	Scheduled bool `json:"scheduled"`
}

// DefaultCleanupPolicies returns a sensible starter set (all disabled; system
// prune only, build-cache rotation, and a keep-last-N image policy).
func DefaultCleanupPolicies() []CleanupPolicy {
	return []CleanupPolicy{
		{
			ID:      "system-prune",
			Name:    "System prune (stopped containers, unused networks/images)",
			Enabled: false,
			Scopes:  []CleanupScope{ScopeSystem},
		},
		{
			ID:               "buildx-rotate",
			Name:             "Rotate build cache older than 7 days",
			Enabled:          false,
			Scopes:           []CleanupScope{ScopeBuildx},
			BuildCacheMaxAge: "168h",
		},
		{
			ID:              "image-keep-last",
			Name:            "Keep last 5 images, prune older",
			Enabled:         false,
			Scopes:          []CleanupScope{ScopeImages},
			ImagesOlderThan: "720h",
			KeepLastImages:  5,
		},
	}
}

// RunsOnSchedule reports whether the policy may run without a confirm.
func (p CleanupPolicy) RunsOnSchedule() bool {
	return p.Enabled && p.Scheduled
}

func (p CleanupPolicy) HasScope(s CleanupScope) bool {
	for _, sc := range p.Scopes {
		if sc == s {
			return true
		}
	}
	return false
}

// EstimateCleanupBytes produces a best-effort dry-run estimate of the bytes a
// policy would reclaim, derived from the current DiskUsageInfo. It never
// deletes anything; it is used to show the user a "freed space" estimate before
// they confirm. The estimate is intentionally conservative (it reuses Docker's
// own reclaimable figures per category).
func EstimateCleanupBytes(d DiskUsageInfo, p CleanupPolicy) int64 {
	var total int64
	if p.HasScope(ScopeSystem) {
		total += d.ReclaimableSpace
	}
	if p.HasScope(ScopeImages) {
		total += d.ImagesReclaimable
	}
	if p.HasScope(ScopeVolumes) {
		// Volume reclaim is only the orphan/available portion; we never count
		// in-use volumes here to avoid scaring the user with false numbers.
		total += d.VolumesReclaimable
	}
	if p.HasScope(ScopeBuildx) {
		total += d.BuildCacheReclaimable
	}
	return total
}

// PolicySummary returns a short, human description of what a policy touches.
func PolicySummary(p CleanupPolicy) string {
	var parts []string
	for _, s := range p.Scopes {
		parts = append(parts, string(s))
	}
	return strings.Join(parts, ", ")
}
