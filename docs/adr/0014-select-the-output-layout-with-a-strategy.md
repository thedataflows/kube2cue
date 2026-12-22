---
type: Architecture Decision Record
title: Select the output layout with a strategy
description: Choose file placement separately from the CUE or Timoni target.
tags: [kube2cue, cue, timoni, cli, layout]
---

# ADR 0014: Select the output layout with a strategy

- **Status**: Accepted
- **Date**: 2026-12-22
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [CLI](../../cmd/generate.go),
  [generation](../../pkg/convert/convert.go),
  [Timoni output](../../pkg/convert/timoni.go),
  [publication](../../internal/output/output.go)

## Context

By default, kube2cue writes [standard CUE](0009-generate-editable-standard-cue.md)
in one file. `--timoni` writes a [module](0010-generate-a-timoni-module.md)
in a new directory. Users who want to review one Deployment per file should
not have to switch targets or give up shared definitions.

## Decision

**L1. Select a layout strategy independently of the target.** Keep `--timoni`
as the target selector. Use `--layout=single|structured|per-object` to place
the same declarations in files and packages. Omitting `--layout` preserves
the default output of each target.

| `--layout` | Standard CUE | Timoni |
| --- | --- | --- |
| Omitted | `single` | Five-file module |
| `single` | One file or stdout | Reject |
| `structured` | Files by role | Module with a separate `definitions.cue` |
| `per-object` | One file per instance | Module with one file per instance |

For `single`, keep the `-o` file and directory options. Timoni needs module
metadata and a workflow, so it cannot use `single`. For all multi-file
output, require `-o` or `--output` with a new directory. A trailing `/` is
optional. For `structured` and `per-object`, reject a path ending in `.cue`
unless it has an explicit trailing `/`. Reject stdout, a file destination
or an unsupported combination before
[publication](0013-publish-output-without-overwriting-user-files.md).

Examples:

```sh
kube2cue --layout=single shop.yaml
kube2cue --layout=structured -o shop shop.yaml
kube2cue --timoni --layout=per-object -o module/ shop.yaml
```

In Go, `convert.GenerateLayout(sources, timoni, layout)` selects the layout.
An empty layout gives the same output as `convert.Generate(sources, timoni)`.

Each strategy places the
[declarations](0015-separate-configuration-definitions-and-instances.md)
after the same analysis. Keep setting paths, defaults and resource order
unchanged. For each
[simplification](0008-share-repeated-structure-only-when-smaller.md),
compare the total formatted bytes of all files before and after the rewrite
for the same target and layout. Count imports and references. Check the
[defaults and isolated edits](0012-verify-defaults-and-isolated-edits.md)
on the whole package, including its imports, before writing any file.

## Consequences

**Positive.**

- Users can keep a pipeline that reads stdout and request separate files
  for review without changing the exported objects.

**Negative.**

- Each supported combination needs a package check. A helper that saves
  space in one file can cost more than it saves across several files.

## Alternatives Considered

**A1. Use `--split`.** A boolean cannot distinguish files by role from one
file per instance.

**A2. Call the option `--fan-out` or `--explode`.** Both names suggest
independent outputs. The files still share settings and one resource list.

## When this changes

- **L1.** Revisit the strategy if a target requires a layout that changes
  which settings users can override or which objects they can export.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
