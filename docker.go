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

			projects[proj] = append(projects[proj], ContainerItem{
				ID:     id,
				Name:   name,
				Image:  c.Image,
				Status: c.Status,
				State:  c.State,
			})
		}

		var stacks []ComposeStackItem
		for name, cList := range projects {
			running := 0
			for _, c := range cList {
				if c.State == "running" {
					running++
				}
			}

			stacks = append(stacks, ComposeStackItem{
				Name:            name,
				TotalContainers: len(cList),
				RunningCount:    running,
				Containers:      cList,
			})
		}

		sort.Slice(stacks, func(i, j int) bool {
			return stacks[i].Name < stacks[j].Name
		})

		return ComposeStacksLoadedMsg{Stacks: stacks}
	}
}

func (d *DockerService) FetchDiskUsageCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()

		du, err := d.cli.DiskUsage(ctx, types.DiskUsageOptions{})
		if err != nil {
			return DiskUsageMsg{Err: err}
		}

		var imgSize, contSize, volSize, reclaimable int64

		for _, img := range du.Images {
			imgSize += img.Size
			if img.Containers == 0 {
				reclaimable += img.Size
			}
		}

		for _, c := range du.Containers {
			contSize += c.SizeRw
		}

		for _, v := range du.Volumes {
			if v.UsageData != nil {
				volSize += v.UsageData.Size
				if v.UsageData.RefCount == 0 {
					reclaimable += v.UsageData.Size
				}
			}
		}

		info := DiskUsageInfo{
			LayersSize:       imgSize + contSize + volSize,
			ImagesSize:       imgSize,
			ContainersSize:   contSize,
			VolumesSize:      volSize,
			ReclaimableSpace: reclaimable,
		}

		return DiskUsageMsg{DiskUsage: info}
	}
}

func (d *DockerService) FetchContainerLogsCmd(id, name string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		options := container.LogsOptions{
			ShowStdout: true,
			ShowStderr: true,
			Tail:       "500",
		}

		out, err := d.cli.ContainerLogs(ctx, id, options)
		if err != nil {
			return ContainerLogsLoadedMsg{ContainerID: id, ContainerName: name, Err: err}
		}
		defer out.Close()

		cleanedLogs := cleanDockerStreamHeader(out)

		return ContainerLogsLoadedMsg{
			ContainerID:   id,
			ContainerName: name,
			Logs:          cleanedLogs,
		}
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

		out, err := d.cli.ContainerLogs(ctx, id, options)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		defer out.Close()

		cleanedLogs := cleanDockerStreamHeader(out)

		dir := filepath.Dir(targetPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return ActionResultMsg{Err: fmt.Errorf("failed to create directory: %w", err)}
			}
		}

		if err := os.WriteFile(targetPath, []byte(cleanedLogs), 0644); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to save log file: %w", err)}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Logs saved successfully to %s", targetPath)}
	}
}

func cleanDockerStreamHeader(r io.Reader) string {
	var buf bytes.Buffer
	header := make([]byte, 8)

	for {
		_, err := io.ReadFull(r, header)
		if err != nil {
			if err != io.EOF && err != io.ErrUnexpectedEOF {
				buf.Write(header)
				_, _ = io.Copy(&buf, r)
			}
			break
		}

		if header[0] <= 2 && header[1] == 0 && header[2] == 0 && header[3] == 0 {
			size := uint32(header[4])<<24 | uint32(header[5])<<16 | uint32(header[6])<<8 | uint32(header[7])
			if size > 0 {
				lr := io.LimitReader(r, int64(size))
				_, _ = io.Copy(&buf, lr)
			}
		} else {
			buf.Write(header)
			_, _ = io.Copy(&buf, r)
			break
		}
	}
	return buf.String()
}

