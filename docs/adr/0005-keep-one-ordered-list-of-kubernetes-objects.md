---
type: Architecture Decision Record
title: Keep one ordered list of Kubernetes objects
description: Keep ordered JSON for verification after strict YAML decoding.
tags: [kube2cue, kubernetes, yaml, cue]
---

# ADR 0005: Keep one ordered list of Kubernetes objects

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [decoder](../../pkg/convert/convert.go), [CUE import](../../pkg/convert/analyze.go), [tests](../../pkg/convert/convert_test.go)

## Context

Both output formats need the same reference for verification. Kubernetes
YAML interprets unquoted `yes` as a boolean and `"yes"` as a string.
Importing YAML directly into CUE can lose this distinction. Sorting or
indexing objects by name would also lose information about their order
or about unnamed objects.

## Decision

**D3. Keep one ordered list of Kubernetes objects.** Split each stream with
[Kubernetes YAMLReader](https://github.com/kubernetes/kubernetes/blob/v1.36.0/staging/src/k8s.io/apimachinery/pkg/util/yaml/decoder.go).
Skip empty documents. Decode each document with
[YAMLToJSONStrict](https://github.com/kubernetes-sigs/yaml/blob/v1.6.0/yaml.go)
and import its JSON with
[CUE json.Extract](https://github.com/cue-lang/cue/blob/v0.18.0/encoding/json/json.go).
Keep the decoded JSON as the reference for verification.

Require each nonempty document to be a mapping with `apiVersion` and
`kind`. Expand core `v1/List` items in place, in order. Keep the source
path, document number and any item index with each object. Reject input
that yields no objects.

Reject a map or scalar in core `v1/List.items`. Validate every expanded item
as a Kubernetes object with `apiVersion` and `kind` before selecting an output
layout. An error names the source, document and zero-based item index. An `items` field
on another kind is ordinary data. Keep its maps and scalar values unchanged.
[T1](0010-generate-a-timoni-module.md) separately rejects a list-valued
`items` field for Timoni.

Preserve unknown kinds and fields, explicit null fields, empty collections
and list order. Do not apply cluster defaults or remove fields that appear
redundant. Reject duplicate mapping keys. Reject a repeated named object
if its API group, kind, supplied namespace and name match. Report both
locations. API version does not distinguish objects in the same group.
Keep unnamed objects distinct by position.

Compare `cue export -e resources` with expected JSON for a stream with a
custom resource, a List, quoted scalars and nulls. Invalid input must
leave no output. Test malformed List items in every standard and Timoni
layout, and preserve valid item order.

```bash
mise exec -- go test ./pkg/convert -run '^(TestGenerate_InvalidInput|TestGenerate_NonListItems|TestGenerateLayout_ListItems)$'
```

## Consequences

**Positive.**

- Both formats can check field presence, scalar types and object order
  against the same JSON.

**Negative.**

- Without cluster information, the duplicate check cannot resolve resource
  scope or an implicit namespace.

## Alternatives Considered

**A1. Import YAML directly into CUE.** This can change the scalar types
that Kubernetes would read, so the result cannot be its own reference.

**A2. Store objects by identity alone.** A map would not preserve source
order or distinguish unnamed objects without another index.

## When this changes

- **D3.** Revisit the list used for analysis if a public engine can infer
  independent settings and pass the same default and override tests.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
