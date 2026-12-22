// docker.go

package docker

import "dockerman/internal/domain"

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/docker/docker/api/types"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
	"github.com/docker/go-connections/nat"
	"github.com/docker/go-units"
)

type SystemStatsMsg struct {
	Stats  domain.SystemStats
	Counts domain.SidebarCounts
	Err    error
}

type DiskUsageMsg struct {
	DiskUsage domain.DiskUsageInfo
	Err       error
}

type ContainersLoadedMsg struct {
	Containers []domain.ContainerItem
	Err        error
}

type ImagesLoadedMsg struct {
	Images []domain.ImageItem
	Err    error
}

type NetworksLoadedMsg struct {
	Networks []domain.NetworkItem
	Err      error
}

type VolumesLoadedMsg struct {
	Volumes []domain.VolumeItem
	Err     error
}

type ComposeStacksLoadedMsg struct {
	Stacks []domain.ComposeStackItem
	Err    error
}

type ContainerLogsLoadedMsg struct {
	ContainerID   string
	ContainerName string
	Logs          string
	Err           error
}

type ContainerTopLoadedMsg struct {
	Processes []domain.ProcessItem
	Err       error
}

type ContainerStatsLoadedMsg struct {
	ContainerID string
	Stats       domain.ContainerRealtimeStats
	Err         error
}

type ContainerEnvLoadedMsg struct {
	ContainerID string
	Env         []string
	Err         error
}

// LogChunkMsg carries one batch of decoded log lines streamed from a container.
type LogChunkMsg struct {
	ContainerID string
	Lines       []string
	Gen         int
	Err         error
}

// LogStreamStartedMsg is emitted when a log stream begins; it hands the model
// the channel to keep reading from.
type LogStreamStartedMsg struct {
	ContainerID string
	Name        string
	Ch          <-chan LogChunkMsg
	Gen         int
}

// LogStreamEndedMsg is emitted when the underlying channel closes.
type LogStreamEndedMsg struct {
	Gen int
}

type LocalFilesLoadedMsg struct {
	Path  string
	Files []domain.FileItem
	Err   error
}

type ContainerFilesLoadedMsg struct {
	ContainerID string
	Path        string
	Files       []domain.FileItem
	Err         error
}

type FileContentLoadedMsg struct {
	FilePath    string
	Content     string
	IsContainer bool
	Err         error
}

type InspectLoadedMsg struct {
	Title   string
	Content string
	// Kind routes payloads that belong in a workspace tab instead of the
	// generic inspect modal ("compose-config", "compose-logs").
	Kind string
	Err  error
}

type ActionResultMsg struct {
	Message string
	Err     error
}

// closeWithLog closes an io.Closer and logs any error to stderr.
// This prevents silent resource leaks from ignored close errors.
func closeWithLog(c io.Closer) {
	if err := c.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "close error: %v\n", err)
	}
}

// closeWithLogNoErr closes a closer that doesn't return an error (e.g., types.HijackedResponse).
func closeWithLogNoErr(c interface{ Close() }) {
	c.Close()
}

type DockerService struct {
	cli DockerClient

	// dfMu/dfCache memoize the CLI `docker system df` breakdown (see
	// cachedSystemDF). The command sizes every image/volume/container and is
	// one of the heaviest daemon operations, so repeated subprocess runs on
	// every refresh tick multiplied daemon load for a value that moves slowly.
	dfMu     sync.RWMutex
	dfCache  map[string]DFEntry
	dfCacheT time.Time

	// volSizeMu/volSizeCache memoize host `du` measurements per volume (see
	// volumes_ext.go) so the 10s Volumes tick stops re-walking volume trees.
	volSizeMu    sync.RWMutex
	volSizeCache map[string]volumeSizeEntry

	// composeFileCache memoizes the result of scanning the filesystem for
	// compose files and parsing their service blocks. Parsing YAML is CPU-heavy
	// and the result changes only when a compose file is saved, so we cache by
	// file path + mtime and reuse for composeFileCacheTTL.
	composeMu    sync.RWMutex
	composeCache map[string]composeCacheEntry
}

func (d *DockerService) ensureClient() error {
	if d.cli == nil {
		return errors.New("DockerService not initialized: call NewDockerService or DefaultDockerService")
	}
	return nil
}

// security: govulncheck reports GO-2026-4887 / GO-2026-4883 (Moby AuthZ
// plugin bypass) against github.com/docker/docker with no fixed release
// upstream. Both are daemon-side middleware flaws; dockerman is a pure API
// client talking to the local unix socket without authz plugins, so those
// paths never execute here. Re-evaluate if this binary embeds a daemon.
func NewDockerService(newClient DockerClient) (*DockerService, error) {
	if newClient == nil {
		DetectRuntime()
		opts := []client.Opt{client.WithAPIVersionNegotiation()}
		if host := RuntimeHost(); host != "" {
			opts = append(opts, client.WithHost(host))
		} else {
			opts = append(opts, client.FromEnv)
		}
		cli, err := client.NewClientWithOpts(opts...)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to %s: %w (set DOCKER_HOST or DOCKERMAN_ENGINE=podman|docker)", DetectRuntime(), err)
		}
		return &DockerService{cli: cli}, nil
	}
	// Check for typed nil interface (nil pointer with non-nil type descriptor)
	if reflect.ValueOf(newClient).IsNil() {
		return nil, errors.New("docker client is nil")
	}
	return &DockerService{cli: newClient}, nil
}

// DefaultDockerService creates a DockerService with a real Docker client
func DefaultDockerService() (*DockerService, error) {
	return NewDockerService(nil)
}

func (d *DockerService) FetchSystemStatsCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return SystemStatsMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		info, err := d.cli.Info(ctx)
		if err != nil {
			return SystemStatsMsg{Err: err}
		}

		// Host load/memory are read from /proc on Linux. The previous
		// implementation incorrectly reported the CPU core count as a
		// percentage and the raw byte count as gigabytes. Counts for the
		// sidebar are derived from already-loaded slices in the model, so the
		// four list calls that used to live here are intentionally omitted.
		cpuPct, ramPct := readHostMetrics(info.NCPU)

		engineLabel := DetectRuntime().String()
		ver := info.ServerVersion
		if ver != "" {
			ver = engineLabel + " " + ver
		} else {
			ver = engineLabel
		}
		stats := domain.SystemStats{
			HostName:      info.Name,
			EngineVer:     ver,
			CPUUsagePct:   cpuPct,
			RAMUsagePct:   ramPct,
			TotalMemory:   uint64(info.MemTotal),
			Connected:     true,
			StorageDriver: info.Driver,
			DockerRootDir: info.DockerRootDir,
			CgroupVersion: info.CgroupVersion,
			Architecture:  info.Architecture,
		}

		return SystemStatsMsg{Stats: stats}
	}
}

// readHostMetrics returns the host CPU load and RAM usage as percentages.
// It reads /proc on Linux; on any other platform it returns 0 so the UI can
// show "n/a" gracefully.
func readHostMetrics(ncpu int) (cpuPct, ramPct float64) {
	load1, lerr := readProcLoadAvg()
	totalKB, availKB, merr := readProcMemInfo()
	if lerr == nil && ncpu > 0 {
		cpuPct = (load1 / float64(ncpu)) * 100.0
	}
	if merr == nil && totalKB > 0 && availKB <= totalKB {
		ramPct = (float64(totalKB-availKB) / float64(totalKB)) * 100.0
	}
	return cpuPct, ramPct
}

func readProcLoadAvg() (float64, error) {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, fmt.Errorf("unexpected /proc/loadavg content")
	}
	return strconv.ParseFloat(fields[0], 64)
}

func readProcMemInfo() (totalKB, availKB uint64, err error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalKB, _ = strconv.ParseUint(fields[1], 10, 64)
		case "MemAvailable:":
			availKB, _ = strconv.ParseUint(fields[1], 10, 64)
		}
	}
	if totalKB == 0 {
		return 0, 0, fmt.Errorf("MemTotal not found")
	}
	return totalKB, availKB, nil
}

func countComposeStacks(containers []container.Summary) int {
	projects := make(map[string]bool)
	for _, c := range containers {
		if p, ok := c.Labels["com.docker.compose.project"]; ok && p != "" {
			projects[p] = true
		}
	}
	return len(projects)
}

