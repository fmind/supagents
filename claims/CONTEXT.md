# Context

Supagents maintains shared subagent instructions across AI coding tools by compiling Markdown sources into native harness files.

## Boundaries and non-goals

- **Pass-through compiler**: Supagents merges shared frontmatter with per-target overrides and preserves the Markdown body. It does not translate tool names, permissions, or model IDs across harnesses.
- **No model calls**: Compilation, checking, cleaning, and host discovery probes never contact model APIs.
- **Runtime enforcement**: Generated instructions describe intent. Actual tool and permission enforcement belongs to each host harness.

## Safety invariants

- **Ownership markers**: Only regular files bearing the generated ownership marker comment are overwritten or removed. Handwritten files, binaries, directories, FIFOs, oversized files, and symlinks fail closed.
- **Scope confinement**: Sources, partials, and outputs stay within the selected project or global scope. Explicit `--source-dir` requires `--scope` (or `SUPAGENTS_SCOPE`) to prevent silent global writes, and symlinked project output directories (unless opted in via `allow_symlink_project_dir`), reparse points, and escaping `OUTPUT` directives fail before any writes.
- **Atomic writes**: Every generated file is written through `os.OpenRoot` to a same-directory temp file, fsynced, and renamed while honoring the process umask.
- **YAML safety**: Frontmatter byte size, parse-time nesting depth, YAML aliases, non-scalar or canonicalized duplicate mapping keys, excessive node counts, and multi-document configs are rejected.
- **Exit contract**: `0` for success, `1` for operational/drift/strict-warning failures, `2` for CLI usage errors, `130` for `SIGINT`, and `143` for `SIGTERM`.
