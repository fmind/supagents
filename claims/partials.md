# Partial Inheritance

Deduplicated post-order DAG inheritance for _*.md partials, {{BODY}} slots, and opt-outs.

| Total | Implemented | Todo | Skipped | Broken |
| ----: | ----------: | ---: | ------: | -----: |
|     2 |           2 |    0 |       0 |      0 |

## Overview

| Status        | ID                                                                                               | Title                                                                       | Source                                                |
| ------------- | ------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------- | ----------------------------------------------------- |
| [implemented] | [PART-DAG](#part-dag-diamond-partial-inheritance-deduplicates-ancestors-and-honors-target-false) | Diamond partial inheritance deduplicates ancestors and honors TARGET: false | [`claim_partials_test.go`](../claim_partials_test.go) |
| [implemented] | [PART-FAIL](#part-fail-cyclic-and-symlinked-partials-fail-closed-before-any-writes)              | Cyclic and symlinked partials fail closed before any writes                 | [`claim_partials_test.go`](../claim_partials_test.go) |

## PART-DAG: Diamond partial inheritance deduplicates ancestors and honors TARGET: false

Multiple parents extending a shared base merge once in post-order, preserve {{BODY}} slots, and respect explicit target opt-outs.

Status: [implemented] | Source: [`claim_partials_test.go`](../claim_partials_test.go) | Tags: `inheritance` `partials`

## PART-FAIL: Cyclic and symlinked partials fail closed before any writes

Invalid partial graphs and symlinked _*.md files abort compilation cleanly with exit code 1.

Steps:

- [x] Reject cyclic partial inheritance before writing outputs
- [x] Reject symlinked partial before writing outputs

Status: [implemented] | Source: [`claim_partials_test.go`](../claim_partials_test.go) | Tags: `partials` `security`
