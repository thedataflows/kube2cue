---
type: Issue
title: "Pin third-party workflow actions to reviewed revisions"
description: "Make third-party CI and release tooling reproducible across runs of the same commit."
tags: [issue, ci, release, security]
---

# ISSUE 0012: Pin third-party workflow actions to reviewed revisions

- **Type**: chore
- **Status**: open
- **Priority**: medium
- **Labels**: [ci, release, security]
- **Assignee**: none
- **Related**: none
- **Related code**: [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml#L25-L48), [`.github/workflows/release.yml`](../../.github/workflows/release.yml#L20-L37), [`mise.toml`](../../mise.toml#L4-L5), [`test/release.sh`](../../test/release.sh#L15-L34)
- **Closing commits**: none

## Summary

Make third-party CI and release tooling reproducible across runs of the same
commit.

## Details

Review finding M10 at `af23ed7`.

The workflows used mutable tags for the lint, mise and GoReleaser actions. The
release step also selected `latest` and received a token with `contents: write`.
A tag or tool update could change the code running with those permissions. This
was a configuration risk, not evidence of compromise.

Pin the three third-party actions to reviewed full commit SHAs. Select an
explicit GoReleaser version compatible with the local tool configuration.

## Local evidence

The workflow files now pin these revisions. On 2026-12-22, `git ls-remote` and the
GitHub API returned the same commit for each release tag.

| Action | Release | Commit |
| --- | --- | --- |
| `golangci/golangci-lint-action` | v9.3.0 | `ba0d7d2ec06a0ea1cb5fa41b2e4a3ab91d21278a` |
| `jdx/mise-action` | v5.6.2 | `409a78585f16b1cb5a75497118d8054c35839b01` |
| `goreleaser/goreleaser-action` | v7.3.0 | `a4f02ab5355a589de60d917a659ce617ed19b3de` |

The release workflow selects GoReleaser v2.20.6. The local tool is also 2.20.6.
`mise exec -- bash test/release.sh` passed. It checks the pins and the token
permissions, then builds all six archives without publishing them.

Hosted CI has not run with these revisions. This issue stays open until it
passes.

## Acceptance Criteria

- [x] The lint, mise and release actions use reviewed immutable revisions. The
      release tool version is explicit.
- [ ] CI and release checks work without broader token permissions.

## E2E Verification (mandatory)

- [ ] Run hosted CI for the pinned revisions. Verify the resolved SHAs in the job
      logs.
- [x] Run a nonpublishing release rehearsal with the pinned release tool and
      confirm the expected archives are built.
- [ ] Record the hosted CI run and its result.

## Out of Scope

- Rotating credentials, publishing a release or redesigning the CI jobs.
