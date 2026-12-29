---
name: harnesses
description: "Add, update, or verify coding-harness targets, scaffolds, examples, and isolated host discovery probes in supagents."
---

# Harness Targets

Maintain target definitions, scaffolds, examples, and isolated discovery probes across supported coding harnesses without regressing compilation or safety contracts.

## Workflow

### 1. Check upstream host specs

- Verify native global paths, project paths, file suffixes, frontmatter or TOML fields, body keys, tool names, and standalone listing flags from upstream docs.

### 2. Update targets in lockstep

- Update `Bundled` in [targets.go](../../../internal/targets/targets.go) with global path, project path, suffix, format, body key, `RequiredFields`, `InitDefaults`, `Executable`, and `Discovery` command list.
- Update [examples/reviewer.md](../../../examples/reviewer.md) with valid current native metadata for every bundled target.
- Update [.gitignore](../../../.gitignore) and `keywords` in [plugin.json](../../../plugin.json).

### 3. Verify tests, hosts, and docs

- Update unit tests, claim assertions, [README.md](../../../README.md), [AGENTS.md](../../../AGENTS.md), and [SKILL.md](../../../skills/supagents/SKILL.md).
- Run host probes, regenerate committed living specs, and run the full repository gate.

```bash
mise run hosts
mise run claims
mise run all
```

## Gotchas

### Probe safety and scope

- **Isolate host probes**: Compile global probes like Antigravity into a temporary `HOME`, pass non-daemon flags, make zero model calls, and never print raw host stdout or stderr.
- **Keep pass-through semantics**: Never add model aliases, permission translators, or cross-harness schema translation.

## Documentation

- [Supagents README](../../../README.md)
- [AGENTS.md](../../../AGENTS.md)
