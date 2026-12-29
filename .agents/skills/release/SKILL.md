---
name: release
description: "Prepare, tag, publish, and verify a supagents Go release via GoReleaser, GitHub Releases, and the Go module proxy."
---

# Release

Repo-specific checklist for explicitly authorized `supagents` releases.

The `cd.yml` workflow gates every version tag on `ci.yml`, verifies `plugin.json` matches the tag, publishes static binaries with provenance, and warms `proxy.golang.org`.

## Workflow

### 1. Bump plugin manifest version

- Set `version` to `X.Y.Z` in [plugin.json](../../../plugin.json).

### 2. Qualify locally

- Run the manifest version check, full gate, vulnerability scan, host probe, and GoReleaser snapshot build before committing.

```bash
SUPAGENTS_RELEASE_TAG="vX.Y.Z" go test -count=1 -run '^TestPluginManifests$' .
mise run all
mise run vuln
mise run hosts
goreleaser release --snapshot --clean
mise run clean
```

### 3. Commit, push, and tag

- Commit `chore(release): vX.Y.Z` with Lefthook enabled, push `origin main`, and wait for exact-HEAD CI to pass.
- Create and verify a signed annotated tag (explicit `-a` skips signing even with `tag.forceSignAnnotated=true`), then push it to trigger `cd.yml`.

```bash
git tag -s "vX.Y.Z" -m "vX.Y.Z" "$(git rev-parse HEAD)"
git verify-tag "vX.Y.Z"
git push origin "refs/tags/vX.Y.Z"
```

### 4. Verify publication

- Confirm GitHub Release assets and `checksums.txt` are published.
- Confirm `Casks/supagents.rb` is updated by `fmind/homebrew-tap`'s `update.yml` workflow (dispatched using `HOMEBREW_TAP_TOKEN` with `Actions: Read and write` only) and `bucket/supagents.json` is updated by `fmind/scoop-bucket`'s `update.yml` workflow (dispatched using `SCOOP_BUCKET_TOKEN` with `Actions: Read and write` only) in the `release` GitHub environment.
- Confirm `supagents` is listed accurately in both `fmind/homebrew-tap` and `fmind/scoop-bucket` `README.md` tables when onboarding or changing its description.
- Verify provenance with `gh attestation verify <archive> --repo fmind/supagents --deny-self-hosted-runners --signer-workflow fmind/supagents/.github/workflows/cd.yml --source-ref refs/tags/vX.Y.Z` and test installation via `go install github.com/fmind/supagents/v6/cmd/supagents@vX.Y.Z`.

## Gotchas

### Release boundaries

- **Never bypass hooks or CI**: Leave Lefthook checks enabled and wait for exact-HEAD CI before pushing tags.
- **Keep tags immutable**: Never move or delete a published release tag once pushed.

## Documentation

- [CD workflow](../../../.github/workflows/cd.yml)
- [GoReleaser config](../../../.goreleaser.yaml)
