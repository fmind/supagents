<p align="center">
  <img src="docs/assets/banner.svg" alt="supagents: Shared subagent instructions across AI coding tools" width="760">
</p>

# Supagents

[![CI](https://github.com/fmind/supagents/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/fmind/supagents/actions/workflows/ci.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/fmind/supagents/v7.svg)](https://pkg.go.dev/github.com/fmind/supagents/v7) [![Release](https://img.shields.io/github/v/release/fmind/supagents)](https://github.com/fmind/supagents/releases/latest) [![Go Version](https://img.shields.io/github/go-mod/go-version/fmind/supagents)](go.mod) [![License: MIT](https://img.shields.io/badge/license-MIT-174EA6)](LICENSE)

Maintain shared subagent instructions across **13 AI coding tools** from one canonical Git source.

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

## Features

- **One source, 13 harnesses**: Generate configs for Antigravity, Claude Code, Codex, Copilot, Cursor, Factory Droid, Gemini CLI, Grok Build, Kilo Code, Kiro, OpenCode, Pi, and Mistral Vibe.
- **Explicit native settings**: Merge shared frontmatter with per-target overrides and pass the Markdown body verbatim with **no lossy translation**.
- **Reusable partials**: Factor shared blocks into `_*.md` partials with post-order `extends` and `TARGET: false` opt-outs.
- **Offline, safe, and CI-ready**: Run a static Go binary with zero model calls, ownership markers, atomic writes, diff previews, strict checks, and JSON output.

## Install

Install with **Homebrew** (macOS / Linux) or **Scoop** (Windows):

```bash
# macOS / Linux
brew install fmind/tap/supagents

# Windows
scoop bucket add fmind https://github.com/fmind/scoop-bucket
scoop install fmind/supagents
```

On macOS, allow unsigned binaries in _System Settings > Privacy & Security_ or run `xattr -dr com.apple.quarantine "$(brew --prefix)/Caskroom/supagents"`.

Or install via `mise`, Go, Linux packages (`.deb`, `.rpm`, `.apk`, `.pkg.tar.zst` with shell completions), or a static archive from [GitHub Releases](https://github.com/fmind/supagents/releases/latest):

```bash
mise use -g github:fmind/supagents
go install github.com/fmind/supagents/v7/cmd/supagents@latest
```

You can also embed the compiler as a Go library via `github.com/fmind/supagents/v7` ([Go Reference](https://pkg.go.dev/github.com/fmind/supagents/v7)).

## Usage

<img src="docs/assets/demo.gif" alt="supagents terminal demo: init reviewer role, strict build for Claude and Codex, zero-drift check, and generated Markdown." width="760">

### Quick start

```bash
supagents init reviewer --scope project --target claude --target codex
supagents build --scope project --diff
supagents build --scope project --strict
supagents check --scope project --strict
```

Save a source role as `.agents/supagents/reviewer.md`:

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

The build writes `.claude/agents/reviewer.md` and `.codex/agents/reviewer.toml`.

The [complete reviewer example](examples/reviewer.md) configures all 13 targets so you can keep only the ones you use.

Only declared target blocks produce outputs. `OUTPUT` overrides a path within scope, and `--allow-custom-output` widens past the target directory while staying confined to scope.

### Commands

| Command            | Purpose                                                       | Key flags                                                             |
| :----------------- | :------------------------------------------------------------ | :-------------------------------------------------------------------- |
| `init NAME`        | Scaffold a new source file with target boilerplate            | `-n`/`--dry-run`, `-f`/`--force`                                      |
| `build`            | Compile sources to target outputs                             | `-n`/`--dry-run`, `--diff`, `--strict`, `-v`/`--verbose`              |
| `check`            | Verify outputs match sources without writing                  | `--diff`, `--strict`, `-v`/`--verbose`, `--allow-custom-output`       |
| `list`             | Show source-to-output mappings as a table or JSON             | `--json`, `--allow-custom-output`                                     |
| `clean`            | Remove obsolete files bearing ownership markers               | `-n`/`--dry-run`, `-y`/`--yes`, `--no-input`, `--allow-custom-output` |
| `completion SHELL` | Print completion scripts for `bash`, `zsh`, `fish`, or `pwsh` | `-h`/`--help`                                                         |

In CI, `supagents check --scope project --strict` exits `1` on drift, missing or obsolete outputs, or warnings without modifying files.

Run `supagents <command> --help` for full flags and scope options.

### Targets

| Target     | Harness        | Project output                   | Global output                | Format   |
| :--------- | :------------- | :------------------------------- | :--------------------------- | :------- |
| `AGY`      | Antigravity    | `.agents/agents/<name>.md`       | `~/.gemini/config/agents/`   | Markdown |
| `CLAUDE`   | Claude Code    | `.claude/agents/<name>.md`       | `~/.claude/agents/`          | Markdown |
| `CODEX`    | Codex          | `.codex/agents/<name>.toml`      | `~/.codex/agents/`           | TOML     |
| `COPILOT`  | GitHub Copilot | `.github/agents/<name>.agent.md` | `~/.copilot/agents/`         | Markdown |
| `CURSOR`   | Cursor         | `.cursor/agents/<name>.md`       | `~/.cursor/agents/`          | Markdown |
| `FACTORY`  | Factory Droid  | `.factory/droids/<name>.md`      | `~/.factory/droids/`         | Markdown |
| `GEMINI`   | Gemini CLI     | `.gemini/agents/<name>.md`       | `~/.gemini/agents/`          | Markdown |
| `GROK`     | Grok Build     | `.grok/agents/<name>.md`         | `~/.grok/agents/`            | Markdown |
| `KILO`     | Kilo Code      | `.kilo/agents/<name>.md`         | `~/.config/kilo/agents/`     | Markdown |
| `KIRO`     | Kiro           | `.kiro/agents/<name>.md`         | `~/.kiro/agents/`            | Markdown |
| `OPENCODE` | OpenCode       | `.opencode/agents/<name>.md`     | `~/.config/opencode/agents/` | Markdown |
| `PI`       | Pi             | `.pi/agents/<name>.md`           | `~/.pi/agent/agents/`        | Markdown |
| `VIBE`     | Mistral Vibe   | `.vibe/agents/<name>.toml`       | `~/.vibe/agents/`            | TOML     |

### Partials and config

Factor shared target settings and output contracts into underscore-prefixed partials (`_*.md`), then reference them with `extends: _readonly`:

```markdown
---
CLAUDE:
  model: inherit
  tools: Read, Glob, Grep
---

{{BODY}}

## Output Contract

Return findings with file:line evidence.
```

Override defaults or define custom targets (including project-only targets and `required_fields`) in `$XDG_CONFIG_HOME/supagents/config.yaml` (defaulting to `~/.config/supagents/config.yaml`).

For chezmoi repositories, pass `--scope`, `--source-dir`, and `--config` (or `SUPAGENTS_SCOPE`, `SUPAGENTS_SOURCE_DIR`, and `SUPAGENTS_CONFIG`):

```bash
supagents build --scope project --source-dir dot_agents/supagents --config supagents.yaml
```

### Plugin and hooks

Install the standalone [/supagents skill](skills/supagents/SKILL.md) with the GitHub CLI or [Agent Plugins 1.0](https://agent-plugins.org/) manifest ([plugin.json](plugin.json)):

```bash
gh skill install fmind/supagents supagents
copilot plugin install fmind/supagents
```

Or add the Go pre-commit hook to `.pre-commit-config.yaml` (pin `rev` to the latest release tag):

```yaml
repos:
  - repo: https://github.com/fmind/supagents
    rev: vX.Y.Z
    hooks:
      - id: supagents-build
```

## Development

| Task               | Purpose                                                            |
| :----------------- | :----------------------------------------------------------------- |
| `mise run install` | Download Go modules and install Git hooks                          |
| `mise run format`  | Format Go sources, docs, and config files                          |
| `mise run claims`  | Regenerate living specs under `claims/`                            |
| `mise run test`    | Run offline tests with `-race -cover` and verify `claims/` drift   |
| `mise run all`     | Check, single-pass test/claims/coverage, and `CGO_ENABLED=0` build |
| `mise run hosts`   | Probe installed host CLIs with zero model calls                    |
| `mise run vuln`    | Online vulnerability scan via `govulncheck`                        |

## AI Agents

- **Skill and plugin**: Install [skills/supagents/SKILL.md](skills/supagents/SKILL.md) via `gh skill install fmind/supagents supagents`, or load [plugin.json](plugin.json).
- **CLI and SDK**: Use `supagents --help` or `go doc github.com/fmind/supagents/v7` ([pkg.go.dev](https://pkg.go.dev/github.com/fmind/supagents/v7)).
- **Specs and rules**: Read [claims/README.md](claims/README.md) (`claims/json/`) and contributor [AGENTS.md](AGENTS.md).

## Security

Supagents **fails closed** on YAML aliases, escaping symlinks, collisions, and unowned files.

It writes through `os.OpenRoot` with ownership markers, atomic rename, and explicit global cleanup confirmation.

Browse [claims/README.md](claims/README.md) for committed black-box living specifications, and report vulnerabilities via the [security policy](https://github.com/fmind/supagents/security/policy).

## License

[MIT](LICENSE) © Médéric Hurier (Fmind)
