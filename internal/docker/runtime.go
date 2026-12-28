// runtime.go — container-engine abstraction (Docker vs Podman).
//
// Detection order:
//  1. DOCKERMAN_ENGINE=docker|podman (explicit override)
//  2. DOCKER_HOST already set → probe which engine answers
//  3. Prefer docker.sock, then user/system Podman sockets
//  4. Fall back to whichever of `docker` / `podman` is on PATH
//
// All external CLI invocations go through CLI() / CommandContext so the rest
// of the package stays engine-agnostic. Compose labels accept both the
// Docker Compose and Podman Compose key sets.

package docker

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/docker/docker/client"
)

// Engine identifies the container runtime dockerman is talking to.
type Engine int

const (
	EngineUnknown Engine = iota
	EngineDocker
	EnginePodman
)

func (e Engine) String() string {
	switch e {
	case EngineDocker:
		return "docker"
	case EnginePodman:
		return "podman"
	default:
		return "unknown"
	}
}

var (
	runtimeOnce   sync.Once
	runtimeEngine Engine
	runtimeCLI    string // binary name: "docker" or "podman"
	runtimeHostMu sync.RWMutex
	runtimeHost   string // DOCKER_HOST used for the SDK client (may be empty = default)

	// buildxProbe is resolved once: SupportsBuildx used to exec
	// `docker buildx version` on every Caps()/hubGroups() call (every UI
	// frame). After a heavy `system prune` the daemon is busy, those probes
	// block the event loop, and subsequent Actions Hub keys appear dead.
	buildxOnce sync.Once
	buildxOK   bool
)

// DetectRuntime resolves the engine once and caches the result.
func DetectRuntime() Engine {
	runtimeOnce.Do(func() {
		runtimeEngine, runtimeCLI, runtimeHost = detectRuntime()
	})
	return runtimeEngine
}

// CLI returns the engine CLI binary name ("docker" or "podman").
func CLI() string {
	DetectRuntime()
	if runtimeCLI == "" {
		return "docker"
	}
	return runtimeCLI
}

// RuntimeHost returns the DOCKER_HOST value that should be used for the SDK
// client, or empty when the default socket is fine.
func RuntimeHost() string {
	DetectRuntime()
	runtimeHostMu.RLock()
	defer runtimeHostMu.RUnlock()
	return runtimeHost
}

func setRuntimeHost(host string) {
	DetectRuntime()
	runtimeHostMu.Lock()
	runtimeHost = host
	runtimeHostMu.Unlock()
}

// IsPodman reports whether the active engine is Podman.
func IsPodman() bool {
	return DetectRuntime() == EnginePodman
}

// SupportsBuildx is true only when the active CLI exposes a working buildx plugin.
// Result is cached after the first probe — this is called from render paths
// (hubGroups, storageCategories, Caps) and must never exec per frame.
func SupportsBuildx() bool {
	if IsPodman() {
		return false
	}
	buildxOnce.Do(func() {
		// Use Command so DOCKER_HOST matches the SDK daemon.
		buildxOK = Command("buildx", "version").Run() == nil
	})
	return buildxOK
}

// SupportsSwarm is true only for Docker Engine (Podman has no Swarm mode).
func SupportsSwarm() bool {
	return !IsPodman()
}

// SupportsDockerContexts is true when the `docker context` CLI is meaningful.
// Podman does not implement Docker contexts the same way.
func SupportsDockerContexts() bool {
	return !IsPodman()
}

// EngineCaps describes features available on the active runtime.
type EngineCaps struct {
	Engine   Engine
	Buildx   bool
	Swarm    bool
	Contexts bool
	Compose  bool // engine CLI has a working "compose" subcommand (best-effort)
}

// Caps returns capability flags for the active engine. Cheap: DetectRuntime and
// SupportsBuildx are memoized; never spawns a process on the hot path.
func Caps() EngineCaps {
	DetectRuntime()
	return EngineCaps{
		Engine:   DetectRuntime(),
		Buildx:   SupportsBuildx(),
		Swarm:    SupportsSwarm(),
		Contexts: SupportsDockerContexts(),
		Compose:  true, // assumed; failures surface as action errors
	}
}

