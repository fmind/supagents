# Safety & Confinement

Ownership markers, symlink and scope confinement, YAML alias rejection, and global cleanup consent.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     3 |           3 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                             | Title                                                                  | Source                                                |
| ------------- | ---------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- | ----------------------------------------------------- |
| [implemented] | [SEC-ALIAS](#sec-alias-yaml-aliases-fail-closed-and-auto-global-clean-requires-consent)        | YAML aliases fail closed and auto-global clean requires consent        | [`claim_security_test.go`](../claim_security_test.go) |
| [implemented] | [SEC-OWNER](#sec-owner-build-refuses-to-overwrite-handwritten-files-before-writing-any-target) | Build refuses to overwrite handwritten files before writing any target | [`claim_security_test.go`](../claim_security_test.go) |
| [implemented] | [SEC-SCOPE](#sec-scope-symlinked-output-directory-escaping-scope-fails-closed-across-commands) | Symlinked output directory escaping scope fails closed across commands | [`claim_security_test.go`](../claim_security_test.go) |

## SEC-ALIAS: YAML aliases fail closed and auto-global clean requires consent

Rejects YAML anchor aliases in frontmatter and refuses unconfirmed deletions in auto-detected global scope.

Steps:

- [x] Reject YAML alias in source frontmatter
- [x] Refuse unconfirmed auto-detected global cleanup

Status: [implemented] | Source: [`claim_security_test.go`](../claim_security_test.go) | Tags: `security` `yaml`

## SEC-OWNER: Build refuses to overwrite handwritten files before writing any target

An existing output without the generated ownership marker aborts the entire build without touching siblings.

Status: [implemented] | Source: [`claim_security_test.go`](../claim_security_test.go) | Tags: `ownership` `security`

## SEC-SCOPE: Symlinked output directory escaping scope fails closed across commands

Default project output directories that traverse a symlink escaping project scope abort build, check, and clean.

Steps:

- [x] Reject absolute OUTPUT dotdot traversal through symlinks

Status: [implemented] | Source: [`claim_security_test.go`](../claim_security_test.go) | Tags: `security` `symlinks`
