# Pull Request Guidelines

## Before Submitting a PR

1. **Tests pass**: `go test -count=1 ./...`
2. **Code builds**: `go build ./...`
3. **Vet passes**: `go vet ./...`
4. **Format**: `go fmt ./...`
5. **No lint errors**: `golangci-lint run`
6. **Tests updated**: Add/update tests for new functionality

## PR Checklist

- [ ] Tests pass locally
- [ ] Code formatted with `go fmt`
- [ ] `go vet` passes
- [ ] No lint errors
- [ ] Tests added for new functionality
- [ ] Documentation updated (README, comments, etc.)
- [ ] CHANGELOG.md updated

## Commit Messages

Follow conventional commits:

```
feat: add resource history sparklines for containers
fix: fix mouse selection in tabbed sections
docs: update README with new keyboard shortcuts
refactor: extract message handlers to separate files
test: add integration tests for volume backup
```

- Start with imperative verb: Add, Fix, Remove, Update, Rename, Refactor, Test, Docs
- One logical change per commit when practical
- Keep first line ≤ 72 characters
- Add body only when reason or impact needs explanation

## Branch Naming

- `feat/<short-description>` — new feature
- `fix/<short-description>` — bug fix
- `docs/<short-description>` — documentation only
- `refactor/<short-description>` — code restructuring
- `test/<short-description>` — test additions

## Review Process

1. Author ensures checklist passes
2. Reviewer checks:
   - Code correctness and style
   - Test coverage
   - Documentation updates
   - CHANGELOG entry
3. CI runs automatically (tests, vet, lint, race detector, govulncheck)
4. Approve and merge

## Breaking Changes

- Mark PR with `BREAKING CHANGE:` in commit message body
- Update version in `VERSION` file
- Document migration in CHANGELOG.md
- Ensure `TestPrefsWireKeysAreStable` still passes for config changes

## Documentation Updates

When adding features, update:
- Relevant `.md` files in repo root or `docs/`
- In-app help (modal help text, keybinding tables)
- GLOSSARY.md if new terms introduced
- CONFIGURATION.md if new config fields added

### Documentation Update Triggers

| Change Type | Required Documentation Updates |
|-------------|--------------------------------|
| New section/tab | FEATURES.md, KEYBOARD.md, in-app help |
| New action/keybinding | KEYBOARD.md, in-app help, GLOSSARY.md |
| New config field | CONFIGURATION.md, GLOSSARY.md |
| New CLI flag/env var | INSTALLATION.md, CONFIGURATION.md |
| New error message | GLOSSARY.md (if new term), TROUBLESHOOTING.md |
| New compose feature | FEATURES.md, PODMAN.md (if Podman differs) |
| Breaking change | CHANGELOG.md, PR_GUIDELINES.md, migration guide |
| Deprecation | CHANGELOG.md, CONFIGURATION.md (mark deprecated) |

### Version-Locked Examples

- All code examples must work with current release (v1.2.0+)
- Verify `go build` commands before merging
- Verify `docker run` commands before merging
- Test configuration examples against `prefs.json` schema
- Update version references when releasing

## Performance Changes

- Include benchmark comparison (`benchstat`) in PR description
- Run `go test -run '^$' -bench BenchmarkView -benchmem -count=6 ./internal/ui/`
- Compare with baseline: `benchstat /tmp/report-old.txt /tmp/report-new.txt`

## Security Changes

- Run `govulncheck ./...` before submitting
- Document any security-relevant changes in PR description
- Reference SECURITY.md for reporting process

## Related

- [Development Setup](../DEVELOPMENT_SETUP.md) — Getting started
- [Architecture](../ARCHITECTURE.md) — System design
- [Code Style](../CODE_STYLE.md) — Formatting and linting