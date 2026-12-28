# Security Policy

## Reporting a Vulnerability

Report security vulnerabilities privately. On GitHub, open the **Security** tab of the repository and select **Report a vulnerability**.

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
- Supply chain attacks on dependencies (run `govulncheck` to find known vulnerabilities)
- Physical access to unlocked terminal

---

## Security Controls

### 1. Archive Checks (Volume Restore)

Before a restore, Dockerman reads every entry in the archive and rejects the archive if it finds:

- An absolute path or an empty name
- A `..` path element
- A symbolic link that points outside the volume
- A hard link with an absolute target or a `..` element
- More than 500,000 entries, or more than 128 GiB of uncompressed data

The check does not reject device files, FIFOs or sockets.

The code is in `internal/docker/volumes_archive_security.go`. The tests are in `volumes_archive_security_test.go` in the same directory.

**Downloads from containers** are extracted with `os.Root`. A path or a symbolic link in the archive cannot lead a write outside the destination directory. The code is in `internal/docker/extract.go`.

### 2. File Permissions

| File | Permissions |
|------|-------------|
| Saved container logs | 0600 |
| Exported container filesystem | 0600 |
| Local files, Dockerfiles and compose files saved from the editor | 0600 for new files |
| Volume backups and exports | Set by the temporary `alpine` container |
| `.env` exports and diagnostic reports | 0600, also when the file already exists |
| `prefs.json` | 0644, less your umask |
| Files that you edit in a container | Owner and permissions are kept |

### 3. External Commands

Dockerman uses the Docker Go SDK for most operations. For compose, shell, system prune, volume backup and similar actions, it runs the `docker` or `podman` CLI.
It passes arguments to the CLI as a list, without a host shell.

Volume backup, restore and export run a shell script in a temporary `alpine` container. Dockerman quotes the file name in that script.

Commands inside a container (list, rename, delete, kill) also run without a shell.

### 4. Terminal Output

Logs, names and labels come from containers and are not trusted. Dockerman removes all control sequences from them except colors, so they cannot change your clipboard or the terminal title, or move the cursor.
The code is in `internal/ui/sanitize.go`.

### 5. Daemon Socket Access

- **Read-only operations** (list, inspect, logs): No elevated privileges needed
- **Write operations** (start, stop, remove, exec): Require socket write access
- **Socket permissions**: Respects existing `docker.sock` permissions (typically `root:docker` or rootless user)
- **No privilege escalation**: Dockerman does not request additional capabilities

### 6. Podman Rootless Support

- Detects rootless Podman socket at `$XDG_RUNTIME_DIR/podman/podman.sock`
- Runs with user's UID/GID (no root required)
- Compose operations run `podman compose`

### 7. Supply Chain

- `go.mod` and `go.sum` pin the dependency versions and checksums
- `make vuln` runs `govulncheck`. Run it before a pull request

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

3. **Be careful with scheduled cleanup policies**. A policy with both `"enabled": true` and `"scheduled": true` deletes resources without confirmation.
   See [Cleanup Policies](./CONFIGURATION.md#cleanup-policies).

---

## Known Limitations

| Limitation | Impact | Mitigation |
|------------|--------|------------|
| No RBAC | Any socket user has full daemon control | Use rootless Podman, restrict socket group |
| No audit logging | Actions not logged to external system | Enable Docker daemon audit logging |
| Secrets in logs | Container logs may contain secrets | Export logs with care (0600 perms), filter before sharing |
| Volume files can be editable | A user who can read the volume mountpoint can edit text files in it | Run Dockerman as a user without access to the mountpoint |

---

## Security Checklist for Contributors

- [ ] Prefer the Docker SDK. If a CLI is necessary, pass arguments as a list and never build a host shell command
- [ ] New files that can contain secrets use `0600` permissions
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
