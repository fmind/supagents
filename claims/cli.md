# CLI Contract

Help, version, exit codes, JSON envelopes, environment overrides, and color controls.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     2 |           2 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                             | Title                                                                     | Source                                      |
| ------------- | ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- | ------------------------------------------- |
| [implemented] | [CLI-EXIT](#cli-exit-cli-honors-side-effect-free-help-version-and-posix-exit-codes)            | CLI honors side-effect-free help, version, and POSIX exit codes           | [`claim_cli_test.go`](../claim_cli_test.go) |
| [implemented] | [CLI-JSON](#cli-json-commands-emit-schema-stable-json-envelopes-and-honor-supagents_-env-vars) | Commands emit schema-stable JSON envelopes and honor SUPAGENTS_* env vars | [`claim_cli_test.go`](../claim_cli_test.go) |

## CLI-EXIT: CLI honors side-effect-free help, version, and POSIX exit codes

Bare invocations, invalid flags, and --source-dir without --scope exit 2; --help and --version exit 0 without touching disk.

Status: [implemented] | Source: [`claim_cli_test.go`](../claim_cli_test.go) | Tags: `cli` `exit-codes`

## CLI-JSON: Commands emit schema-stable JSON envelopes and honor SUPAGENTS_* env vars

Supports unified --json output across commands and picks up SUPAGENTS_SCOPE, SUPAGENTS_CONFIG, and SUPAGENTS_SOURCE_DIR.

Status: [implemented] | Source: [`claim_cli_test.go`](../claim_cli_test.go) | Tags: `cli` `env` `json`