func (d *DockerService) FetchContainerStatsCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()

		resp, err := d.cli.ContainerStats(ctx, id, false)
		if err != nil {
			return ContainerStatsLoadedMsg{ContainerID: id, Err: err}
		}
		defer resp.Body.Close()

		var statsJSON types.StatsJSON
		if err := json.NewDecoder(resp.Body).Decode(&statsJSON); err != nil {
			return ContainerStatsLoadedMsg{ContainerID: id, Err: err}
		}

		cpuPercent := calculateCPUPercentUnix(&statsJSON)
		memUsage := statsJSON.MemoryStats.Usage
		memLimit := statsJSON.MemoryStats.Limit

		var rx, tx uint64
		for _, net := range statsJSON.Networks {
			rx += net.RxBytes
			tx += net.TxBytes
		}

		var blkRead, blkWrite uint64
		for _, bio := range statsJSON.BlkioStats.IoServiceBytesRecursive {
			switch strings.ToLower(bio.Op) {
			case "read":
				blkRead += bio.Value
			case "write":
				blkWrite += bio.Value
			}
		}

		st := ContainerRealtimeStats{
			CPUPercent:  cpuPercent,
			MemoryUsage: memUsage,
			MemoryLimit: memLimit,
			NetworkRx:   rx,
			NetworkTx:   tx,
			BlockRead:   blkRead,
			BlockWrite:  blkWrite,
		}

		return ContainerStatsLoadedMsg{ContainerID: id, Stats: st}
	}
}

func calculateCPUPercentUnix(v *types.StatsJSON) float64 {
	var (
		cpuPercent  = 0.0
		cpuDelta    = float64(v.CPUStats.CPUUsage.TotalUsage) - float64(v.PreCPUStats.CPUUsage.TotalUsage)
		systemDelta = float64(v.CPUStats.SystemUsage) - float64(v.PreCPUStats.SystemUsage)
		onlineCPUs  = float64(v.CPUStats.OnlineCPUs)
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

func (d *DockerService) FetchContainerTopCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		top, err := d.cli.ContainerTop(ctx, id, []string{"aux"})
		if err != nil {
			top, err = d.cli.ContainerTop(ctx, id, []string{})
			if err != nil {
				return ContainerTopLoadedMsg{Err: err}
			}
		}

		var processes []ProcessItem
		for _, proc := range top.Processes {
			if len(proc) >= 5 {
				user := proc[0]
				pid := proc[1]
				cpuStr := proc[2]
				memStr := proc[3]
				cmdStr := strings.Join(proc[4:], " ")

				if !strings.HasSuffix(cpuStr, "%") {
					if _, err := strconv.ParseFloat(cpuStr, 64); err == nil {
						cpuStr = cpuStr + "%"
					}
				}

				processes = append(processes, ProcessItem{
					PID:     pid,
					User:    user,
					CPU:     cpuStr,
					Mem:     memStr,
					Command: cmdStr,
				})
			}
		}

		return ContainerTopLoadedMsg{Processes: processes}
	}
}

func (d *DockerService) KillContainerProcessCmd(containerID, pid string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		execCfg := types.ExecConfig{
			Cmd: []string{"kill", "-9", pid},
		}
		execID, err := d.cli.ContainerExecCreate(ctx, containerID, execCfg)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to create kill exec: %w", err)}
		}

		err = d.cli.ContainerExecStart(ctx, execID.ID, types.ExecStartCheck{})
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to start kill exec: %w", err)}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Killed process %s in container", pid)}
	}
}

func (d *DockerService) FetchLocalFilesCmd(pathStr string) tea.Cmd {
	return func() tea.Msg {
		absPath, err := filepath.Abs(pathStr)
		if err != nil {
			absPath = pathStr
		}

		entries, err := os.ReadDir(absPath)
		if err != nil {
			return LocalFilesLoadedMsg{Err: err}
		}

		var files []FileItem
		files = append(files, FileItem{Name: "..", IsDir: true, Mode: "drwxr-xr-x"})

		for _, entry := range entries {
			info, err := entry.Info()
			if err != nil {
				continue
			}

			files = append(files, FileItem{
				Name:    entry.Name(),
				Size:    info.Size(),
				IsDir:   entry.IsDir(),
				Mode:    info.Mode().String(),
				ModTime: info.ModTime(),
			})
		}

		return LocalFilesLoadedMsg{Path: absPath, Files: files}
	}
}

