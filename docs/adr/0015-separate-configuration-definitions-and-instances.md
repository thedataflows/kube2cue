---
type: Architecture Decision Record
title: Separate configuration, definitions and instances
description: Validate settings and pass each template its own instance values.
tags: [kube2cue, cue, timoni, layout]
---

# ADR 0015: Separate configuration, definitions and instances

- **Status**: Accepted
- **Date**: 2026-12-22
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0014 - Select the output layout with a strategy](0014-select-the-output-layout-with-a-strategy.md)
- **Related code**: [settings](../../pkg/convert/analyze.go),
  [standard CUE](../../pkg/convert/convert.go),
  [Timoni module](../../pkg/convert/timoni.go),
  [verification](../../pkg/convert/verify.go)

## Context

The Deployments `shop-api` and `shop-worker` can share a template. Each
needs its own replica count even if both start at `2`. Putting the count
in the template can tie the two settings together. Putting a concrete `2`
in standard CUE prevents a user from supplying `3` in another file.

## Decision

**L2. Separate configuration, reusable definitions and instance values.**
Pass each instance its own values from the root package. Reusable resource
definitions validate common structure. Equal values do not imply a shared
setting. These definitions do not validate the full schema of a custom
resource.

The standard CUE layouts place these declarations as follows:

- Omitting `--layout` or using `--layout=single` keeps the one-file
  output with typed defaults. Neither adds a closed `#Config`.
- `structured` uses one root package. `config.cue` sets overridable defaults
  in `values` and validates them with a closed `#Config`. `definitions.cue`
  holds reusable templates. `resources.cue` binds each instance to its
  settings and collects the instances in the ordered `resources` list.
- `per-object` keeps the same `config.cue` and puts
  [definitions by kind](0016-group-resource-definitions-by-kind.md)
  in a separate package. All root files belong to one package. The
  [root instance files](0017-keep-resource-instances-in-the-root-package.md)
  `deployment.shop-api.cue` and `deployment.shop-worker.cue` both import
  the definitions package to use the template in `definitions/deployment.cue`.

Keep the [workload settings](0006-expose-independent-workload-settings.md)
in `values` at the root. For example, `config.cue` in either multi-file
layout can set the replica count for `web` as follows:

```cue
package main

#Config: deployment: web: replicas: *2 | int
values: #Config
```

A second file can set `values: deployment: web: replicas: 3`. The integer
constraint still applies. A concrete `2` instead of `*2 | int` would
conflict with `3`.

For each layout, check that changing `shop-api` to three replicas leaves
`shop-worker` at two. Reject the string `"3"` for an integer setting. For
`structured` and `per-object`, also check that `#Config` rejects a misspelled
field such as `repilcas`.

For [Timoni](0010-generate-a-timoni-module.md), keep concrete values in
`values.cue`. Use Timoni to apply overrides. Keep `#Config` in `config.cue`,
the workflow in `timoni.cue` and module metadata in `cue.mod/module.cue`.
The `structured` and `per-object` layouts separate templates and instances
as in standard CUE. Without `--layout`, keep the templates in `resources.cue`.

## Consequences

**Positive.**

- Users can override a setting without editing a shared template. A closed
  `#Config` rejects unknown fields instead of leaving a typo unused.

**Negative.**

- A reader of structured output must follow references across files to see
  how a setting affects a resource.

## Alternatives Considered

**A1. Store concrete values for both targets.** Timoni can replace values
before evaluation. Standard CUE combines constraints and rejects conflicting
concrete values.

**A2. Let templates read root settings directly.** A template tied to
`shop-api` cannot serve `shop-worker` without a change to the template.

## When this changes

- **L2.** Revisit the separation if a target can no longer validate settings
  independently of the templates that use them.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
