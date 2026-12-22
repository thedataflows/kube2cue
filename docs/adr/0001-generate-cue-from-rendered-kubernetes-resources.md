---
type: Architecture Decision Record
title: Generate CUE from rendered Kubernetes resources
description: Generate editable CUE for the resources in one selected render.
tags: [kube2cue, kubernetes, cue, timoni]
---

# ADR 0001: Generate CUE from rendered Kubernetes resources

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: none
- **Related code**: [CLI](../../cmd/generate.go),
  [converter](../../pkg/convert/convert.go),
  [acceptance check](../../test/acceptance.sh)

## Context

Users need editable CUE whose defaults reproduce the resources they
selected. A Helm chart can define an Ingress that the selected values
disable. A Kustomize base can supply resources to several overlays. The
user who selects production does not need the development overlay.

This record first covered the full conversion. The [decision index](README.md)
lists the related decisions by topic:

- [Input roots](0002-select-input-roots-before-rendering.md),
  [local rendering](0003-render-locally-with-public-go-apis.md) and
  [Kustomize file access](0004-restrict-kustomize-file-access.md).
- [Ordered objects](0005-keep-one-ordered-list-of-kubernetes-objects.md),
  [workload settings](0006-expose-independent-workload-settings.md),
  [Flux Helm values](0007-expose-flux-helm-values-by-source.md) and
  [repeated structure](0008-share-repeated-structure-only-when-smaller.md).
- [Standard CUE](0009-generate-editable-standard-cue.md),
  [Timoni modules](0010-generate-a-timoni-module.md) and
  [resource identities](0011-preserve-rendered-resource-identities.md).
- [Defaults and isolated edits](0012-verify-defaults-and-isolated-edits.md)
  and [publication](0013-publish-output-without-overwriting-user-files.md).

## Decision

**R1. Generate editable CUE from one selected render.** Use the resources
that the selected inputs and options produce. Do not translate Helm
templates or Kustomize patches into CUE. If the selected values disable an
Ingress, the output contains neither the Ingress nor a switch to enable it.

### Acceptance and release checks

The original acceptance checks used CUE v0.18.0, Timoni v0.38.0, Helm v4.3.3
and Kustomize v5.8.3. [mise.toml](../../mise.toml) sets only the major and
minor versions, so a later run can use different patch releases.

Before release, run `go test ./...` and `mise run acceptance`. The
[CI acceptance job](../../.github/workflows/ci.yml) runs `mise run acceptance`.
The [script](../../test/acceptance.sh) builds kube2cue and runs it with an
empty `PATH` for all six pairs. It converts plain YAML, a Kustomize overlay
and a Helm chart to both standard CUE and a Timoni module. It runs the
upstream tools separately:

- Use the plain manifests, `kustomize build` and `helm template --include-crds`
  as references. Use the same render options for each comparison.
- Compare `cue export -e resources` and the `List.items` from `timoni build`
  with the reference. Run `timoni mod vet` on each module.
- In each format, change one Deployment replica count and, separately, one
  server port in Flux Helm values. Only the intended field may change. Check
  the ConfigMap hash suffix, watch label and HelmRelease reference.

Publish the tested versions and examples in the [README](../../README.md)
only after all six pairs and the isolated edits pass.

## Consequences

**Positive.**

- Users can edit the result without the original chart or overlay.
- Both formats have the same reference for checking the default resources.

**Negative.**

- The output loses source comments, unused values, conditional branches and
  patch history.
- To select different resources, change the inputs and convert again. A new
  run does not merge edits to earlier output.

## Alternatives Considered

**A1. Translate templates and patches.** This could preserve unselected
branches. It would require reproducing Helm and Kustomize behavior for inputs
outside the selected render.

## When this changes

- **R1.** Revisit the scope if users need to enable unselected resources or
  switch environments in the generated CUE without another conversion.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
