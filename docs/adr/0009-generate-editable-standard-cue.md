---
type: Architecture Decision Record
title: Generate editable standard CUE
description: Export resources with overridable settings in a CUE package.
tags: [kube2cue, kubernetes, cue, cli]
---

# ADR 0009: Generate editable standard CUE

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [CLI](../../cmd/generate.go),
  [commands](../../cmd/root.go),
  [CUE output](../../pkg/convert/convert.go),
  [CLI tests](../../cmd/root_test.go),
  [conversion tests](../../pkg/convert/convert_test.go)

## Context

Users need to export the selected render before they edit it. They also need
to change a setting without finding every use of its value in the resources.

## Decision

**D5. Generate a standard CUE package by default.** Put the editable settings
in `values` with overridable CUE defaults. Use them to produce a concrete
`resources` list. The [Timoni module](0010-generate-a-timoni-module.md) uses
the same settings and ordered objects.

The command is `kube2cue [generate] [flags] [<paths> ...]`. `generate` is the
default command. `convert` is an alias. Put flags before paths. With no path,
read piped input. If stdin is a terminal or the pipe is empty, show help on
stderr without waiting for input. See
[input selection](0002-select-input-roots-before-rendering.md).

The CLI uses the [per-object layout](0014-select-the-output-layout-with-a-strategy.md)
by default. Use `-o DIR` or `--output=DIR` to name a new package directory.
Run `cue export . -e resources` in that directory to export only the list.

Use `--layout=single` for stdout or `--layout=single -o app.cue` for a
file. With this layout, if `-o` names an existing directory or a new path
ending in `/`, write `resources.cue` in that directory.

Check stdin, multiple documents, files and directories. Compare the exported
JSON with the expected objects for a custom resource, a `v1/List`, quoted
scalars and explicit nulls.

## Consequences

**Positive.**

- Users can edit `values` or supply an override file without the original
  chart or overlay.

**Negative.**

- Exporting the entire package includes the settings. Consumers that need only
  Kubernetes objects must select `resources`.

## Alternatives Considered

**A1. Export a literal list.** This preserves the default objects but forces
users to edit fields in the list instead of overriding named settings.

## When this changes

- **D5.** Revisit the package format if CUE can no longer export the default
  list and accept a separate override file with the same settings.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
