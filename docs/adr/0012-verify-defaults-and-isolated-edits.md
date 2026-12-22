---
type: Architecture Decision Record
title: Verify defaults and isolated edits
description: Compare both outputs with the render and test one edit per setting.
tags: [kube2cue, kubernetes, cue, timoni, verification]
---

# ADR 0012: Verify defaults and isolated edits

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [verification](../../pkg/convert/verify.go),
  [Timoni check](../../pkg/convert/timoni.go),
  [conversion tests](../../pkg/convert/convert_test.go),
  [Flux tests](../../pkg/convert/flux_test.go)

## Context

Two Deployments can both specify two replicas. A shared setting could export
the correct defaults but change both Deployments when the user edits one.

## Decision

**D6. Check the defaults and one edit per setting before publication.**
Compile the formatted output in memory. Require
[concrete values](https://github.com/cue-lang/cue/blob/v0.18.0/cue/types.go)
for the output list. Compare its JSON field by field with the
[ordered objects in D3](0005-keep-one-ordered-list-of-kubernetes-objects.md).
Ignore map key order and YAML spelling. Preserve scalar types, field presence,
resource count, resource order and array order.

Decode JSON numbers with `json.Number`. When their spellings differ, compare
them as exact rational values with `big.Rat`. Equivalent exponent forms and
signed zero compare equal. Do not convert through `float64`. Adjacent large
integers remain distinct, and a number remains different from a string.

```bash
mise exec -- go test ./pkg/convert -run '^TestVerifyNumericValues$'
```

For each setting, start again with the defaults. Supply a different valid
value. Compare the entire result with the reference after changing only the
intended paths. Stop conversion if the required settings or defaults fail.

Only for ConfigMap entries exposed under
[`values.helm`](0007-expose-flux-helm-values-by-source.md), compare decoded
YAML maps because `yaml.Marshal` can change the text. A nested edit must
change only its source entry. Compare all other strings exactly.

For Timoni, set the instance tags to `name=demo` and `namespace=prod`.
Validate the instance against the published
[instance schema](https://github.com/stefanprodan/timoni/blob/v0.38.0/api/v1alpha1/schema.go).
The in-memory check first verifies `timoni.apply.app` with the concrete
defaults in the generated `values.cue`. For isolated edits, it overlays
`values.cue` with separately generated overridable defaults. This verification
file is not published. The overlay models isolated edits but cannot prove how
the Timoni CLI merges the shipped concrete defaults. The in-memory check does
not load the upstream schema. The
[Timoni acceptance check](0010-generate-a-timoni-module.md) runs the
Timoni CLI against the generated module, including whole-list replacement.

## Consequences

**Positive.**

- The comparison detects linked settings and changes to unrelated fields.

**Negative.**

- Each setting requires another comparison of the full list. One edit per
  setting does not test every combination of overrides.

## Alternatives Considered

**A1. Check only the default export.** Equal defaults hide unintended links
between independent settings.

**A2. Compare YAML text.** This rejects equivalent maps after a change in
formatting or key order.

## When this changes

- **D6.** Revisit Timoni verification when Timoni changes its schema or
  publishes a supported Go module generator.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
