---
type: Index
title: Architecture decision records
description: Accepted and proposed architecture decisions for kube2cue.
tags: [kube2cue, architecture, adr]
---

# Architecture decision records

ADR 0001 originally covered decisions D1 through D6. Each now has its own
record with the same decision ID.

## Accepted

- [ADR 0001, R1](0001-generate-cue-from-rendered-kubernetes-resources.md):
  Generate CUE from rendered Kubernetes resources.
- [ADR 0002, D1](0002-select-input-roots-before-rendering.md):
  Select input roots before rendering.
- [ADR 0003, D2](0003-render-locally-with-public-go-apis.md):
  Render locally with public Go APIs.
- [ADR 0004, K1](0004-restrict-kustomize-file-access.md):
  Restrict Kustomize file access.
- [ADR 0005, D3](0005-keep-one-ordered-list-of-kubernetes-objects.md):
  Keep one ordered list of Kubernetes objects.
- [ADR 0006, D4](0006-expose-independent-workload-settings.md):
  Expose independent workload settings.
- [ADR 0007, F1](0007-expose-flux-helm-values-by-source.md):
  Expose Flux Helm values by source.
- [ADR 0008, S1](0008-share-repeated-structure-only-when-smaller.md):
  Share repeated structure only when smaller.
- [ADR 0009, D5](0009-generate-editable-standard-cue.md):
  Generate editable standard CUE.
- [ADR 0010, T1](0010-generate-a-timoni-module.md):
  Generate a Timoni module.
- [ADR 0011, I1](0011-preserve-rendered-resource-identities.md):
  Preserve rendered resource identities.
- [ADR 0012, D6](0012-verify-defaults-and-isolated-edits.md):
  Verify defaults and isolated edits.
- [ADR 0013, P1](0013-publish-output-without-overwriting-user-files.md):
  Publish output without overwriting user files.

## Proposed

- [ADR 0014, L1](0014-select-the-output-layout-with-a-strategy.md):
  Select the output layout with a strategy.
- [ADR 0015, L2](0015-separate-configuration-definitions-and-instances.md):
  Separate configuration, definitions and instances.
- [ADR 0016, L3](0016-group-resource-definitions-by-kind.md):
  Group resource definitions by kind.
- [ADR 0017, L4](0017-keep-resource-instances-in-the-root-package.md):
  Keep resource instances in the root package.
- [ADR 0018, L5](0018-name-instance-files-by-kind-and-resource-name.md):
  Name instance files by kind and resource name.
