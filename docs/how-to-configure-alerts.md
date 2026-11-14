# How to Configure Alert Thresholds

## Prerequisites

- dockerman running and connected to Docker daemon
- Access to Diagnostics section (Section 7)

## Procedure

### Via UI (Recommended)

1. Press `7` to open Diagnostics section
2. Open Diagnostics and use `]` / `[` to reach the Alerts tab
3. Navigate to the threshold you want to change:
   - Disk usage % (default 80%)
   - Memory usage % (default 85%)
   - Docker storage % (default 90%)
   - Build cache limit (default 2 GB)
4. Press `Enter` to edit the value
5. Type the new value
6. Press `Enter` to save
7. Changes auto-save to `~/.config/dockerman/prefs.json`

### Via File Editor

1. Open the configuration file:
   ```bash
   $EDITOR ~/.config/dockerman/prefs.json
   ```
2. Modify the `thresholds` section:
   ```json
   "thresholds": {
     "DiskUsagePct": 85,
     "MemUsagePct": 90,
     "DockerStoragePct": 85,
     "BuildCacheBytes": 3221225472
   }
   ```
3. Save the file
4. Restart dockerman or press `Ctrl+R` to refresh

### Via Command Line (jq)

```bash
# Update disk threshold to 85%
jq '.thresholds.DiskUsagePct = 85' ~/.config/dockerman/prefs.json > /tmp/prefs.json && mv /tmp/prefs.json ~/.config/dockerman/prefs.json

# Update memory threshold to 90%
jq '.thresholds.MemUsagePct = 90' ~/.config/dockerman/prefs.json > /tmp/prefs.json && mv /tmp/prefs.json ~/.config/dockerman/prefs.json

# Update build cache limit to 3 GB
jq '.thresholds.BuildCacheBytes = 3221225472' ~/.config/dockerman/prefs.json > /tmp/prefs.json && mv /tmp/prefs.json ~/.config/dockerman/prefs.json
```

## Verification

- Open Diagnostics → Alerts tab — new values should display
- Trigger an alert (e.g., create large container) — alert badge should appear in System and Diagnostics
- Footer should show alert indicator when threshold exceeded

## Related

- [CONFIGURATION.md](../CONFIGURATION.md#thresholds) — Field reference
- [GLOSSARY.md](../GLOSSARY.md#threshold) — Terminology