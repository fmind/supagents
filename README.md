<p align="center">
  <img src="docs/assets/banner.svg" alt="supagents: Shared subagent instructions across AI coding tools" width="760">
</p>

# Supagents

[![CI](https://github.com/fmind/supagents/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/fmind/supagents/actions/workflows/ci.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/fmind/supagents/v7.svg)](https://pkg.go.dev/github.com/fmind/supagents/v7) [![Release](https://img.shields.io/github/v/release/fmind/supagents)](https://github.com/fmind/supagents/releases/latest) [![Go Version](https://img.shields.io/github/go-mod/go-version/fmind/supagents)](go.mod) [![License: MIT](https://img.shields.io/badge/license-MIT-174EA6)](LICENSE)

Maintain shared subagent instructions across **13 AI coding tools** from one Git source.

Compile Markdown roles into native Markdown or TOML configs with explicit tool settings.

```mermaid
mindmap
  root((supagents))
    Sources
      Roles
      Partials
      config.yaml
    Commands
      init
      build
      check
      list
      clean
    Outputs
      Tools
      Metadata
      Permissions
      Instructions
    Safety
      Offline static binary
      Ownership markers
      Atomic writes
```

## Features

- **One source, 13 tools**: Generate native configs for all 13 harnesses listed below.
- **Native settings**: Merge shared metadata with overrides, passing bodies verbatim.
- **Reusable partials**: Share `_*.md` blocks with `extends` and `TARGET: false` opt-outs.
- **Offline and CI-ready**: Static binary with markers, atomic writes, diffs, and JSON.

## Install

Install with **Homebrew** (macOS / Linux) or **Scoop** (Windows):

```bash
# macOS / Linux
brew install fmind/tap/supagents

# Windows
scoop bucket add fmind https://github.com/fmind/scoop-bucket
scoop install fmind/supagents
```

On macOS, allow unsigned binaries in _Privacy & Security_ or clear quarantine:

```bash
xattr -dr com.apple.quarantine "$(brew --prefix)/Caskroom/supagents"
```

Or use `mise`, Go, `.deb`/`.rpm`/`.apk`/`.pkg.tar.zst`, or [GitHub Releases](https://github.com/fmind/supagents/releases/latest):

```bash
mise use -g github:fmind/supagents
go install github.com/fmind/supagents/v7/cmd/supagents@latest
```

Embed the Go library via `github.com/fmind/supagents/v7` ([Go Reference](https://pkg.go.dev/github.com/fmind/supagents/v7)).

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

Read the assigned files. Report findings with line evidence. Do not edit or delegate.
```

The build writes `.claude/agents/reviewer.md` and `.codex/agents/reviewer.toml`.

See the [complete reviewer example](examples/reviewer.md) for all 13 target blocks.

Only declared target blocks emit files.

Use `OUTPUT` within scope, or `--allow-custom-output` beyond the target directory.

### Commands

| Command            | Purpose                                                       | Key flags                                                             |
| :----------------- | :------------------------------------------------------------ | :-------------------------------------------------------------------- |
| `init NAME`        | Scaffold a new source file with target boilerplate            | `-n`/`--dry-run`, `-f`/`--force`                                      |
| `build`            | Compile sources to target outputs                             | `-n`/`--dry-run`, `--diff`, `--strict`, `-v`/`--verbose`              |
| `check`            | Verify outputs match sources without writing                  | `--diff`, `--strict`, `-v`/`--verbose`, `--allow-custom-output`       |
| `list`             | Show source-to-output mappings as a table or JSON             | `--json`, `--allow-custom-output`                                     |
| `clean`            | Remove obsolete files bearing ownership markers               | `-n`/`--dry-run`, `-y`/`--yes`, `--no-input`, `--allow-custom-output` |
| `completion SHELL` | Print completion scripts for `bash`, `zsh`, `fish`, or `pwsh` | `-h`/`--help`                                                         |

In CI, `supagents check --scope project --strict` exits `1` on drift or warnings.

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

Factor shared settings into `_*.md` partials, then include them with `extends: _readonly`:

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

Override defaults or add custom targets in `$XDG_CONFIG_HOME/supagents/config.yaml`.

Custom targets support project-only paths and `required_fields`.

The default config path is `~/.config/supagents/config.yaml`.

For chezmoi repos, pass `--scope`, `--source-dir`, and `--config` (or `SUPAGENTS_*` env):

```bash
supagents build --scope project --source-dir dot_agents/supagents --config supagents.yaml
```

### Plugin and hooks

Install the [/supagents skill](skills/supagents/SKILL.md) via `gh` or the [Agent Plugins 1.0](https://agent-plugins.org/) manifest ([plugin.json](plugin.json)):

```bash
gh skill install fmind/supagents supagents
copilot plugin install fmind/supagents
```

Or add the pre-commit hook to `.pre-commit-config.yaml` (pin `rev` to the latest tag):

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

- **Skill**: Install [SKILL.md](skills/supagents/SKILL.md) with `gh skill install fmind/supagents supagents`, or load [plugin.json](plugin.json).
- **CLI and SDK**: Use `supagents --help` or `go doc github.com/fmind/supagents/v7`.
- **Specs and rules**: Read [claims/README.md](claims/README.md) (`claims/json/`) and contributor [AGENTS.md](AGENTS.md).

## Security

Supagents **fails closed** on YAML aliases, escaping symlinks, collisions, and unowned files.

Writes use `os.OpenRoot`, ownership markers, atomic rename, and global clean consent.

See [claims/README.md](claims/README.md) for specs and the [security policy](https://github.com/fmind/supagents/security/policy) to report issues.

## License

[MIT](LICENSE) © Médéric Hurier (Fmind)