func (d *DockerService) FetchContainersCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainersLoadedMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ContainersLoadedMsg{Err: fmt.Errorf("failed to list containers: %w. Is Docker daemon running and accessible?", err)}
		}

		items := make([]domain.ContainerItem, 0, len(containers))
		for _, c := range containers {
			name := "unnamed"
			if len(c.Names) > 0 {
				name = strings.TrimPrefix(c.Names[0], "/")
			}

			var ports []string
			for _, p := range c.Ports {
				if p.PublicPort != 0 {
					ports = append(ports, fmt.Sprintf("%d:%d", p.PublicPort, p.PrivatePort))
				} else {
					ports = append(ports, fmt.Sprintf("%d", p.PrivatePort))
				}
			}

			ipAddr := ""
			if c.NetworkSettings != nil {
				for _, net := range c.NetworkSettings.Networks {
					if net.IPAddress != "" {
						ipAddr = net.IPAddress
						break
					}
				}
			}

			id := c.ID
			if len(id) > 12 {
				id = id[:12]
			}

			items = append(items, domain.ContainerItem{
				ID:        id,
				Name:      name,
				Image:     c.Image,
				Status:    c.Status,
				State:     c.State,
				Ports:     strings.Join(ports, ", "),
				IPAddress: ipAddr,
				CreatedAt: time.Unix(c.Created, 0).Format("2006-01-02 15:04"),
				Labels:    c.Labels,
			})
		}

		return ContainersLoadedMsg{Containers: items}
	}
}

func (d *DockerService) FetchImagesCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ImagesLoadedMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		imagesList, err := d.cli.ImageList(ctx, ImageListOptions{All: true})
		if err != nil {
			return ImagesLoadedMsg{Err: fmt.Errorf("failed to list images: %w. Is Docker daemon running and accessible?", err)}
		}

		items := make([]domain.ImageItem, 0, len(imagesList))
		for _, img := range imagesList {
			tag := "<none>:<none>"
			if len(img.RepoTags) > 0 {
				tag = img.RepoTags[0]
			}

			id := strings.TrimPrefix(img.ID, "sha256:")
			if len(id) > 12 {
				id = id[:12]
			}

			items = append(items, domain.ImageItem{
				ID:        id,
				Tag:       tag,
				Size:      units.HumanSize(float64(img.Size)),
				CreatedAt: time.Unix(img.Created, 0).Format("2006-01-02 15:04"),
			})
		}

		return ImagesLoadedMsg{Images: items}
	}
}

func (d *DockerService) FetchNetworksCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return NetworksLoadedMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		nets, err := d.cli.NetworkList(ctx, NetworkListOptions{})
		if err != nil {
			return NetworksLoadedMsg{Err: fmt.Errorf("failed to list networks: %w. Is Docker daemon running and accessible?", err)}
		}

		var items []domain.NetworkItem
		for _, n := range nets {
			subnet, gateway := "", ""
			if len(n.IPAM.Config) > 0 {
				subnet = n.IPAM.Config[0].Subnet
				gateway = n.IPAM.Config[0].Gateway
			}

			id := n.ID
			if len(id) > 12 {
				id = id[:12]
			}

			items = append(items, domain.NetworkItem{
				ID:        id,
				Name:      n.Name,
				Driver:    n.Driver,
				Scope:     n.Scope,
				Subnet:    subnet,
				Gateway:   gateway,
				CreatedAt: n.Created.Format("2006-01-02 15:04"),
			})
		}

		return NetworksLoadedMsg{Networks: items}
	}
}

func (d *DockerService) FetchVolumesCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return VolumesLoadedMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		vols, err := d.cli.VolumeList(ctx, volume.ListOptions{})
		if err != nil {
			return VolumesLoadedMsg{Err: fmt.Errorf("failed to list volumes: %w. Is Docker daemon running and accessible?", err)}
		}

		// Cross-reference every volume against the containers' Mounts so orphan
		// volumes (used by nobody) can be surfaced. A container-list failure is
		// not fatal: the volumes are still listed, just without usage data.
		containers, cerr := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		if cerr != nil {
			containers = nil
		}

		items := BuildVolumeItems(vols.Volumes, containers)
		d.measureVolumeSizes(items)
		return VolumesLoadedMsg{Volumes: items}
	}
}

func (d *DockerService) FetchComposeStacksCmd() tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ComposeStacksLoadedMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ComposeStacksLoadedMsg{Err: fmt.Errorf("failed to list containers for compose: %w. Is Docker daemon running and accessible?", err)}
		}

		// Label-based grouping plus filesystem detection, so stopped stacks and
		// their services are listed too.
		return ComposeStacksLoadedMsg{Stacks: d.buildComposeStacks(containers)}
	}
}

func (d *DockerService) FetchContainerLogsCmd(id, name string, f domain.LogFilterState) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		options := LogsOptionsFor(f, false)

		reader, err := d.cli.ContainerLogs(ctx, id, options)
		if err != nil {
			return ContainerLogsLoadedMsg{ContainerID: id, ContainerName: name, Err: err}
		}
		defer closeWithLog(reader)

		buf := new(bytes.Buffer)
		_, _ = io.Copy(buf, io.LimitReader(reader, maxLogRead))

		var rawLogs string
		if d.containerIsTTY(ctx, id) {
			// TTY containers stream raw bytes without the 8-byte multiplexing
			// headers; frame-stripping them would swallow every line.
			rawLogs = normalizeLogNewlines(buf.String())
		} else {
			rawLogs = sanitizeDockerLogs(buf.Bytes())
		}

		return ContainerLogsLoadedMsg{
			ContainerID:   id,
			ContainerName: name,
			Logs:          rawLogs,
		}
	}
}

// containerIsTTY reports whether the container allocates a TTY. TTY containers
// emit a raw byte stream with no 8-byte multiplexing headers, so the frame
// demuxers must be bypassed — otherwise every line is silently swallowed and
// the log view stays empty. On inspect failure the multiplexed layout is
// assumed (the common non-TTY case).
func (d *DockerService) containerIsTTY(ctx context.Context, id string) bool {
	insp, err := d.cli.ContainerInspect(ctx, id)
	if err != nil || insp.Config == nil {
		return false
	}
	return insp.Config.Tty
}

// StreamContainerLogsCmd opens a follow-mode log stream for the container and
// pushes decoded batches over a channel. It returns immediately with a
// LogStreamStartedMsg carrying the channel; a separate listener command reads
// from it. The stream is cancelled by closing stopCh, which also cancels the
// Docker request so the blocking read unwinds (no leaked goroutines).
func (d *DockerService) StreamContainerLogsCmd(id, name string, stopCh <-chan struct{}, gen int, f domain.LogFilterState) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan LogChunkMsg, 16)

		tty := d.containerIsTTY(ctx, id)

		go func() {
			defer close(ch)
			defer cancel()

			reader, err := d.cli.ContainerLogs(ctx, id, LogsOptionsFor(f, true))
			if err != nil {
				ch <- LogChunkMsg{ContainerID: id, Gen: gen, Err: err}
				return
			}
			defer closeWithLog(reader)

			go func() {
				// Closing the reader unblocks a pending Read when the
				// stream is stopped.
				select {
				case <-stopCh:
				case <-ctx.Done():
				}
				cancel()
			}()
			pumpLogStream(ctx, reader, tty, func(lines []string) bool {
				select {
				case ch <- LogChunkMsg{ContainerID: id, Gen: gen, Lines: lines}:
					return true
				case <-ctx.Done():
					return false
				}
			})
		}()

		return LogStreamStartedMsg{ContainerID: id, Name: name, Ch: ch, Gen: gen}
	}
}

// logBatchInterval is how often a log stream hands collected lines to the
// UI. One message per read made the UI re-render for every 8 KB of output;
// batching keeps a busy container from flooding the event loop.
const logBatchInterval = 50 * time.Millisecond

// logBatchMax caps the lines held between two batches. Older lines past it
// are dropped: the UI keeps only the last few thousand lines anyway.
const logBatchMax = 10000

