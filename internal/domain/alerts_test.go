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

func TestEvaluateThresholds_DiskCritical(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	// Disk >= threshold + 10 => Critical
	a := EvaluateThresholds(90, 50, 50, 1, cfg) // 90 >= 80+10 = 90, so Critical
	if len(a) != 1 || a[0].Level != AlertCritical {
		t.Errorf("expected Disk Critical alert, got %+v", a)
	}
}

func TestEvaluateThresholds_DiskWarn(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	// Disk >= threshold but < threshold + 10 => Warn
	a := EvaluateThresholds(85, 50, 50, 1, cfg) // 85 >= 80 but < 90
	if len(a) != 1 || a[0].Level != AlertWarn {
		t.Errorf("expected Disk Warn alert, got %+v", a)
	}
}

func TestEvaluateThresholds_MemoryCritical(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	a := EvaluateThresholds(50, 95, 50, 1, cfg) // 95 >= 85+10 = 95, so Critical
	if len(a) != 1 || a[0].Level != AlertCritical || a[0].Label != "Memory" {
		t.Errorf("expected Memory Critical alert, got %+v", a)
	}
}

func TestEvaluateThresholds_MemoryWarn(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	a := EvaluateThresholds(50, 90, 50, 1, cfg) // 90 >= 85 but < 95
	if len(a) != 1 || a[0].Level != AlertWarn || a[0].Label != "Memory" {
		t.Errorf("expected Memory Warn alert, got %+v", a)
	}
}

func TestEvaluateThresholds_DockerStorageCritical(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	a := EvaluateThresholds(50, 50, 90, 1, cfg) // 90 >= 80+10 = 90, so Critical
	if len(a) != 1 || a[0].Level != AlertCritical || a[0].Label != "Docker storage" {
		t.Errorf("expected Docker storage Critical alert, got %+v", a)
	}
}

func TestEvaluateThresholds_DockerStorageWarn(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	a := EvaluateThresholds(50, 50, 85, 1, cfg) // 85 >= 80 but < 90
	if len(a) != 1 || a[0].Level != AlertWarn || a[0].Label != "Docker storage" {
		t.Errorf("expected Docker storage Warn alert, got %+v", a)
	}
}

func TestEvaluateThresholds_BuildCacheWarn(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	a := EvaluateThresholds(50, 50, 50, 3*1024*1024*1024, cfg)
	if len(a) != 1 || a[0].Level != AlertWarn || a[0].Label != "Build cache" {
		t.Errorf("expected Build cache Warn alert, got %+v", a)
	}
}

func TestEvaluateThresholds_BuildCacheDisabled(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  0, // Disabled
	}
	a := EvaluateThresholds(50, 50, 50, 10*1024*1024*1024, cfg)
	if len(a) != 0 {
		t.Errorf("expected no alerts when BuildCacheBytes=0, got %+v", a)
	}
}

func TestEvaluateThresholds_ExactThreshold(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	// Exactly at threshold should trigger Warn
	a := EvaluateThresholds(80, 85, 80, 2*1024*1024*1024, cfg)
	if len(a) != 4 {
		t.Errorf("expected 4 alerts at exact thresholds, got %d (%+v)", len(a), a)
	}
	for _, alert := range a {
		if alert.Level != AlertWarn {
			t.Errorf("expected Warn at exact threshold, got %+v", alert)
		}
	}
}

func TestEvaluateThresholds_NegativeValues(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}
	a := EvaluateThresholds(-10, -10, -10, -1, cfg)
	if len(a) != 0 {
		t.Errorf("expected no alerts for negative values, got %+v", a)
	}
}

func TestAlertLevelString(t *testing.T) {
	tests := []struct {
		level    AlertLevel
		expected string
	}{
		{AlertInfo, "INFO"},
		{AlertWarn, "WARN"},
		{AlertCritical, "CRIT"},
		{AlertLevel(99), "?"},
	}
	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if got := tt.level.String(); got != tt.expected {
				t.Errorf("AlertLevel.String() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestHumanBytes(t *testing.T) {
	tests := []struct {
		input    int64
		expected string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1024 * 1024, "1.0 MB"},
		{1024 * 1024 * 1024, "1.0 GB"},
		{1024 * 1024 * 1024 * 1024, "1.0 TB"},
		{1024 * 1024 * 1024 * 1024 * 1024, "1.0 PB"},
		{1024 * 1024 * 1024 * 1024 * 1024 * 1024, "1.0 EB"},
	}
	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if got := humanBytes(tt.input); got != tt.expected {
				t.Errorf("humanBytes(%d) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestResourceAlert_String(t *testing.T) {
	alert := ResourceAlert{
		Level:   AlertWarn,
		Label:   "Disk",
		Message: "Host disk usage 90.0% (threshold 80.0%)",
	}
	if alert.Level != AlertWarn || alert.Label != "Disk" || alert.Message == "" {
		t.Errorf("ResourceAlert struct not working correctly")
	}
}

func TestAlerts_ThresholdCrossing(t *testing.T) {
	cfg := ThresholdsConfig{
		DiskUsagePct:     80,
		MemUsagePct:      85,
		DockerStoragePct: 80,
		BuildCacheBytes:  2 * 1024 * 1024 * 1024,
	}

	a := EvaluateThresholds(79, 50, 50, 1, cfg)
	if len(a) != 0 {
		t.Errorf("79%% disk (below 80%% threshold) should not alert, got %+v", a)
	}

	a = EvaluateThresholds(80, 50, 50, 1, cfg)
	if len(a) != 1 || a[0].Level != AlertWarn {
		t.Errorf("80%% disk (at threshold) should be Warn, got %+v", a)
	}

	a = EvaluateThresholds(89, 50, 50, 1, cfg)
	if len(a) != 1 || a[0].Level != AlertWarn {
		t.Errorf("89%% disk (above threshold, below critical) should be Warn, got %+v", a)
	}

	a = EvaluateThresholds(90, 50, 50, 1, cfg)
	if len(a) != 1 || a[0].Level != AlertCritical {
		t.Errorf("90%% disk (at threshold+10) should be Critical, got %+v", a)
	}

	a = EvaluateThresholds(91, 50, 50, 1, cfg)
	if len(a) != 1 || a[0].Level != AlertCritical {
		t.Errorf("91%% disk (above critical) should be Critical, got %+v", a)
	}

	a = EvaluateThresholds(90, 95, 90, 3*1024*1024*1024, cfg)
	if len(a) != 4 {
		t.Errorf("expected 4 alerts at critical levels, got %d: %+v", len(a), a)
	}
	criticalCount := 0
	for _, alert := range a {
		if alert.Label != "Build cache" && alert.Level != AlertCritical {
			t.Errorf("non-build-cache alerts should be Critical at high values, got %+v", alert)
		}
		if alert.Level == AlertCritical {
			criticalCount++
		}
	}
	if criticalCount < 3 {
		t.Errorf("expected at least 3 Critical alerts, got %d", criticalCount)
	}

	a = EvaluateThresholds(90, 50, 50, 1, cfg)
	if len(a) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(a))
	}
	diskAlert := a[0]

	a = EvaluateThresholds(95, 50, 50, 1, cfg)
	if len(a) != 1 || a[0].Level != diskAlert.Level {
		t.Errorf("disk alert level should not change when already critical, got %+v", a)
	}
}
