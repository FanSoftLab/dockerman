package docker

import "dockerman/internal/domain"

import (
	"bytes"
	"context"
	"fmt"
	"github.com/docker/docker/api/types/network"
	"os/exec"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// ConnectivityMsg carries the results of a network connectivity probe.
type ConnectivityMsg struct {
	Network string
	Source  string
	Results []domain.NetworkConnectivityResult
	Err     error
}

// connTarget is one container reachable on the inspected network.
type connTarget struct {
	name    string
	ip      string
	ports   []int
	running bool
}

// NetworkConnectivityCmd probes reachability between containers on a network.
//
// The host cannot reach container IPs on a user-defined bridge, so every probe
// runs *inside* a source container. srcContainer picks that container; when it
// is empty a running container attached to the network is chosen automatically.
// DNS is checked with `getent hosts`, and the gateway plus a public address are
// probed so "container is down" can be told apart from "network is broken".
func (d *DockerService) NetworkConnectivityCmd(networkName, srcContainer string) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return ConnectivityMsg{Network: networkName, Err: err}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		net, err := d.cli.NetworkInspect(ctx, networkName, NetworkInspectOptions{})
		if err != nil {
			return ConnectivityMsg{Network: networkName, Err: fmt.Errorf("failed to inspect network %s: %w", networkName, err)}
		}

		targets := d.connectivityTargets(ctx, net, networkName)
		src := srcContainer
		if src == "" {
			for _, t := range targets {
				if t.running {
					src = t.name
					break
				}
			}
		}

		if src == "" {
			// Degrade gracefully: report why nothing could be probed instead of
			// returning an error that hides the network details.
			return ConnectivityMsg{
				Network: networkName,
				Results: []domain.NetworkConnectivityResult{{
					Target: "no probe source",
					Kind:   "host",
					OK:     false,
					Err:    "no running container is attached to this network, so probes cannot run from inside it",
				}},
			}
		}

		var results []domain.NetworkConnectivityResult

		for _, t := range targets {
			if t.name == src {
				continue
			}
			// DNS: container-name resolution only works on user-defined networks.
			ok, out := execInContainer(src, fmt.Sprintf("getent hosts %s", ShellQuote(t.name)))
			results = append(results, domain.NetworkConnectivityResult{
				Target:  t.name,
				Address: t.ip,
				Kind:    "dns",
				OK:      ok && strings.Contains(out, t.ip),
				Err:     dnsErr(ok, out, t.ip),
			})

			if !t.running {
				results = append(results, domain.NetworkConnectivityResult{
					Target: t.name, Address: t.ip, Kind: "tcp", OK: false,
					Err: "container is not running",
				})
				continue
			}
			if len(t.ports) == 0 {
				results = append(results, domain.NetworkConnectivityResult{
					Target: t.name, Address: t.ip, Kind: "tcp", OK: false,
					Err: "no exposed ports to probe",
				})
				continue
			}
			for _, port := range t.ports {
				pok, pout := execInContainer(src, TcpProbeScript(t.ip, port))
				results = append(results, domain.NetworkConnectivityResult{
					Target:  fmt.Sprintf("%s (%s:%d)", t.name, t.ip, port),
					Address: fmt.Sprintf("%s:%d", t.ip, port),
					Kind:    "tcp",
					OK:      pok,
					Err:     trimErr(pout, pok),
				})
			}
		}

		// Gateway reachability distinguishes a broken bridge from a dead peer.
		for _, cfg := range net.IPAM.Config {
			if cfg.Gateway == "" {
				continue
			}
			ok, out := execInContainer(src, pingProbeScript(cfg.Gateway))
			results = append(results, domain.NetworkConnectivityResult{
				Target: "gateway " + cfg.Gateway, Address: cfg.Gateway, Kind: "gateway",
				OK: ok, Err: trimErr(out, ok),
			})
			break
		}

		// Egress check (skipped implicitly for internal networks, which fail).
		ok, out := execInContainer(src, TcpProbeScript("1.1.1.1", 53))
		results = append(results, domain.NetworkConnectivityResult{
			Target: "internet (1.1.1.1:53)", Address: "1.1.1.1:53", Kind: "internet",
			OK: ok, Err: trimErr(out, ok),
		})

		return ConnectivityMsg{Network: networkName, Source: src, Results: results}
	}
}