// pumpLogStream reads a container log stream, decodes the multiplexed frames
// (unless tty), splits the text into lines and calls send with batches of
// complete lines at most every logBatchInterval. A line split across two
// reads is joined before it is sent. send returns false to stop.
func pumpLogStream(ctx context.Context, reader io.Reader, tty bool, send func([]string) bool) {
	type chunk struct {
		data []byte
		err  error
	}
	reads := make(chan chunk, 8)
	go func() {
		defer close(reads)
		for {
			buf := make([]byte, 32*1024)
			n, err := reader.Read(buf)
			select {
			case reads <- chunk{buf[:n], err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var frames bytes.Buffer
	var partial string
	var pending []string
	idle, skipLF := false, false
	ticker := time.NewTicker(logBatchInterval)
	defer ticker.Stop()

	flush := func(withPartial bool) bool {
		if withPartial && partial != "" {
			pending = append(pending, partial)
			partial = ""
		}
		if len(pending) == 0 {
			return true
		}
		out := pending
		pending = nil
		return send(out)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case c, ok := <-reads:
			if !ok {
				flush(true)
				return
			}
			idle = false
			if len(c.data) > 0 {
				var text string
				if tty {
					text = string(c.data)
				} else {
					frames.Write(c.data)
					text = extractDockerFrames(&frames)
				}
				// A "\r\n" split between two reads must stay one line break.
				if skipLF && strings.HasPrefix(text, "\n") {
					text = text[1:]
				}
				skipLF = strings.HasSuffix(text, "\r")
				text = partial + normalizeLogNewlines(text)
				partial = ""
				if i := strings.LastIndexByte(text, '\n'); i < len(text)-1 {
					partial = text[i+1:]
					text = text[:i+1]
				}
				if text != "" {
					pending = append(pending, splitLogLines(text)...)
				}
				if over := len(pending) - logBatchMax; over > 0 {
					pending = pending[over:]
				}
			}
			if c.err != nil {
				flush(true)
				return
			}
		case <-ticker.C:
			// A line without its newline is sent once the stream has been
			// quiet for a whole interval (prompts, progress output).
			if !flush(idle) {
				return
			}
			idle = true
		}
	}
}

// stringBuilderPool recycles strings.Builder instances to reduce GC pressure
// in the hot log-demux loop.
var stringBuilderPool = sync.Pool{
	New: func() interface{} { return new(strings.Builder) },
}

// extractDockerFrames decodes as many complete multiplexed frames from buf as
// possible and returns the concatenated payload. Consumed bytes are dropped
// from buf so partial frames remain buffered.
func extractDockerFrames(buf *bytes.Buffer) string {
	data := buf.Bytes()
	out := stringBuilderPool.Get().(*strings.Builder)
	out.Reset()
	defer stringBuilderPool.Put(out)
	consumed := 0
	i := 0
	for i+8 <= len(data) {
		size := int(data[i+4])<<24 | int(data[i+5])<<16 | int(data[i+6])<<8 | int(data[i+7])
		if i+8+size > len(data) {
			break
		}
		out.Write(data[i+8 : i+8+size])
		i += 8 + size
		consumed = i
	}
	if consumed > 0 {
		buf.Next(consumed)
	}
	return normalizeLogNewlines(out.String())
}

// splitLogLines splits text into lines, keeping empty lines so numbering and
// visual rhythm are preserved.
func splitLogLines(text string) []string {
	raw := strings.Split(text, "\n")
	if len(raw) > 0 && raw[len(raw)-1] == "" {
		raw = raw[:len(raw)-1]
	}
	return raw
}

func (d *DockerService) FetchContainerEnvCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// Lazily loaded on demand (Env tab / inspect) instead of once per tick,
		// which previously issued an Inspect call for every container each refresh.
		insp, err := d.cli.ContainerInspect(ctx, id)
		if err != nil {
			return ContainerEnvLoadedMsg{ContainerID: id, Err: err}
		}
		if insp.Config == nil {
			return ContainerEnvLoadedMsg{ContainerID: id, Env: []string{}}
		}
		return ContainerEnvLoadedMsg{ContainerID: id, Env: insp.Config.Env}
	}
}

func (d *DockerService) FetchContainerTopCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// Use an explicit ps column layout so the CPU / MEM columns are
		// unambiguous across container runtimes. With `-eo
		// pid,user:12,pcpu,pmem,comm` the order is always:
		//   0=PID 1=USER 2=%CPU 3=%MEM 4=COMMAND
		top, err := d.cli.ContainerTop(ctx, id, []string{"-eo", "pid,user:12,pcpu,pmem,comm"})
		if err != nil {
			return ContainerTopLoadedMsg{Err: err}
		}

		var processes = make([]domain.ProcessItem, 0, len(top.Processes))
		for _, proc := range top.Processes {
			switch {
			case len(proc) >= 5:
				processes = append(processes, domain.ProcessItem{
					PID:     proc[0],
					User:    proc[1],
					CPU:     proc[2],
					Mem:     proc[3],
					Command: strings.TrimSpace(strings.Join(proc[4:], " ")),
				})
			case len(proc) >= 4:
				processes = append(processes, domain.ProcessItem{
					PID:     proc[0],
					User:    proc[1],
					CPU:     proc[2],
					Mem:     proc[3],
					Command: "",
				})
			case len(proc) > 0:
				processes = append(processes, domain.ProcessItem{
					PID:     proc[0],
					User:    "root",
					CPU:     "0.0",
					Mem:     "0.0",
					Command: strings.Join(proc, " "),
				})
			}
		}

		return ContainerTopLoadedMsg{Processes: processes}
	}
}

func (d *DockerService) FetchContainerStatsCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		stats, err := d.cli.ContainerStatsOneShot(ctx, id)
		if err != nil {
			return ContainerStatsLoadedMsg{ContainerID: id, Err: err}
		}
		defer closeWithLog(stats.Body)

		var v StatsJSON
		if err := json.NewDecoder(stats.Body).Decode(&v); err != nil {
			return ContainerStatsLoadedMsg{ContainerID: id, Err: err}
		}

		cpuPct := calculateCPUPercentUnix(&v)
		memUsage := v.MemoryStats.Usage
		memLimit := v.MemoryStats.Limit

		var rx, tx uint64
		for _, net := range v.Networks {
			rx += net.RxBytes
			tx += net.TxBytes
		}

		blockRead, blockWrite := calculateBlockIO(&v)

		return ContainerStatsLoadedMsg{
			ContainerID: id,
			Stats: domain.ContainerRealtimeStats{
				CPUPercent:  cpuPct,
				MemoryUsage: memUsage,
				MemoryLimit: memLimit,
				NetworkRx:   rx,
				NetworkTx:   tx,
				BlockRead:   blockRead,
				BlockWrite:  blockWrite,
			},
		}
	}
}

// statsFromJSON converts a decoded stats payload into the domain type shared
// by the per-container and all-container stat fetchers.
func statsFromJSON(v *StatsJSON) domain.ContainerRealtimeStats {
	var rx, tx uint64
	for _, net := range v.Networks {
		rx += net.RxBytes
		tx += net.TxBytes
	}
	blockRead, blockWrite := calculateBlockIO(v)
	return domain.ContainerRealtimeStats{
		CPUPercent:  calculateCPUPercentUnix(v),
		MemoryUsage: v.MemoryStats.Usage,
		MemoryLimit: v.MemoryStats.Limit,
		NetworkRx:   rx,
		NetworkTx:   tx,
		BlockRead:   blockRead,
		BlockWrite:  blockWrite,
	}
}

// fetchStatsParallel runs ContainerStatsOneShot for every id through a bounded
// worker pool. The daemon answers each call independently, so overlapping the
// HTTP round-trips turns N sequential round-trips into ~N/limit, which keeps
// the 5s aggregate sweep from lagging behind its own cadence on busy hosts.
// The shared context still caps the whole sweep.
func (d *DockerService) fetchStatsParallel(ctx context.Context, ids []string) map[string]domain.ContainerRealtimeStats {
	const maxParallel = 4
	results := make(map[string]domain.ContainerRealtimeStats, len(ids))
	if len(ids) == 0 {
		return results
	}
	workers := maxParallel
	if workers > len(ids) {
		workers = len(ids)
	}
	jobs := make(chan string)
	var mu sync.RWMutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				stats, err := d.cli.ContainerStatsOneShot(ctx, id)
				if err != nil {
					continue // skip failed containers
				}
				var v StatsJSON
				decodeErr := json.NewDecoder(stats.Body).Decode(&v)
				// Explicit close: a defer inside the worker would pile one up
				// per container until the whole pool exits.
				closeErr := stats.Body.Close()
				if decodeErr != nil || closeErr != nil {
					continue
				}
				s := statsFromJSON(&v)
				mu.Lock()
				results[id] = s
				mu.Unlock()
			}
		}()
	}
	for _, id := range ids {
		jobs <- id
	}
	close(jobs)
	wg.Wait()
	return results
}

// FetchAllContainerStatsCmd fetches stats for all containers to compute aggregate usage.
func (d *DockerService) FetchAllContainerStatsCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return AllContainerStatsLoadedMsg{Err: fmt.Errorf("failed to list containers: %w", err)}
		}

		ids := make([]string, 0, len(containers))
		for _, c := range containers {
			if c.State == "running" {
				ids = append(ids, c.ID)
			}
		}
		results := d.fetchStatsParallel(ctx, ids)

		var totalCPU float64
		var totalMemUsage uint64
		var totalMemLimit uint64
		for _, s := range results {
			totalCPU += s.CPUPercent
			totalMemUsage += s.MemoryUsage
			totalMemLimit += s.MemoryLimit
		}

		return AllContainerStatsLoadedMsg{
			TotalCPUPercent:  totalCPU,
			TotalMemoryUsage: totalMemUsage,
			TotalMemoryLimit: totalMemLimit,
			RunningCount:     len(results),
			Err:              nil,
		}
	}
}

