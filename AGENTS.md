# AGENTS.md

`supagents` maintains shared subagent instructions and compiles them into native configs across AI coding tools.

Generated living specs under `claims/` are committed contracts verified by `mise run test`.

## Principles

### Architecture

- **Keep the core small**: Public API lives in the root package, cohesive internals live under `internal/`, and `cmd/supagents/` stays thin.
- **Minimal runtime surface**: Runtime packages stay stdlib-first with minimal dependencies, while TOML emission and unified diffs remain pure stdlib.
- **No cross-harness translation**: Keep Supagents as a pass-through metadata and body compiler without model aliases or permission translators.
- **Self-contained skills**: Keep `skills/supagent/SKILL.md` concise and free of `../` links outside its folder.

### Safety and testing

- **Fail closed**: Reject YAML aliases, excessive nesting or file sizes, symlinks escaping scope, non-regular files, and unowned overwrites before writing.
- **Confine filesystem mutations**: Use `os.OpenRoot`-pinned atomic writes and verified orphan removals within scope.
- **Verify offline and deterministically**: Test normal, boundary, and failure paths offline with `-race -shuffle=on`, and never bypass Lefthook hooks.
- **Preserve living specs**: Edit tests or [claims/CONTEXT.md](claims/CONTEXT.md), never generated files under `claims/`.

## Commands

- **Install**: `mise run install`
- **Format**: `mise run format`
- **Test**: `mise run test`
- **Focused test**: `TZ=UTC go test -race -count=1 -run TestName ./...`
- **Regenerate claims**: `mise run claims`
- **Host probe**: `mise run hosts`
- **Vulnerability scan (online)**: `mise run vuln`
- **Full gate**: `mise run all`
- **Targets and releases**: Follow [harnesses](.agents/skills/harnesses/SKILL.md) and [release](.agents/skills/release/SKILL.md).

## Layout

- **Root package & `cmd/supagents/`**: Public library API (`config.go`, `supagents.go`, `clean.go`, `init.go`, `doc.go`) and thin CLI entrypoint.
- **`internal/`**: Internals for filesystem confinement, frontmatter parsing, rendering, source inheritance, CLI wiring, and host probes.
- **`claim_*_test.go` & `claims/`**: Black-box acceptance specs and committed living specifications.
- **`skills/`, `examples/`, & manifests**: User `/supagent` skill, Agent Plugins 1.0 `plugin.json`, `.pre-commit-hooks.yaml`, and portable `examples/reviewer.md`.
- **Config & docs**: `go.mod`, `.golangci.yml`, `.goreleaser.yaml`, and `mise.toml` own pins and tasks, [README.md](README.md) owns usage, and community defaults inherit from `fmind/.github`.
