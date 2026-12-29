# Compilation & Lifecycle

End-to-end scaffolding, compilation, drift checking, listing, and cleanup across all bundled targets.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     3 |           3 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                              | Title                                                                     | Source                                              |
| ------------- | ----------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- | --------------------------------------------------- |
| [implemented] | [COMP-ALL](#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly)           | Default init scaffolds all bundled targets and compiles cleanly           | [`claim_compile_test.go`](../claim_compile_test.go) |
| [implemented] | [COMP-CFG](#comp-cfg-custom-config-and---source-dir-redirect-outputs-without-touching-defaults) | Custom config and --source-dir redirect outputs without touching defaults | [`claim_compile_test.go`](../claim_compile_test.go) |
| [implemented] | [COMP-DRIFT](#comp-drift-check-detects-missing-modified-and-obsolete-outputs-without-writing)   | Check detects missing, modified, and obsolete outputs without writing     | [`claim_compile_test.go`](../claim_compile_test.go) |

## COMP-ALL: Default init scaffolds all bundled targets and compiles cleanly

Scaffolding without --target emits valid configurations for every bundled harness, including Codex and Vibe TOML, and passes strict check with zero drift.

Steps:

- [x] Scaffold reviewer without --target
- [x] Build strictly and verify Codex and Vibe TOML parse
- [x] Verify strict check reports 13 unchanged and 0 obsolete
- [x] Delete source and clean orphaned outputs

Records:

- `targets`: `13`

Status: [implemented] | Source: [`claim_compile_test.go`](../claim_compile_test.go) | Tags: `compile` `targets`

## COMP-CFG: Custom config and --source-dir redirect outputs without touching defaults

Supports chezmoi-style source and output directories via --config and --source-dir.

Status: [implemented] | Source: [`claim_compile_test.go`](../claim_compile_test.go) | Tags: `chezmoi` `config`

## COMP-DRIFT: Check detects missing, modified, and obsolete outputs without writing

Running check --strict --diff fails with exit 1 and prints unified diffs while leaving disk untouched.

Status: [implemented] | Source: [`claim_compile_test.go`](../claim_compile_test.go) | Tags: `check` `diff`
