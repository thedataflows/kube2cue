---
type: Architecture Decision Record
title: Expose independent workload settings
description: Keep replica counts and container images editable per workload.
tags: [kube2cue, kubernetes, cue, workloads]
---

# ADR 0006: Expose independent workload settings

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [analysis](../../pkg/convert/analyze.go),
  [settings tests](../../pkg/convert/convert_test.go),
  [acceptance checks](../../test/acceptance.sh)

## Context

Two Deployments can use the same image today and need different versions
tomorrow. The
[object list](0005-keep-one-ordered-list-of-kubernetes-objects.md)
shows the rendered values. Equal values do not tell us which fields users
want to change together.

## Decision

**D4. Give each workload its own typed settings.** Analyze the objects once
for standard CUE and Timoni. Start with `apps/v1` Deployments and StatefulSets.
Use the rendered values as defaults. Expose `spec.replicas` as an `int`,
including `0`, and each named container's nonempty image as a `string`.
Keep an explicit `image: ""` in the resource. Only `--output-empty-values`
makes it editable with `""` as the default. Missing fields have no rendered
default. Do not add them or infer settings from arbitrary strings or Secret
data.

Use `values.<kind>.<name>` with the lowercase kind. If the same kind and name
occur more than once, use `values.<kind>.<namespace>.<name>`. Append
`replicas` or `containers.<container>.image` to this path.

Identify workload settings first, then
[Flux Helm values](0007-expose-flux-helm-values-by-source.md). Only then try to
[share repeated structure](0008-share-repeated-structure-only-when-smaller.md).
[D6](0012-verify-defaults-and-isolated-edits.md) checks defaults and isolated
edits for both targets. Stop conversion if a required setting or default fails.

## Consequences

**Positive.**

- Users can change one workload without the original chart or overlay.
- With two Deployments at `replicas: 2`, changing one to `3` must leave the
  other at `2`. The acceptance checks also require the matching Service to
  stay unchanged in both targets.

**Negative.**

- Other workload kinds get no replica or image settings. Adding a workload
  with the same kind and name in another namespace changes the setting path.

## Alternatives Considered

**A1. Share settings by value.** A single image setting would change both
Deployments even when only one needs an update. Correct defaults would hide
this error.

## When this changes

- **D4.** Revisit the analyzer if a public engine can infer independent
  settings and pass the same default and override tests.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
