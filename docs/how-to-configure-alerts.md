# How to Configure Alert Thresholds

## In Dockerman

1. Press `7` to open System.
2. Press `A` to open the alert thresholds form.
3. Press `Tab` to go to the field that you want to change.
4. Type the new value.
5. Press `Enter` to save.

| Field | Default |
|-------|---------|
| Disk usage % | 80 |
| Memory usage % | 85 |
| Docker storage % | 80 |
| Build cache limit (GB) | 2 |

Dockerman saves the values to `prefs.json` immediately.

## In the Configuration File

Dockerman writes `prefs.json` when it quits, so it replaces changes that you make while it runs.

1. Quit Dockerman.
2. Open `~/.config/dockerman/prefs.json`. For other systems, see [File Location](../CONFIGURATION.md#file-location).
3. Change the `thresholds` object. Keep all four fields, because a missing field becomes 0:

   ```json
   "thresholds": {
     "DiskUsagePct": 85,
     "MemUsagePct": 90,
     "DockerStoragePct": 85,
     "BuildCacheBytes": 3221225472
   }
   ```

4. Save the file and start Dockerman.

`BuildCacheBytes` is in bytes. The example value is 3 GiB.

## Check the Result

1. Press `7`, then `A`. The form shows the new values.
2. Press `Esc` to close the form.

## Related

- [Thresholds field reference](../CONFIGURATION.md#thresholds)
- [Glossary](../GLOSSARY.md#configuration)