func (d *DockerService) FetchContainerFilesCmd(id, pathStr string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		cleanPath := filepath.Clean(pathStr)
		if cleanPath == "" {
			cleanPath = "/"
		}

		reader, _, err := d.cli.CopyFromContainer(ctx, id, cleanPath)
		if err != nil {
			return ContainerFilesLoadedMsg{Err: err}
		}
		defer reader.Close()

		tarReader := tar.NewReader(reader)
		var files []FileItem
		if cleanPath != "/" {
			files = append(files, FileItem{Name: "..", IsDir: true, Mode: "drwxr-xr-x"})
		}

		for {
			header, err := tarReader.Next()
			if err == io.EOF || err != nil {
				break
			}

			rel := strings.TrimPrefix(header.Name, "./")
			rel = strings.TrimPrefix(rel, filepath.Base(cleanPath))
			rel = strings.TrimPrefix(rel, "/")

			if rel == "" || rel == "." {
				continue
			}

			parts := strings.Split(rel, "/")
			if len(parts) > 1 && parts[1] != "" {
				continue
			}

			files = append(files, FileItem{
				Name:    parts[0],
				Size:    header.Size,
				IsDir:   header.Typeflag == tar.TypeDir,
				Mode:    fmt.Sprintf("%o", header.Mode),
				ModTime: header.ModTime,
			})
		}

		return ContainerFilesLoadedMsg{Path: cleanPath, Files: files}
	}
}

func (d *DockerService) ReadFileContentCmd(filePath string, isContainer bool, containerID string) tea.Cmd {
	return func() tea.Msg {
		if !isContainer {
			data, err := os.ReadFile(filePath)
			if err != nil {
				return FileContentLoadedMsg{Err: err}
			}
			return FileContentLoadedMsg{FilePath: filePath, Content: string(data), IsContainer: false}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		reader, _, err := d.cli.CopyFromContainer(ctx, containerID, filePath)
		if err != nil {
			return FileContentLoadedMsg{Err: err}
		}
		defer reader.Close()

		tarReader := tar.NewReader(reader)
		for {
			header, err := tarReader.Next()
			if err == io.EOF || err != nil {
				break
			}
			if header.Typeflag == tar.TypeReg {
				var buf bytes.Buffer
				if _, err := io.Copy(&buf, tarReader); err != nil {
					return FileContentLoadedMsg{Err: err}
				}
				return FileContentLoadedMsg{FilePath: filePath, Content: buf.String(), IsContainer: true}
			}
		}
		return FileContentLoadedMsg{Err: fmt.Errorf("file not found in container")}
	}
}

func (d *DockerService) SaveFileContentCmd(filePath string, content string, isContainer bool, containerID string) tea.Cmd {
	return func() tea.Msg {
		if !isContainer {
			err := os.WriteFile(filePath, []byte(content), 0644)
			if err != nil {
				return ActionResultMsg{Err: err}
			}
			return ActionResultMsg{Message: "Local file saved successfully"}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		hdr := &tar.Header{
			Name: filepath.Base(filePath),
			Mode: 0644,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return ActionResultMsg{Err: err}
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			return ActionResultMsg{Err: err}
		}
		tw.Close()

		destDir := filepath.Dir(filePath)
		err := d.cli.CopyToContainer(ctx, containerID, destDir, &buf, types.CopyToContainerOptions{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: "Container file updated successfully"}
	}
}

func (d *DockerService) DownloadFromContainerCmd(id, containerPath, localDir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		reader, _, err := d.cli.CopyFromContainer(ctx, id, containerPath)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed copy from container: %w", err)}
		}
		defer reader.Close()

		tarReader := tar.NewReader(reader)
		for {
			header, err := tarReader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return ActionResultMsg{Err: err}
			}

			target := filepath.Join(localDir, header.Name)
			switch header.Typeflag {
			case tar.TypeDir:
				if err := os.MkdirAll(target, 0755); err != nil {
					return ActionResultMsg{Err: err}
				}
			case tar.TypeReg:
				baseDir := filepath.Dir(target)
				if err := os.MkdirAll(baseDir, 0755); err != nil {
					return ActionResultMsg{Err: err}
				}
				outFile, err := os.Create(target)
				if err != nil {
					return ActionResultMsg{Err: err}
				}
				if _, err := io.Copy(outFile, tarReader); err != nil {
					outFile.Close()
					return ActionResultMsg{Err: err}
				}
				outFile.Close()
			}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Downloaded %s to %s", containerPath, localDir)}
	}
}

func (d *DockerService) UploadToContainerCmd(id, localFile, containerDir string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		info, err := os.Stat(localFile)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("local path error: %w", err)}
		}

		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)

		if info.IsDir() {
			err = filepath.Walk(localFile, func(path string, fi os.FileInfo, err error) error {
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(filepath.Dir(localFile), path)
				if err != nil {
					return err
				}
				hdr, err := tar.FileInfoHeader(fi, fi.Name())
				if err != nil {
					return err
				}
				hdr.Name = rel
				if err := tw.WriteHeader(hdr); err != nil {
					return err
				}
				if !fi.IsDir() {
					f, err := os.Open(path)
					if err != nil {
						return err
					}
					defer f.Close()
					_, err = io.Copy(tw, f)
					return err
				}
				return nil
			})
		} else {
			hdr, err := tar.FileInfoHeader(info, info.Name())
			if err == nil {
				hdr.Name = filepath.Base(localFile)
				err = tw.WriteHeader(hdr)
				if err == nil {
					f, openErr := os.Open(localFile)
					if openErr == nil {
						_, err = io.Copy(tw, f)
						f.Close()
					}
				}
			}
		}

		tw.Close()
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("tar build failed: %w", err)}
		}

		err = d.cli.CopyToContainer(ctx, id, containerDir, &buf, types.CopyToContainerOptions{})
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("upload failed: %w", err)}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Uploaded %s to %s", localFile, containerDir)}
	}
}

