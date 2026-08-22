package docker

import "dockerman/internal/domain"

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbletea"
)

// ResourceSampleMsg carries a single point-in-time resource measurement.
type ResourceSampleMsg struct {
	Sample domain.ResourceSample
	Err    error
}

// ResourceSampleCmd samples host + Docker aggregate resource usage. CPU is
// derived from /proc/stat deltas across a short window; memory from
// /proc/meminfo. Docker aggregate is taken from the last AllContainerStats
// fetch the model already holds (passed in).
func (d *DockerService) ResourceSampleCmd() tea.Cmd {
	return func() tea.Msg {
		cpu := hostCPUUsage()
		memPct, _ := hostMemUsagePct()
		rx, tx := hostNetCounters()
		return ResourceSampleMsg{
			Sample: domain.ResourceSample{
				Time:  time.Now(),
				CPU:   cpu,
				Mem:   memPct,
				NetRx: rx,
				NetTx: tx,
			},
		}
	}
}

// hostNetCounters returns the host's cumulative rx/tx byte counters, which the
// resource history turns into a throughput series (2.4).
func hostNetCounters() (rx, tx uint64) {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	return ParseProcNetDev(string(data))
}

// virtualNetPrefixes are the interface families skipped when summing host
// traffic: loopback and Docker's own bridges/veth pairs, which would otherwise
// count container traffic two or three times.
var virtualNetPrefixes = []string{"lo", "veth", "br-", "docker", "virbr"}

// parseProcNetDev sums the receive/transmit byte columns of /proc/net/dev over
// the physical interfaces.
func ParseProcNetDev(content string) (rx, tx uint64) {
	for _, line := range strings.Split(content, "\n") {
		name, rest, found := strings.Cut(line, ":")
		if !found {
			continue // the two header lines carry no colon
		}
		name = strings.TrimSpace(name)
		skip := false
		for _, p := range virtualNetPrefixes {
			if name == p || strings.HasPrefix(name, p) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		r, _ := strconv.ParseUint(fields[0], 10, 64)
		t, _ := strconv.ParseUint(fields[8], 10, 64)
		rx += r
		tx += t
	}
	return rx, tx
}

// hostCPUUsage returns the host CPU usage percentage between two /proc/stat
// samples over a ~250ms window.
func hostCPUUsage() float64 {
	read := func() (idle, total uint64) {
		f, err := os.Open("/proc/stat")
		if err != nil {
			return 0, 0
		}
		defer closeWithLog(f)
		sc := bufio.NewScanner(f)
		if sc.Scan() {
			fields := strings.Fields(sc.Text())
			for i, v := range fields {
				if i == 0 {
					continue
				}
				n, _ := strconv.ParseUint(v, 10, 64)
				total += n
				if i == 4 { // idle
					idle = n
				}
			}
		}
		return idle, total
	}
	i1, t1 := read()
	time.Sleep(250 * time.Millisecond)
	i2, t2 := read()
	if t2 == t1 {
		return 0
	}
	idleDelta := float64(i2 - i1)
	totalDelta := float64(t2 - t1)
	return (1 - idleDelta/totalDelta) * 100
}

// hostMemUsagePct returns the host memory usage percentage and used bytes.
func hostMemUsagePct() (float64, uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer closeWithLog(f)
	var total, available uint64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "MemTotal:"):
			total = meminfoVal(line)
		case strings.HasPrefix(line, "MemAvailable:"):
			available = meminfoVal(line)
		}
	}
	if total == 0 {
		return 0, 0
	}
	used := total - available
	return float64(used) / float64(total) * 100, used
}

func meminfoVal(line string) uint64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	n, _ := strconv.ParseUint(fields[1], 10, 64)
	return n * 1024 // kB -> bytes
}
