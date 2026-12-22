---
type: Architecture Decision Record
title: Restrict Kustomize file access
description: Keep local file access restricted unless the user trusts the input.
tags: [kube2cue, kubernetes, kustomize, security]
---

# ADR 0004: Restrict Kustomize file access

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0003 - Render locally with public Go APIs](0003-render-locally-with-public-go-apis.md)
- **Related code**: [CLI](../../cmd/generate.go), [Kustomize loader checks](../../internal/render/kustomize.go), [loader tests](../../internal/render/kustomize_test.go), [CLI tests](../../cmd/root_test.go)

## Context

A Kustomization can refer to `../../secrets` and copy its contents into
the generated output. Some trusted overlays also need files outside their
root. File restrictions alone do not keep a build offline. The
[Kustomize loader](https://github.com/kubernetes-sigs/kustomize/blob/kustomize%2Fv5.8.3/api/internal/loader/fileloader.go)
can fetch HTTP and Git sources even with local file restrictions.

## Decision

**K1. Restrict Kustomize file access by default.** Keep Kustomize defaults
for [root-only file loading and disabled external plugins](https://github.com/kubernetes-sigs/kustomize/blob/kustomize%2Fv5.8.3/api/krusty/options.go).
Allow local bases in the permitted input tree. The boolean flag
`--kustomize-allow-external` is off by default. Enable it only for trusted
input that needs local files outside the root. It does not allow remote
references or enable external plugins.

Apply the same access policy to absolute and relative local file references.
Resolve a relative path against the current Kustomization directory. Check an
absolute file at its stated location instead of joining it to that directory.
An absolute file inside the permitted root needs no flag. One outside the root
needs `--kustomize-allow-external`. A missing absolute file remains an error
with the flag. This does not add support for absolute base directories, which
Kustomize itself does not support.

Before rendering, reject missing or remote references in the selected
Kustomization and in nested bases. Report the reference and ask for a
local path. Check these fields with or without the flag:

- `resources`, `bases`, `components`, `configurations`, `crds` and
  `openapi.path`.
- `transformers`, `generators`, `validators` and the deprecated
  `patchesStrategicMerge`. Accept inline YAML resources, including inline
  strategic merge patches, without treating them as paths.
- The `path` field of `patches`, `patchesJson6902` and `replacements`.
- The `files`, `env` and `envs` inputs of `configMapGenerator` and
  `secretGenerator`. For `key=path`, check the path after the equals sign.

Test that external files need the flag and that rejected remote references,
including nested ones, cause no network requests. Test absolute paths inside
and outside the root, and a missing absolute path with the flag.

```bash
mise exec -- go test ./cmd -run '^TestRun_KustomizeAbsolutePaths$'
```

## Consequences

**Positive.**

- Users can allow trusted local files without relaxing the offline check.

**Negative.**

- A trusted overlay can fail until the user moves a file or sets the flag.
  With the flag, a malicious input can copy sensitive local data.
- These checks are not a sandbox. They cover only the fields listed above.

## Alternatives Considered

**A1. Allow all local files by default.** An untrusted Kustomization could
read files the user never meant to include.

**A2. Rely on root-only loading alone.** It restricts local file paths but
does not block HTTP or Git access.

## When this changes

- **K1.** Review the checks if Kustomize adds file inputs or changes how
  it loads remote references. Revisit the offline rule if users need remote
  sources.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