// connectivityTargets resolves every container attached to the network to a
// name, IP and the set of ports worth probing.
func (d *DockerService) connectivityTargets(ctx context.Context, net network.Inspect, networkName string) []connTarget {
	var targets []connTarget
	for id := range net.Containers {
		c, cerr := d.cli.ContainerInspect(ctx, id)
		if cerr != nil {
			continue
		}
		ip := ""
		if c.NetworkSettings != nil {
			if n, ok := c.NetworkSettings.Networks[networkName]; ok && n != nil {
				ip = n.IPAddress
			}
			if ip == "" {
				for _, n := range c.NetworkSettings.Networks {
					if n != nil && n.IPAddress != "" {
						ip = n.IPAddress
						break
					}
				}
			}
		}
		if ip == "" {
			continue
		}
		var ports []int
		if c.NetworkSettings != nil {
			for p := range c.NetworkSettings.Ports {
				if p.Proto() == "tcp" {
					ports = append(ports, p.Int())
				}
			}
		}
		sort.Ints(ports)
		if len(ports) > 5 {
			// Keep the probe bounded; each port costs a docker exec round-trip.
			ports = ports[:5]
		}
		running := c.State != nil && c.State.Running
		targets = append(targets, connTarget{
			name:    strings.TrimPrefix(c.Name, "/"),
			ip:      ip,
			ports:   ports,
			running: running,
		})
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].name < targets[j].name })
	return targets
}

// tcpProbeScript builds a portable TCP reachability one-liner. bash's /dev/tcp
// is the roadmap's primary mechanism, but busybox `sh` lacks it, so nc and
// wget are tried as well. Exit status 0 means "reachable".
// validProbeHost restricts interpolated probe targets to IP/hostname
// characters. Today callers pass Docker-inspected IPs or constants, but the
// value reaches a shell inside a container — keep this guard so a future
// caller can never turn it into command injection.
// security: sh -c interpolation is safe here because validProbeHost() allows
// only [A-Za-z0-9._:-] and rejects shell metacharacters.
func validProbeHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, r := range host {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '-' || r == ':':
		default:
			return false
		}
	}
	return true
}

// TcpProbeScript returns a portable shell snippet that attempts a TCP connect
// to ip:port using netcat, bash /dev/tcp, or wget. Returns "false" with a
// comment if the IP is invalid. The caller embeds this into a helper container
// exec so the probe runs inside the Docker network namespace.
func TcpProbeScript(ip string, port int) string {
	if !validProbeHost(ip) {
		return "false # invalid probe target"
	}
	return fmt.Sprintf(
		"if command -v nc >/dev/null 2>&1; then nc -z -w 3 %[1]s %[2]d; "+
			"elif command -v bash >/dev/null 2>&1; then bash -c 'exec 3<>/dev/tcp/%[1]s/%[2]d' 2>/dev/null; "+
			"elif command -v wget >/dev/null 2>&1; then wget -q -T 3 -O /dev/null http://%[1]s:%[2]d/ 2>/dev/null || wget -q -T 3 -O /dev/null %[1]s:%[2]d 2>/dev/null; "+
			"else exec 3<>/dev/tcp/%[1]s/%[2]d; fi", ip, port)
}

// pingProbeScript checks L3 reachability, falling back to a TCP probe when the
// image has no ping (or lacks NET_RAW).
func pingProbeScript(ip string) string {
	if !validProbeHost(ip) {
		return "false # invalid probe target"
	}
	return fmt.Sprintf("if command -v ping >/dev/null 2>&1; then ping -c 1 -W 3 %[1]s >/dev/null 2>&1; else %[2]s; fi",
		ip, TcpProbeScript(ip, 53))
}

// execInContainer runs a shell command inside a container and returns success
// plus combined output (used for connectivity probes).
func execInContainer(containerName, script string) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "docker", "exec", containerName, "sh", "-c", script)
	var buf bytes.Buffer
	c.Stdout = &buf
	c.Stderr = &buf
	err := c.Run()
	return err == nil, buf.String()
}

// dnsErr explains a failed DNS probe.
func dnsErr(ok bool, out, wantIP string) string {
	if !ok {
		return trimErr(out, ok)
	}
	if !strings.Contains(out, wantIP) {
		return "resolved to a different address than " + wantIP
	}
	return ""
}

func trimErr(out string, ok bool) string {
	if ok {
		return ""
	}
	o := strings.TrimSpace(out)
	if o == "" {
		return "connection failed"
	}
	if len(o) > 120 {
		return o[:120]
	}
	return o
}
