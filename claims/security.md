# Safety & Confinement

Ownership markers, symlink and scope confinement, YAML alias rejection, and global cleanup consent.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     3 |           3 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                        | Title                                                             | Source                                                                                                             |
| ------------- | ----------------------------------------------------------------------------------------- | ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| [implemented] | [SEC-ALIAS](#sec-alias-yaml-aliases-fail-closed-and-auto-global-clean-requires-consent)   | YAML aliases fail closed and auto-global clean requires consent   | [`claim_security_test.go`](../claim_security_test.go) (`TestClaimRejectsYAMLAliasesAndRequiresGlobalCleanConsent`) |
| [implemented] | [SEC-OWNER](#sec-owner-build-refuses-handwritten-overwrites-before-writing-any-target)    | Build refuses handwritten overwrites before writing any target    | [`claim_security_test.go`](../claim_security_test.go) (`TestClaimRefusesUnownedOverwrite`)                         |
| [implemented] | [SEC-SCOPE](#sec-scope-symlinked-output-directory-escaping-scope-fails-closed-everywhere) | Symlinked output directory escaping scope fails closed everywhere | [`claim_security_test.go`](../claim_security_test.go) (`TestClaimRejectsSymlinkOutputDirEscapingScope`)            |

## Dependencies

```mermaid
flowchart LR
  accTitle: Safety and Confinement Dependencies
  accDescr: Local claim dependencies and direct external prerequisites.
  SEC_ALIAS["SEC-ALIAS"]
  SEC_OWNER["SEC-OWNER"]
  SEC_SCOPE["SEC-SCOPE"]
  subgraph ext_architecture["Architecture"]
    ARCH_BOUNDARIES(["ARCH-BOUNDARIES"])
  end
  SEC_ALIAS -.-> ARCH_BOUNDARIES
  SEC_OWNER -.-> ARCH_BOUNDARIES
  SEC_SCOPE -.-> ARCH_BOUNDARIES
```

## SEC-ALIAS: YAML aliases fail closed and auto-global clean requires consent

Rejects YAML anchor aliases in frontmatter and refuses unconfirmed deletions in auto-detected global scope.

Steps:

- [x] Reject YAML alias in source frontmatter
- [x] Refuse unconfirmed auto-detected global cleanup

Metadata:

- Status: [implemented]
- Source: [`claim_security_test.go`](../claim_security_test.go) (`TestClaimRejectsYAMLAliasesAndRequiresGlobalCleanConsent`)
- Requires: [ARCH-BOUNDARIES](architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts)
- Tags: `security` `yaml`

## SEC-OWNER: Build refuses handwritten overwrites before writing any target

An existing output without the generated ownership marker aborts the entire build without touching siblings.

Metadata:

- Status: [implemented]
- Source: [`claim_security_test.go`](../claim_security_test.go) (`TestClaimRefusesUnownedOverwrite`)
- Requires: [ARCH-BOUNDARIES](architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts)
- Tags: `ownership` `security`

## SEC-SCOPE: Symlinked output directory escaping scope fails closed everywhere

Default project output directories that traverse a symlink escaping project scope abort `build`, `check`, and `clean`.

Steps:

- [x] Reject absolute OUTPUT dotdot traversal through symlinks

Metadata:

- Status: [implemented]
- Source: [`claim_security_test.go`](../claim_security_test.go) (`TestClaimRejectsSymlinkOutputDirEscapingScope`)
- Requires: [ARCH-BOUNDARIES](architecture.md#arch-boundaries-cli-go-sdk-and-storage-boundaries-enforce-contracts)
- Tags: `security` `symlinks`
