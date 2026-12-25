---
type: Architecture Decision Record
title: Name instance files by kind and resource name
description: Use the full rendered name and qualify only colliding filenames.
tags: [kube2cue, kubernetes, cue, timoni, layout]
---

# ADR 0018: Name instance files by kind and resource name

- **Status**: Accepted
- **Date**: 2026-12-22
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0017 - Keep resource instances in the root package](0017-keep-resource-instances-in-the-root-package.md)
- **Related code**: [object identities](../../pkg/convert/convert.go),
  [publication](../../internal/output/output.go),
  [layout tests](../../pkg/convert/layout_test.go)

## Context

With `--layout=per-object`, a Service and a Deployment may both
be named `shop-api`. Two Deployments in different namespaces may also have
that name. Users need to find an instance by the name in the render.
Some Kubernetes names contain characters that a filesystem does not allow.
For example, Windows does not allow `:` in a filename.

## Decision

**L5. Name each instance file `kind.name-suffix.cue`.** Start with the
lowercase kind, a dot and the full rendered `metadata.name`. Keep any suffix
already in the name, including a Kustomize hash. Add nothing to a unique
name before `.cue`.

For example, `shop-api` and `shop-worker` use `deployment.shop-api.cue` and
`deployment.shop-worker.cue`. Do not add a counter such as `-1`. The
[shared definition](0016-group-resource-definitions-by-kind.md) stays in
`definitions/deployment.cue`. A ConfigMap named `web-config-k7t8m9` uses
`configmap.web-config-k7t8m9.cue`, not `configmap.web-config.cue`.

Reject names that contain a slash or backslash. In the filename only, keep ASCII
letters, digits, dots, underscores and hyphens. Replace each other character
with one underscore. Keep `metadata.name` unchanged in the object.
For example, the ClusterRole `cert-manager-controller-approve:cert-manager-io`
uses `clusterrole.cert-manager-controller-approve_cert-manager-io.cue`.

Check for collisions after replacement. For example, `a:b` and `a_b` both
become `a_b`. If paths collide, append the supplied namespace before `.cue`,
then the API group if needed. Use `deployment.shop-api-dev.cue` and
`deployment.shop-api-prod.cue`. Distinguish an absent namespace from any
supplied namespace. For an unnamed resource, use its position in the
[ordered list](0005-keep-one-ordered-list-of-kubernetes-objects.md).

Check all paths together before
[publication](0013-publish-output-without-overwriting-user-files.md).
Reject path separators, paths outside the root and any remaining collision,
including a match with a file already on disk. Never overwrite a file or
change a [resource identity](0011-preserve-rendered-resource-identities.md)
to make a path unique.

Reject a complete instance filename over 255 bytes before publication. Report
the resource position, generated filename, actual byte count and 255-byte
limit. Include `--layout=structured` in the diagnostic. Do not truncate or
rename the resource. The structured layout preserves the full rendered name.

```bash
mise exec -- go test ./pkg/convert -run '^TestGenerateLayout_LongResourceName$'
```

## Consequences

**Positive.**

- Users can match a filename to a rendered object, even after Kustomize
  adds a hash.

**Negative.**

- Adding an object with the same kind and name can change an existing
  filename. Reordering unnamed objects can also change their filenames.
- A valid Kubernetes name can produce an overlong instance filename. Use the
  structured layout for that resource set.

## Alternatives Considered

**A1. Number all files in render order.** Inserting one object changes
the filenames of every object after it.

**A2. Drop generated suffixes.** Two ConfigMaps with different hashes can
then have the same filename.

## When this changes

- **L5.** Revisit the naming rule if a supported filesystem cannot store
  a valid rendered name with its kind and qualifiers.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
