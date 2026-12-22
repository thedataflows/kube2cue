---
type: Architecture Decision Record
title: Expose Flux Helm values by source
description: Expose each referenced ConfigMap entry once as nested Helm values.
tags: [kube2cue, kubernetes, cue, flux, helm]
---

# ADR 0007: Expose Flux Helm values by source

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: [ADR 0001 - Generate CUE from rendered Kubernetes resources](0001-generate-cue-from-rendered-kubernetes-resources.md)
- **Related code**: [Flux settings](../../pkg/convert/flux.go),
  [verification](../../pkg/convert/verify.go),
  [Flux tests](../../pkg/convert/flux_test.go),
  [acceptance checks](../../test/acceptance.sh)

## Context

Several Flux HelmReleases can read one ConfigMap entry. Different entries can
contain identical YAML. The `spec.valuesFrom` reference identifies the source
of Helm values without a flag.

## Decision

**F1. Group editable Helm values by source.** After checking for
[workload settings](0006-expose-independent-workload-settings.md), scan the same
objects for `helm.toolkit.fluxcd.io/v2` HelmReleases. For each ConfigMap
reference in `spec.valuesFrom`, match a `v1` ConfigMap by name and supplied
namespace. Read the `data` key named by `valuesKey`, or `values.yaml` if
omitted. Skip nonempty `targetPath` entries because they set a single Helm
value. Leave Secrets, missing or invalid sources, non-map values and unrelated
data alone.

Collect all references before rewriting any ConfigMap. Key each source by
supplied namespace, ConfigMap name and data key. If one source key has both a
whole-values reference and a nonempty `targetPath` reference, leave its
original string unchanged and expose no setting for it. This rule does not
depend on input order. A `targetPath` reference in another namespace does not
block the source. Other values-only keys in the same ConfigMap remain editable.

Expose editable entries as nested defaults at
`values.helm.<namespace>.<configmap-name>.<data-key>`. Use `""` when both
resources omit the namespace. By default, omit `null`, `""`, `[]` and
`{}` from these defaults at each map level. Omit a map if no editable
entries remain. Keep `false`, `0` and strings that contain only whitespace.
Keep each nonempty list intact because removing an item shifts the items
after it. With `--output-empty-values`, expose the original map.

Helm can treat an absent key differently from an explicit empty value.
Keep omitted entries in the ConfigMap even when another setting changes.
Use CUE `yaml.Marshal` to write the complete map back as a string.
Both targets use these settings before
[simplification](0008-share-repeated-structure-only-when-smaller.md).

For [D6](0012-verify-defaults-and-isolated-edits.md), compare decoded
YAML maps only for entries exposed under `values.helm`. Compare all other
strings exactly. A nested edit must change only its source entry.

Test both reference orders and a ConfigMap that follows its HelmReleases. A
mixed-use key must keep its original string while a values-only key in the
same ConfigMap uses `yaml.Marshal`.

```bash
mise exec -- go test ./pkg/convert -run '^TestGenerate_Flux(MixedTargetPath|TargetPathOtherNamespace)$'
```

## Consequences

**Positive.**

- Releases that read the same entry share one setting. Equal maps in other
  entries remain independent.
- The [fixed identity rule](0011-preserve-rendered-resource-identities.md)
  keeps the ConfigMap name, including its Kustomize hash suffix. The
  acceptance checks change `server.port` to `9090` in both targets. The
  name, HelmRelease reference and existing `reconcile.fluxcd.io/watch` label
  stay unchanged.

**Negative.**

- Rewriting the YAML loses comments and can change formatting.
- Changing data under a fixed name does not guarantee immediate Flux
  reconciliation.

## Alternatives Considered

**A1. Key settings by release.** Two releases could supply conflicting edits
to the same ConfigMap entry.

**A2. Share equal maps.** Editing one entry would also change an unrelated
source with the same defaults.

## When this changes

- **F1.** Revisit source matching if a public analyzer can infer independent
  settings and pass the same default and nested override tests.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.
