# Architecture

System boundaries, offline package layers, and confined workspace storage.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     2 |           2 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                      | Title                                                 | Source                                                                                      |
| ------------- | --------------------------------------------------------------------------------------- | ----------------------------------------------------- | ------------------------------------------------------------------------------------------- |
| [implemented] | [ARCH-BOUNDARIES](#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) | CLI, Go SDK, and storage boundaries enforce contracts | [`claim_architecture_test.go`](../claim_architecture_test.go) (`TestClaimSystemBoundaries`) |
| [implemented] | [ARCH-LAYERS](#arch-layers-packages-follow-a-one-way-offline-layer-dag)                 | Packages follow a one-way offline layer DAG           | [`claim_architecture_test.go`](../claim_architecture_test.go) (`TestClaimPackageLayers`)    |

## Dependencies

```mermaid
flowchart LR
  accTitle: Architecture Dependencies
  accDescr: Local claim dependencies and direct external prerequisites.
  ARCH_BOUNDARIES["ARCH-BOUNDARIES"]
  ARCH_LAYERS["ARCH-LAYERS"]
  ARCH_BOUNDARIES --> ARCH_LAYERS
```

## ARCH-BOUNDARIES: CLI, Go SDK, and storage boundaries enforce contracts

Inbound CLI and Go SDK surfaces and confined `os.Root` workspace storage are verified through live accept and reject proofs.

Steps:

- [x] boundary: CLI
  - [x] discover: CLI
  - [x] accept: prints version cleanly without disk writes
  - [x] reject: unknown command exits with usage code 2
- [x] boundary: Go SDK
  - [x] accept: compiles sources and partials purely in memory
  - [x] reject: rejects unknown target filter
- [x] boundary: Workspace Storage
  - [x] accept: writes and checks confined outputs atomically
  - [x] reject: refuses unowned file overwrite

Metadata:

- Status: [implemented]
- Source: [`claim_architecture_test.go`](../claim_architecture_test.go) (`TestClaimSystemBoundaries`)
- Requires: [ARCH-LAYERS](#arch-layers-packages-follow-a-one-way-offline-layer-dag)
- Tags: `architecture` `cli` `sdk`
- Diagrams: [System](diagrams/system.md)

## ARCH-LAYERS: Packages follow a one-way offline layer DAG

All production packages stay acyclic from `cmd/supagents` down to `internal/frontmatter` and `internal/fsutil`, keeping the root SDK and core internals transitively free of `os/exec` and `net/http`.

Steps:

- [x] packages: Package Architecture

Metadata:

- Status: [implemented]
- Source: [`claim_architecture_test.go`](../claim_architecture_test.go) (`TestClaimPackageLayers`)
- Tags: `architecture`
- Diagrams: [Packages](diagrams/packages.md)