func (d *DockerService) DeleteLocalPathCmd(path string) tea.Cmd {
	return func() tea.Msg {
		err := os.RemoveAll(path)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Deleted local path: %s", path)}
	}
}

func (d *DockerService) DeleteContainerPathCmd(containerID, path string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		execCfg := types.ExecConfig{
			Cmd: []string{"rm", "-rf", path},
		}
		execID, err := d.cli.ContainerExecCreate(ctx, containerID, execCfg)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		err = d.cli.ContainerExecStart(ctx, execID.ID, types.ExecStartCheck{})
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Deleted container path: %s", path)}
	}
}

func (d *DockerService) RenameLocalPathCmd(oldPath, newName string) tea.Cmd {
	return func() tea.Msg {
		newPath := filepath.Join(filepath.Dir(oldPath), newName)
		err := os.Rename(oldPath, newPath)
		if err != nil {
			return ActionResultMsg{Err: err}
		}
		return ActionResultMsg{Message: fmt.Sprintf("Renamed to %s", newName)}
	}
}

func (d *DockerService) InspectObjectCmd(title, objType, id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()

		var data interface{}
		var err error

		switch objType {
		case "container":
			data, err = d.cli.ContainerInspect(ctx, id)
		case "image":
			data, _, err = d.cli.ImageInspectWithRaw(ctx, id)
		case "network":
			data, err = d.cli.NetworkInspect(ctx, id, types.NetworkInspectOptions{})
		case "volume":
			data, err = d.cli.VolumeInspect(ctx, id)
		}

		if err != nil {
			return InspectLoadedMsg{Err: err}
		}

		jsonBytes, err := json.MarshalIndent(data, "", "  ")
		if err != nil {
			return InspectLoadedMsg{Err: err}
		}

		return InspectLoadedMsg{Title: title, Content: string(jsonBytes)}
	}
}

func (d *DockerService) StartContainerCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := d.cli.ContainerStart(ctx, id, container.StartOptions{}); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to start container: %w", err)}
		}
		return ActionResultMsg{Message: "Container started successfully"}
	}
}

func (d *DockerService) StopContainerCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		timeout := 10
		stopOpts := container.StopOptions{Timeout: &timeout}
		if err := d.cli.ContainerStop(ctx, id, stopOpts); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to stop container: %w", err)}
		}
		return ActionResultMsg{Message: "Container stopped successfully"}
	}
}