type AllContainerStatsLoadedMsg struct {
	TotalCPUPercent  float64
	TotalMemoryUsage uint64
	TotalMemoryLimit uint64
	RunningCount     int
	Err              error
}

func (d *DockerService) FetchLocalFilesCmd(path string) tea.Cmd {
	return func() tea.Msg {
		if path == "" {
			path = "."
		}

		// Expand tilde (~) and relative paths to an absolute location
		path = normalizeUserPath(path)

		absPath := path

		entries, err := os.ReadDir(absPath)
		if err != nil {
			return LocalFilesLoadedMsg{Err: err}
		}

		var items []domain.FileItem
		if absPath != "/" {
			items = append(items, domain.FileItem{
				Name:  "..",
				IsDir: true,
				Mode:  "drwxr-xr-x",
			})
		}

		for _, e := range entries {
			// Hide dotfiles/dotdirs in the local pane (the ".." entry is added
			// separately above, so it is unaffected).
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}

			info, err := e.Info()
			size := int64(0)
			mode := "rw-r--r--"
			modTime := time.Now()

			if err == nil {
				size = info.Size()
				mode = info.Mode().String()
				modTime = info.ModTime()
			}

			items = append(items, domain.FileItem{
				Name:    e.Name(),
				Size:    size,
				IsDir:   e.IsDir(),
				Mode:    mode,
				ModTime: modTime,
			})
		}

		// Sort so directories come first (alphabetical), then files
		// (alphabetical), mirroring the container pane. ".." stays on top.
		sort.Slice(items, func(i, j int) bool {
			if items[i].Name == ".." {
				return true
			}
			if items[j].Name == ".." {
				return false
			}
			if items[i].IsDir != items[j].IsDir {
				return items[i].IsDir
			}
			return items[i].Name < items[j].Name
		})

		return LocalFilesLoadedMsg{
			Path:  absPath,
			Files: items,
		}
	}
}

// ListContainerDirCmd lists a single level of a container directory using
// `ls -lap` executed inside the container. This replaces the previous
// CopyFromContainer approach which archived the *entire* container filesystem
// and read it fully into memory — catastrophically slow on containers with a
// large filesystem. Listing is limited to one level on purpose.
func (d *DockerService) ListContainerDirCmd(id, path string) tea.Cmd {
	return func() tea.Msg {
		if path == "" {
			path = "/"
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		items, err := d.listContainerDir(ctx, id, path)
		if err != nil {
			return ContainerFilesLoadedMsg{Err: fmt.Errorf("failed to list path %s: %w", path, err)}
		}

		return ContainerFilesLoadedMsg{
			ContainerID: id,
			Path:        path,
			Files:       items,
		}
	}
}

func (d *DockerService) listContainerDir(ctx context.Context, id, path string) ([]domain.FileItem, error) {
	// The path is passed as a single argument after `--` so it can never be
	// split into multiple arguments or injected into the command (no /bin/sh
	// is involved).
	execConfig := ExecConfig{
		User:         "0",
		Cmd:          []string{"ls", "-lap", "--", path},
		AttachStdout: true,
		AttachStderr: true,
	}
	execID, err := d.cli.ContainerExecCreate(ctx, id, execConfig)
	if err != nil {
		return nil, err
	}

	resp, err := d.cli.ContainerExecAttach(ctx, execID.ID, ExecStartCheck{})
	if err != nil {
		return nil, err
	}
	defer closeWithLogNoErr(&resp)

	var stdout bytes.Buffer
	if _, err := stdcopy.StdCopy(&stdout, &stdout, resp.Reader); err != nil {
		// Fall back to a plain copy if the stream was not multiplexed.
		stdout.Reset()
		_, _ = io.Copy(&stdout, resp.Reader)
	}

	return parseLSOutput(stdout.String(), path)
}

// parseLSOutput parses the output of `ls -lap` into domain.FileItem entries. The
// first column is the permission string ("d" prefix => directory); the size
// is the 5th column; the name is everything after the 8th column (so it may
// contain spaces). Symlink targets ("name -> target") are reduced to the
// link name.
func parseLSOutput(raw, path string) ([]domain.FileItem, error) {
	var items []domain.FileItem
	if path != "/" {
		items = append(items, domain.FileItem{
			Name:  "..",
			IsDir: true,
			Mode:  "drwxr-xr-x",
		})
	}

	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "total ") {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}

		perms := fields[0]
		name := strings.Join(fields[8:], " ")
		if idx := strings.Index(name, " -> "); idx >= 0 {
			name = name[:idx]
		}
		// `ls -p` appends "/" to directory names; drop it so the renderer's own
		// trailing "/" (consistent with the local pane) is the only one shown.
		name = strings.TrimSuffix(name, "/")
		if name == "" || name == "." || name == ".." {
			continue
		}

		isDir := strings.HasPrefix(perms, "d")
		var size int64
		if !isDir {
			if sz, err := strconv.ParseInt(fields[4], 10, 64); err == nil {
				size = sz
			}
		}

		items = append(items, domain.FileItem{
			Name:  name,
			Size:  size,
			IsDir: isDir,
			Mode:  perms,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Name == ".." {
			return true
		}
		if items[j].Name == ".." {
			return false
		}
		if items[i].IsDir != items[j].IsDir {
			return items[i].IsDir
		}
		return items[i].Name < items[j].Name
	})

	return items, nil
}

// maxFileRead caps every single-file read (local or container) so opening a
// large file cannot load it entirely into memory and stall the UI.
const maxFileRead = 1 << 20

// maxLogRead caps every container-log read so a single large log file cannot
// monopolize memory. 4 MB is enough for several thousand lines of typical
// container output.
const maxLogRead = 4 << 20

