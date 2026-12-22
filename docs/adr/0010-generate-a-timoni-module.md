---
type: Architecture Decision Record
title: Generate a Timoni module
description: Write the same settings and resources as a Timoni module.
tags: [kube2cue, kubernetes, cue, timoni]
---

# ADR 0010: Generate a Timoni module

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [module generator](../../pkg/convert/timoni.go),
  [list merge helpers](../../pkg/convert/timoni_lists.go),
  [CLI](../../cmd/generate.go),
  [module tests](../../pkg/convert/timoni_test.go),
  [acceptance check](../../test/acceptance.sh),
  [Timoni CLI list checks](../../test/timoni.sh)

## Context

Timoni needs an instance and an apply workflow. The `values` and `resources`
fields of a [standard CUE package](0009-generate-editable-standard-cue.md)
alone do not tell Timoni which objects to build.

## Decision

**T1. Generate a module in the documented Timoni format.** `--timoni`
requires `--output` to name a new module directory. Follow the
[minimal module](https://github.com/stefanprodan/timoni/blob/v0.38.0/examples/minimal/timoni.cue)
for Timoni v0.38.0 and its
[CUE v0.18.0 dependency](https://github.com/stefanprodan/timoni/blob/v0.38.0/go.mod).

The module contains:

- [Module metadata](https://github.com/stefanprodan/timoni/blob/v0.38.0/examples/minimal/cue.mod/module.cue)
  in `cue.mod/module.cue`.
- [Defaults](https://github.com/stefanprodan/timoni/blob/v0.38.0/examples/minimal/values.cue)
  in `values.cue` and the configuration schema in `config.cue`.
- The ordered list in `resources.cue`. The CLI uses the
  [per-object layout](0014-select-the-output-layout-with-a-strategy.md) by
  default, with one file per instance and one definition file per kind.
- The root workflow in `timoni.cue`. It connects `values` to
  `timoni.instance.config` and supplies the ordered resource list to
  `timoni.apply.app` under
  [API v1alpha1](https://github.com/stefanprodan/timoni/blob/v0.38.0/schemas/timoni.sh/core/v1alpha1/timoni.cue).

When `--output-empty-values` exposes an empty list, write `*[] | _` in
`values.cue`. A literal `[]` fixes the list length at zero. The expression
lets Timoni replace it with a nonempty list and still export `[]` by
default. `#Config` requires a list.

Make every editable list replaceable, including a list nested in another list.
Write its concrete list as an overridable default in `values.cue`. Timoni
replaces the complete default list with the list from one
override file. The replacement can be shorter, longer or empty, and its items
can contain different fields. Default item fields do not survive the
replacement.

Generate `#Config` separately from the concrete defaults in `values.cue`.
Remove default list values from the schema without removing its list, map and
scalar constraints. This lets a replacement change list length and item fields
while `#Config` still requires a list and checks the surrounding values.
[D6](0012-verify-defaults-and-isolated-edits.md) uses separate editable
defaults for its in-memory isolated-edit checks. Do not publish those defaults
in place of the concrete `values.cue`.

Reject objects that [Timoni would skip or expand](https://github.com/stefanprodan/timoni/blob/v0.38.0/internal/engine/resourceset.go)
if that would change the
[ordered list](0005-keep-one-ordered-list-of-kubernetes-objects.md).
For example, Timoni can replace an object that has an `items` list with its
items.

Check the module with
[timoni mod vet](https://github.com/stefanprodan/timoni/blob/v0.38.0/cmd/timoni/mod_vet.go)
and [timoni build demo ./module -n prod -o json](https://github.com/stefanprodan/timoni/blob/v0.38.0/cmd/timoni/build.go).
Compare `List.items` with the rendered list at defaults and with the expected
changes after an override. Check that
[resource identities](0011-preserve-rendered-resource-identities.md) stay fixed.

Run the shipped module through the Timoni CLI. The in-memory check substitutes
editable defaults, so it cannot prove how Timoni merges the concrete file.
The following script checks both multi-file layouts with default, shorter,
longer, empty and different-field list overrides. It also populates a nested
empty list, decodes the ConfigMap YAML and compares the complete result.

```bash
mise exec -- bash test/timoni.sh
```

## Consequences

**Positive.**

- Users can supply Timoni values without a manual import step.

**Negative.**

- Compatibility depends on the Timoni workflow and CUE versions. Check both
  together.
- Vet cannot prove that a custom resource is valid without its schema.
- Timoni merges lists from multiple values files by index. Use one override
  file per list for whole-list replacement.

## Alternatives Considered

**A1. Import the Timoni builder directly.** The
[module builder](https://github.com/stefanprodan/timoni/blob/v0.38.0/internal/engine/module_builder.go)
is internal to Timoni. We check the documented format with the CLI instead
of copying the builder.

**A2. Stop after CUE import.** The
[Timoni guide](https://github.com/stefanprodan/timoni/blob/v0.38.0/docs/cue/module/import-resources.mdx)
requires manual changes after import to create a usable module.

## When this changes

- **T1.** Revisit module generation when Timoni changes its schema or
  publishes a supported Go module generator.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