func (d *DockerService) RemoveContainerCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		opts := container.RemoveOptions{Force: true, RemoveVolumes: true}
		if err := d.cli.ContainerRemove(ctx, id, opts); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to remove container: %w", err)}
		}
		return ActionResultMsg{Message: "Container removed successfully"}
	}
}

func (d *DockerService) RemoveImageCmd(id string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		opts := types.ImageRemoveOptions{Force: true, PruneChildren: true}
		if _, err := d.cli.ImageRemove(ctx, id, opts); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to remove image: %w", err)}
		}
		return ActionResultMsg{Message: "Image removed successfully"}
	}
}

func (d *DockerService) RemoveVolumeCmd(name string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := d.cli.VolumeRemove(ctx, name, true); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to remove volume: %w", err)}
		}
		return ActionResultMsg{Message: "Volume removed successfully"}
	}
}

func (d *DockerService) PruneSystemCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		pruneFilters := filters.NewArgs()
		report, err := d.cli.ContainersPrune(ctx, pruneFilters)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to prune containers: %w", err)}
		}

		_, _ = d.cli.NetworksPrune(ctx, pruneFilters)
		_, _ = d.cli.VolumesPrune(ctx, pruneFilters)
		_, _ = d.cli.ImagesPrune(ctx, pruneFilters)

		return ActionResultMsg{Message: fmt.Sprintf("Pruned %d containers, reclaimed %s", len(report.ContainersDeleted), units.HumanSize(float64(report.SpaceReclaimed)))}
	}
}

func (d *DockerService) PullImageCmd(form PullImageForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()

		out, err := d.cli.ImagePull(ctx, form.ImageName, types.ImagePullOptions{})
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to pull image: %w", err)}
		}
		defer out.Close()
		_, _ = io.Copy(io.Discard, out)

		return ActionResultMsg{Message: fmt.Sprintf("Image %s pulled successfully", form.ImageName)}
	}
}

func (d *DockerService) RunContainerCmd(form RunContainerForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		config := &container.Config{
			Image: form.ImageName,
		}

		if form.EnvVars != "" {
			config.Env = strings.Split(form.EnvVars, ",")
		}

		hostConfig := &container.HostConfig{}

		if form.PortBindings != "" {
			parts := strings.Split(form.PortBindings, ":")
			if len(parts) == 2 {
				hostPort := parts[0]
				containerPort := nat.Port(parts[1] + "/tcp")
				config.ExposedPorts = nat.PortSet{
					containerPort: struct{}{},
				}
				hostConfig.PortBindings = nat.PortMap{
					containerPort: []nat.PortBinding{
						{HostIP: "0.0.0.0", HostPort: hostPort},
					},
				}
			}
		}

		if form.VolumeMount != "" {
			hostConfig.Binds = []string{form.VolumeMount}
		}

		resp, err := d.cli.ContainerCreate(ctx, config, hostConfig, nil, nil, form.ContainerName)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to create container: %w", err)}
		}

		if err := d.cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("container created but failed to start: %w", err)}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Container %s started", resp.ID[:12])}
	}
}

func (d *DockerService) CreateNetworkCmd(form CreateNetworkForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		driver := form.Driver
		if driver == "" {
			driver = "bridge"
		}

		options := types.NetworkCreate{
			Driver: driver,
		}

		if form.Subnet != "" {
			options.IPAM = &network.IPAM{
				Config: []network.IPAMConfig{
					{Subnet: form.Subnet},
				},
			}
		}

		res, err := d.cli.NetworkCreate(ctx, form.Name, options)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to create network: %w", err)}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Network %s created (%s)", form.Name, res.ID[:12])}
	}
}

func (d *DockerService) CreateVolumeCmd(form CreateVolumeForm) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		driver := form.Driver
		if driver == "" {
			driver = "local"
		}

		options := volume.CreateOptions{
			Name:   form.Name,
			Driver: driver,
		}

		v, err := d.cli.VolumeCreate(ctx, options)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to create volume: %w", err)}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Volume %s created", v.Name)}
	}
}

