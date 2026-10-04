# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in Dockerman, please report it privately:

1. **Email**: security@nikolya.example.com (replace with actual contact)
2. **GitHub Security Advisories**: Use the "Report a vulnerability" tab on the repository

Do **not** open a public issue for security vulnerabilities.

We aim to respond within 72 hours and provide a fix timeline.

---

## Threat Model

Dockerman is a terminal-based Docker management tool that interacts with the Docker/Podman daemon via its API socket. The threat model considers:

### Assets
- **Daemon socket access** — Full control over containers, images, networks, volumes
- **Host filesystem** — Volume browse, backup/restore, container filesystem access
- **Secrets in containers** — Environment variables, mounted files, logs
- **User configuration** — `prefs.json` with cleanup policies, thresholds

### Trust Boundaries
```
┌─────────────────────────────────────────────────────────────┐
│                        User Terminal                          │
│  ┌─────────────────┐    ┌─────────────────────────────────┐  │
│  │  Dockerman TUI  │───▶│  Docker/Podman API (unix socket) │  │
│  │  (this process) │    │  (root/rootless daemon)          │  │
│  └─────────────────┘    └─────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────┘
```

### Assumptions
- User has legitimate access to the Docker/Podman socket
- Daemon is trusted (not compromised)
- Terminal emulator is trusted
- Host OS enforces standard Unix permissions

### Out of Scope
- Compromised daemon or host kernel
- Malicious terminal emulator
- Supply chain attacks on dependencies (mitigated via `govulncheck`)
- Physical access to unlocked terminal

---

## Security Controls

### 1. Tar-Slip Protection (Volume Restore)

**Location**: `internal/docker/volumes_archive_security.go`

When restoring a volume from a tar archive, Dockerman validates every entry before extraction:

```go
// Rejects entries with:
// - Absolute paths (/etc/passwd)
// - Path traversal (../)
// - Symlinks pointing outside volume root
// - Hard links to sensitive files
// - Device files, FIFOs, sockets
```

**Tests**: `internal/docker/volumes_archive_security_test.go` covers:
- Absolute path rejection
- Directory traversal (`../../etc/passwd`)
- Symlink escape attempts
- Nested archive bombs
- Unicode normalization attacks

### 2. File Permissions (0600)

All user-generated files are created with restrictive permissions:

| Operation | File Type | Permissions | Rationale |
|-----------|-----------|-------------|-----------|
| Container log export | `.log` | 0600 | May contain secrets, tokens, PII |
| Container filesystem snapshot | `.tar` | 0600 | Full filesystem dump |
| Editor-saved files | Any | 0600 | User may edit secret files |
| Volume backup | `.tar` | 0600 | Volume contents may be sensitive |

**Implementation**: `os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)`

### 3. Input Validation

- **Container names/IDs**: Validated via Docker API (no shell interpolation)
- **Image references**: Parsed by `docker/distribution/reference` library
- **Compose file paths**: Restricted to current working directory or explicit paths
- **Volume paths**: Validated against volume mount point (no host path traversal)
- **Network names**: Docker API validation

**No shell command injection**: All Docker operations use the Go SDK (`github.com/docker/docker/client`), not `exec.Command("docker", ...)`.

### 4. Daemon Socket Access

- **Read-only operations** (list, inspect, logs): No elevated privileges needed
- **Write operations** (start, stop, remove, exec): Require socket write access
- **Socket permissions**: Respects existing `docker.sock` permissions (typically `root:docker` or rootless user)
- **No privilege escalation**: Dockerman does not request additional capabilities

### 5. Podman Rootless Support

- Detects rootless Podman socket at `$XDG_RUNTIME_DIR/podman/podman.sock`
- Runs with user's UID/GID (no root required)
- Compose operations use `podman compose` plugin
- Buildx cache prune shows clear error (Docker-only feature)

### 6. Supply Chain Security

- **Dependencies**: Pinned in `go.mod` with checksums in `go.sum`
- **Vulnerability scanning**: `govulncheck ./...` in CI and release pipeline
- **Reproducible builds**: `-buildvcs=false -trimpath` with GoReleaser
- **Binary signing**: GoReleaser generates checksums (SHA256) and optional cosign signatures
- **Minimal dependencies**: Only well-maintained libraries (charmbracelet, docker, stretchr/testify)

---

## Secure Configuration

### Recommended Practices

1. **Use rootless Podman** when possible:
   ```bash
   systemctl --user enable --now podman.socket
   export DOCKER_HOST=unix://$XDG_RUNTIME_DIR/podman/podman.sock
   ```

2. **Restrict Docker socket access**:
   ```bash
   # Create dedicated docker group
   sudo groupadd docker
   sudo usermod -aG docker $USER
   # Socket: /var/run/docker.sock (root:docker, 660)
   ```

3. **Disable unnecessary cleanup policies** in `prefs.json`:
   ```json
   "cleanupPolicies": [
     { "enabled": false, ... }
   ]
   ```

4. **Set appropriate thresholds** to avoid alert fatigue:
   ```json
   "thresholds": {
     "DiskUsagePct": 80,
     "MemUsagePct": 85,
     "DockerStoragePct": 90
   }
   ```

---

## Known Limitations

| Limitation | Impact | Mitigation |
|------------|--------|------------|
| No RBAC | Any socket user has full daemon control | Use rootless Podman, restrict socket group |
| No audit logging | Actions not logged to external system | Enable Docker daemon audit logging |
| Secrets in logs | Container logs may contain secrets | Export logs with care (0600 perms), filter before sharing |
| Volume browse is read-only | Cannot modify volume files from UI | By design — prevents accidental corruption |

---

## Security Checklist for Contributors

- [ ] No `exec.Command` with user input — use Docker SDK
- [ ] All file writes use `0600` permissions
- [ ] Path validation for any filesystem operation
- [ ] No hardcoded secrets or tokens
- [ ] Error messages don't leak sensitive data
- [ ] Run `govulncheck ./...` before PR
- [ ] Update `SECURITY.md` for new attack surfaces

---

## Version Support

Security fixes are backported to the latest stable release. Older versions do not receive security updates.

| Version | Supported |
|---------|-----------|
| Latest release | ✅ |
| Previous release | ⚠️ (critical only) |
| Older | ❌ |

---

## Acknowledgments

Security improvements inspired by:
- [Docker Bench for Security](https://github.com/docker/docker-bench-security)
- [Podman Security](https://docs.podman.io/en/latest/markdown/podman-security.1.html)
- [OWASP Container Security](https://owasp.org/www-project-container-security/)
