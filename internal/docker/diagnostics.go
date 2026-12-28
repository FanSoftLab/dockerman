package docker

import "dockerman/internal/domain"

import (
	"context"
	"fmt"
	"github.com/docker/docker/api/types"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/volume"
)

// ContainerDetailMsg carries the enriched container detail.
type ContainerDetailMsg struct {
	Detail domain.ContainerDetail
	Err    error
}

// DiagnosticReportMsg carries the generated diagnostic report.
type DiagnosticReportMsg struct {
	Report domain.DiagnosticReport
	Err    error
}

// ContainerDetailCmd returns an enriched container detail view: health, restart
// bookkeeping, security posture, resource limits, published ports and (best
// effort) the sockets the container is listening on.
func (d *DockerService) ContainerDetailCmd(id string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainerDetailMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		insp, err := d.api().ContainerInspect(ctx, id)
		if err != nil {
			return ContainerDetailMsg{Err: fmt.Errorf("failed to inspect container %s: %w", id, err)}
		}

		detail := domain.ContainerDetail{
			ID:           id,
			Name:         strings.TrimPrefix(insp.Name, "/"),
			RestartCount: insp.RestartCount,
		}
		if insp.State != nil {
			detail.State = insp.State.Status
			detail.Status = insp.State.Status
			detail.ExitCode = insp.State.ExitCode
			detail.OOMKilled = insp.State.OOMKilled
		}
		if insp.Config != nil {
			detail.Image = insp.Config.Image
		}
		if insp.HostConfig != nil {
			detail.RestartPolicy = string(insp.HostConfig.RestartPolicy.Name)
			if insp.HostConfig.RestartPolicy.MaximumRetryCount > 0 {
				detail.RestartPolicy += fmt.Sprintf(" (max %d)", insp.HostConfig.RestartPolicy.MaximumRetryCount)
			}
			detail.ReadOnly = insp.HostConfig.ReadonlyRootfs
			detail.Privileged = insp.HostConfig.Privileged
			detail.Runtime = insp.HostConfig.Runtime
			detail.SecurityOpt = insp.HostConfig.SecurityOpt
			if insp.HostConfig.Resources.PidsLimit != nil {
				detail.PIDsLimit = *insp.HostConfig.Resources.PidsLimit
			}
			switch {
			case insp.HostConfig.Resources.NanoCPUs > 0:
				detail.CPULimit = fmt.Sprintf("%.2f cores", float64(insp.HostConfig.Resources.NanoCPUs)/1e9)
			case insp.HostConfig.Resources.CPUQuota > 0 && insp.HostConfig.Resources.CPUPeriod > 0:
				detail.CPULimit = fmt.Sprintf("%.2f cores", float64(insp.HostConfig.Resources.CPUQuota)/float64(insp.HostConfig.Resources.CPUPeriod))
			}
			if insp.HostConfig.Resources.Memory > 0 {
				detail.MemLimit = formatBytes(insp.HostConfig.Resources.Memory)
			}
			for _, c := range insp.HostConfig.CapAdd {
				detail.Capabilities = append(detail.Capabilities, "+"+c)
			}
			for _, c := range insp.HostConfig.CapDrop {
				detail.Capabilities = append(detail.Capabilities, "-"+c)
			}
		}
		switch {
		case insp.State != nil && insp.State.Health != nil:
			detail.Healthcheck = insp.State.Health.Status
		case insp.Config != nil && insp.Config.Healthcheck != nil && len(insp.Config.Healthcheck.Test) > 0:
			detail.Healthcheck = "defined"
		default:
			detail.Healthcheck = "none"
		}

		if insp.NetworkSettings != nil {
			for p, bindings := range insp.NetworkSettings.Ports {
				cp := domain.ContainerPort{Type: p.Proto(), PrivatePort: p.Int()}
				if len(bindings) > 0 {
					if hp, e := strconv.Atoi(bindings[0].HostPort); e == nil {
						cp.PublicPort = hp
					}
					cp.IP = bindings[0].HostIP
				}
				detail.OpenPorts = append(detail.OpenPorts, cp)
			}
		}

		for _, mnt := range insp.Mounts {
			src := mnt.Source
			if src == "" {
				src = mnt.Name
			}
			mode := "rw"
			if !mnt.RW {
				mode = "ro"
			}
			detail.Mounts = append(detail.Mounts,
				fmt.Sprintf("%s -> %s (%s, %s)", src, mnt.Destination, mnt.Type, mode))
		}

		// Sockets are only observable from inside the container, and only while
		// it is running.
		if detail.State == "running" {
			detail.Connections, detail.ConnectionsNote = containerNetConns(id)
		} else {
			detail.ConnectionsNote = "Container is not running - sockets are only visible while it runs."
		}

		return ContainerDetailMsg{Detail: detail}
	}
}

