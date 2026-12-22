# Supagents

[![CI](https://github.com/fmind/supagents/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/fmind/supagents/actions/workflows/ci.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/fmind/supagents/v3.svg)](https://pkg.go.dev/github.com/fmind/supagents/v3) [![Release](https://img.shields.io/github/v/release/fmind/supagents)](https://github.com/fmind/supagents/releases/latest) [![Go Version](https://img.shields.io/github/go-mod/go-version/fmind/supagents/v3)](go.mod) [![License: MIT](https://img.shields.io/badge/license-MIT-174EA6)](LICENSE)

Maintain shared subagent instructions across AI coding tools.

Keep role definitions in Git and generate native Markdown or TOML configs while preserving explicit per-tool settings.

[Quick Start](#quick-start) · [Targets](#targets) · [Commands](#commands) · [Living Specs](claims/README.md) · [Plugin & Hooks](#plugin-and-hooks)

```mermaid
flowchart LR
  Source[".agents/supagents/*.md"] --> CLI["supagents"]
  Partials["_*.md partials"] --> CLI
  CLI --> MD["Markdown + YAML hosts"]
  CLI --> TOML["TOML hosts (Codex, Vibe)"]
```

## Quick Start

Install the static Go binary or grab a prebuilt archive from [GitHub Releases](https://github.com/fmind/supagents/releases/latest):

```bash
go install github.com/fmind/supagents/v3/cmd/supagents@latest
supagents init reviewer --project --target claude --target codex
# Edit .agents/supagents/reviewer.md using the example below.
supagents build --project --diff
supagents build --project --strict
supagents check --project --strict
```

The final check reports `0 would change, 2 unchanged, 0 obsolete, 0 warnings, 0 errors`.

Compilation runs offline with zero model calls from a static `CGO_ENABLED=0` binary.

## Targets

| Target     | Harness        | Project output                   | Global output                | Format                 |
| ---------- | -------------- | -------------------------------- | ---------------------------- | ---------------------- |
| `AGY`      | Antigravity    | `.agents/agents/<name>.md`       | `~/.gemini/config/agents/`   | Markdown / `.md`       |
| `CLAUDE`   | Claude Code    | `.claude/agents/<name>.md`       | `~/.claude/agents/`          | Markdown / `.md`       |
| `CODEX`    | Codex          | `.codex/agents/<name>.toml`      | `~/.codex/agents/`           | TOML / `.toml`         |
| `COPILOT`  | GitHub Copilot | `.github/agents/<name>.agent.md` | `~/.copilot/agents/`         | Markdown / `.agent.md` |
| `CURSOR`   | Cursor         | `.cursor/agents/<name>.md`       | `~/.cursor/agents/`          | Markdown / `.md`       |
| `FACTORY`  | Factory Droid  | `.factory/droids/<name>.md`      | `~/.factory/droids/`         | Markdown / `.md`       |
| `GEMINI`   | Gemini CLI     | `.gemini/agents/<name>.md`       | `~/.gemini/agents/`          | Markdown / `.md`       |
| `GROK`     | Grok Build     | `.grok/agents/<name>.md`         | `~/.grok/agents/`            | Markdown / `.md`       |
| `KILO`     | Kilo Code      | `.kilo/agents/<name>.md`         | `~/.config/kilo/agents/`     | Markdown / `.md`       |
| `KIRO`     | Kiro           | `.kiro/agents/<name>.md`         | `~/.kiro/agents/`            | Markdown / `.md`       |
| `OPENCODE` | OpenCode       | `.opencode/agents/<name>.md`     | `~/.config/opencode/agents/` | Markdown / `.md`       |
| `PI`       | Pi             | `.pi/agents/<name>.md`           | `~/.pi/agent/agents/`        | Markdown / `.md`       |
| `VIBE`     | Mistral Vibe   | `.vibe/agents/<name>.toml`       | `~/.vibe/agents/`            | TOML / `.toml`         |

## One Source, Native Settings

```markdown
---
name: reviewer
description: Review assigned changes and report demonstrated defects.
CLAUDE:
  model: inherit
  tools: Read, Glob, Grep
CODEX:
  sandbox_mode: read-only
---

Read the assigned files and requirements. Return findings with file and line references, evidence, and unresolved gaps. Do not implement fixes or delegate further work.
```

Save this source as `.agents/supagents/reviewer.md`.

The [complete reviewer example](examples/reviewer.md) includes all 13 targets so you can keep only the ones you use.

Only declared target blocks produce outputs.

Supagents merges shared frontmatter with each target block and passes the body verbatim without translating tool names, permissions, or model IDs.

Codex writes the body under `developer_instructions` and requires non-empty `name` and `description`.

Mistral Vibe writes the body under `instructions`.

### Partial Inheritance

Factor repeated target settings and output contracts into `_*.md` partials in the same source directory:

```markdown
---
CLAUDE:
  model: inherit
  tools: Read, Glob, Grep
CODEX:
  sandbox_mode: read-only
---

{{BODY}}

## Output Contract

Return findings with file:line evidence.
```

Reference partials with `extends: _readonly` or `extends: [_a, _b]`.

Ancestors linearize in deduplicated post-order, and `TARGET: false` disables an inherited target.

Symlinked partials, traversal paths, and inheritance cycles fail closed.

### Configuration and Chezmoi

The optional config file lives at `$XDG_CONFIG_HOME` + `/supagents/config.yaml`, defaulting to `~/.config/supagents/config.yaml`.

Override per field or define custom targets with both `global_path` and `project_path`:

```yaml
targets:
  CODEX:
    project_path: dot_codex/agents
  CLAUDE:
    project_path: dot_claude/agents
  MYTOOL:
    global_path: ~/.mytool/agents
    project_path: .mytool/agents
    filename_suffix: .toml
    format: toml
    body_key: instructions
```

For chezmoi repositories, keep canonical sources in `dot_agents/supagents/` and pass `--source-dir` and `--config`, or set `SUPAGENTS_SOURCE_DIR` and `SUPAGENTS_CONFIG`:

```bash
supagents build --project --source-dir dot_agents/supagents --config supagents.yaml
supagents check --strict --project --source-dir dot_agents/supagents --config supagents.yaml
```

## Commands

| Command                                    | Purpose                                                               |
| ------------------------------------------ | --------------------------------------------------------------------- |
| `init NAME --target claude --target codex` | Scaffold selected targets with `-n`/`--dry-run` and `-f`/`--force`    |
| `build --diff`                             | Preview content changes and source-to-output mappings without writing |
| `build --strict`                           | Reject warnings before writing changed outputs                        |
| `check --strict`                           | Fail on missing, modified, or obsolete outputs without writing        |
| `list`                                     | Show source-to-output mappings as a table or `--json`                 |
| `clean --dry-run`                          | Preview obsolete generated files before removing them                 |

Every command accepts `-h`/`--help`, `-p`/`--project`, `-g`/`--global`, repeatable `-t`/`--target`, `-c`/`--config`, `--source-dir`, `-q`/`--quiet`, `--json`, and `--no-color`.

`build`, `check`, `clean`, and `list` also accept `--allow-custom-output`, and `build --check` aliases `check`.

Shell completions are built in via `supagents completion`.

A local `.agents/supagents/` selects project scope by default, and `~/.agents/supagents/` is used otherwise.

### Exit Codes

| Code  | Meaning                                                                    |
| ----- | -------------------------------------------------------------------------- |
| `0`   | Success, including `--help`, `--version`, and clean `EPIPE`                |
| `1`   | Operational failure, drift, strict warning, or refused write or cleanup    |
| `2`   | CLI usage error such as unknown flags, unknown targets, or missing command |
| `130` | Interrupted by `SIGINT`                                                    |
| `143` | Terminated by `SIGTERM`                                                    |

## Safety Guarantees

- **Fail-closed validation**: Builds reject YAML aliases, excessive nesting or node counts, oversized files, non-regular entries, escaping symlinks, collisions, and unowned outputs before writing.
- **Ownership markers**: Only regular files carrying `# Generated by supagents from ...` are overwritten or removed, leaving handwritten files, binaries, directories, and symlinks untouched.
- **Root-pinned atomic writes**: Outputs write through `os.OpenRoot` to a same-directory temp file with `fsync` and atomic rename while honoring process umask.
- **Safe diff and cleanup**: Interactive `--diff` previews escape terminal control sequences, and `clean` re-verifies ownership on the same directory handle before unlinking.
- **Global cleanup consent**: Auto-detected global orphans require `--global`, `--yes`, or interactive TTY confirmation unless `--no-input` disables prompts.

Browse [claims/README.md](claims/README.md) and [claims/CONTEXT.md](claims/CONTEXT.md) for committed black-box living specifications.

## Plugin and Hooks

This repository ships an [Agent Plugins 1.0](https://agent-plugins.org/) manifest ([plugin.json](plugin.json)), the standalone [/supagent skill](skills/supagent/SKILL.md), and a Go pre-commit hook (`.pre-commit-hooks.yaml`).

Plugin installation does not install the `supagents` binary:

```bash
skills add fmind/supagents -s supagent
copilot plugin install fmind/supagents
```

## Development

```bash
mise trust
mise run install    # download Go modules and install Git hooks
mise run format     # format Go sources, docs, and config files
mise run claims     # regenerate living specs under claims/
mise run test       # run offline tests with -race and verify claims/
mise run all        # check, test, and CGO_ENABLED=0 build
mise run hosts      # probe installed host CLIs with zero model calls
mise run vuln       # online vulnerability scan via govulncheck
```

## Upgrading from v2 to v3

- **Distribution moved to Go**: Install with `go install github.com/fmind/supagents/v3/cmd/supagents@latest` or grab static binaries from GitHub Releases instead of PyPI.
- **Repository renamed**: GitHub and Go module paths moved from `fmind/agent-supagents` to `fmind/supagents`, while the CLI binary and config paths stay `supagents`.
- **Expanded target list**: v3 bundles 13 targets including `FACTORY`, `KIRO`, and `VIBE`, with `VIBE` emitting TOML under `instructions`.
- **Consolidated plugin manifest**: Root `plugin.json` adopts Agent Plugins 1.0 and replaces `.claude-plugin/` and `gemini-extension.json`.
- **Go pre-commit hook**: `.pre-commit-hooks.yaml` now uses `language: golang`.
- **Docs consolidated**: Usage lives in this `README.md` with living specs under [claims/](claims/README.md) and release notes on GitHub Releases.

## License

[MIT](LICENSE) © Médéric Hurier (Fmind)
