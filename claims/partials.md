# Partial Inheritance

Deduplicated post-order DAG inheritance for _*.md partials, {{BODY}} slots, and opt-outs.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     2 |           2 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                           | Title                                                                  | Source                                                                                              |
| ------------- | -------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| [implemented] | [PART-DAG](#part-dag-diamond-partial-inheritance-deduplicates-ancestors-and-honors-opt-outs) | Diamond partial inheritance deduplicates ancestors and honors opt-outs | [`claim_partials_test.go`](../claim_partials_test.go) (`TestClaimPartialDiamondAndOptOut`)          |
| [implemented] | [PART-FAIL](#part-fail-cyclic-and-symlinked-partials-fail-closed-before-any-writes)          | Cyclic and symlinked partials fail closed before any writes            | [`claim_partials_test.go`](../claim_partials_test.go) (`TestClaimPartialCycleAndSymlinkFailClosed`) |

## Dependencies

```mermaid
flowchart LR
  accTitle: Partial Inheritance Dependencies
  accDescr: Local claim dependencies and direct external prerequisites.
  PART_DAG["PART-DAG"]
  PART_FAIL["PART-FAIL"]
  subgraph ext_security["Safety and Confinement"]
    SEC_ALIAS(["SEC-ALIAS"])
    SEC_SCOPE(["SEC-SCOPE"])
  end
  PART_FAIL --> PART_DAG
  PART_DAG -.-> SEC_ALIAS
  PART_FAIL -.-> SEC_SCOPE
```

## PART-DAG: Diamond partial inheritance deduplicates ancestors and honors opt-outs

Multiple parents extending a shared base merge once in post-order, preserve `{{BODY}}` slots, and respect explicit `TARGET: false` opt-outs.

Metadata:

- Status: [implemented]
- Source: [`claim_partials_test.go`](../claim_partials_test.go) (`TestClaimPartialDiamondAndOptOut`)
- Requires: [SEC-ALIAS](security.md#sec-alias-yaml-aliases-fail-closed-and-auto-global-clean-requires-consent)
- Tags: `inheritance` `partials`

## PART-FAIL: Cyclic and symlinked partials fail closed before any writes

Invalid partial graphs and symlinked `_*.md` files abort compilation cleanly with exit code 1.

Steps:

- [x] Reject cyclic partial inheritance before writing outputs
- [x] Reject symlinked partial before writing outputs

Metadata:

- Status: [implemented]
- Source: [`claim_partials_test.go`](../claim_partials_test.go) (`TestClaimPartialCycleAndSymlinkFailClosed`)
- Requires: [PART-DAG](#part-dag-diamond-partial-inheritance-deduplicates-ancestors-and-honors-opt-outs), [SEC-SCOPE](security.md#sec-scope-symlinked-output-directory-escaping-scope-fails-closed-everywhere)
- Tags: `partials` `security`
