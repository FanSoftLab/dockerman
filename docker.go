// docker.go
package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
	"github.com/docker/go-units"
)

var (
	modifiedContainersLock sync.Mutex
	modifiedContainers     = make(map[string]bool)
)

func TrackModifiedContainer(id string) {
	modifiedContainersLock.Lock()
	defer modifiedContainersLock.Unlock()
	modifiedContainers[id] = true
}

func ResetAllContainerLimits(cli *client.Client) {
	modifiedContainersLock.Lock()
	defer modifiedContainersLock.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for id := range modifiedContainers {
		_, _ = cli.ContainerUpdate(ctx, id, container.UpdateConfig{
			Resources: container.Resources{
				Memory:   0,
				NanoCPUs: 0,
			},
		})
	}
}

type SystemStatsMsg struct {
	Stats  SystemStats
	Counts SidebarCounts
	Err    error
}

type DiskUsageMsg struct {
	DiskUsage DiskUsageInfo
	Err       error
}

type ContainersLoadedMsg struct {
	Containers []ContainerItem
	Err        error
}

type ImagesLoadedMsg struct {
	Images []ImageItem
	Err    error
}

type NetworksLoadedMsg struct {
	Networks []NetworkItem
	Err      error
}

type VolumesLoadedMsg struct {
	Volumes []VolumeItem
	Err     error
}

type ComposeStacksLoadedMsg struct {
	Stacks []ComposeStackItem
	Err    error
}

type ContainerLogsLoadedMsg struct {
	ContainerID   string
	ContainerName string
	Logs          string
	Err           error
}

type ContainerTopLoadedMsg struct {
	Processes []ProcessItem
	Err       error
}

type ContainerStatsLoadedMsg struct {
	ContainerID string
	Stats       ContainerRealtimeStats
	Err         error
}

type LocalFilesLoadedMsg struct {
	Path  string
	Files []FileItem
	Err   error
}

type ContainerFilesLoadedMsg struct {
	Path  string
	Files []FileItem
	Err   error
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
	Err     error
}

type ActionResultMsg struct {
	Message string
	Err     error
}

type DockerService struct {
	cli *client.Client
}

func NewDockerService() (*DockerService, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Docker daemon: %w", err)
	}
	return &DockerService{cli: cli}, nil
}

func (d *DockerService) FetchSystemStatsCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		info, err := d.cli.Info(ctx)
		if err != nil {
			return SystemStatsMsg{Err: err}
		}

		containers, _ := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		imagesList, _ := d.cli.ImageList(ctx, types.ImageListOptions{All: true})
		networksList, _ := d.cli.NetworkList(ctx, types.NetworkListOptions{})
		volumes, _ := d.cli.VolumeList(ctx, volume.ListOptions{})

		stats := SystemStats{
			HostName:    info.Name,
			EngineVer:   info.ServerVersion,
			CPUUsagePct: float64(info.NCPU),
			RAMUsagePct: float64(info.MemTotal) / (1024 * 1024 * 1024),
			TotalMemory: uint64(info.MemTotal),
			Connected:   true,
		}

		counts := SidebarCounts{
			Containers: len(containers),
			Images:     len(imagesList),
			Networks:   len(networksList),
			Volumes:    len(volumes.Volumes),
			Compose:    countComposeStacks(containers),
			System:     1,
		}

		return SystemStatsMsg{Stats: stats, Counts: counts}
	}
}

func countComposeStacks(containers []types.Container) int {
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
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ContainersLoadedMsg{Err: err}
		}

		var items []ContainerItem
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

			var envVars []string
			insp, err := d.cli.ContainerInspect(ctx, c.ID)
			if err == nil && insp.Config != nil {
				envVars = insp.Config.Env
			}

			items = append(items, ContainerItem{
				ID:        id,
				Name:      name,
				Image:     c.Image,
				Status:    c.Status,
				State:     c.State,
				Ports:     strings.Join(ports, ", "),
				IPAddress: ipAddr,
				CreatedAt: time.Unix(c.Created, 0).Format("2006-01-02 15:04"),
				Env:       envVars,
				Labels:    c.Labels,
			})
		}

		return ContainersLoadedMsg{Containers: items}
	}
}

