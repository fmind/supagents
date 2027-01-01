# Claims

Supagents maintains shared subagent instructions across AI coding tools by compiling Markdown sources into native harness files.

See [CONTEXT.md](CONTEXT.md) for background context and agreed assumptions.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|    12 |          12 |    0 |       0 |      0 |

## Modules

| Module                                | Summary                                                                                               | Total | Implemented | Todo | Skipped | Broken |
| ------------------------------------- | ----------------------------------------------------------------------------------------------------- | ----: | ----------: | ---: | ------: | -----: |
| [Architecture](architecture.md)       | System boundaries, offline package layers, and confined workspace storage.                            |     2 |           2 |    0 |       0 |      0 |
| [CLI Contract](cli.md)                | Help, version, exit codes, JSON envelopes, environment overrides, and color controls.                 |     2 |           2 |    0 |       0 |      0 |
| [Compilation & Lifecycle](compile.md) | End-to-end scaffolding, compilation, drift checking, listing, and cleanup across all bundled targets. |     3 |           3 |    0 |       0 |      0 |
| [Partial Inheritance](partials.md)    | Deduplicated post-order DAG inheritance for _*.md partials, {{BODY}} slots, and opt-outs.             |     2 |           2 |    0 |       0 |      0 |
| [Safety & Confinement](security.md)   | Ownership markers, symlink and scope confinement, YAML alias rejection, and global cleanup consent.   |     3 |           3 |    0 |       0 |      0 |

## Diagrams

Visual diagrams compiled from verified claims and requirement links.

| Group                                    | Kinds          | Summary                               | Claims |
| ---------------------------------------- | -------------- | ------------------------------------- | -----: |
| [Packages](diagrams/packages.md)         | `packages`     | 9 packages, 16 imports, 5 policies    |      1 |
| [Requirements](diagrams/requirements.md) | `requirements` | 12 claims, 5 modules, 15 dependencies |     12 |
| [System](diagrams/system.md)             | `boundaries`   | 3 boundaries                          |      1 |

## Tags

| Tag            | Total | Implemented | Todo | Skipped | Broken |
| -------------- | ----: | ----------: | ---: | ------: | -----: |
| `architecture` |     2 |           2 |    0 |       0 |      0 |
| `check`        |     1 |           1 |    0 |       0 |      0 |
| `chezmoi`      |     1 |           1 |    0 |       0 |      0 |
| `cli`          |     3 |           3 |    0 |       0 |      0 |
| `compile`      |     1 |           1 |    0 |       0 |      0 |
| `config`       |     1 |           1 |    0 |       0 |      0 |
| `diff`         |     1 |           1 |    0 |       0 |      0 |
| `env`          |     1 |           1 |    0 |       0 |      0 |
| `exit-codes`   |     1 |           1 |    0 |       0 |      0 |
| `inheritance`  |     1 |           1 |    0 |       0 |      0 |
| `json`         |     1 |           1 |    0 |       0 |      0 |
| `ownership`    |     1 |           1 |    0 |       0 |      0 |
| `partials`     |     2 |           2 |    0 |       0 |      0 |
| `sdk`          |     1 |           1 |    0 |       0 |      0 |
| `security`     |     4 |           4 |    0 |       0 |      0 |
| `symlinks`     |     1 |           1 |    0 |       0 |      0 |
| `targets`      |     1 |           1 |    0 |       0 |      0 |
| `yaml`         |     1 |           1 |    0 |       0 |      0 |
