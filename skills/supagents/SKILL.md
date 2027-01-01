---
name: supagents
description: "Scaffold, compile, check, and clean shared subagent profiles and _*.md partials across AI coding tools with the supagents CLI."
license: MIT
---

# Supagents

Compile one Markdown role file with shared instructions and explicit native target blocks into per-harness subagent definitions.

Read [README.md](https://github.com/fmind/supagents/blob/main/README.md) for target paths and flags, and [claims/README.md](https://github.com/fmind/supagents/blob/main/claims/README.md) for verified contracts.

## Workflow

### 1. Inspect and scaffold

- Inspect existing sources, generated outputs, Git status, and installed harness versions before editing.
- Preserve handwritten profiles and unrelated working-tree edits.
- Scaffold only active harnesses in project `.agents/supagents/` or global `~/.agents/supagents/` scope.

```bash
supagents init NAME --scope project --target claude --target codex
```

### 2. Author the role

- Define task inputs, allowed actions, handoff format, and stop conditions inside the Markdown body.
- Keep shared `name`, `description`, and instructions portable across targets.
- Put model, tool allowlists, and permission settings inside each uppercase target block after checking current host docs.
- Factor repeated target settings and `{{BODY}}` slots into `_*.md` partials using `extends: _name` or `extends: [_a, _b]`, and opt out with `TARGET: false`.

### 3. Preview, compile, and verify

- Preview diffs and output mappings without writing files.
- Pass `--scope project --source-dir PATH --config FILE` or set `SUPAGENTS_SCOPE`, `SUPAGENTS_SOURCE_DIR`, and `SUPAGENTS_CONFIG` for custom or chezmoi layouts.
- Compile and check strictly until zero warnings, errors, drift, or obsolete files remain.
- Verify native discovery inside each host separately from compilation and runtime permission checks.

```bash
supagents build --scope project --diff
supagents build --scope project --strict
supagents check --scope project --strict
```

## Native Formats

### Target serialization

- **Markdown targets**: `AGY`, `CLAUDE`, `COPILOT`, `CURSOR`, `FACTORY`, `GEMINI`, `GROK`, `KILO`, `KIRO`, `OPENCODE`, and `PI` emit merged YAML frontmatter.
- **TOML targets**: `CODEX` writes the body under `developer_instructions` and requires non-empty `name` and `description`, while `VIBE` writes the body under `instructions`.
- **Custom paths and targets**: `OUTPUT` overrides an output path within scope, `--allow-custom-output` widens past the target folder, and custom config targets support `format: toml`, `body_key`, `required_fields`, and single-scope paths.

## Gotchas

### Safety and scope

- **Respect ownership markers**: Never add a generated marker comment to a handwritten file without migrating it into the source first.
- **Preview deletions first**: Run `supagents clean --dry-run` before authorized removal, and pass `--scope global` or `--yes` for auto-detected global orphans.
- **No implicit safety parity**: Supagents passes target metadata verbatim without translating tools or enforcing runtime permissions.
- **Keep chezmoi sources clean**: Compile into chezmoi source directories with `--scope project` and deploy with chezmoi instead of writing directly to home.

## Documentation

- [Supagents README](https://github.com/fmind/supagents/blob/main/README.md)
- [Living specifications](https://github.com/fmind/supagents/blob/main/claims/README.md)
