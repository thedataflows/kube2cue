---
type: Architecture Decision Record
title: Keep resource instances in the root package
description: Keep one file per instance and list the objects in render order.
tags: [kube2cue, kubernetes, cue, timoni, layout]
---

# ADR 0017: Keep resource instances in the root package

- **Status**: Accepted
- **Date**: 2026-12-22
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0015 - Separate configuration, definitions and instances](0015-separate-configuration-definitions-and-instances.md)
- **Related code**: [resource list](../../pkg/convert/analyze.go),
  [Timoni workflow](../../pkg/convert/timoni.go),
  [verification](../../pkg/convert/verify.go)

## Context

By default, standard CUE puts the resources in one file. Timoni puts them
in `resources.cue`. With the
[per-object layout](0014-select-the-output-layout-with-a-strategy.md), each
instance still needs the root settings. Sorting by filename can change the
order of the rendered objects.

## Decision

**L4. Write one file per resource instance in the root package.** For
`--layout=per-object`, keep the instance files, configuration and ordered
list in `package main`. Only the
[kind definitions](0016-group-resource-definitions-by-kind.md) use a separate
package. For example, two Deployments produce this tree:

```text
module/
  cue.mod/module.cue
  config.cue
  definitions/deployment.cue
  deployment.shop-api.cue
  deployment.shop-worker.cue
  resources.cue
  timoni.cue                  Timoni only
  values.cue                  Timoni only
```

Each file named
[`kind.name-suffix.cue`](0018-name-instance-files-by-kind-and-resource-name.md)
declares a hidden CUE field. Derive a stable, unique field name from the
object identity. Use the render position for an unnamed object. Read settings
from the root `values` field. For example, `_deploymentShopApi` reads
`values.deployment["shop-api"].replicas` for its replica count.

When unnamed workloads share a kind and namespace, use their one-based
render positions for filenames and `values.<kind>.<namespace>["@<position>"]`
for settings without changing resource identities.

If `shop-worker` came first, `resources.cue` contains this list:

```cue
resources: [_deploymentShopWorker, _deploymentShopApi]
```

List each hidden field once in
[render order](0005-keep-one-ordered-list-of-kubernetes-objects.md). Keep
its position even if the instance falls back to a literal object.

Standard CUE uses the defaults in `config.cue`. Run `cue export . -e resources`
at the module root to export the list. The
[Timoni workflow](0010-generate-a-timoni-module.md) supplies the same list to
`timoni.apply.app` after Timoni merges overrides with `values.cue`.

## Consequences

**Positive.**

- Users can edit one instance without changing the order of the list.
  Hidden fields do not add copies of objects to the exported package.

**Negative.**

- An instance file needs the rest of the root package to resolve settings.

## Alternatives Considered

**A1. Put instances in an `instances/` package.** The root would import
instances for the list. Importing the root for settings would then create
a cycle. Avoiding it would require passing configuration across packages.

## When this changes

- **L4.** Revisit the root package if another module needs to import the
  instances with its own configuration.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
