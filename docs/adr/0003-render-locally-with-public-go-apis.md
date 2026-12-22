---
type: Architecture Decision Record
title: Render locally with public Go APIs
description: Render charts and overlays offline for both output formats.
tags: [kube2cue, kubernetes, helm, kustomize]
---

# ADR 0003: Render locally with public Go APIs

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [Helm](../../internal/render/render.go), [Kustomize](../../internal/render/kustomize.go), [acceptance check](../../test/acceptance.sh)

## Context

Both output formats must use the same selected render. Users must be able
to convert local input without a cluster or matching installations of Helm,
Kustomize, CUE and Timoni.

## Decision

**D2. Render local inputs with public Go APIs.** Pass plain YAML directly
to the decoder. Do not contact a cluster, fetch missing dependencies or
run external commands. Reject unsupported generators and remote sources
with instructions for using a local alternative.

Load a local Helm 4 chart with
[chart/loader.Load](https://github.com/helm/helm/blob/v4.3.3/pkg/chart/loader/load.go).
Require all declared dependencies in the chart. If one is missing, tell
the user to vendor it with `helm dependency build` before conversion.
Run [action.Install](https://github.com/helm/helm/blob/v4.3.3/pkg/action/install.go)
with [DryRunClient](https://github.com/helm/helm/blob/v4.3.3/pkg/action/action.go).
Use fixed capabilities for the render. Apply chart defaults first, then
each `--helm-values` file in argument order. Use `--helm-name` and
`--helm-namespace` for the release name and namespace. Their defaults are
`release` and `default`. Include custom resource definitions.

Inspect hooks separately, as
[helm template](https://github.com/helm/helm/blob/v4.3.3/pkg/cmd/template.go)
does. Reject lifecycle and test hooks with their source and event. A hook
Job would run at the wrong time if it became a permanent resource.

Run [krusty.Kustomizer.Run](https://github.com/kubernetes-sigs/kustomize/blob/kustomize%2Fv5.8.3/api/krusty/kustomizer.go)
on the selected root. Use the same resource order as `kustomize build`.
Apply the [Kustomize file restrictions](0004-restrict-kustomize-file-access.md)
before rendering.

The [acceptance check](../../test/acceptance.sh) runs kube2cue with an empty
`PATH`. Compare both outputs with `kustomize build` v5.8.3 and
`helm template --include-crds` v4.3.3, using the same options as kube2cue.
These are the tested versions. [mise.toml](../../mise.toml) sets only the
major and minor versions. Cover a local base with two overlays, a packaged
chart, multiple values files and a disabled Ingress. Check that hooks and
missing dependencies stop conversion.

## Consequences

**Positive.**

- Users need only the kube2cue binary. Both formats use the same local
  renderer for each input type.

**Negative.**

- A render cannot reproduce live cluster lookups. A chart that uses time or
  randomness can give different results on the next run.
- Charts and overlays that require external services or programs cannot run.
- Go dependencies increase binary size. Upgrades can require changes to
  several dependencies, so test the selected versions together.

## Alternatives Considered

**A1. Run the existing CLIs.** This would shorten initial development but
require matching tool installations. It would not reduce the work needed
to analyze the objects.

## When this changes

- **D2.** Revisit local rendering if a module must combine environments,
  load remote sources or reproduce Helm lifecycle behavior.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