// UnsupportedMsg returns a user-facing explanation when a feature is missing
// on the current engine.
func UnsupportedMsg(feature string) string {
	eng := DetectRuntime().String()
	switch feature {
	case "buildx", "build-cache", "build cache":
		return fmt.Sprintf("Build cache (buildx) is not available on %s — use Docker Engine for this action.", eng)
	case "swarm":
		return fmt.Sprintf("Docker Swarm is not available on %s.", eng)
	case "context", "contexts":
		return fmt.Sprintf("Docker contexts are not available on %s.", eng)
	default:
		return fmt.Sprintf("%s is not supported on %s.", feature, eng)
	}
}

// ErrUnsupported returns an error suitable for ActionResultMsg.Err.
func ErrUnsupported(feature string) error {
	return fmt.Errorf("%s", UnsupportedMsg(feature))
}

// CommandContext builds an *exec.Cmd for the active engine CLI.
// DOCKER_HOST is injected so CLI prune/df hit the same daemon as the SDK
// client (rootless sockets, remote hosts, DOCKERMAN_ENGINE overrides).
func CommandContext(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, CLI(), args...)
	cmd.Env = engineCLIEnv()
	return interruptible(cmd)
}

// Command builds an *exec.Cmd without a context.
func Command(args ...string) *exec.Cmd {
	cmd := exec.Command(CLI(), args...)
	cmd.Env = engineCLIEnv()
	return cmd
}

// engineCLIEnv returns os.Environ() with DOCKER_HOST set to RuntimeHost when
// the SDK is bound to a non-default socket/host. Without this, `docker
// builder prune` and `docker system df` can talk to a different engine than
// the one the UI shows stats for — so actions appear to "do nothing".
func engineCLIEnv() []string {
	env := os.Environ()
	host := RuntimeHost()
	if host == "" {
		return env
	}
	// Replace any existing DOCKER_HOST; append if absent.
	out := make([]string, 0, len(env)+1)
	found := false
	for _, e := range env {
		if strings.HasPrefix(e, "DOCKER_HOST=") {
			out = append(out, "DOCKER_HOST="+host)
			found = true
			continue
		}
		out = append(out, e)
	}
	if !found {
		out = append(out, "DOCKER_HOST="+host)
	}
	return out
}

// ComposeArgs prefixes the compose subcommand. Both Docker Compose v2 and
// Podman Compose accept `compose` as a subcommand of the engine binary.
func ComposeArgs(extra ...string) []string {
	return append([]string{"compose"}, extra...)
}

// composeProjectFromLabels returns the compose project name from container labels,
// accepting Docker Compose and Podman Compose key variants.
func composeProjectFromLabels(labels map[string]string) string {
	if labels == nil {
		return ""
	}
	for _, k := range []string{
		"com.docker.compose.project",
		"io.podman.compose.project",
		"io.compose.project",
	} {
		if v := strings.TrimSpace(labels[k]); v != "" {
			return v
		}
	}
	return ""
}

// composeServiceFromLabels returns the service name from container labels.
func composeServiceFromLabels(labels map[string]string) string {
	if labels == nil {
		return ""
	}
	for _, k := range []string{
		"com.docker.compose.service",
		"io.podman.compose.service",
		"io.compose.service",
	} {
		if v := strings.TrimSpace(labels[k]); v != "" {
			return v
		}
	}
	return ""
}

// composeConfigFilesLabel returns the compose config_files label value.
func composeConfigFilesLabel(labels map[string]string) string {
	if labels == nil {
		return ""
	}
	for _, k := range []string{
		"com.docker.compose.project.config_files",
		"io.podman.compose.project.config_files",
		"io.compose.project.config_files",
	} {
		if v := strings.TrimSpace(labels[k]); v != "" {
			return v
		}
	}
	return ""
}

// composeWorkingDirLabel returns the compose working_dir label value.
func composeWorkingDirLabel(labels map[string]string) string {
	if labels == nil {
		return ""
	}
	for _, k := range []string{
		"com.docker.compose.project.working_dir",
		"io.podman.compose.project.working_dir",
		"io.compose.project.working_dir",
	} {
		if v := strings.TrimSpace(labels[k]); v != "" {
			return v
		}
	}
	return ""
}