func (d *DockerService) UpdateContainerLimitsCmd(form LimitsForm, totalRAM uint64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		memBytes, err := ParseMemoryBytes(form.MemoryInput, totalRAM)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		nanoCPUs, err := ParseNanoCPUs(form.CPUInput)
		if err != nil {
			return ActionResultMsg{Err: err}
		}

		updateConfig := container.UpdateConfig{
			Resources: container.Resources{
				Memory:   memBytes,
				NanoCPUs: nanoCPUs,
			},
		}

		_, err = d.cli.ContainerUpdate(ctx, form.ContainerID, updateConfig)
		if err != nil {
			return ActionResultMsg{Err: fmt.Errorf("failed to update resource limits: %w", err)}
		}

		TrackModifiedContainer(form.ContainerID)

		return ActionResultMsg{Message: fmt.Sprintf("Resource limits updated for %s", form.ContainerName)}
	}
}

func (d *DockerService) ScaleComposeServiceCmd(form ScaleComposeForm) tea.Cmd {
	return func() tea.Msg {
		cmd := exec.Command("docker", "compose", "-p", form.StackName, "up", "-d", "--scale", fmt.Sprintf("%s=%s", form.ServiceName, form.Replicas))
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out

		if err := cmd.Run(); err != nil {
			return ActionResultMsg{Err: fmt.Errorf("docker compose scale failed: %w: %s", err, out.String())}
		}

		return ActionResultMsg{Message: fmt.Sprintf("Scaled %s in stack %s to %s replicas", form.ServiceName, form.StackName, form.Replicas)}
	}
}

func (d *DockerService) ExecContainerTTYCmd(containerID string) tea.Cmd {
	c := exec.Command("docker", "exec", "-it", containerID, "/bin/sh")
	return tea.ExecProcess(c, func(err error) tea.Msg {
		if err != nil {
			c2 := exec.Command("docker", "exec", "-it", containerID, "sh")
			_ = c2.Run()
		}
		return ActionResultMsg{Message: "Exited container shell"}
	})
}

func ParseMemoryBytes(input string, totalRAM uint64) (int64, error) {
	input = strings.TrimSpace(strings.ToUpper(input))
	if input == "" {
		return 0, nil
	}

	if strings.HasSuffix(input, "%") {
		pctStr := strings.TrimSuffix(input, "%")
		pct, err := strconv.ParseFloat(pctStr, 64)
		if err != nil || pct < 0 || pct > 100 {
			return 0, fmt.Errorf("invalid percentage: %s", input)
		}
		if totalRAM == 0 {
			totalRAM = 8 * 1024 * 1024 * 1024
		}
		return int64(float64(totalRAM) * (pct / 100.0)), nil
	}

	unitsMap := map[string]int64{
		"KB": 1024,
		"MB": 1024 * 1024,
		"GB": 1024 * 1024 * 1024,
		"K":  1024,
		"M":  1024 * 1024,
		"G":  1024 * 1024 * 1024,
		"B":  1,
	}

	for suffix, multiplier := range unitsMap {
		if strings.HasSuffix(input, suffix) {
			numStr := strings.TrimSpace(strings.TrimSuffix(input, suffix))
			num, err := strconv.ParseFloat(numStr, 64)
			if err != nil || num < 0 {
				return 0, fmt.Errorf("invalid size number: %s", input)
			}
			return int64(num * float64(multiplier)), nil
		}
	}

	num, err := strconv.ParseInt(input, 10, 64)
	if err == nil && num >= 0 {
		return num * 1024 * 1024, nil
	}

	return 0, fmt.Errorf("unrecognized memory format: %s", input)
}

func ParseNanoCPUs(input string) (int64, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return 0, nil
	}

	if strings.HasSuffix(input, "%") {
		pctStr := strings.TrimSuffix(input, "%")
		pct, err := strconv.ParseFloat(pctStr, 64)
		if err != nil || pct < 0 {
			return 0, fmt.Errorf("invalid cpu percentage: %s", input)
		}
		return int64((pct / 100.0) * 1e9), nil
	}

	cpus, err := strconv.ParseFloat(input, 64)
	if err != nil || cpus < 0 {
		return 0, fmt.Errorf("invalid cpu input: %s", input)
	}
	return int64(cpus * 1e9), nil
}
