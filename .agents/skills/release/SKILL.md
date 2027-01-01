---
name: release
description: "Prepare and verify supagents-specific manifest and probe deltas for an authorized Go release."
---

# Release

Repo-specific delta checklist for explicitly authorized `supagents` releases.

Follow the global `git-delivery/release` and `go/release` skills for signed tagging, CI/CD watching, immutable release checks, SLSA attestations, Homebrew/Scoop tap verification, and Go proxy checks.

## Repo deltas

### 1. Bump plugin manifest version

- Set `version` to `X.Y.Z` in [plugin.json](../../../plugin.json) before committing `chore(release): vX.Y.Z`.

### 2. Run repo-specific qualification checks

- Run the manifest parity check, full offline gate, vulnerability scan, offline host probes, and GoReleaser snapshot build before pushing `main`.

```bash
SUPAGENTS_RELEASE_TAG="vX.Y.Z" go test -count=1 -run '^TestPluginManifests$' .
mise run format
mise run all
mise run vuln
mise run hosts
goreleaser release --snapshot --clean
mise run clean
```

### 3. Tag and verify via global release skills

- Push `main`, wait for exact-HEAD CI, and push signed tag `refs/tags/vX.Y.Z` via global `git-delivery/release`.
- Run the global `verify_release.py` verifier (`--commit`, `--wait 120`) to verify release immutability, checksums, SLSA attestations, `Casks/supagents.rb`, `bucket/supagents.json`, and `proxy.golang.org`, then smoke-test `go install "$(go list -m)/cmd/supagents@vX.Y.Z"`.

## Documentation

- [CD workflow](../../../.github/workflows/cd.yml)
- [GoReleaser config](../../../.goreleaser.yaml)