// containerNetConns reads the container's TCP socket tables from
// /proc/net/tcp{,6} and decodes them into human-readable rows. /proc is present
// in every Linux container, so this needs neither `ss` nor `netstat`; the raw
// little-endian hex is never surfaced to the user. The second return value is a
// plain-language note explaining an empty result.
func containerNetConns(id string) ([]domain.NetConn, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	read := func(args ...string) string {
		full := append([]string{"exec", id}, args...)
		out, err := CommandContext(ctx, full...).Output()
		if err != nil {
			return ""
		}
		return string(out)
	}

	// One shell round-trip covers IPv4 + IPv6; containers without a shell fall
	// back to a direct `cat` of the IPv4 table.
	raw := read("sh", "-c", "cat /proc/net/tcp 2>/dev/null; cat /proc/net/tcp6 2>/dev/null")
	if strings.TrimSpace(raw) == "" {
		raw = read("cat", "/proc/net/tcp")
	}
	if strings.TrimSpace(raw) == "" {
		return nil, "Could not read the socket table (/proc/net/tcp) inside this container."
	}

	conns := domain.ParseProcNetTCP(raw, "")
	if len(conns) == 0 {
		return nil, "No active TCP sockets."
	}
	domain.SortNetConns(conns)
	return conns, ""
}

// diagnosticReportEventCount caps how many recent events are embedded in the
// report so a busy daemon cannot produce a multi-megabyte text blob.
const diagnosticReportEventCount = 50

// dockerVersionText returns the `docker version` client/server summary. It
// degrades to an empty string when the CLI is unavailable (the SDK-derived
// daemon block still carries the server version).
func dockerVersionText() string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := CommandContext(ctx, "version", "--format",
		"Client {{.Client.Version}} (API {{.Client.APIVersion}}) | Server {{.Server.Version}} (API {{.Server.APIVersion}}, {{.Server.Os}}/{{.Server.Arch}})").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// GenerateDiagnosticReportCmd collects a snapshot of the Docker environment
