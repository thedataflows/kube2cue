---
type: Architecture Decision Record
title: Select input roots before rendering
description: Select one root per path and combine only explicit inputs.
tags: [kube2cue, kubernetes, input, helm, kustomize]
---

# ADR 0002: Select input roots before rendering

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [CLI](../../cmd/generate.go), [discovery](../../internal/input/input.go), [CLI tests](../../cmd/root_test.go)

## Context

A directory can contain a base, production and development overlays, and
plain manifests. Selecting production must not emit the base a second time
or include development resources. A chart also contains YAML files that
supply values or templates rather than Kubernetes objects.

## Decision

**D1. Select one input root per path before rendering it.** A root is one
Helm chart, one Kustomization or a set of plain manifests. Combine roots
only when the user gives their paths, in argument order.

Accept local files, directories and YAML streams. An explicit `-` always
reads stdin. With no path, read stdin only when a pipe supplies data.
For a terminal or an empty implicit stream, print help on stderr and exit
without waiting for user input. An explicit empty stream alone fails
because it contains no objects.

Walk directories in stable path order. Treat loose `.yaml` and `.yml` files
in an ordinary tree as one root. Recognize local chart archives in `.tgz`
or `.tar.gz` format. A `Chart.yaml`, `kustomization.yaml`, `kustomization.yml`
or `Kustomization` file selects its directory. Stop discovery there and let
the renderer read the templates, values and patches.

Use a single unambiguous root. If several roots match, list the candidate
paths on stderr and ask the user to pass the intended paths. List loose
files separately when they occur alongside charts or Kustomizations.
Do not prompt on stdin. For ambiguous markers or non-resource YAML, report
the path and the action needed to resolve the problem.

Test stdin, multiple documents, local files and directories. Check that
a mixed tree lists the candidates and explicit paths keep their order.

## Consequences

**Positive.**

- A script can select one overlay or combine known inputs in a stable order.
- Discovery does not consume piped manifests to answer a prompt.

**Negative.**

- Users must supply paths for mixed trees. Discovery cannot infer which
  environment they want.
- The current directory check takes the first matching marker. It can miss
  a conflict between markers in the same directory.

## Alternatives Considered

**A1. Import all YAML files recursively.** This would include chart values
and patches as manifests and could combine unrelated environments.

**A2. Prompt for a root.** A prompt would compete with YAML on stdin and
block unattended runs.

## When this changes

- **D1.** Revisit root selection if one module must include several
  environments, remote inputs or separate Helm lifecycle resources.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
