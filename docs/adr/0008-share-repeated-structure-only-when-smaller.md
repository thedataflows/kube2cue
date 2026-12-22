---
type: Architecture Decision Record
title: Share repeated structure only when smaller
description: Keep a CUE helper only if it reduces the formatted byte count.
tags: [kube2cue, kubernetes, cue, simplification]
---

# ADR 0008: Share repeated structure only when smaller

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [rewrites](../../pkg/convert/analyze.go),
  [formatting](../../pkg/convert/convert.go),
  [simplification tests](../../pkg/convert/analyze_test.go)

## Context

A literal conversion can repeat the same labels in a Service selector, a
Deployment selector and a Pod template. A helper can cost more bytes than it
saves. If the Pod has extra labels, copying them into a selector would change
which Pods match.

## Decision

**S1. Share exact repeats only when the formatted CUE gets smaller.** Both
targets use the same analysis. Identify
[workload settings](0006-expose-independent-workload-settings.md) and then
[Flux Helm values](0007-expose-flux-helm-values-by-source.md) before looking for
repeated structure. Keep distinct Helm sources independent.

Use CUE syntax trees for rewrites. For general tree traversal, use CUE v0.18.0
[astutil.Apply](https://github.com/cue-lang/cue/blob/v0.18.0/cue/ast/astutil/apply.go).
kube2cue decides which fields can share a definition.
Compare subtrees with sorted map keys, typed scalars and ordered lists.
Confirm an exact match before replacing an occurrence. Within a workload,
identical selector and Pod labels can use a local binding. Across workloads,
share a definition only if each workload still supplies its own settings.
Use stable names and break ties in source order.

Use [format.Simplify](https://github.com/cue-lang/cue/blob/v0.18.0/cue/format/format.go)
for syntax. Consider
[trim.Files](https://github.com/cue-lang/cue/blob/v0.18.0/tools/trim/trim.go)
only for fields that existing constraints imply. Never remove an override.

Compare the total formatted byte count of all output files before and after
each rewrite for the same
[target and layout](0014-select-the-output-layout-with-a-strategy.md).
Count the helper, all references and imports. Every accepted rewrite must
reduce the byte count. The resulting output must pass all
[D6 checks](0012-verify-defaults-and-isolated-edits.md) for defaults and
isolated edits. If a rewrite links independent settings, discard it even if
the defaults match.

For selector and Pod label rewrites, apply and render one candidate at a time
to build a group. Require each render to reduce the total byte count relative
to the preceding render and revert a growing candidate immediately. These size
prefilters do not run full package verification. Verify the grouped candidate
once. If the group fails
the size check or any D6 check, roll back the whole group and retry each
candidate separately with the same size requirement and full D6 checks.
Restore the last verified form after any failed rewrite. Stop conversion if a
required setting or default fails in that form.

```bash
mise exec -- go test ./pkg/convert -run '^(TestSimplifyBatchesIndependentLabels|TestSimplifyDiscardsGrowingRewriteFromGroup|TestSimplify_DiscardsFailedRewrite)$'
```

## Consequences

**Positive.**

- Developers can add or remove a rule without changing either renderer.
- Tests require smaller output for the repeated fixture with the same
  settings, and byte-identical output for the same ordered objects and
  options. Extra Pod labels must not appear in the selector.

**Negative.**

- Each candidate needs another formatting pass. Short maps can remain
  repeated when the helper and references cost as much as the original.
- A failed group can require separate package verification during fallback.

## Alternatives Considered

**A1. Use an existing analyzer as the converter.** In a local test with CUE
language version v0.16.1, `cue import --list --simplify` kept five copies of
one label map across a Service and a Deployment.
[CUE trim](https://github.com/cue-lang/cue/blob/v0.18.0/cmd/cue/cmd/trim.go)
removes fields implied by constraints and
[KubeLinter](https://github.com/stackrox/kube-linter/blob/main/README.md)
checks policies, but neither decides which settings should change together.

## When this changes

- **S1.** Revisit the analyzer if a public engine can infer independent
  settings and pass the same default and override tests.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