// readLocalFileContent reads a local file, expanding a leading ~, and caps the
// read at maxFileRead.
func readLocalFileContent(path string) (string, error) {
	f, err := os.Open(normalizeUserPath(path))
	if err != nil {
		return "", err
	}
	defer closeWithLog(f)
	data, err := io.ReadAll(io.LimitReader(f, maxFileRead))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// readContainerFileContent copies one file out of a container and returns its
// (capped) contents. A truncation note is appended when the file is larger than
// maxFileRead.
func (d *DockerService) readContainerFileContent(ctx context.Context, containerID, path string) (string, error) {
	reader, _, err := d.cli.CopyFromContainer(ctx, containerID, path)
	if err != nil {
		return "", err
	}
	defer closeWithLog(reader)

	tarReader := tar.NewReader(reader)
	for {
		header, err := tarReader.Next()
		if err != nil {
			return "", err
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		buf := new(bytes.Buffer)
		n, err := io.Copy(buf, io.LimitReader(tarReader, maxFileRead))
		if err != nil {
			return "", err
		}
		content := buf.String()
		if header.Size > maxFileRead {
			content += fmt.Sprintf("\n\n[… file truncated: showing first %d of %d bytes …]", n, header.Size)
		}
		return content, nil
	}
}

func (d *DockerService) ReadFileContentCmd(path string, isContainer bool, containerID string) tea.Cmd {
	return func() tea.Msg {
		if !isContainer {
			full := normalizeUserPath(path)
			content, err := readLocalFileContent(full)
			if err != nil {
				return FileContentLoadedMsg{Err: err}
			}
			return FileContentLoadedMsg{FilePath: full, Content: content, IsContainer: false}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		content, err := d.readContainerFileContent(ctx, containerID, path)
		if err != nil {
			return FileContentLoadedMsg{Err: err}
		}
		return FileContentLoadedMsg{FilePath: path, Content: content, IsContainer: true}
	}
}

func (d *DockerService) SaveFileContentCmd(path, content string, isContainer bool, containerID string) tea.Cmd {
	return func() tea.Msg {
		if !isContainer {
			// Expand tilde (~) in path for local files
			path = normalizeUserPath(path)
			// security: 0600 — saved files are frequently .env exports or
			// other secret-bearing content; world-readable would leak them.
			err := os.WriteFile(path, []byte(content), 0o600)
			if err != nil {
				return ActionResultMsg{Err: err}
			}
			return ActionResultMsg{Message: "File saved successfully: " + path}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)

		hdr := &tar.Header{
			Name: filepath.Base(path),
			Mode: 0644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return ActionResultMsg{Err: err}
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			return ActionResultMsg{Err: err}
		}
		_ = tw.Close()

		destDir := filepath.Dir(path)
		err := d.cli.CopyToContainer(ctx, containerID, destDir, &buf, CopyToContainerOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Container file updated: " + path}
	}
}

// SaveDockerfileCmd saves Dockerfile content to a user-specified path.
func (d *DockerService) SaveDockerfileCmd(content, destinationPath string) tea.Cmd {
	return func() tea.Msg {
		destinationPath = normalizeUserPath(destinationPath)
		// security: 0600 — Dockerfiles may contain secrets
		err := os.WriteFile(destinationPath, []byte(content), 0o600)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Dockerfile saved successfully: " + destinationPath}
	}
}

// SaveComposeFileCmd saves docker-compose.yml content to a user-specified path.
func (d *DockerService) SaveComposeFileCmd(content, destinationPath string) tea.Cmd {
	return func() tea.Msg {
		destinationPath = normalizeUserPath(destinationPath)
		// security: 0600 — compose files may contain secrets
		err := os.WriteFile(destinationPath, []byte(content), 0o600)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Compose file saved successfully: " + destinationPath}
	}
}

func (d *DockerService) UploadToContainerCmd(containerID, localPath, targetDir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		// Expand tilde (~) in localPath and targetDir
		localPath = normalizeUserPath(localPath)
		targetDir = normalizeUserPath(targetDir)

		info, err := os.Stat(localPath)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		if info.IsDir() {
			return ActionResultMsg{Err: fmt.Errorf("upload of directories is not supported: %s", localPath)}
		}

		// Stream the local file straight into the tar archive (and therefore
		// into the Docker copy) instead of buffering the whole file in memory,
		// so large uploads stay memory-friendly.
		pr, pw := io.Pipe()
		tw := tar.NewWriter(pw)
		go func() {
			defer closeWithLog(pw)
			defer closeWithLog(tw)
			f, err := os.Open(localPath)
			if err != nil {
				pw.CloseWithError(err)
				return
			}
			defer closeWithLog(f)

			hdr := &tar.Header{
				Name: filepath.Base(localPath),
				Mode: 0644,
				Size: info.Size(),
			}
			if err := tw.WriteHeader(hdr); err != nil {
				pw.CloseWithError(err)
				return
			}

			// Copy with context cancellation support
			done := make(chan error, 1)
			go func() {
				_, err := io.Copy(tw, f)
				done <- err
			}()

			select {
			case <-ctx.Done():
				pw.CloseWithError(ctx.Err())
			case err := <-done:
				if err != nil {
					pw.CloseWithError(err)
				}
			}
		}()

		err = d.cli.CopyToContainer(ctx, containerID, targetDir, pr, CopyToContainerOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Uploaded %s to container %s:%s", filepath.Base(localPath), containerID[:6], targetDir)}
	}
}

func (d *DockerService) DownloadFromContainerCmd(containerID, containerPath, localDir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		// Expand tilde (~) in localDir
		localDir = normalizeUserPath(localDir)

		reader, _, err := d.cli.CopyFromContainer(ctx, containerID, containerPath)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		defer closeWithLog(reader)

		tarReader := tar.NewReader(reader)
		var downloadedFiles []string
		for {
			header, err := tarReader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return ActionResultMsg{Err: err}
			}

			if header.Typeflag == tar.TypeReg {
				outPath := filepath.Join(localDir, filepath.Base(header.Name))
				outFile, err := os.Create(outPath)
				if err != nil {
					return ActionResultMsg{Err: err}
				}

				_, err = io.Copy(outFile, tarReader)
				_ = outFile.Close()
				if err != nil {
					return ActionResultMsg{Err: err}
				}

				downloadedFiles = append(downloadedFiles, outPath)
			}
		}

		if len(downloadedFiles) == 0 {
			return ActionResultMsg{Message: "No files downloaded"}
		}
		return ActionResultMsg{Message: "Downloaded " + strconv.Itoa(len(downloadedFiles)) + " file(s) to " + localDir}
	}
}

// UploadDirectoryToContainerCmd tars a local directory and streams it to a container.
func (d *DockerService) UploadDirectoryToContainerCmd(containerID, localDir, targetDir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		// Expand tilde (~) in localDir and targetDir
		localDir = normalizeUserPath(localDir)
		targetDir = normalizeUserPath(targetDir)

		info, err := os.Stat(localDir)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		if !info.IsDir() {
			return ActionResultMsg{Err: fmt.Errorf("not a directory: %s", localDir)}
		}

		// Stream the local directory straight into the tar archive
		pr, pw := io.Pipe()
		tw := tar.NewWriter(pw)
		go func() {
			defer closeWithLog(pw)
			defer closeWithLog(tw)
			err := filepath.Walk(localDir, func(path string, info os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				// Skip the root directory itself
				if path == localDir {
					return nil
				}

				// Get relative path from localDir
				relPath, err := filepath.Rel(localDir, path)
				if err != nil {
					return err
				}

				// Preserve symlinks but don't follow them outside the source directory
				linkTarget := ""
				if info.Mode()&os.ModeSymlink != 0 {
					linkTarget, _ = os.Readlink(path)
				}

				hdr, err := tar.FileInfoHeader(info, linkTarget)
				if err != nil {
					return err
				}
				hdr.Name = relPath

				if err := tw.WriteHeader(hdr); err != nil {
					return err
				}

				if info.Mode().IsRegular() {
					f, err := os.Open(path)
					if err != nil {
						return err
					}
					defer closeWithLog(f)
					if _, err := io.Copy(tw, f); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				pw.CloseWithError(err)
			}
		}()

		err = d.cli.CopyToContainer(ctx, containerID, targetDir, pr, CopyToContainerOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Uploaded directory %s to container %s:%s", filepath.Base(localDir), containerID[:6], targetDir)}
	}
}

// DownloadDirectoryFromContainerCmd tars a container directory and extracts it locally.
func (d *DockerService) DownloadDirectoryFromContainerCmd(containerID, containerDir, localDir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		// Expand tilde (~) in localDir
		localDir = normalizeUserPath(localDir)

		reader, _, err := d.cli.CopyFromContainer(ctx, containerID, containerDir)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		defer closeWithLog(reader)

		tarReader := tar.NewReader(reader)
		var extractedCount int
		for {
			header, err := tarReader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return ActionResultMsg{Err: err}
			}

			outPath := filepath.Join(localDir, header.Name)

			// Handle symlinks - create symlink
			if header.Typeflag == tar.TypeSymlink {
				// Remove existing file/link if any
				_ = os.Remove(outPath)
				if err := os.Symlink(header.Linkname, outPath); err != nil {
					return ActionResultMsg{Err: err}
				}
				extractedCount++
				continue
			}

			// Create directory if needed
			if header.Typeflag == tar.TypeDir {
				if err := os.MkdirAll(outPath, os.FileMode(header.Mode)); err != nil {
					return ActionResultMsg{Err: err}
				}
				extractedCount++
				continue
			}

			// Regular file
			if header.Typeflag == tar.TypeReg {
				outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(header.Mode))
				if err != nil {
					return ActionResultMsg{Err: err}
				}
				if _, err := io.Copy(outFile, tarReader); err != nil {
					_ = outFile.Close()
					return ActionResultMsg{Err: err}
				}
				_ = outFile.Close()
				extractedCount++
			}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Downloaded directory with %d item(s) to %s", extractedCount, localDir)}
	}
}

func (d *DockerService) RenameLocalPathCmd(oldPath, newName string) tea.Cmd {
	return func() tea.Msg {
		// Expand tilde (~) in oldPath
		oldPath = normalizeUserPath(oldPath)

		newPath := filepath.Join(filepath.Dir(oldPath), newName)
		err := os.Rename(oldPath, newPath)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Renamed to " + newName}
	}
}

func (d *DockerService) DeleteLocalPathCmd(path string) tea.Cmd {
	return func() tea.Msg {
		// Expand tilde (~) in path
		path = normalizeUserPath(path)
		err := os.RemoveAll(path)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Deleted local path: " + path}
	}
}

func (d *DockerService) DeleteContainerPathCmd(containerID, path string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		execConfig := ExecConfig{
			Cmd: []string{"rm", "-rf", path},
		}

		execID, err := d.cli.ContainerExecCreate(ctx, containerID, execConfig)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		err = d.cli.ContainerExecStart(ctx, execID.ID, ExecStartCheck{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Deleted container path: " + path}
	}
}

// RenameContainerPathCmd renames a file or directory inside a container by
// executing `mv` via `docker exec`. newName is the new base name; the target is
// kept in the same directory as the original.
func (d *DockerService) RenameContainerPathCmd(containerID, oldPath, newName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		newPath := filepath.Join(filepath.Dir(oldPath), newName)
		execConfig := ExecConfig{
			Cmd: []string{"mv", "--", oldPath, newPath},
		}

		execID, err := d.cli.ContainerExecCreate(ctx, containerID, execConfig)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		err = d.cli.ContainerExecStart(ctx, execID.ID, ExecStartCheck{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Renamed container path: " + oldPath + " → " + newPath}
	}
}

func (d *DockerService) KillContainerProcessCmd(containerID, pid string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		execConfig := ExecConfig{
			Cmd: []string{"kill", "-9", pid},
		}

		execID, err := d.cli.ContainerExecCreate(ctx, containerID, execConfig)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		_ = d.cli.ContainerExecStart(ctx, execID.ID, ExecStartCheck{})
		return ActionResultMsg{Message: "Sent SIGKILL to PID " + pid}
	}
}

func (d *DockerService) StartContainerCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		err := d.cli.ContainerStart(ctx, id, container.StartOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Container started successfully"}
	}
}

func (d *DockerService) StopContainerCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		timeout := 5
		err := d.cli.ContainerStop(ctx, id, container.StopOptions{Timeout: &timeout})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Container stopped successfully"}
	}
}

