---
type: Architecture Decision Record
title: Group resource definitions by kind
description: Use one local CUE definition file per Kubernetes kind.
tags: [kube2cue, kubernetes, cue, timoni, layout]
---

# ADR 0016: Group resource definitions by kind

- **Status**: Proposed
- **Date**: 2026-12-22
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0015 - Separate configuration, definitions and instances](0015-separate-configuration-definitions-and-instances.md)
- **Related code**: [CUE output](../../pkg/convert/convert.go),
  [Timoni module](../../pkg/convert/timoni.go)

## Context

The proposed
[per-object layout](0014-select-the-output-layout-with-a-strategy.md)
lets users edit one resource at a time. Two Deployments
can use the same definition without sharing their replica counts. A matching
kind alone does not establish that two APIs have the same schema.

In a local test with CUE 0.18.0 and Timoni 0.38.0, two synthetic ConfigMap
modules used different layouts. One kept its definition at the root. The
other imported the package that contained `definitions/configmap.cue`.
Both passed `timoni mod vet`,
`timoni build` with defaults and with `-f`, and `timoni mod build`. Both
rejected an override of the wrong type. The local OCI artifact included
the nested file. Without the import, the nested example failed with
`reference "#ConfigMap" not found`. The test did not use a registry or a
live cluster.

## Decision

**L3. Write one `definitions/<kind>.cue` per kind in a local CUE package.**
For `--layout=per-object`, use the lowercase kind only. Keep all API groups
and versions of a kind in that file. Give distinct definitions unique names
by group and version where needed. Do not infer a shared schema or split the
file by namespace or instance.

For example, `deployment.shop-api.cue` and `deployment.shop-worker.cue` can
both use `definitions.#Deployment` from `definitions/deployment.cue`. Each
[root file](0017-keep-resource-instances-in-the-root-package.md) that uses a
definition needs `import "kube2cue.local/module/definitions"`. The files in
`package definitions` must not import the root package. That would create
an import cycle.

Reuse the [Timoni module](0010-generate-a-timoni-module.md) metadata in
`cue.mod/module.cue`. Standard CUE needs the same file for this layout:

```cue
module: "kube2cue.local/module"
language: version: "v0.18.0"
```

## Consequences

**Positive.**

- Users can find the definitions for a kind without knowing instance names.

**Negative.**

- Even a single resource needs module metadata and an explicit import.

## Alternatives Considered

**A1. Write a definition file per instance.** This duplicates common rules
and makes users check several files for changes to one kind.

**A2. Keep definitions at the root.** This avoids imports but mixes kind
files with [instances](0018-name-instance-files-by-kind-and-resource-name.md)
named `kind.name-suffix.cue`.

## When this changes

- **L3.** Revisit the package boundary if a supported Timoni version cannot
  build or package the imported definitions.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