// into a single saveable text blob: docker version, daemon info, every
// container/image/network/volume, the most recent events, the current resource
// usage and the disk-usage breakdown.
//
// recentEvents and usage come from the model (the event buffer and the resource
// history ring) because the daemon cannot replay them.
func (d *DockerService) GenerateDiagnosticReportCmd(recentEvents []domain.DockerEvent, usage domain.ResourceSample) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return DiagnosticReportMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		report := domain.DiagnosticReport{GeneratedAt: time.Now()}

		if info, err := d.api().Info(ctx); err == nil {
			report.Version = info.ServerVersion
			report.Daemon = domain.SystemStats{
				HostName:      info.Name,
				EngineVer:     info.ServerVersion,
				StorageDriver: info.Driver,
				DockerRootDir: info.DockerRootDir,
				CgroupVersion: info.CgroupVersion,
				Architecture:  info.Architecture,
				TotalMemory:   uint64(info.MemTotal),
				Connected:     true,
			}
		}
		report.Daemon.CPUUsagePct = usage.CPU
		report.Daemon.RAMUsagePct = usage.Mem

		if du, err := d.api().DiskUsage(ctx, types.DiskUsageOptions{}); err == nil {
			var imgSize, contSize, volSize int64
			for _, img := range du.Images {
				imgSize += img.Size
			}
			for _, c := range du.Containers {
				contSize += c.SizeRw
			}
			for _, v := range du.Volumes {
				if v.UsageData != nil {
					volSize += v.UsageData.Size
				}
			}
			report.Disk = domain.DiskUsageInfo{
				LayersSize:       du.LayersSize,
				ImagesSize:       imgSize,
				ContainersSize:   contSize,
				VolumesSize:      volSize,
				ReclaimableSpace: imgSize + contSize + volSize,
			}
			df := d.cachedSystemDF()
			report.Disk.ImagesReclaimable = df["Images"].Reclaimable
			report.Disk.ContainersReclaimable = df["Containers"].Reclaimable
			report.Disk.VolumesReclaimable = df["Local Volumes"].Reclaimable
			report.Disk.BuildCacheSize = df["Build Cache"].Size
			report.Disk.BuildCacheReclaimable = df["Build Cache"].Reclaimable
		}

		containers, _ := d.api().ContainerList(ctx, container.ListOptions{All: true})
		report.Counts.Containers = len(containers)
		running := 0
		for _, c := range containers {
			if c.State == "running" {
				running++
			}
		}
		images, _ := d.api().ImageList(ctx, ImageListOptions{All: true})
		report.Counts.Images = len(images)
		nets, _ := d.api().NetworkList(ctx, NetworkListOptions{})
		report.Counts.Networks = len(nets)

		var volItems []domain.VolumeItem
		orphanVols := 0
		if vols, err := d.api().VolumeList(ctx, volume.ListOptions{}); err == nil {
			report.Counts.Volumes = len(vols.Volumes)
			volItems = BuildVolumeItems(vols.Volumes, containers)
			for _, v := range volItems {
				if v.IsOrphan {
					orphanVols++
				}
			}
		}

		// Keep only the newest events, oldest first, so the report reads like a
		// timeline.
		if len(recentEvents) > diagnosticReportEventCount {
			recentEvents = recentEvents[len(recentEvents)-diagnosticReportEventCount:]
		}
		report.Events = recentEvents

		th := domain.DefaultThresholds()
		if report.Disk.BuildCacheSize > th.BuildCacheBytes {
			report.Alerts = append(report.Alerts, "build cache above threshold: "+formatBytes(report.Disk.BuildCacheSize))
		}
		if orphanVols > 0 {
			report.Alerts = append(report.Alerts, fmt.Sprintf("%d orphan volume(s)", orphanVols))
		}
		if usage.Mem > th.MemUsagePct {
			report.Alerts = append(report.Alerts, fmt.Sprintf("host memory at %.0f%% (threshold %.0f%%)", usage.Mem, th.MemUsagePct))
		}

		var b strings.Builder
		fmt.Fprintf(&b, "Dockerman Diagnostic Report\nGenerated: %s\n\n", report.GeneratedAt.Format(time.RFC3339))
		if v := dockerVersionText(); v != "" {
			fmt.Fprintf(&b, "VERSION\n  %s\n\n", v)
		} else {
			fmt.Fprintf(&b, "VERSION\n  Server %s (docker CLI unavailable)\n\n", orNone(report.Version))
		}
		fmt.Fprintf(&b, "DAEMON\n  Engine:         %s\n  Host:           %s\n", report.Daemon.EngineVer, report.Daemon.HostName)
		fmt.Fprintf(&b, "  Storage driver: %s\n  Root dir:       %s\n  Cgroup version: %s\n  Architecture:   %s\n  Total memory:   %s\n\n",
			report.Daemon.StorageDriver, report.Daemon.DockerRootDir, report.Daemon.CgroupVersion,
			report.Daemon.Architecture, formatBytes(int64(report.Daemon.TotalMemory)))
		fmt.Fprintf(&b, "RESOURCE USAGE\n  Host CPU:            %.1f%%\n  Host memory:         %.1f%%\n  Container CPU (sum): %.1f%%\n  Container mem (sum): %.1f%%\n\n",
			usage.CPU, usage.Mem, usage.DockerCPU, usage.DockerMem)
		fmt.Fprintf(&b, "INVENTORY\n  Containers: %d (%d running)\n  Images:     %d\n  Networks:   %d\n  Volumes:    %d (%d orphan)\n\n",
			report.Counts.Containers, running, report.Counts.Images, report.Counts.Networks, report.Counts.Volumes, orphanVols)
		fmt.Fprintf(&b, "DISK\n  Layers:       %s\n  Images:       %s (reclaimable %s)\n  Containers:   %s (reclaimable %s)\n  Volumes:      %s (reclaimable %s)\n  Build cache:  %s (reclaimable %s)\n\n",
			formatBytes(report.Disk.LayersSize),
			formatBytes(report.Disk.ImagesSize), formatBytes(report.Disk.ImagesReclaimable),
			formatBytes(report.Disk.ContainersSize), formatBytes(report.Disk.ContainersReclaimable),
			formatBytes(report.Disk.VolumesSize), formatBytes(report.Disk.VolumesReclaimable),
			formatBytes(report.Disk.BuildCacheSize), formatBytes(report.Disk.BuildCacheReclaimable))
		if len(report.Alerts) > 0 {
			b.WriteString("ALERTS\n")
			for _, a := range report.Alerts {
				fmt.Fprintf(&b, "  - %s\n", a)
			}
			b.WriteString("\n")
		}

		b.WriteString("CONTAINERS\n")
		for _, c := range containers {
			name := "unnamed"
			if len(c.Names) > 0 {
				name = strings.TrimPrefix(c.Names[0], "/")
			}
			fmt.Fprintf(&b, "  %-28s %-12s %-28s %s\n", truncateString(name, 27), c.State, truncateString(c.Image, 27), c.Status)
		}

		b.WriteString("\nIMAGES\n")
		for _, img := range images {
			tag := "<none>"
			if len(img.RepoTags) > 0 {
				tag = img.RepoTags[0]
			}
			id := strings.TrimPrefix(img.ID, "sha256:")
			if len(id) > 12 {
				id = id[:12]
			}
			fmt.Fprintf(&b, "  %-14s %-46s %10s\n", id, truncateString(tag, 45), formatBytes(img.Size))
		}

		b.WriteString("\nNETWORKS\n")
		for _, n := range nets {
			id := n.ID
			if len(id) > 12 {
				id = id[:12]
			}
			fmt.Fprintf(&b, "  %-14s %-32s %-10s %s\n", id, truncateString(n.Name, 31), n.Driver, n.Scope)
		}

		b.WriteString("\nVOLUMES\n")
		for _, v := range volItems {
			usedBy := "orphan"
			if len(v.UsedByContainers) > 0 {
				usedBy = strings.Join(v.UsedByContainers, ",")
			}
			fmt.Fprintf(&b, "  %-36s %-8s %10s  used by: %s\n",
				truncateString(v.Name, 35), v.Driver, formatVolumeSize(v.UsageBytes), truncateString(usedBy, 40))
		}

		fmt.Fprintf(&b, "\nRECENT EVENTS (%d)\n", len(report.Events))
		if len(report.Events) == 0 {
			b.WriteString("  (no events captured — open the Events section to start the stream)\n")
		}
		for _, e := range report.Events {
			fmt.Fprintf(&b, "  %s  %-12s %-14s %s\n",
				e.Time.Format("2006-01-02 15:04:05"), e.Type, e.Action, truncateString(e.Actor, 40))
		}

		report.Body = b.String()

		return DiagnosticReportMsg{Report: report}
	}
}