func (d *DockerService) RestartContainerCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		timeout := 10
		if err := d.cli.ContainerStop(ctx, id, container.StopOptions{Timeout: &timeout}); err != nil {
			return ActionResultMsg{Err: err}
		}
		if err := d.cli.ContainerStart(ctx, id, container.StartOptions{}); err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Container restarted successfully"}
	}
}

func (d *DockerService) RemoveContainerCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		err := d.cli.ContainerRemove(ctx, id, container.RemoveOptions{Force: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Container removed"}
	}
}

func (d *DockerService) RemoveImageCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		_, err := d.cli.ImageRemove(ctx, id, ImageRemoveOptions{Force: true})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Image removed"}
	}
}

func (d *DockerService) RemoveVolumeCmd(name string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		err := d.cli.VolumeRemove(ctx, name, true)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Volume removed"}
	}
}

func (d *DockerService) RemoveNetworkCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := d.cli.NetworkRemove(ctx, id); err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Network removed"}
	}
}

func (d *DockerService) RunContainerCmd(form domain.RunContainerForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		portMap := make(nat.PortMap)
		exposedPorts := make(nat.PortSet)

		if form.PortBindings != "" {
			parts := strings.Split(form.PortBindings, ":")
			if len(parts) == 2 {
				hostPort := parts[0]
				contPort := nat.Port(parts[1] + "/tcp")
				exposedPorts[contPort] = struct{}{}
				portMap[contPort] = []nat.PortBinding{{HostPort: hostPort}}
			}
		}

		var envList []string
		if form.EnvVars != "" {
			envList = strings.Split(form.EnvVars, ",")
		}

		config := &container.Config{
			Image:        form.ImageName,
			ExposedPorts: exposedPorts,
			Env:          envList,
		}

		hostConfig := &container.HostConfig{
			PortBindings: portMap,
		}

		if binds := parseVolumeMounts(form.VolumeMount); len(binds) > 0 {
			hostConfig.Binds = binds
		}

		resp, err := d.cli.ContainerCreate(ctx, config, hostConfig, nil, nil, form.ContainerName)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		err = d.cli.ContainerStart(ctx, resp.ID, container.StartOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Container created and started: " + resp.ID[:12]}
	}
}

func (d *DockerService) CreateNetworkCmd(form domain.CreateNetworkForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var ipam *network.IPAM
		if form.Subnet != "" {
			ipam = &network.IPAM{
				Config: []network.IPAMConfig{{Subnet: form.Subnet}},
			}
		}

		resp, err := d.cli.NetworkCreate(ctx, form.Name, NetworkCreate{
			Driver: form.Driver,
			IPAM:   ipam,
		})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Network created: " + resp.ID[:12]}
	}
}

func (d *DockerService) CreateVolumeCmd(form domain.CreateVolumeForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		vol, err := d.cli.VolumeCreate(ctx, volume.CreateOptions{
			Name:   form.Name,
			Driver: form.Driver,
		})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Volume created: " + vol.Name}
	}
}

func (d *DockerService) UpdateContainerLimitsCmd(form domain.LimitsForm, totalRAM uint64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		memBytes, err := ParseMemoryBytes(form.MemoryInput, totalRAM)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("invalid memory: %w", err)}
		}

		nanoCPUs, err := ParseNanoCPUs(form.CPUInput)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("invalid CPU: %w", err)}
		}

		// PIDs limit is optional; an empty field or 0 means "unlimited".
		var pidsLimit *int64
		if trimmed := strings.TrimSpace(form.PIDsInput); trimmed != "" {
			n, perr := strconv.ParseInt(trimmed, 10, 64)
			if perr != nil || n < 0 {
				return ActionResultMsg{Err: fmt.Errorf("invalid PIDs limit %q", form.PIDsInput)}
			}
			pidsLimit = &n
		}

		cfg := container.UpdateConfig{
			Resources: container.Resources{
				Memory:    memBytes,
				NanoCPUs:  nanoCPUs,
				PidsLimit: pidsLimit,
			},
		}

		// An empty policy leaves the container's current one untouched, so
		// "restart with policy" is only applied when the user typed one.
		policy := strings.TrimSpace(strings.ToLower(form.RestartPolicy))
		applyPolicy := policy != ""
		if applyPolicy {
			if !ValidRestartPolicy(policy) {
				return ActionResultMsg{Err: fmt.Errorf("invalid restart policy %q (use no|on-failure|always|unless-stopped)", form.RestartPolicy)}
			}
			cfg.RestartPolicy = container.RestartPolicy{Name: container.RestartPolicyMode(policy)}
		}

		if _, err = d.cli.ContainerUpdate(ctx, form.ContainerID, cfg); err != nil {
			return ActionResultMsg{Err: err}
		}

		TrackModifiedContainer(form.ContainerID)
		if applyPolicy {
			// Restart so the new policy takes effect immediately.
			if rerr := d.cli.ContainerRestart(ctx, form.ContainerID, container.StopOptions{}); rerr != nil {
				return ActionResultMsg{Err: fmt.Errorf("limits updated but restart failed: %w", rerr)}
			}
			return ActionResultMsg{Message: "Resource limits updated; restarted with policy " + policy}
		}
		return ActionResultMsg{Message: "Resource limits updated"}
	}
}

// PullProgressMsg carries one streamed layer-progress update during an image
// pull, so the footer op area can show live "3/8 layers 45%" instead of a
// bare spinner for the whole pull. Ch carries the stream so the handler can
// re-arm the listener.
type PullProgressMsg struct {
	Label    string
	Ch       <-chan PullProgressMsg
	Finished bool
}

// ListenPullProgressCmd waits for the next progress event and returns it as a
// message. The UI handler re-arms it until the stream closes; a closed stream
// yields a Finished event so the handler stops re-arming.
func ListenPullProgressCmd(ch <-chan PullProgressMsg) tea.Cmd {
	return func() tea.Msg {
		p, ok := <-ch
		if !ok {
			return PullProgressMsg{Finished: true}
		}
		return p
	}
}

// pullEvent mirrors one JSON line of the docker pull progress stream. Only the
// fields the progress label needs are kept.
type pullProgress struct {
	Status         string `json:"status"`
	ID             string `json:"id"`
	ProgressDetail struct {
		Current int64 `json:"current"`
		Total   int64 `json:"total"`
	} `json:"progressDetail"`
	Error string `json:"error"`
}

// PullImageCmd pulls an image while streaming layer progress to the UI. The
// daemon emits one JSON line per layer state change; the loop aggregates them
// into "Pulling ref: done/total layers" and pushes non-blocking updates so a
// slow consumer can never stall the pull itself. Esc-cancellation is not
// wired (the op spinner has no cancel plumbing yet).
func (d *DockerService) PullImageCmd(form domain.PullImageForm) tea.Cmd {
	progress := make(chan PullProgressMsg, 16)
	return tea.Batch(
		ListenPullProgressCmd(progress),
		func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()

			reader, err := d.cli.ImagePull(ctx, form.ImageName, ImagePullOptions{})
			if err != nil {
				close(progress)
				return ActionResultMsg{Err: err}
			}
			defer closeWithLog(reader)
			defer close(progress)

			// Per-layer bookkeeping across the JSONL progress stream.
			layerTotal := map[string]bool{}
			layerDone := map[string]bool{}
			lastSent := ""

			scanner := bufio.NewScanner(reader)
			scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
			for scanner.Scan() {
				var ev pullProgress
				if json.Unmarshal(scanner.Bytes(), &ev) != nil {
					continue
				}
				if ev.Error != "" {
					return ActionResultMsg{Err: fmt.Errorf("pull failed: %s", ev.Error)}
				}
				if ev.ID != "" {
					switch ev.Status {
					case "Pulling fs layer":
						layerTotal[ev.ID] = true
					case "Download complete", "Pull complete", "Already exists":
						layerDone[ev.ID] = true
					}
				}

				label := fmt.Sprintf("Pulling %s: %d/%d layers",
					form.ImageName, len(layerDone), max(len(layerTotal), 1))
				if ev.Status == "Downloading" && ev.ProgressDetail.Total > 0 {
					pct := ev.ProgressDetail.Current * 100 / ev.ProgressDetail.Total
					if pct < 0 {
						pct = 0
					}
					label = fmt.Sprintf("Pulling %s: layer %s %d%% (%d/%d layers)",
						form.ImageName, ev.ID, int(pct), len(layerDone), max(len(layerTotal), 1))
				}
				// Throttle by label change; never block the pull on a slow UI.
				if label != lastSent {
					lastSent = label
					select {
					case progress <- PullProgressMsg{Label: label, Ch: progress}:
					default:
					}
				}
			}
			if err := scanner.Err(); err != nil {
				return ActionResultMsg{Err: fmt.Errorf("pull stream read failed: %w", err)}
			}
			return ActionResultMsg{Message: "Successfully pulled image: " + form.ImageName}
		},
	)
}

