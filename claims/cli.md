# CLI Contract

Help, version, exit codes, JSON envelopes, environment overrides, and color controls.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     2 |           2 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                  | Title                                                           | Source                                                                          |
| ------------- | ----------------------------------------------------------------------------------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| [implemented] | [CLI-EXIT](#cli-exit-cli-honors-side-effect-free-help-version-and-posix-exit-codes) | CLI honors side-effect-free help, version, and POSIX exit codes | [`claim_cli_test.go`](../claim_cli_test.go) (`TestClaimCLIExitCodesAndHelp`)    |
| [implemented] | [CLI-JSON](#cli-json-commands-emit-stable-json-envelopes-and-honor-env-overrides)   | Commands emit stable JSON envelopes and honor env overrides     | [`claim_cli_test.go`](../claim_cli_test.go) (`TestClaimCLIJSONAndEnvOverrides`) |

## Dependencies

```mermaid
flowchart LR
  accTitle: CLI Contract Dependencies
  accDescr: Local claim dependencies and direct external prerequisites.
  CLI_EXIT["CLI-EXIT"]
  CLI_JSON["CLI-JSON"]
  subgraph ext_architecture["Architecture"]
    ARCH_BOUNDARIES(["ARCH-BOUNDARIES"])
  end
  subgraph ext_compile["Compilation and Lifecycle"]
    COMP_ALL(["COMP-ALL"])
  end
  CLI_JSON --> CLI_EXIT
  CLI_EXIT -.-> ARCH_BOUNDARIES
  CLI_JSON -.-> COMP_ALL
```

## CLI-EXIT: CLI honors side-effect-free help, version, and POSIX exit codes

Bare invocations, invalid flags, and `--source-dir` without `--scope` exit 2; `--help` and `--version` exit 0 without touching disk.

Metadata:

- Status: [implemented]
- Source: [`claim_cli_test.go`](../claim_cli_test.go) (`TestClaimCLIExitCodesAndHelp`)
- Requires: [ARCH-BOUNDARIES](architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts)
- Tags: `cli` `exit-codes`

## CLI-JSON: Commands emit stable JSON envelopes and honor env overrides

Supports unified `--json` output across commands and picks up `SUPAGENTS_SCOPE`, `SUPAGENTS_CONFIG`, and `SUPAGENTS_SOURCE_DIR`.

Metadata:

- Status: [implemented]
- Source: [`claim_cli_test.go`](../claim_cli_test.go) (`TestClaimCLIJSONAndEnvOverrides`)
- Requires: [CLI-EXIT](#cli-exit-cli-honors-side-effect-free-help-version-and-posix-exit-codes), [COMP-ALL](compile.md#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly)
- Tags: `cli` `env` `json`
