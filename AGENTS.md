# AGENTS.md

`supagents` maintains shared subagent instructions and compiles them into native configs across AI coding tools.

It stays an offline pass-through Go library and CLI with zero model calls, leaving tool translation and runtime enforcement to each host harness.

## Principles

- **Pass-through, never a translator**: Merge shared frontmatter with per-target overrides and preserve bodies verbatim, without model aliases, permission translation, or model calls.
- **Fail closed by default**: Never overwrite unowned files, escape the chosen scope, or accept untrusted input, keeping exact safety invariants in [claims/CONTEXT.md](claims/CONTEXT.md).
- **Clean offline core**: Keep the Go library embeddable, deterministic, acyclic, and free of network, subprocess, or process-level side effects behind a thin CLI shell.
- **Executable specs as truth**: Express behavior, architecture, and safety contracts in `go-claims` specs and [claims/CONTEXT.md](claims/CONTEXT.md), never hand-editing generated files under `claims/`.
- **Aligned, self-contained surfaces**: Ship targets, examples, manifests, docs, and the standalone user skill in lockstep via [harnesses](.agents/skills/harnesses/SKILL.md) so consumer surfaces stay self-contained.
- **Cross-platform parity**: Treat Linux, macOS, and Windows as first-class across path handling, filesystem safety, tests, and toolchains.

## Commands

- **Full CI gate**: `mise run all` (runs `check`, `test`, and `build`). List all tasks via `mise tasks`.
- **Setup & format**: `mise run install` (modules and Git hooks) and `mise run format` (Go, docs, and configs).
- **Focused test**: `TZ=UTC go test -race -count=1 -run TestName ./...` (or `mise run test` for full coverage and `claims/` drift).
- **Specs, probes & audits**: `mise run claims` (regenerate `claims/`), `mise run hosts` (isolated offline host probes), and `mise run vuln` or `mise run secure` (online audits).
- **Pre-release**: Bump [plugin.json](plugin.json), then run `SUPAGENTS_RELEASE_TAG=vX.Y.Z go test -count=1 -run '^TestPluginManifests$' .`, `mise run vuln`, `mise run hosts`, and `goreleaser release --snapshot --clean` before tagging.

## Layout

- **Living specs**: Start with [claims/README.md](claims/README.md) (generated specs and diagrams) and [claims/CONTEXT.md](claims/CONTEXT.md), backed by root `claim_*_test.go`, `architecture_test.go`, and `metadata_test.go`.
- **Go packages**: Public library API at repo root, layered internals under `internal/` per [claims/diagrams/packages.md](claims/diagrams/packages.md), and thin CLI entrypoint in `cmd/supagents/`.
- **Skills**: Standalone consumer skill in [skills/supagents/SKILL.md](skills/supagents/SKILL.md) and repo-local maintainer skills under `.agents/skills/`, including [harnesses](.agents/skills/harnesses/SKILL.md).
- **User assets & manifests**: [examples/reviewer.md](examples/reviewer.md), [plugin.json](plugin.json), and [.pre-commit-hooks.yaml](.pre-commit-hooks.yaml).
- **Docs, tooling & policies**: [README.md](README.md) owns usage, `docs/assets/` holds media, [mise.toml](mise.toml) and `tools/` own tasks and pins, and security and community policies inherit from `fmind/.github`.