func (d *DockerService) ScaleComposeServiceCmd(form domain.ScaleComposeForm) tea.Cmd {
	return func() tea.Msg {
		cmd := Command(append(ComposeArgs("-p", form.StackName, "up", "-d", "--scale", fmt.Sprintf("%s=%s", form.ServiceName, form.Replicas)))...)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("%v: %s", err, string(output))}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Scaled %s service %s to %s replicas", form.StackName, form.ServiceName, form.Replicas)}
	}
}

func (d *DockerService) SaveContainerLogsToFileCmd(id, targetPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		options := container.LogsOptions{
			ShowStdout: true,
			ShowStderr: true,
			Timestamps: true,
		}

		reader, err := d.cli.ContainerLogs(ctx, id, options)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		defer closeWithLog(reader)

		buf := new(bytes.Buffer)
		if _, err := io.Copy(buf, reader); err != nil {
			return ActionResultMsg{Err: err}
		}

		// Demultiplex the 8-byte-framed Docker stream before writing to disk.
		sanitized := sanitizeDockerLogs(buf.Bytes())

		dir := filepath.Dir(targetPath)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return ActionResultMsg{Err: err}
		}

		// security: 0600 — container logs can embed secrets printed by apps.
		file, err := os.OpenFile(targetPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		defer closeWithLog(file)

		if _, err = io.WriteString(file, sanitized); err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Saved logs to " + targetPath}
	}
}

func (d *DockerService) SaveImageCmd(imageID, fileName string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()

		dir := filepath.Dir(fileName)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return ActionResultMsg{Err: err}
		}

		cmd := CommandContext(ctx, "save", "-o", fileName, imageID)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("save image: %v: %s", err, string(out))}
		}
		return ActionResultMsg{Message: "Saved image to " + fileName}
	}
}

func (d *DockerService) ComposeUpCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "up", "-d")
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose up: %w: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Compose stack '%s' started", project)}
	}
}

func (d *DockerService) ComposeDownCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		// Prefer a gentle stop of services first, then down to remove containers.
		// Some stacks hang on plain `down` when containers ignore SIGTERM quickly.
		if out, err := runCompose(ctx, project, configPath, "stop"); err != nil {
			// Fall through to down even if stop reported an error (e.g. already stopped).
			_ = out
		}
		out, err := runCompose(ctx, project, configPath, "down", "--remove-orphans")
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose down: %w: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Compose stack '%s' stopped", project)}
	}
}

func (d *DockerService) ComposeRestartCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "restart")
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("compose restart: %w: %s", err, out)}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Compose stack '%s' restarted", project)}
	}
}

func (d *DockerService) ComposeLogsCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		out, err := runCompose(ctx, project, configPath, "logs", "--tail=300")
		if err != nil {
			return InspectLoadedMsg{Title: "Compose Logs: " + project, Content: normalizeLogNewlines(string(out)), Kind: "compose-logs"}
		}
		return InspectLoadedMsg{Title: "Compose Logs: " + project, Content: normalizeLogNewlines(string(out)), Kind: "compose-logs"}
	}
}

func (d *DockerService) ComposeInspectCmd(project, configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// Prefer reading the file directly when we know a path on disk — avoids
		// "no configuration file provided" when the project was started from a
		// directory that is no longer the CWD of `docker compose`.
		if configPath != "" {
			if data, err := os.ReadFile(configPath); err == nil {
				return InspectLoadedMsg{
					Title:   "Compose Config: " + project,
					Content: string(data),
					Kind:    "compose-config",
				}
			}
		}

		out, err := runCompose(ctx, project, configPath, "config")
		if err != nil && configPath != "" {
			// Retry without -f (project name only) — works when the stack is
			// still registered with the compose plugin via labels.
			out2, err2 := runCompose(ctx, project, "", "config")
			if err2 == nil {
				return InspectLoadedMsg{Title: "Compose Config: " + project, Content: out2, Kind: "compose-config"}
			}
			msg := strings.TrimSpace(out)
			if msg == "" {
				msg = err.Error()
			}
			if configPath != "" {
				msg = fmt.Sprintf("%s\n\nConfig path: %s", msg, configPath)
			}
			return InspectLoadedMsg{Title: "Compose Config: " + project, Content: msg, Kind: "compose-config"}
		}
		if err != nil {
			msg := strings.TrimSpace(out)
			if msg == "" {
				msg = err.Error()
			}
			return InspectLoadedMsg{Title: "Compose Config: " + project, Content: msg, Kind: "compose-config"}
		}
		return InspectLoadedMsg{Title: "Compose Config: " + project, Content: out, Kind: "compose-config"}
	}
}

// FetchDiskUsageCmd refreshes the disk-usage snapshot on the tick cadences,
// reusing the TTL-cached CLI breakdown.
func (d *DockerService) FetchDiskUsageCmd() tea.Cmd {
	return d.fetchDiskUsage(false)
}

// FetchDiskUsageCmdForce is FetchDiskUsageCmd with the CLI `system df` cache
// dropped, so prune/cleanup completion paths re-measure immediately.
func (d *DockerService) FetchDiskUsageCmdForce() tea.Cmd {
	return d.fetchDiskUsage(true)
}

func (d *DockerService) fetchDiskUsage(force bool) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return DiskUsageMsg{Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		du, err := d.cli.DiskUsage(ctx, types.DiskUsageOptions{})
		if err != nil {
			return DiskUsageMsg{Err: fmt.Errorf("failed to get disk usage: %w. Is Docker daemon running and accessible?", err)}
		}

		var imgSize, contSize, volSize, reclaimable int64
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

		// SDK BuildCache (API ≥ 1.42): accurate per-record sizes from the same
		// daemon the UI is connected to — independent of CLI DOCKER_HOST.
		var sdkBuildCache, sdkBuildCacheReclaim int64
		for _, bc := range du.BuildCache {
			sdkBuildCache += bc.Size
			if !bc.InUse {
				sdkBuildCacheReclaim += bc.Size
			}
		}

		// Get host disk usage for Docker root directory (usually /var/lib/docker)
		hostTotal, hostUsed, hostFree := getHostDiskUsage("/var/lib/docker")

		// Prefer `docker system df` for per-category Size + Reclaimable when the
		// CLI reaches the same daemon; fall back to SDK aggregates. The CLI
		// subprocess is TTL-cached (see cachedSystemDF) so tick cadences do
		// not re-exec it every time; the force variant drops the cache first
		// (prune/cleanup flows) so freed space is never masked by it.
		if force {
			d.InvalidateSystemDFCache()
		}
		df := d.cachedSystemDF()
		imagesReclaim := df["Images"].Reclaimable
		containersReclaim := df["Containers"].Reclaimable
		volumesReclaim := df["Local Volumes"].Reclaimable
		buildCache := df["Build Cache"].Size
		buildCacheReclaim := df["Build Cache"].Reclaimable

		if s := df["Images"].Size; s > 0 {
			imgSize = s
		}
		if s := df["Containers"].Size; s > 0 {
			contSize = s
		}
		if s := df["Local Volumes"].Size; s > 0 {
			volSize = s
		}
		// Prefer SDK build-cache when CLI returned nothing (or different host).
		if buildCache == 0 && sdkBuildCache > 0 {
			buildCache = sdkBuildCache
		}
		if buildCacheReclaim == 0 && sdkBuildCacheReclaim > 0 {
			buildCacheReclaim = sdkBuildCacheReclaim
		}
		if buildCache == 0 {
			buildCache = sdkBuildCache
		}

		// ReclaimableSpace is the sum of per-category reclaimable figures only.
		// Never fall back to full Size totals — that left System / Storage /
		// Alerts showing gigabytes "reclaimable" after a successful prune when
		// df correctly reported 0 reclaimable per category.
		reclaimable = imagesReclaim + containersReclaim + volumesReclaim + buildCacheReclaim

		return DiskUsageMsg{
			DiskUsage: domain.DiskUsageInfo{
				LayersSize:            du.LayersSize,
				ImagesSize:            imgSize,
				ContainersSize:        contSize,
				VolumesSize:           volSize,
				ReclaimableSpace:      reclaimable,
				HostTotalBytes:        hostTotal,
				HostUsedBytes:         hostUsed,
				HostFreeBytes:         hostFree,
				ImagesReclaimable:     imagesReclaim,
				ContainersReclaimable: containersReclaim,
				VolumesReclaimable:    volumesReclaim,
				BuildCacheSize:        buildCache,
				BuildCacheReclaimable: buildCacheReclaim,
			},
		}
	}
}

