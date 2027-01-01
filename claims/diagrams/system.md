# System

See [Claims](../README.md) and [CONTEXT.md](../CONTEXT.md).

## Boundaries

```mermaid
flowchart LR
  accTitle: System boundaries
  accDescr: Runtime-verified inbound actors, external services, and data stores grounded in passing claims.
  system["supagents"]
  in_Developer_CI(["Developer / CI"])
  in_Developer_CI -->|"CLI"| system
  in_Go_Embedder(["Go Embedder"])
  in_Go_Embedder -->|"Go SDK (Compile / Workspace)"| system
  store_Project_Global_Dirs[("Project / Global Dirs")]
  system -->|"Workspace Storage (os.Root)"| store_Project_Global_Dirs
```

| Kind      | Name              | Peer                  | Transport             | Capabilities                              | Proven by                                                                                                 |
| --------- | ----------------- | --------------------- | --------------------- | ----------------------------------------- | --------------------------------------------------------------------------------------------------------- |
| `inbound` | CLI               | Developer / CI        | `CLI`                 | `build`, `check`, `clean`, `init`, `list` | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) |
| `inbound` | Go SDK            | Go Embedder           | `Compile / Workspace` |                                           | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) |
| `store`   | Workspace Storage | Project / Global Dirs | `os.Root`             |                                           | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) |

### Verified Rules

| Boundary          | Kind     | Rule                                           |
| ----------------- | -------- | ---------------------------------------------- |
| CLI               | `accept` | prints version cleanly without disk writes     |
| CLI               | `reject` | unknown command exits with usage code 2        |
| Go SDK            | `accept` | compiles sources and partials purely in memory |
| Go SDK            | `reject` | rejects unknown target filter                  |
| Workspace Storage | `accept` | writes and checks confined outputs atomically  |
| Workspace Storage | `reject` | refuses unowned file overwrite                 |
