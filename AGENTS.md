# AGENTS.md

`supagents` maintains shared subagent instructions and compiles them into native configs across AI coding tools.

Generated living specs under `claims/` are committed contracts verified by `mise run test`.

## Principles

- **Keep the core small**: Public API lives in the root package, cohesive internals live under `internal/`, and `cmd/supagents/` stays thin.
- **Pass-through compiler**: Merge frontmatter and preserve bodies without model aliases or permission translators.
- **Fail closed within scope**: Enforce validation, ownership markers, scope confinement, and safe writes per [claims/CONTEXT.md](claims/CONTEXT.md).
- **Preserve living specs**: Edit tests or [claims/CONTEXT.md](claims/CONTEXT.md), never generated files under `claims/`.
- **Keep user skill self-contained**: Keep `skills/supagents/SKILL.md` concise and free of `../` links outside its folder.

## Commands

- **Install**: `mise run install`
- **Format**: `mise run format`
- **Test**: `mise run test`
- **Coverage gate**: `mise run coverage` (unit and black-box `GOCOVERDIR` tests, `claims/` drift, and coverage floors)
- **Focused test**: `TZ=UTC go test -race -count=1 -run TestName ./...`
- **Regenerate claims**: `mise run claims`
- **Full gate**: `mise run all`
- **Vulnerability scan**: `mise run vuln`
- **Host probe**: `mise run hosts`
- **Targets and releases**: Follow [harnesses](.agents/skills/harnesses/SKILL.md) and [release](.agents/skills/release/SKILL.md).

## Layout

- **Go packages**: Root library API, cohesive `internal/` packages, and thin `cmd/supagents/` entrypoint.
- **Specs**: `claim_*_test.go` acceptance tests and committed living specs under `claims/`.
- **User assets & manifests**: `skills/`, `examples/`, `plugin.json`, and `.pre-commit-hooks.yaml`.
- **Docs & config**: [README.md](README.md) owns usage, repo configs own pins and tasks, and community defaults inherit from `fmind/.github`.
