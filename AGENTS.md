# AGENTS.md

`supagents` maintains shared subagent instructions and compiles them into native configs across AI coding tools.

It stays an offline pass-through Go library and CLI with zero model calls, leaving tool translation and runtime enforcement to each host harness.

## Principles

- **Keep the core layered**: Keep the public API in the root package, layered internals in `internal/` per [claim_architecture_test.go](claim_architecture_test.go), a thin `cmd/supagents/`, and no `init()` or library `os.Exit` per [architecture_test.go](architecture_test.go).
- **Pass-through compiler**: Merge shared frontmatter with per-target overrides and preserve bodies verbatim without model aliases, permission translators, or model calls.
- **Fail closed within scope**: Enforce YAML validation, ownership markers, scope confinement, atomic `os.OpenRoot` writes, and global cleanup consent per [claims/CONTEXT.md](claims/CONTEXT.md).
- **Preserve living specs**: Edit `claim_*_test.go` or [claims/CONTEXT.md](claims/CONTEXT.md), never generated files under `claims/`, and verify zero drift via `mise run test`.
- **Keep user skill self-contained**: Keep [skills/supagents/SKILL.md](skills/supagents/SKILL.md) within its line and frontmatter contract and free of `../` links outside its folder.
- **Keep targets in lockstep**: Update bundled targets, [examples/reviewer.md](examples/reviewer.md), [plugin.json](plugin.json), and docs together via [harnesses](.agents/skills/harnesses/SKILL.md).
- **Preserve cross-platform parity**: Keep filesystem confinement, tests, and multi-platform `mise.lock` working across Linux, macOS, and Windows.

## Commands

- **Full CI gate**: `mise run all` (runs `check`, `test`, and `build`). List tasks via `mise tasks`.
- **Setup & format**: `mise run install` (modules and Git hooks) and `mise run format` (Go, docs, and configs).
- **Checks & tests**: `mise run check`, `mise run test` (coverage plus `claims/` drift), or `TZ=UTC go test -race -count=1 -run TestName ./...`.
- **Living specs**: `mise run claims` regenerates committed specs under `claims/`.
- **Probes & audits**: `mise run hosts` (isolated offline host probes) and `mise run vuln` or `mise run secure` (online audits).
- **Targets & releases**: Follow [harnesses](.agents/skills/harnesses/SKILL.md) and [release](.agents/skills/release/SKILL.md).

## Layout

- **Go packages**: Root library API, layered `internal/` packages (`frontmatter`, `fsutil`, `targets`, `render`, `sources`, `cli`, `hosts`), and thin `cmd/supagents/` entrypoint.
- **Specs & contracts**: `claim_*_test.go`, `architecture_test.go`, `metadata_test.go`, [claims/CONTEXT.md](claims/CONTEXT.md), and generated specs and diagrams under [claims/README.md](claims/README.md).
- **Skills**: Standalone user skill at [skills/supagents/SKILL.md](skills/supagents/SKILL.md) and repo-local maintainer skills under `.agents/skills/`.
- **User assets & manifests**: [examples/reviewer.md](examples/reviewer.md), [plugin.json](plugin.json), and [.pre-commit-hooks.yaml](.pre-commit-hooks.yaml).
- **Docs, tooling & policies**: [README.md](README.md) owns usage, `docs/assets/` holds media, [mise.toml](mise.toml) and `tools/` own tasks and pins, and security and community policies inherit from `fmind/.github`.