// DFEntry is one row of `docker system df`: total size and how much of it can
// be reclaimed.
type DFEntry struct {
	Size        int64
	Reclaimable int64
}

// parseDockerSystemDF runs `docker system df` and returns the per-category
// breakdown keyed by category ("Images", "Containers", "Local Volumes",
// "Build Cache"). An empty map is returned when the CLI is unavailable — the
// caller then falls back to the SDK aggregates.
func parseDockerSystemDF() map[string]DFEntry {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Explicit --format avoids depending on column alignment, which varies
	// with the human-readable sizes Docker prints.
	out, err := CommandContext(ctx, "system", "df",
		"--format", "{{.Type}}\t{{.Size}}\t{{.Reclaimable}}").Output()
	if err == nil {
		if m := ParseSystemDFOutput(string(out)); len(m) > 0 {
			return m
		}
	}
	// Fallback: plain table output (some engines ignore/alter --format).
	out2, err2 := CommandContext(ctx, "system", "df").Output()
	if err2 != nil {
		return map[string]DFEntry{}
	}
	return parseSystemDFTable(string(out2))
}

// systemDFCacheTTL bounds how long the CLI `system df` breakdown is reused.
// Prune/cleanup flows fetch with force (see FetchDiskUsageCmdForce) so a fresh
// cleanup is never masked by the cache.
const systemDFCacheTTL = 30 * time.Second

// cachedSystemDF returns the `docker system df` breakdown, re-running the CLI
// subprocess at most once per TTL. FetchDiskUsageCmd fires on the 10s list
// tick, after every prune step and from the delayed DiskRefreshTickMsg; the
// double subprocess exec of an uncached run made every one of those tick
// cadences several times heavier than it needed to be.
func (d *DockerService) cachedSystemDF() map[string]DFEntry {
	d.dfMu.Lock()
	defer d.dfMu.Unlock()
	if d.dfCache != nil && time.Since(d.dfCacheT) < systemDFCacheTTL {
		return d.dfCache
	}
	d.dfCache = parseDockerSystemDF()
	d.dfCacheT = time.Now()
	return d.dfCache
}

