package domain

import "testing"

func TestEvaluateThresholds(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	// All below thresholds => no alerts.
	if a := EvaluateThresholds(50, 50, 50, 1, cfg); len(a) != 0 {
		t.Errorf("expected no alerts, got %+v", a)
	}
	// Disk over threshold.
	a := EvaluateThresholds(90, 50, 50, 1, cfg)
	if len(a) != 1 || a[0].Label != "Disk" {
		t.Errorf("expected Disk alert, got %+v", a)
	}
	// Build cache over threshold.
	a = EvaluateThresholds(50, 50, 50, 3*1024*1024*1024, cfg)
	if len(a) != 1 || a[0].Label != "Build cache" {
		t.Errorf("expected Build cache alert, got %+v", a)
	}
	// Multiple alerts.
	a = EvaluateThresholds(95, 95, 95, 3*1024*1024*1024, cfg)
	if len(a) != 4 {
		t.Errorf("expected 4 alerts, got %d (%+v)", len(a), a)
	}
}

func TestAlertLevelString(t *testing.T) {
	if AlertInfo.String() != "INFO" || AlertWarn.String() != "WARN" || AlertCritical.String() != "CRIT" {
		t.Error("alert level strings mismatch")
	}
}

func TestHumanBytes(t *testing.T) {
	if humanBytes(512) != "512 B" {
		t.Errorf("got %s", humanBytes(512))
	}
	if humanBytes(1024) != "1.0 KB" {
		t.Errorf("got %s", humanBytes(1024))
	}
}
