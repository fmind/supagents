# Compilation & Lifecycle

End-to-end scaffolding, compilation, drift checking, listing, and cleanup across all bundled targets.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     3 |           3 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                            | Title                                                                 | Source                                                                                         |
| ------------- | --------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| [implemented] | [COMP-ALL](#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly)         | Default init scaffolds all bundled targets and compiles cleanly       | [`claim_compile_test.go`](../claim_compile_test.go) (`TestClaimInitBuildCheckCleanAllTargets`) |
| [implemented] | [COMP-CFG](#comp-cfg-custom-config-and-source-directory-redirect-outputs-cleanly)             | Custom config and source directory redirect outputs cleanly           | [`claim_compile_test.go`](../claim_compile_test.go) (`TestClaimCustomConfigAndChezmoiLayout`)  |
| [implemented] | [COMP-DRIFT](#comp-drift-check-detects-missing-modified-and-obsolete-outputs-without-writing) | Check detects missing, modified, and obsolete outputs without writing | [`claim_compile_test.go`](../claim_compile_test.go) (`TestClaimCheckDetectsDriftAndDiff`)      |

## Dependencies

```mermaid
flowchart LR
  accTitle: Compilation and Lifecycle Dependencies
  accDescr: Local claim dependencies and direct external prerequisites.
  COMP_ALL["COMP-ALL"]
  COMP_CFG["COMP-CFG"]
  COMP_DRIFT["COMP-DRIFT"]
  subgraph ext_architecture["Architecture"]
    ARCH_BOUNDARIES(["ARCH-BOUNDARIES"])
  end
  subgraph ext_security["Safety and Confinement"]
    SEC_OWNER(["SEC-OWNER"])
    SEC_SCOPE(["SEC-SCOPE"])
  end
  COMP_CFG --> COMP_ALL
  COMP_DRIFT --> COMP_ALL
  COMP_ALL -.-> ARCH_BOUNDARIES
  COMP_ALL -.-> SEC_OWNER
  COMP_CFG -.-> SEC_SCOPE
```

## COMP-ALL: Default init scaffolds all bundled targets and compiles cleanly

Scaffolding without `--target` emits valid configurations for every bundled harness, including Codex and Vibe TOML, and passes strict check with zero drift.

Steps:

- [x] Scaffold reviewer without --target
- [x] Build strictly and verify Codex and Vibe TOML parse
- [x] Verify strict check reports 13 unchanged and 0 obsolete
- [x] Delete source and clean orphaned outputs

Records:

- `targets`: `13`

Metadata:

- Status: [implemented]
- Source: [`claim_compile_test.go`](../claim_compile_test.go) (`TestClaimInitBuildCheckCleanAllTargets`)
- Requires: [ARCH-BOUNDARIES](architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts), [SEC-OWNER](security.md#sec-owner-build-refuses-handwritten-overwrites-before-writing-any-target)
- Tags: `compile` `targets`

## COMP-CFG: Custom config and source directory redirect outputs cleanly

Supports chezmoi-style source and output directories via `--config` and `--source-dir` without touching default paths.

Metadata:

- Status: [implemented]
- Source: [`claim_compile_test.go`](../claim_compile_test.go) (`TestClaimCustomConfigAndChezmoiLayout`)
- Requires: [COMP-ALL](#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly), [SEC-SCOPE](security.md#sec-scope-symlinked-output-directory-escaping-scope-fails-closed-everywhere)
- Tags: `chezmoi` `config`

## COMP-DRIFT: Check detects missing, modified, and obsolete outputs without writing

Running `check --strict --diff` fails with exit 1 and prints unified diffs while leaving disk untouched.

Metadata:

- Status: [implemented]
- Source: [`claim_compile_test.go`](../claim_compile_test.go) (`TestClaimCheckDetectsDriftAndDiff`)
- Requires: [COMP-ALL](#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly)
- Tags: `check` `diff`