// InvalidateSystemDFCache drops the memoized `system df` breakdown so the
// next fetch re-measures. Prune/cleanup paths fetch disk with force so freed
// space shows up immediately instead of after the cache TTL.
func (d *DockerService) InvalidateSystemDFCache() {
	d.dfMu.Lock()
	d.dfCache = nil
	d.dfCacheT = time.Time{}
	d.dfMu.Unlock()

	d.duMu.Lock()
	d.duCache = nil
	d.duMu.Unlock()
}

// cachedDiskUsage is cachedSystemDF for the Engine API. The lock is held
// during the request so that overlapping refreshes share one measurement.
func (d *DockerService) cachedDiskUsage(ctx context.Context) (types.DiskUsage, error) {
	d.duMu.Lock()
	defer d.duMu.Unlock()
	if d.duCache != nil && time.Since(d.duCacheT) < systemDFCacheTTL {
		return *d.duCache, nil
	}
	du, err := d.api().DiskUsage(ctx, types.DiskUsageOptions{})
	if err != nil {
		return du, err
	}
	d.duCache, d.duCacheT = &du, time.Now()
	return du, nil
}

// parseSystemDFTable parses the default human-readable `docker system df`
// table: TYPE  TOTAL  ACTIVE  SIZE  RECLAIMABLE
// TYPE may be one or two words ("Images", "Local Volumes", "Build Cache").
// RECLAIMABLE may be "1.23GB" or "1.23GB (45%)".
func parseSystemDFTable(out string) map[string]DFEntry {
	result := map[string]DFEntry{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToUpper(line), "TYPE") {
			continue
		}
		fields := strings.Fields(line)
		n := len(fields)
		if n < 5 {
			continue
		}
		// Strip trailing "(NN%)" if present as its own token.
		reclaimStr := fields[n-1]
		sizeStr := fields[n-2]
		typeEnd := n - 4 // TOTAL ACTIVE SIZE RECLAIMABLE
		if strings.HasPrefix(fields[n-1], "(") {
			reclaimStr = fields[n-2]
			sizeStr = fields[n-3]
			typeEnd = n - 5
		}
		if typeEnd < 1 {
			continue
		}
		category := strings.Join(fields[:typeEnd], " ")
		result[category] = DFEntry{
			Size:        ParseDockerSize(sizeStr),
			Reclaimable: ParseDockerSize(reclaimStr),
		}
	}
	return result
}

// parseSystemDFOutput parses tab-separated "Type\tSize\tReclaimable" rows.
// Reclaimable may carry a trailing percentage, e.g. "9.518GB (65%)".
func ParseSystemDFOutput(out string) map[string]DFEntry {
	result := map[string]DFEntry{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		category := strings.TrimSpace(parts[0])
		if category == "" || strings.EqualFold(category, "TYPE") {
			continue
		}
		result[category] = DFEntry{
			Size:        ParseDockerSize(parts[1]),
			Reclaimable: ParseDockerSize(parts[2]),
		}
	}
	return result
}

// dockerSizeUnits maps Docker's size suffixes to their byte multiplier.
// `docker system df` prints decimal units (kB/MB/GB); binary units are accepted
// too so the parser also handles `docker system df -v` style output.
var dockerSizeUnits = []struct {
	suffix string
	mult   int64
}{
	{"KIB", 1 << 10}, {"MIB", 1 << 20}, {"GIB", 1 << 30}, {"TIB", 1 << 40},
	{"KB", 1000}, {"MB", 1000 * 1000}, {"GB", 1000 * 1000 * 1000}, {"TB", 1000 * 1000 * 1000 * 1000},
	{"B", 1},
}

// parseDockerSize converts a Docker size string ("1.234GB", "0B",
// "9.518GB (65%)", "-") into bytes. Unparsable input yields 0.
func ParseDockerSize(s string) int64 {
	s = strings.TrimSpace(s)
	// Drop any trailing "(65%)" annotation.
	if i := strings.IndexByte(s, '('); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if s == "" || s == "-" || s == "N/A" {
		return 0
	}
	upper := strings.ToUpper(s)
	for _, u := range dockerSizeUnits {
		if !strings.HasSuffix(upper, u.suffix) {
			continue
		}
		num := strings.TrimSpace(s[:len(s)-len(u.suffix)])
		val, err := strconv.ParseFloat(num, 64)
		if err != nil {
			return 0
		}
		return int64(val * float64(u.mult))
	}
	// No recognizable unit: treat it as a raw byte count.
	val, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int64(val)
}
