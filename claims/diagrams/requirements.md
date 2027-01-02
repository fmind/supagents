# Requirements

See [Claims](../README.md) and [CONTEXT.md](../CONTEXT.md).

## Claim Requirements

Metadata:

- Modules: 5
- Claims: 12
- Dependencies: 15

```mermaid
flowchart LR
  accTitle: Claim Requirements
  accDescr: Cross-module requirement dependencies aggregated by module.
  architecture["Architecture"]
  cli["CLI Contract"]
  compile["Compilation and Lifecycle"]
  partials["Partial Inheritance"]
  security["Safety and Confinement"]
  cli -->|"1"| architecture
  cli -->|"1"| compile
  compile -->|"1"| architecture
  compile -->|"2"| security
  partials -->|"2"| security
  security -->|"3"| architecture
```

| Status | Claim | Module | Title | Requires | Required by |
| --- | --- | --- | --- | --- | --- |
| [implemented] | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) | [Architecture](../architecture.md) | CLI, Go SDK, and storage boundaries enforce contracts | [ARCH-LAYERS](../architecture.md#arch-layers-packages-follow-a-one-way-offline-layer-dag) | [CLI-EXIT](../cli.md#cli-exit-cli-honors-side-effect-free-help-version-and-posix-exit-codes), [COMP-ALL](../compile.md#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly), [SEC-ALIAS](../security.md#sec-alias-yaml-aliases-fail-closed-and-auto-global-clean-requires-consent), [SEC-OWNER](../security.md#sec-owner-build-refuses-handwritten-overwrites-before-writing-any-target), [SEC-SCOPE](../security.md#sec-scope-symlinked-output-directory-escaping-scope-fails-closed-everywhere) |
| [implemented] | [ARCH-LAYERS](../architecture.md#arch-layers-packages-follow-a-one-way-offline-layer-dag) | [Architecture](../architecture.md) | Packages follow a one-way offline layer DAG |  | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) |
| [implemented] | [CLI-EXIT](../cli.md#cli-exit-cli-honors-side-effect-free-help-version-and-posix-exit-codes) | [CLI Contract](../cli.md) | CLI honors side-effect-free help, version, and POSIX exit codes | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) | [CLI-JSON](../cli.md#cli-json-commands-emit-stable-json-envelopes-and-honor-env-overrides) |
| [implemented] | [CLI-JSON](../cli.md#cli-json-commands-emit-stable-json-envelopes-and-honor-env-overrides) | [CLI Contract](../cli.md) | Commands emit stable JSON envelopes and honor env overrides | [CLI-EXIT](../cli.md#cli-exit-cli-honors-side-effect-free-help-version-and-posix-exit-codes), [COMP-ALL](../compile.md#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly) |  |
| [implemented] | [COMP-ALL](../compile.md#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly) | [Compilation & Lifecycle](../compile.md) | Default init scaffolds all bundled targets and compiles cleanly | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts), [SEC-OWNER](../security.md#sec-owner-build-refuses-handwritten-overwrites-before-writing-any-target) | [CLI-JSON](../cli.md#cli-json-commands-emit-stable-json-envelopes-and-honor-env-overrides), [COMP-CFG](../compile.md#comp-cfg-custom-config-and-source-directory-redirect-outputs-cleanly), [COMP-DRIFT](../compile.md#comp-drift-check-detects-missing-modified-and-obsolete-outputs-without-writing) |
| [implemented] | [COMP-CFG](../compile.md#comp-cfg-custom-config-and-source-directory-redirect-outputs-cleanly) | [Compilation & Lifecycle](../compile.md) | Custom config and source directory redirect outputs cleanly | [COMP-ALL](../compile.md#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly), [SEC-SCOPE](../security.md#sec-scope-symlinked-output-directory-escaping-scope-fails-closed-everywhere) |  |
| [implemented] | [COMP-DRIFT](../compile.md#comp-drift-check-detects-missing-modified-and-obsolete-outputs-without-writing) | [Compilation & Lifecycle](../compile.md) | Check detects missing, modified, and obsolete outputs without writing | [COMP-ALL](../compile.md#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly) |  |
| [implemented] | [PART-DAG](../partials.md#part-dag-diamond-partial-inheritance-deduplicates-ancestors-and-honors-opt-outs) | [Partial Inheritance](../partials.md) | Diamond partial inheritance deduplicates ancestors and honors opt-outs | [SEC-ALIAS](../security.md#sec-alias-yaml-aliases-fail-closed-and-auto-global-clean-requires-consent) | [PART-FAIL](../partials.md#part-fail-cyclic-and-symlinked-partials-fail-closed-before-any-writes) |
| [implemented] | [PART-FAIL](../partials.md#part-fail-cyclic-and-symlinked-partials-fail-closed-before-any-writes) | [Partial Inheritance](../partials.md) | Cyclic and symlinked partials fail closed before any writes | [PART-DAG](../partials.md#part-dag-diamond-partial-inheritance-deduplicates-ancestors-and-honors-opt-outs), [SEC-SCOPE](../security.md#sec-scope-symlinked-output-directory-escaping-scope-fails-closed-everywhere) |  |
| [implemented] | [SEC-ALIAS](../security.md#sec-alias-yaml-aliases-fail-closed-and-auto-global-clean-requires-consent) | [Safety & Confinement](../security.md) | YAML aliases fail closed and auto-global clean requires consent | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) | [PART-DAG](../partials.md#part-dag-diamond-partial-inheritance-deduplicates-ancestors-and-honors-opt-outs) |
| [implemented] | [SEC-OWNER](../security.md#sec-owner-build-refuses-handwritten-overwrites-before-writing-any-target) | [Safety & Confinement](../security.md) | Build refuses handwritten overwrites before writing any target | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) | [COMP-ALL](../compile.md#comp-all-default-init-scaffolds-all-bundled-targets-and-compiles-cleanly) |
| [implemented] | [SEC-SCOPE](../security.md#sec-scope-symlinked-output-directory-escaping-scope-fails-closed-everywhere) | [Safety & Confinement](../security.md) | Symlinked output directory escaping scope fails closed everywhere | [ARCH-BOUNDARIES](../architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts) | [COMP-CFG](../compile.md#comp-cfg-custom-config-and-source-directory-redirect-outputs-cleanly), [PART-FAIL](../partials.md#part-fail-cyclic-and-symlinked-partials-fail-closed-before-any-writes) |
