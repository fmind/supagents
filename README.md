# Supagents

[![CI](https://github.com/fmind/supagents/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/fmind/supagents/actions/workflows/ci.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/fmind/supagents/v3.svg)](https://pkg.go.dev/github.com/fmind/supagents/v3) [![Release](https://img.shields.io/github/v/release/fmind/supagents)](https://github.com/fmind/supagents/releases/latest) [![Go Version](https://img.shields.io/github/go-mod/go-version/fmind/supagents)](go.mod) [![License: MIT](https://img.shields.io/badge/license-MIT-174EA6)](LICENSE)

Maintain shared subagent instructions across AI coding tools from one canonical Git source.

Compile Markdown role definitions into native Markdown or TOML configs while keeping every tool's native settings explicit.

```mermaid
mindmap
  root((supagents))
    Sources
      Roles .agents/supagents
      Partials _*.md
      Optional config.yaml
    Commands
      init
      build
      check
      list and clean
    Outputs
      11 Markdown harnesses
      Codex and Vibe TOML
    Safety
      Offline static binary
      Ownership markers
      Atomic writes
```

## Highlights

- **One source, 13 harnesses**: Generate configs for Antigravity, Claude Code, Codex, Copilot, Cursor, Factory Droid, Gemini CLI, Grok Build, Kilo Code, Kiro, OpenCode, Pi, and Mistral Vibe.
- **Explicit native settings**: Merge shared frontmatter with per-target overrides and pass the Markdown body verbatim without lossy translation.
- **Offline, safe, and CI-ready**: Run a static `CGO_ENABLED=0` binary with zero model calls, ownership markers, atomic writes, `--diff`, `--check`, and `--strict`.

## Prerequisites

Requires Go 1.27+ to build from source, or a prebuilt static Linux, macOS, or Windows binary (`amd64` or `arm64`).

## Installation

Install with [Homebrew](https://brew.sh/) (macOS / Linux) or [Scoop](https://scoop.sh/) (Windows):

```bash
# macOS / Linux
brew install fmind/tap/supagents

# Windows
scoop bucket add fmind https://github.com/fmind/scoop-bucket
scoop install fmind/supagents
```

Or use `mise`, `go install`, or a static archive with `checksums.txt` from [GitHub Releases](https://github.com/fmind/supagents/releases/latest):

```bash
mise use -g github:fmind/supagents
go install github.com/fmind/supagents/v3/cmd/supagents@latest
```

You can also embed the compiler as a Go library via `github.com/fmind/supagents/v3` ([Go Reference](https://pkg.go.dev/github.com/fmind/supagents/v3)).

## Quick start

```bash
supagents init reviewer --project --target claude --target codex
# Edit .agents/supagents/reviewer.md using the example below.
supagents build --project --diff
supagents build --project --strict
supagents check --project --strict
```

The build writes `.claude/agents/reviewer.md` and `.codex/agents/reviewer.toml`.

The final check prints `Summary: 0 would change, 2 unchanged, 0 obsolete, 0 warnings, 0 errors`.

Save this source as `.agents/supagents/reviewer.md`:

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

The [complete reviewer example](examples/reviewer.md) configures all 13 targets so you can keep only the ones you use.

Only declared target blocks produce outputs.

Supagents merges shared frontmatter with each target block and passes the body verbatim without translating tool names, permissions, or model IDs.

Codex writes the body under `developer_instructions` and requires non-empty `name` and `description`.

Mistral Vibe writes the body under `instructions`.

Set `OUTPUT` inside a target block to override an output path within scope, passing `--allow-custom-output` when targeting a directory outside the target folder.

## Partials and configuration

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

The optional config file lives at `$XDG_CONFIG_HOME/supagents/config.yaml`, defaulting to `~/.config/supagents/config.yaml`.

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

For chezmoi repositories, point to your source tree with `--source-dir` and `--config` (or `SUPAGENTS_SOURCE_DIR` and `SUPAGENTS_CONFIG`):

```bash
supagents build --project --source-dir dot_agents/supagents --config supagents.yaml
supagents check --strict --project --source-dir dot_agents/supagents --config supagents.yaml
```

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

## Commands

| Command            | Purpose                                                             | Key flags                                                             |
| ------------------ | ------------------------------------------------------------------- | --------------------------------------------------------------------- |
| `init NAME`        | Scaffold a new source file with target boilerplate                  | `-n`/`--dry-run`, `-f`/`--force`                                      |
| `build`            | Compile sources to target outputs                                   | `-n`/`--dry-run`, `--diff`, `--check`, `--strict`, `-v`/`--verbose`   |
| `check`            | Verify generated outputs match sources without writing              | `--diff`, `--strict`, `-v`/`--verbose`, `--allow-custom-output`       |
| `list`             | Show source-to-output mappings as a table or JSON                   | `--json`, `--allow-custom-output`                                     |
| `clean`            | Remove obsolete generated files bearing ownership markers           | `-n`/`--dry-run`, `-y`/`--yes`, `--no-input`, `--allow-custom-output` |
| `completion SHELL` | Print shell completion scripts for `bash`, `zsh`, `fish`, or `pwsh` | `-h`/`--help`                                                         |

`init`, `build`, `check`, `list`, and `clean` share `-h`/`--help`, `-p`/`--project`, `-g`/`--global`, repeatable `-t`/`--target`, `-c`/`--config`, `--source-dir`, `-q`/`--quiet`, `--json`, and `--no-color`.

Run `supagents <command> --help` for full option details.

A local `.agents/supagents/` directory selects project scope automatically, and `~/.agents/supagents/` is used otherwise.

In CI, `supagents check --project --strict` exits `1` on drift, missing or obsolete outputs, or warnings without modifying files.

Exit codes: `0` success, `1` failure/drift/strict warning/refused write, `2` usage error, `130` `SIGINT`, `143` `SIGTERM`.

## Safety guarantees

- **Fail-closed validation**: Reject YAML aliases, excessive nesting or node counts, oversized files, non-regular entries, escaping symlinks, collisions, and unowned outputs before writing.
- **Ownership markers**: Overwrite or remove only regular files carrying `# Generated by supagents from ...`, leaving handwritten files, binaries, directories, and symlinks untouched.
- **Root-pinned atomic writes**: Write outputs through `os.OpenRoot` to a same-directory temp file with `fsync` and atomic rename while honoring process umask.
- **Safe diff and cleanup**: Escape terminal control sequences in `--diff` previews and re-verify ownership on the same directory handle before unlinking.
- **Global cleanup consent**: Require `--global`, `--yes`, or interactive TTY confirmation before deleting auto-detected global orphans unless `--no-input` disables prompts.
- **Non-goals**: Never translates models or permissions across harnesses, never enforces runtime limits, and never makes model or network calls.

Browse [claims/README.md](claims/README.md) and [claims/CONTEXT.md](claims/CONTEXT.md) for committed black-box living specifications.

## Plugin and hooks

This repository ships an [Agent Plugins 1.0](https://agent-plugins.org/) manifest ([plugin.json](plugin.json)), the standalone [/supagent skill](skills/supagent/SKILL.md), and a Go pre-commit hook ([.pre-commit-hooks.yaml](.pre-commit-hooks.yaml)).

Plugin installation does not install the `supagents` binary:

```bash
skills add fmind/supagents -s supagent
copilot plugin install fmind/supagents
```

To run strict builds automatically before commits, add this hook to `.pre-commit-config.yaml`:

```yaml
repos:
  - repo: https://github.com/fmind/supagents
    rev: v3.0.1
    hooks:
      - id: supagents-build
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

## Security

Report vulnerabilities via the [security policy](https://github.com/fmind/supagents/security/policy).

## License

[MIT](LICENSE) © Médéric Hurier (Fmind)
