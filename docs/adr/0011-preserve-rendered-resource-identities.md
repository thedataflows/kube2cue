---
type: Architecture Decision Record
title: Preserve rendered resource identities
description: Keep names, namespaces and references fixed in both outputs.
tags: [kube2cue, kubernetes, cue, timoni]
---

# ADR 0011: Preserve rendered resource identities

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [Timoni workflow](../../pkg/convert/timoni.go),
  [identity tests](../../pkg/convert/timoni_test.go),
  [acceptance check](../../test/acceptance.sh)

## Context

A Timoni instance can have a different name and namespace than the objects
in the selected render. Renaming an object can break references to it.
kube2cue cannot tell which strings in a custom resource are references.

## Decision

**I1. Keep the rendered names and namespaces in both outputs.** If the
render omits a namespace, leave it absent. Bind the Timoni name and namespace
tags only to instance metadata. Do not use the tags to rewrite resources
or their references. Explain the fixed destinations before use in the
[usage limits](../../README.md#limitations) and the generated workflow.

For example, building instance `demo` in `prod` must keep `shop-api` in
`dev` under its original name. An edit to
[Flux Helm values](0007-expose-flux-helm-values-by-source.md) must preserve
the ConfigMap name, including any Kustomize hash suffix, the HelmRelease
reference and any existing `reconcile.fluxcd.io/watch` label.

## Consequences

**Positive.**

- A build preserves the links between resources even when kube2cue does not
  know the schema of a custom resource.

**Negative.**

- Two instances can collide because they use the same resource identities.
  The guarantee covers build output only. It does not cover cluster admission,
  apply order or the safety of installing multiple instances.
- A data change under a fixed ConfigMap name does not guarantee immediate
  Flux reconciliation.

## Alternatives Considered

**A1. Derive resource identities from the instance tags.** This could separate
instances, but moving or renaming resources without rules for all references
can leave them pointing to the wrong objects.

## When this changes

- **I1.** Revisit fixed identities if users need relocatable instances and can
  supply explicit rules for references in custom resources.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