func (d *DockerService) FetchImagesCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		imagesList, err := d.cli.ImageList(ctx, types.ImageListOptions{All: true})
		if err != nil {
			return ImagesLoadedMsg{Err: err}
		}

		var items []ImageItem
		for _, img := range imagesList {
			tag := "<none>:<none>"
			if len(img.RepoTags) > 0 {
				tag = img.RepoTags[0]
			}

			id := strings.TrimPrefix(img.ID, "sha256:")
			if len(id) > 12 {
				id = id[:12]
			}

			items = append(items, ImageItem{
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
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		nets, err := d.cli.NetworkList(ctx, types.NetworkListOptions{})
		if err != nil {
			return NetworksLoadedMsg{Err: err}
		}

		var items []NetworkItem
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

			items = append(items, NetworkItem{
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
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		vols, err := d.cli.VolumeList(ctx, volume.ListOptions{})
		if err != nil {
			return VolumesLoadedMsg{Err: err}
		}

		var items []VolumeItem
		for _, v := range vols.Volumes {
			created := ""
			if v.CreatedAt != "" {
				created = v.CreatedAt
			}

			items = append(items, VolumeItem{
				Name:       v.Name,
				Driver:     v.Driver,
				Scope:      v.Scope,
				MountPoint: v.Mountpoint,
				CreatedAt:  created,
			})
		}

		return VolumesLoadedMsg{Volumes: items}
	}
}

func (d *DockerService) FetchComposeStacksCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		containers, err := d.cli.ContainerList(ctx, container.ListOptions{All: true})
		if err != nil {
			return ComposeStacksLoadedMsg{Err: err}
		}

		projects := make(map[string][]ContainerItem)
		for _, c := range containers {
			proj := c.Labels["com.docker.compose.project"]
			if proj == "" {
				continue
			}

			name := "unnamed"
			if len(c.Names) > 0 {
				name = strings.TrimPrefix(c.Names[0], "/")
			}

			id := c.ID
			if len(id) > 12 {
				id = id[:12]
			}

			item := ContainerItem{
				ID:     id,
				Name:   name,
				Image:  c.Image,
				Status: c.Status,
				State:  c.State,
			}
			projects[proj] = append(projects[proj], item)
		}

		var stacks []ComposeStackItem
		for pName, cList := range projects {
			running := 0
			for _, c := range cList {
				if c.State == "running" {
					running++
				}
			}
			stacks = append(stacks, ComposeStackItem{
				Name:            pName,
				TotalContainers: len(cList),
				RunningCount:    running,
				Containers:      cList,
			})
		}

		return ComposeStacksLoadedMsg{Stacks: stacks}
	}
}

func (d *DockerService) FetchContainerLogsCmd(id, name string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		options := container.LogsOptions{
			ShowStdout: true,
			ShowStderr: true,
			Timestamps: true,
			Tail:       "300",
		}

		reader, err := d.cli.ContainerLogs(ctx, id, options)
		if err != nil {
			return ContainerLogsLoadedMsg{ContainerID: id, ContainerName: name, Err: err}
		}
		defer reader.Close()

		buf := new(bytes.Buffer)
		_, _ = io.Copy(buf, reader)

		rawLogs := sanitizeDockerLogs(buf.Bytes())
		styles := DefaultStyles()
		coloredLogs := colorizeLogLines(rawLogs, styles)

		return ContainerLogsLoadedMsg{
			ContainerID:   id,
			ContainerName: name,
			Logs:          coloredLogs,
		}
	}
}

func sanitizeDockerLogs(data []byte) string {
	var result strings.Builder
	for len(data) > 0 {
		if len(data) < 8 {
			result.Write(data)
			break
		}
		header := data[:8]
		size := int(header[4])<<24 | int(header[5])<<16 | int(header[6])<<8 | int(header[7])
		data = data[8:]
		if size > len(data) {
			result.Write(data)
			break
		}
		result.Write(data[:size])
		data = data[size:]
	}
	return result.String()
}