// getHostDiskUsage returns total, used, free bytes for the filesystem at path.
func getHostDiskUsage(path string) (total, used, free int64) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		// Fallback to root filesystem
		if err := syscall.Statfs("/", &stat); err != nil {
			return 0, 0, 0
		}
	}
	total = int64(stat.Blocks) * int64(stat.Bsize)
	free = int64(stat.Bavail) * int64(stat.Bsize)
	used = total - int64(stat.Bfree)*int64(stat.Bsize)
	return total, used, free
}

func (d *DockerService) PruneSystemCmd() tea.Cmd {
	// Use the same CLI path as SystemPruneUntilCmd. The SDK ImagesPrune with
	// empty filters often reclaims nothing (dangling-only semantics vary by
	// engine version), which made [p] Prune Docker look broken.
	return d.SystemPruneUntilCmd("")
}

// formatBytes renders a byte count as a short human-readable size.
func formatBytes(b int64) string {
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

// buildCachePruner is satisfied by *client.Client without widening DockerClient.
type buildCachePruner interface {
	BuildCachePrune(ctx context.Context, opts types.BuildCachePruneOptions) (*types.BuildCachePruneReport, error)
}

// pruneBuildCacheAPI uses the Engine API when available (same daemon as the
// SDK, no CLI host mismatch). all=true removes all unused cache records.
func (d *DockerService) pruneBuildCacheAPI(ctx context.Context, all bool) (spaceReclaimed uint64, ok bool) {
	if err := d.ensureClient(); err != nil {
		return 0, false
	}
	p, yes := d.cli.(buildCachePruner)
	if !yes {
		return 0, false
	}
	report, err := p.BuildCachePrune(ctx, types.BuildCachePruneOptions{All: all})
	if err != nil || report == nil {
		return 0, false
	}
	return report.SpaceReclaimed, true
}

// PruneBuildxSourceCacheCmd removes dangling/unused build cache.
// Prefer Engine API (same socket as UI stats), then builder/buildx CLI with
// DOCKER_HOST injected so they target the same daemon.
func (d *DockerService) PruneBuildxSourceCacheCmd() tea.Cmd {
	return func() tea.Msg {
		if IsPodman() {
			return ActionResultMsg{Err: fmt.Errorf("build cache prune is not available on %s (Docker only)", DetectRuntime())}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()

		if reclaimed, ok := d.pruneBuildCacheAPI(ctx, false); ok {
			if reclaimed > 0 {
				return ActionResultMsg{Message: fmt.Sprintf("Build cache pruned (dangling/unused) — reclaimed: %s", formatBytes(int64(reclaimed)))}
			}
			return ActionResultMsg{Message: "Build cache pruned (dangling/unused) — nothing to reclaim"}
		}

		out, err := CommandContext(ctx, "builder", "prune", "-f").CombinedOutput()
		if err != nil {
			out2, err2 := CommandContext(ctx, "buildx", "prune", "-f").CombinedOutput()
			if err2 != nil {
				return ActionResultMsg{Err: fmt.Errorf("build cache prune: API unavailable; builder: %v (%s); buildx: %v (%s)",
					err, strings.TrimSpace(string(out)), err2, strings.TrimSpace(string(out2)))}
			}
			out = out2
		}
		if r := extractReclaimedSpace(string(out)); r != "" {
			return ActionResultMsg{Message: fmt.Sprintf("Build cache pruned (dangling/unused) — reclaimed: %s", r)}
		}
		return ActionResultMsg{Message: "Build cache pruned (dangling/unused)"}
	}
}

// PruneBuildxAllCmd removes ALL unused build cache (All: true on the API /
// builder prune -a). Also runs buildx prune -a for the selected builder's
// internal/frontend records.
func (d *DockerService) PruneBuildxAllCmd() tea.Cmd {
	return func() tea.Msg {
		if IsPodman() {
			return ActionResultMsg{Err: fmt.Errorf("build cache prune is not available on %s (Docker only)", DetectRuntime())}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()

		var parts []string
		apiOK := false
		if reclaimed, ok := d.pruneBuildCacheAPI(ctx, true); ok {
			apiOK = true
			if reclaimed > 0 {
				parts = append(parts, "API reclaimed "+formatBytes(int64(reclaimed)))
			} else {
				parts = append(parts, "API: nothing to reclaim")
			}
		}

		out, err := CommandContext(ctx, "builder", "prune", "-a", "-f").CombinedOutput()
		if err != nil {
			parts = append(parts, fmt.Sprintf("builder: %v", err))
		} else if r := extractReclaimedSpace(string(out)); r != "" {
			parts = append(parts, "builder reclaimed "+r)
		} else {
			parts = append(parts, "builder ok")
		}

		if out2, err2 := CommandContext(ctx, "buildx", "prune", "-a", "-f").CombinedOutput(); err2 != nil {
			parts = append(parts, fmt.Sprintf("buildx: %v", err2))
		} else if r := extractReclaimedSpace(string(out2)); r != "" {
			parts = append(parts, "buildx reclaimed "+r)
		}

		if !apiOK && err != nil {
			return ActionResultMsg{Err: fmt.Errorf("build cache full prune failed: %s", strings.Join(parts, "; "))}
		}
		return ActionResultMsg{Message: "Build cache fully pruned (" + strings.Join(parts, "; ") + ")"}
	}
}

// isBuildxAvailable checks if the docker buildx plugin is installed and available.
func isBuildxAvailable() bool {
	cmd := Command("buildx", "version")
	err := cmd.Run()
	return err == nil
}

func (d *DockerService) InspectObjectCmd(title, objType, id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var raw interface{}
		var err error

		switch objType {
		case "container":
			raw, err = d.cli.ContainerInspect(ctx, id)
		case "image":
			raw, _, err = d.cli.ImageInspectWithRaw(ctx, id)
		case "network":
			raw, err = d.cli.NetworkInspect(ctx, id, NetworkInspectOptions{})
		case "volume":
			raw, err = d.cli.VolumeInspect(ctx, id)
		}

		if err != nil {
			return InspectLoadedMsg{Err: err}
		}

		formatted, err := json.MarshalIndent(raw, "", "  ")
		if err != nil {
			return InspectLoadedMsg{Err: err}
		}

		return InspectLoadedMsg{
			Title:   title,
			Content: string(formatted),
		}
	}
}

func (d *DockerService) ExecContainerTTYCmd(id string) tea.Cmd {
	return tea.ExecProcess(Command("exec", "-it", id, "/bin/sh"), func(err error) tea.Msg {
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Exited container terminal"}
	})
}

// ---------------------------------------------------------------------------
// Disk cleanup commands (shell out to the docker CLI; buildx/compose are CLI
// plugins with no Go-SDK equivalent). Arguments are passed as discrete
// parameters (never via /bin/sh -c) to avoid shell injection.
// ---------------------------------------------------------------------------

// validRestartPolicy reports whether name is one of Docker's restart policies.
func ValidRestartPolicy(name string) bool {
	switch name {
	case "no", "on-failure", "always", "unless-stopped":
		return true
	}
	return false
}

func (d *DockerService) FetchContainersStatsCmd(ids []string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ContainersStatsLoadedMsg{Err: err}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// Same bounded pool as the aggregate sweep: compose stacks with many
		// containers no longer serialize one round-trip after another inside
		// a single 5s budget.
		return ContainersStatsLoadedMsg{
			Stats: d.fetchStatsParallel(ctx, ids),
		}
	}
}

type ContainersStatsLoadedMsg struct {
	Stats map[string]domain.ContainerRealtimeStats
	Err   error
}
