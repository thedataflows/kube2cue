---
type: Architecture Decision Record
title: Publish output without overwriting user files
description: Stage verified output and keep diagnostics off stdout.
tags: [kube2cue, cli, output, cue, timoni]
---

# ADR 0013: Publish output without overwriting user files

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [publication](../../internal/output/output.go),
  [generation](../../cmd/generate.go),
  [diagnostics](../../cmd/root.go),
  [CLI tests](../../cmd/root_test.go)

## Context

Users edit generated files. A second conversion cannot merge their edits with
a new render. A failed write can also leave part of a module at the requested
path. Generated files can contain Kubernetes Secrets.

## Decision

**P1. Stage verified output and reject collisions.** After
[verification](0012-verify-defaults-and-isolated-edits.md), write file or
directory output to a temporary path beside its destination. Link the finished
file into place or rename the finished directory. Do not overwrite user files.
For stdout, write the verified CUE directly. Treat all output as sensitive.

Reject input with no resources. With no paths and no input, the
[command](0009-generate-editable-standard-cue.md) shows help instead.
On failure, return a nonzero status. Send diagnostics to stderr with the
source location and field path when available. Do not print secret values in
diagnostics.

## Consequences

**Positive.**

- Invalid input leaves no output. A collision leaves existing edits intact.
- A command that reads CUE from stdout does not receive error messages.

**Negative.**

- A new conversion requires a free destination. Staging requires write access
  in the parent directory, and file publication requires hard links.

## Alternatives Considered

**A1. Write directly to the destination.** Opening an existing file for
writing can erase user edits. A failed write can leave a partial module.

## When this changes

- **P1.** Revisit staging if a supported filesystem lacks hard links or
  cannot rename a directory without replacing user files.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