func colorizeLogLines(logs string, styles Styles) string {
	lines := strings.Split(logs, "\n")
	var coloredLines []string

	reTime := regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d+Z?)\s*(.*)$`)

	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}

		timePrefix := ""
		content := line

		if matches := reTime.FindStringSubmatch(line); len(matches) == 3 {
			timePrefix = styles.LogTime.Render(matches[1]) + " "
			content = matches[2]
		}

		upperContent := strings.ToUpper(content)
		switch {
		case strings.Contains(upperContent, "ERROR") || strings.Contains(upperContent, "ERR") || strings.Contains(upperContent, "FATAL"):
			content = styles.LogError.Render(content)
		case strings.Contains(upperContent, "WARN") || strings.Contains(upperContent, "WARNING"):
			content = styles.LogWarn.Render(content)
		case strings.Contains(upperContent, "INFO"):
			content = styles.LogInfo.Render(content)
		case strings.Contains(upperContent, "DEBUG") || strings.Contains(upperContent, "TRACE"):
			content = styles.LogDebug.Render(content)
		default:
			content = styles.CleanText.Render(content)
		}

		coloredLines = append(coloredLines, timePrefix+content)
	}

	return strings.Join(coloredLines, "\n")
}

func (d *DockerService) FetchContainerTopCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		top, err := d.cli.ContainerTop(ctx, id, []string{"-ef"})
		if err != nil {
			return ContainerTopLoadedMsg{Err: err}
		}

		var processes []ProcessItem
		for _, proc := range top.Processes {
			if len(proc) >= 8 {
				processes = append(processes, ProcessItem{
					PID:     proc[1],
					User:    proc[0],
					CPU:     proc[2],
					Mem:     proc[3],
					Command: strings.Join(proc[7:], " "),
				})
			} else if len(proc) > 0 {
				processes = append(processes, ProcessItem{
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
		defer stats.Body.Close()

		var v types.StatsJSON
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

		return ContainerStatsLoadedMsg{
			ContainerID: id,
			Stats: ContainerRealtimeStats{
				CPUPercent:  cpuPct,
				MemoryUsage: memUsage,
				MemoryLimit: memLimit,
				NetworkRx:   rx,
				NetworkTx:   tx,
			},
		}
	}
}

func calculateCPUPercentUnix(v *types.StatsJSON) float64 {
	var (
		cpuPercent = 0.0
		cpuDelta   = float64(v.CPUStats.CPUUsage.TotalUsage) - float64(v.PreCPUStats.CPUUsage.TotalUsage)
		systemDelta = float64(v.CPUStats.SystemUsage) - float64(v.PreCPUStats.SystemUsage)
		onlineCPUs = float64(v.CPUStats.OnlineCPUs)
	)

	if onlineCPUs == 0.0 {
		onlineCPUs = float64(len(v.CPUStats.CPUUsage.PercpuUsage))
	}
	if onlineCPUs == 0.0 {
		onlineCPUs = 1.0
	}

	if systemDelta > 0.0 && cpuDelta > 0.0 {
		cpuPercent = (cpuDelta / systemDelta) * onlineCPUs * 100.0
	}
	return cpuPercent
}

func (d *DockerService) FetchLocalFilesCmd(path string) tea.Cmd {
	return func() tea.Msg {
		if path == "" {
			path = "."
		}

		absPath, err := filepath.Abs(path)
		if err != nil {
			return LocalFilesLoadedMsg{Err: err}
		}

		entries, err := os.ReadDir(absPath)
		if err != nil {
			return LocalFilesLoadedMsg{Err: err}
		}

		var items []FileItem
		if absPath != "/" {
			items = append(items, FileItem{
				Name:  "..",
				IsDir: true,
				Mode:  "drwxr-xr-x",
			})
		}

		for _, e := range entries {
			info, err := e.Info()
			size := int64(0)
			mode := "rw-r--r--"
			modTime := time.Now()

			if err == nil {
				size = info.Size()
				mode = info.Mode().String()
				modTime = info.ModTime()
			}

			items = append(items, FileItem{
				Name:    e.Name(),
				Size:    size,
				IsDir:   e.IsDir(),
				Mode:    mode,
				ModTime: modTime,
			})
		}

		return LocalFilesLoadedMsg{
			Path:  absPath,
			Files: items,
		}
	}
}

func (d *DockerService) FetchContainerFilesCmd(id, path string) tea.Cmd {
	return func() tea.Msg {
		if path == "" {
			path = "/"
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		reader, _, err := d.cli.CopyFromContainer(ctx, id, path)
		if err != nil {
			return ContainerFilesLoadedMsg{Err: fmt.Errorf("failed to read path %s: %w", path, err)}
		}
		defer reader.Close()

		tarReader := tar.NewReader(reader)
		var items []FileItem

		if path != "/" {
			items = append(items, FileItem{
				Name:  "..",
				IsDir: true,
				Mode:  "drwxr-xr-x",
			})
		}

		seen := make(map[string]bool)

		for {
			header, err := tarReader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				break
			}

			cleanName := filepath.Base(header.Name)
			if cleanName == "." || cleanName == "/" || cleanName == "" || seen[cleanName] {
				continue
			}

			seen[cleanName] = true
			isDir := header.Typeflag == tar.TypeDir

			items = append(items, FileItem{
				Name:    cleanName,
				Size:    header.Size,
				IsDir:   isDir,
				Mode:    os.FileMode(header.Mode).String(),
				ModTime: header.ModTime,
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

		return ContainerFilesLoadedMsg{
			Path:  path,
			Files: items,
		}
	}
}

func (d *DockerService) ReadFileContentCmd(path string, isContainer bool, containerID string) tea.Cmd {
	return func() tea.Msg {
		if !isContainer {
			data, err := os.ReadFile(path)
			if err != nil {
				return FileContentLoadedMsg{Err: err}
			}
			return FileContentLoadedMsg{FilePath: path, Content: string(data), IsContainer: false}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		reader, _, err := d.cli.CopyFromContainer(ctx, containerID, path)
		if err != nil {
			return FileContentLoadedMsg{Err: err}
		}
		defer reader.Close()

		tarReader := tar.NewReader(reader)
		for {
			header, err := tarReader.Next()
			if err != nil {
				return FileContentLoadedMsg{Err: err}
			}
			if header.Typeflag == tar.TypeReg {
				buf := new(bytes.Buffer)
				_, err = io.Copy(buf, tarReader)
				if err != nil {
					return FileContentLoadedMsg{Err: err}
				}
				return FileContentLoadedMsg{FilePath: path, Content: buf.String(), IsContainer: true}
			}
		}
	}
}

func (d *DockerService) SaveFileContentCmd(path, content string, isContainer bool, containerID string) tea.Cmd {
	return func() tea.Msg {
		if !isContainer {
			err := os.WriteFile(path, []byte(content), 0644)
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
		err := d.cli.CopyToContainer(ctx, containerID, destDir, &buf, types.CopyToContainerOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Container file updated: " + path}
	}
}

func (d *DockerService) UploadToContainerCmd(containerID, localPath, targetDir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		fileData, err := os.ReadFile(localPath)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)

		hdr := &tar.Header{
			Name: filepath.Base(localPath),
			Mode: 0644,
			Size: int64(len(fileData)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return ActionResultMsg{Err: err}
		}
		if _, err := tw.Write(fileData); err != nil {
			return ActionResultMsg{Err: err}
		}
		_ = tw.Close()

		err = d.cli.CopyToContainer(ctx, containerID, targetDir, &buf, types.CopyToContainerOptions{})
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

		reader, _, err := d.cli.CopyFromContainer(ctx, containerID, containerPath)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		defer reader.Close()

		tarReader := tar.NewReader(reader)
		for {
			header, err := tarReader.Next()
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

				return ActionResultMsg{Message: "Downloaded file to " + outPath}
			}
		}
	}
}

func (d *DockerService) RenameLocalPathCmd(oldPath, newName string) tea.Cmd {
	return func() tea.Msg {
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

		execConfig := types.ExecConfig{
			Cmd: []string{"rm", "-rf", path},
		}

		execID, err := d.cli.ContainerExecCreate(ctx, containerID, execConfig)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		err = d.cli.ContainerExecStart(ctx, execID.ID, types.ExecStartCheck{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Deleted container path: " + path}
	}
}

func (d *DockerService) KillContainerProcessCmd(containerID, pid string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		execConfig := types.ExecConfig{
			Cmd: []string{"kill", "-9", pid},
		}

		execID, err := d.cli.ContainerExecCreate(ctx, containerID, execConfig)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		_ = d.cli.ContainerExecStart(ctx, execID.ID, types.ExecStartCheck{})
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

		_, err := d.cli.ImageRemove(ctx, id, types.ImageRemoveOptions{Force: true})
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

func (d *DockerService) RunContainerCmd(form RunContainerForm) tea.Cmd {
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

func (d *DockerService) CreateNetworkCmd(form CreateNetworkForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var ipam *network.IPAM
		if form.Subnet != "" {
			ipam = &network.IPAM{
				Config: []network.IPAMConfig{{Subnet: form.Subnet}},
			}
		}

		resp, err := d.cli.NetworkCreate(ctx, form.Name, types.NetworkCreate{
			Driver: form.Driver,
			IPAM:   ipam,
		})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Network created: " + resp.ID[:12]}
	}
}

func (d *DockerService) CreateVolumeCmd(form CreateVolumeForm) tea.Cmd {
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

func (d *DockerService) UpdateContainerLimitsCmd(form LimitsForm, totalRAM uint64) tea.Cmd {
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

		_, err = d.cli.ContainerUpdate(ctx, form.ContainerID, container.UpdateConfig{
			Resources: container.Resources{
				Memory:   memBytes,
				NanoCPUs: nanoCPUs,
			},
		})
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		TrackModifiedContainer(form.ContainerID)
		return ActionResultMsg{Message: "Resource limits updated"}
	}
}

func ParseMemoryBytes(input string, totalRAM uint64) (int64, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return 0, nil
	}

	if strings.HasSuffix(input, "%") {
		pctStr := strings.TrimSuffix(input, "%")
		pct, err := strconv.ParseFloat(pctStr, 64)
		if err != nil {
			return 0, err
		}
		return int64((pct / 100.0) * float64(totalRAM)), nil
	}

	bytes, err := units.RAMInBytes(input)
	if err != nil {
		return 0, err
	}
	return bytes, nil
}

func ParseNanoCPUs(input string) (int64, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return 0, nil
	}

	if strings.HasSuffix(input, "%") {
		pctStr := strings.TrimSuffix(input, "%")
		pct, err := strconv.ParseFloat(pctStr, 64)
		if err != nil {
			return 0, err
		}
		return int64((pct / 100.0) * 1e9), nil
	}

	cores, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return 0, err
	}
	return int64(cores * 1e9), nil
}

func (d *DockerService) PullImageCmd(form PullImageForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		reader, err := d.cli.ImagePull(ctx, form.ImageName, types.ImagePullOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		defer reader.Close()

		_, _ = io.Copy(io.Discard, reader)
		return ActionResultMsg{Message: "Successfully pulled image: " + form.ImageName}
	}
}

func (d *DockerService) ScaleComposeServiceCmd(form ScaleComposeForm) tea.Cmd {
	return func() tea.Msg {
		cmd := exec.Command("docker", "compose", "-p", form.StackName, "up", "-d", "--scale", fmt.Sprintf("%s=%s", form.ServiceName, form.Replicas))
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
		defer reader.Close()

		dir := filepath.Dir(targetPath)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return ActionResultMsg{Err: err}
		}

		file, err := os.Create(targetPath)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		defer file.Close()

		_, err = io.Copy(file, reader)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		return ActionResultMsg{Message: "Saved logs to " + targetPath}
	}
}

func (d *DockerService) FetchDiskUsageCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		du, err := d.cli.DiskUsage(ctx, types.DiskUsageOptions{})
		if err != nil {
			return DiskUsageMsg{Err: err}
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

		reclaimable = imgSize + contSize + volSize

		return DiskUsageMsg{
			DiskUsage: DiskUsageInfo{
				LayersSize:       du.LayersSize,
				ImagesSize:       imgSize,
				ContainersSize:   contSize,
				VolumesSize:      volSize,
				ReclaimableSpace: reclaimable,
			},
		}
	}
}

func (d *DockerService) PruneSystemCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		_, _ = d.cli.ContainersPrune(ctx, filters.Args{})
		_, _ = d.cli.NetworksPrune(ctx, filters.Args{})
		_, _ = d.cli.VolumesPrune(ctx, filters.Args{})
		_, _ = d.cli.ImagesPrune(ctx, filters.Args{})

		return ActionResultMsg{Message: "System prune completed"}
	}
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
			raw, err = d.cli.NetworkInspect(ctx, id, types.NetworkInspectOptions{})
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
	return tea.ExecProcess(exec.Command("docker", "exec", "-it", id, "/bin/sh"), func(err error) tea.Msg {
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Exited container terminal"}
	})
}
