# Packages

See [Claims](../README.md) and [CONTEXT.md](../CONTEXT.md).

## Package Architecture

Metadata:

- Packages: 9
- Direct imports: 16 (11 shown after transitive reduction)
- Proven by: [ARCH-LAYERS](../architecture.md#arch-layers-packages-follow-a-one-way-offline-layer-dag) ([`claim_architecture_test.go`](../../claim_architecture_test.go))
- Verified policies:
  - `forbid deps . -> net/http`
  - `forbid deps . -> os/exec`
  - `forbid deps internal/frontmatter -> os/exec`
  - `forbid deps internal/fsutil -> os/exec`
  - `strict acyclic layers`

```mermaid
flowchart TB
  accTitle: Package Architecture
  accDescr: Transitive reduction of the verified acyclic Go package dependency graph.
  cmd_supagents["L4: cmd/supagents"]
  internal_cli["L3: internal/cli"]
  internal_hosts["L3: internal/hosts"]
  root_pkg["L2: root (.)"]
  internal_render["L1: internal/render"]
  internal_sources["L1: internal/sources"]
  internal_targets["L1: internal/targets"]
  internal_frontmatter["L0: internal/frontmatter"]
  internal_fsutil["L0: internal/fsutil"]
  cmd_supagents --> internal_cli
  internal_cli --> root_pkg
  internal_hosts --> root_pkg
  root_pkg --> internal_render
  root_pkg --> internal_sources
  root_pkg --> internal_targets
  internal_render --> internal_frontmatter
  internal_render --> internal_fsutil
  internal_sources --> internal_frontmatter
  internal_sources --> internal_fsutil
  internal_targets --> internal_frontmatter
```

| Layer                             | Package                | Description                                                                                                                                  |
| --------------------------------- | ---------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| L4 (CLI Entrypoint)               | `cmd/supagents`        | Command supagents compiles shared Markdown subagent sources and _*.md partials into native configurations across supported coding harnesses. |
| L3 (CLI and Host Probes)          | `internal/cli`         | Package cli implements the urfave/cli/v3 command-line interface for supagents.                                                               |
| L3 (CLI and Host Probes)          | `internal/hosts`       | Package hosts probes installed coding-harness CLIs against a synthetic compiled reviewer profile without executing any model calls.          |
| L2 (Public Compiler SDK)          | `.`                    | Package supagents compiles shared Markdown subagent sources and _*.md partials into native configurations across supported coding harnesses. |
| L1 (Targets, Render, and Sources) | `internal/render`      | Package render serializes subagent outputs to Markdown or TOML, checks ownership markers, and produces unified diffs.                        |
| L1 (Targets, Render, and Sources) | `internal/sources`     | Package sources parses concrete subagent sources, _*.md partials, and deduplicated post-order DAG inheritance.                               |
| L1 (Targets, Render, and Sources) | `internal/targets`     | Package targets holds the canonical metadata for all bundled coding-harness targets.                                                         |
| L0 (Frontmatter and Filesystem)   | `internal/frontmatter` | Package frontmatter provides Markdown frontmatter splitting, alias-free YAML node parsing, and deep cloning/merging helpers.                 |
| L0 (Frontmatter and Filesystem)   | `internal/fsutil`      | Package fsutil provides confined filesystem operations, control-character checks, home expansion, and atomic file writes.                    |