func detectRuntime() (Engine, string, string) {
	// 1. Explicit override
	switch strings.ToLower(strings.TrimSpace(os.Getenv("DOCKERMAN_ENGINE"))) {
	case "podman":
		host := os.Getenv("DOCKER_HOST")
		if host == "" {
			if s := firstExistingSocket(podmanSocketCandidates()); s != "" {
				host = "unix://" + s
			}
		}
		return EnginePodman, preferredCLI(EnginePodman), host
	case "docker":
		return EngineDocker, preferredCLI(EngineDocker), os.Getenv("DOCKER_HOST")
	}

	// 2. DOCKER_HOST already set — probe the engine
	if host := os.Getenv("DOCKER_HOST"); host != "" {
		eng, cli := probeEngine(host)
		return eng, cli, host
	}

	// 3. Prefer Docker socket, then Podman sockets
	if s := firstExistingSocket(dockerSocketCandidates()); s != "" {
		host := "unix://" + s
		eng, cli := probeEngine(host)
		if eng == EngineUnknown {
			eng, cli = EngineDocker, preferredCLI(EngineDocker)
		}
		return eng, cli, host
	}
	if s := firstExistingSocket(podmanSocketCandidates()); s != "" {
		host := "unix://" + s
		eng, cli := probeEngine(host)
		if eng == EngineUnknown {
			eng, cli = EnginePodman, preferredCLI(EnginePodman)
		}
		return eng, cli, host
	}

	// 4. PATH-based fallback
	if _, err := exec.LookPath("docker"); err == nil {
		return EngineDocker, "docker", ""
	}
	if _, err := exec.LookPath("podman"); err == nil {
		host := ""
		if s := firstExistingSocket(podmanSocketCandidates()); s != "" {
			host = "unix://" + s
		}
		return EnginePodman, "podman", host
	}

	return EngineDocker, "docker", ""
}

func preferredCLI(e Engine) string {
	if e == EnginePodman {
		if _, err := exec.LookPath("podman"); err == nil {
			return "podman"
		}
		if _, err := exec.LookPath("docker"); err == nil {
			return "docker" // podman-docker shim
		}
		return "podman"
	}
	if _, err := exec.LookPath("docker"); err == nil {
		return "docker"
	}
	if _, err := exec.LookPath("podman"); err == nil {
		return "podman"
	}
	return "docker"
}

func dockerSocketCandidates() []string {
	var out []string
	// System Docker sockets (rootful)
	out = append(out,
		"/var/run/docker.sock",
		"/run/docker.sock",
	)

	// Rootless Docker sockets
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		out = append(out, filepath.Join(xdg, "docker.sock"))
	}
	uid := os.Getuid()
	out = append(out,
		filepath.Join("/run/user", strconv.Itoa(uid), "docker.sock"),
	)

	// Legacy rootless Docker socket location
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = append(out, filepath.Join(home, ".docker", "run", "docker.sock"))
	}

	return out
}

func podmanSocketCandidates() []string {
	var out []string
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		out = append(out, filepath.Join(xdg, "podman", "podman.sock"))
	}
	uid := os.Getuid()
	out = append(out,
		filepath.Join("/run/user", strconv.Itoa(uid), "podman", "podman.sock"),
		"/run/podman/podman.sock",
		"/var/run/podman/podman.sock",
	)
	return out
}

func firstExistingSocket(paths []string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// probeEngine tries to open a short-lived client against host and classify it.
func probeEngine(host string) (Engine, string) {
	cli, err := client.NewClientWithOpts(client.WithHost(host), client.WithAPIVersionNegotiation())
	if err != nil {
		return EngineUnknown, preferredCLI(EngineDocker)
	}
	defer closeWithLog(cli)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	info, err := cli.Info(ctx)
	if err != nil {
		return EngineUnknown, preferredCLI(EngineDocker)
	}

	blob := strings.ToLower(info.Name + " " + info.OperatingSystem + " " + info.InitBinary + " " + info.Driver)
	if ver, err := cli.ServerVersion(ctx); err == nil {
		blob += " " + strings.ToLower(ver.Version+" "+ver.Platform.Name+" "+ver.APIVersion)
		for _, c := range ver.Components {
			blob += " " + strings.ToLower(c.Name+" "+c.Version)
		}
	}

	if strings.Contains(blob, "podman") {
		return EnginePodman, preferredCLI(EnginePodman)
	}
	return EngineDocker, preferredCLI(EngineDocker)
}

// EngineStatusLine is a short human-readable summary for the UI.
func EngineStatusLine() string {
	e := DetectRuntime()
	host := RuntimeHost()
	if host == "" {
		host = "default"
	}
	return fmt.Sprintf("%s · %s", e.String(), host)
}
