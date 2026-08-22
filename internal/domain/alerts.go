package domain

import "fmt"

// AlertLevel ranks the severity of a resource alert.
type AlertLevel int

const (
	AlertInfo AlertLevel = iota
	AlertWarn
	AlertCritical
)

func (a AlertLevel) String() string {
	switch a {
	case AlertInfo:
		return "INFO"
	case AlertWarn:
		return "WARN"
	case AlertCritical:
		return "CRIT"
	default:
		return "?"
	}
}

// ResourceAlert is one active resource alert produced by EvaluateThresholds.
type ResourceAlert struct {
	Level   AlertLevel
	Label   string
	Message string
}

// EvaluateThresholds compares the current host/Docker resource measurements
// against the configured thresholds and returns the active alerts (empty when
// everything is within bounds). All inputs are best-effort: callers pass the
// measured percentages/bytes and the function only compares them.
func EvaluateThresholds(hostUsedPct, memPct, dockerStoragePct float64, buildCacheBytes int64, cfg ThresholdsConfig) []ResourceAlert {
	var alerts []ResourceAlert

	if hostUsedPct >= cfg.DiskUsagePct {
		level := AlertWarn
		if hostUsedPct >= cfg.DiskUsagePct+10 {
			level = AlertCritical
		}
		alerts = append(alerts, ResourceAlert{
			Level:   level,
			Label:   "Disk",
			Message: fmt.Sprintf("Host disk usage %.1f%% (threshold %.1f%%)", hostUsedPct, cfg.DiskUsagePct),
		})
	}

	if memPct >= cfg.MemUsagePct {
		level := AlertWarn
		if memPct >= cfg.MemUsagePct+10 {
			level = AlertCritical
		}
		alerts = append(alerts, ResourceAlert{
			Level:   level,
			Label:   "Memory",
			Message: fmt.Sprintf("Memory usage %.1f%% (threshold %.1f%%)", memPct, cfg.MemUsagePct),
		})
	}

	if dockerStoragePct >= cfg.DockerStoragePct {
		level := AlertWarn
		if dockerStoragePct >= cfg.DockerStoragePct+10 {
			level = AlertCritical
		}
		alerts = append(alerts, ResourceAlert{
			Level:   level,
			Label:   "Docker storage",
			Message: fmt.Sprintf("Docker storage usage %.1f%% (threshold %.1f%%)", dockerStoragePct, cfg.DockerStoragePct),
		})
	}

	if cfg.BuildCacheBytes > 0 && buildCacheBytes >= cfg.BuildCacheBytes {
		alerts = append(alerts, ResourceAlert{
			Level:   AlertWarn,
			Label:   "Build cache",
			Message: fmt.Sprintf("Build cache %s (threshold %s)", humanBytes(buildCacheBytes), humanBytes(cfg.BuildCacheBytes)),
		})
	}

	return alerts
}

// humanBytes formats a byte count with binary units (mirrors docker/go-units
// style output without importing it here).
func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
