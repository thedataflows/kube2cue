---
type: Architecture Decision Record
title: Generate CUE from rendered Kubernetes resources
description: Use one verified resource list to generate editable CUE packages and Timoni modules.
tags: [kube2cue, kubernetes, cue, timoni]
---

# ADR 0001: Generate CUE from rendered Kubernetes resources

- **Status**: Accepted
- **Date**: 2026-12-21
- **Supersedes**: none
- **Superseded by**: none
- **Parent**: none
- **Related code**: [Usage](../../README.md), [CLI](../../cmd/), [converter](../../pkg/convert/), [input, rendering and output](../../internal/), [acceptance check](../../test/acceptance.sh)

## Context

The project brief calls for editable CUE templates. A literal YAML conversion
can repeat the same labels in a Service selector, a Deployment selector and a
Pod template. Conversely, two Deployments can use the same image today but
need different versions tomorrow. Equal values alone do not justify a shared
setting.

The conversion must preserve the resources produced by **one selected render**.
For example, if the selected Helm values disable an Ingress, the output has
no Ingress and no switch to recreate it. Users can change the input values
and convert again to select a different set of resources.

## Decision

**D1. Select the input roots before rendering.** A root is one chart, one
Kustomization or a set of plain manifest files. Accept YAML streams on stdin,
local files and directories. Recognize local chart archives, chart directories
and Kustomization files or directories. Treat loose manifests in an
ordinary directory tree as one root. Walk it in stable path order.
Stop at a chart or Kustomization. Let its renderer read its files.
Never import values, patches or chart templates as separate resources.

If discovery finds one unambiguous root, use it. If it finds several, list
the candidate paths on stderr and ask the user to pass the intended paths.
Do not prompt on stdin. Combine only explicitly selected roots, in argument
order. For example, selecting the production overlay must not also emit its
base or the development overlay. Report ambiguous markers or non-resource
YAML with the path and the action needed to resolve it.

**D2. Render locally with public Go APIs.** Use the same conversion path for
both targets. The installed binary must not require Helm, Kustomize, CUE or
Timoni executables.

- Plain YAML needs no renderer.
- Load local charts with Helm 4 [chart/loader.Load](https://github.com/helm/helm/blob/v4.3.3/pkg/chart/loader/load.go)
  and use [action.Install](https://github.com/helm/helm/blob/v4.3.3/pkg/action/install.go) with
  [DryRunClient](https://github.com/helm/helm/blob/v4.3.3/pkg/action/action.go). Apply chart defaults, then the supplied
  values files in order. Fix the capabilities for the render. Take the release
  name and namespace from `--helm-name` and `--helm-namespace` (defaults
  `release` and `default`). Include CRDs. Inspect hooks separately, as
  [helm template](https://github.com/helm/helm/blob/v4.3.3/pkg/cmd/template.go) does. Reject lifecycle and test hooks
  with their source and event. Treating a hook Job as a permanent resource
  would change when it runs.
- Run [krusty.Kustomizer.Run](https://github.com/kubernetes-sigs/kustomize/blob/kustomize%2Fv5.8.3/api/krusty/kustomizer.go) on the selected root. Keep
  [root-only file loading and disabled external plugins](https://github.com/kubernetes-sigs/kustomize/blob/kustomize%2Fv5.8.3/api/krusty/options.go).
  Allow local bases inside the permitted input tree. Reject remote references
  before rendering, including those in nested bases. Check `resources`, `bases`,
  `components`, `transformers`, `generators`, `validators`, `configurations`,
  `crds`, `openapi.path`, the deprecated `patchesStrategicMerge` (inline YAML is
  allowed), the `path` of `patches`, `patchesJson6902` and `replacements`,
  and the file and env inputs of `configMapGenerator` and `secretGenerator`.
  This is not a sandbox: other fields are not checked. The [Kustomize loader](https://github.com/kubernetes-sigs/kustomize/blob/kustomize%2Fv5.8.3/api/internal/loader/fileloader.go)
  can fetch HTTP and Git sources even with file restrictions.
  Root-only loading stays the default, because a Kustomization from an
  untrusted source can name any local file, for example `../../secrets`, and
  kube2cue would write its content into the output. The flag
  `--kustomize-allow-external` (a boolean, off by default) lets the user
  allow local files outside the root for input they trust. It does not change
  the remote-reference check, and kube2cue stays offline.

Do not contact a cluster, fetch missing dependencies or run external commands.
Require vendored chart dependencies: a declared dependency missing from the
chart fails with a message to vendor it. Reject unsupported generators and remote
sources with a local alternative. A render captures the values returned by
the renderer. It cannot reproduce live cluster lookups or promise identical
results across renders that use time or randomness.

**D3. Keep one ordered list of Kubernetes objects.** Split document streams
with [Kubernetes YAMLReader](https://github.com/kubernetes/kubernetes/blob/v1.36.0/staging/src/k8s.io/apimachinery/pkg/util/yaml/decoder.go). Skip empty documents. Decode
each document with [YAMLToJSONStrict](https://github.com/kubernetes-sigs/yaml/blob/v1.6.0/yaml.go) and import its JSON
with [CUE json.Extract](https://github.com/cue-lang/cue/blob/v0.18.0/encoding/json/json.go). Kubernetes YAML rules distinguish
unquoted `yes` from the string `"yes"`. Direct CUE YAML import can lose that
distinction. Keep the decoded JSON as the reference for verification.

Require a mapping with `apiVersion` and `kind`. Keep the input path and
document or item number with each object. Expand
core `v1/List` items in order. Preserve unknown kinds and fields, explicit
nulls, empty collections and list order. Do not apply cluster defaults or
remove fields that look redundant. Reject duplicate mapping keys and duplicate
named objects by API group, kind, supplied namespace and name. Report both
locations. Keep unnamed objects distinct by position. This check cannot
resolve cluster scope or an implicit namespace without more information.

**D4. Analyze the objects once for both targets.** Use CUE syntax trees and
[astutil.Apply](https://github.com/cue-lang/cue/blob/v0.18.0/cue/ast/astutil/apply.go) for rewrites. kube2cue owns the rules
that decide which fields belong together. Apply them in this order:

1. Expose existing workload replica counts and container images as typed
   settings with the rendered defaults. Start with Deployments and StatefulSets.
   Key each setting as `values.<kind>.<name>`, with `containers.<container>.image`
   for images. If the same kind and name occur more than once, add the
   namespace: `values.<kind>.<namespace>.<name>`. Preserve
   an absent field. Do not infer settings from arbitrary strings or Secret data.

   For a Flux `helm.toolkit.fluxcd.io/v2` HelmRelease, `spec.valuesFrom`
   identifies Helm values without a flag. Match a `v1` ConfigMap by name and
   supplied namespace. Use `valuesKey` or its default, `values.yaml`. Skip
   nonempty `targetPath` entries because they set a single Helm value. Leave
   missing or invalid sources and unrelated data unchanged.

   Expose each referenced YAML map once as nested defaults at
   `values.helm.<namespace>.<configmap-name>.<data-key>`. Use `""` for an
   omitted namespace. Key by source because several releases can read one
   entry, but identical maps in different entries must stay independent.
   Use CUE `yaml.Marshal` to keep the ConfigMap data field a string.
2. Find repeated subtrees using sorted map keys, typed scalar values and ordered
   lists. Confirm an exact match before replacing an occurrence. Within one
   workload, identical selector labels and Pod labels can use a local binding.
   Do not add extra Pod labels to a selector. Across workloads, share a CUE
   definition only if each workload still supplies its own settings.
3. Compare each candidate with the formatted output before the rewrite. Keep a
   helper only if it removes repeated structure and reduces formatted size,
   in bytes, including all references. Use stable names. Break ties by source
   order.
   Use [format.Simplify](https://github.com/cue-lang/cue/blob/v0.18.0/cue/format/format.go) for syntax. Consider [trim.Files](https://github.com/cue-lang/cue/blob/v0.18.0/tools/trim/trim.go)
   only when existing constraints imply a field. Never trim away an override.
4. Verify the result under D6. Discard a failed rewrite and keep the last
   verified form. If the required settings or defaults fail, stop conversion.

For example, two Deployments with `replicas: 2` must have two replica settings.
Changing one to `3` must leave the other at `2`. A shared workload definition
can remove repetition without linking their values.

**D5. Generate two output formats from the same settings and objects.**

- **Standard CUE:** Write a package with editable `values` and a concrete
  `resources` list. Use overridable CUE defaults. Export the list with
  `cue export -e resources`. Support stdout, a file or a package directory.
  The command is `kube2cue [generate] [<paths> ...] [flags]`. `generate` is the
  default command and `convert` is an alias. Flags go before paths. With no
  path, kube2cue reads stdin only if data is piped in. A terminal or empty
  implicit stdin prints help and does not wait. `--timoni` needs `--output`,
  which names a new module directory.
- **Timoni:** Write a module directory following the [minimal module](https://github.com/stefanprodan/timoni/blob/v0.38.0/examples/minimal/timoni.cue).
  Include [module metadata](https://github.com/stefanprodan/timoni/blob/v0.38.0/examples/minimal/cue.mod/module.cue), [concrete default values](https://github.com/stefanprodan/timoni/blob/v0.38.0/examples/minimal/values.cue),
  a configuration schema, templates and the root workflow. Connect `values`
  to `timoni.instance` and put the resource list in `timoni.apply.app` under
  [API v1alpha1](https://github.com/stefanprodan/timoni/blob/v0.38.0/schemas/timoni.sh/core/v1alpha1/timoni.cue). Bind the instance name and namespace tags
  to instance metadata only. Reject resources that [Timoni would skip or expand](https://github.com/stefanprodan/timoni/blob/v0.38.0/internal/engine/resourceset.go)
  if that would change the D3 list.

Keep rendered names and namespaces, including an omitted namespace. Report
fixed destinations before use. Building instance `demo` in `prod` must not
rename `shop-api` or move it out of `dev`. Instance tags must not rewrite
resource references. The guarantee covers build output, not cluster admission,
apply order or the safety of installing multiple instances.

**D6. Verify before publishing.** Compile the formatted output in memory.
For Timoni, supply the instance tags and validate against the published
[instance schema](https://github.com/stefanprodan/timoni/blob/v0.38.0/api/v1alpha1/schema.go). Require
[concrete values](https://github.com/cue-lang/cue/blob/v0.18.0/cue/types.go) for the output list and compare its JSON
with D3. Compare objects field by field. Ignore map key order and YAML spelling.
Retain scalar types, field presence, resource count and array order. For each
setting, test a different valid value. Compare the actual changes with the
intended paths. A correct default alone cannot detect linked settings.

Only for the ConfigMap entries exposed under `values.helm`, compare the
decoded YAML maps because `yaml.Marshal` can change the text. Compare all
other strings exactly. A nested edit must change only its source entry.

Keep diagnostics on stderr. On failure, return a nonzero status with a source
location and field path where available. Do not print secret values. Reject
empty input and output collisions. Stage file or directory output before
publishing it. Do not overwrite user edits. Generated artifacts can contain
Secrets, so treat them as sensitive.

### Delivery plan and acceptance checks

1. **Plain YAML to standard CUE.** Replace the copied command list with the
   conversion entry point. Test stdin, multiple documents, files and directories.
   Compare `cue export -e resources` with expected JSON for a custom resource,
   a List, quoted scalars and nulls. Verify that invalid input leaves no output.
2. **Editable settings and simplification.** Add D4 to the same conversion.
   Test two independent Deployments, a matching Service and a Pod with extra
   labels. Compare size with the same settings before D4 step 2. Require a
   reduction for the repeated fixture. Check default equality, isolated edits
   and byte-identical output for the same ordered objects and options.
3. **Timoni output.** Target Timoni v0.38.0 and its
   [CUE v0.18.0 dependency](https://github.com/stefanprodan/timoni/blob/v0.38.0/go.mod) first. In CI, `test/acceptance.sh` runs [timoni mod vet](https://github.com/stefanprodan/timoni/blob/v0.38.0/cmd/timoni/mod_vet.go)
   and [timoni build demo ./module -n prod -o json](https://github.com/stefanprodan/timoni/blob/v0.38.0/cmd/timoni/build.go). Compare
   `List.items` with D3 for defaults and with the expected changes for an
   override. Verify fixed identities. Vet cannot prove custom resource validity
   without the corresponding schemas.
4. **Kustomize and Helm inputs.** Compare with `kustomize build` v5.8.3 and
   `helm template --include-crds` v4.3.3. Use the same render options.
   Feed both targets the resulting objects. Cover a
   local base, two overlays, a packaged chart, multiple values files and a
   disabled Ingress. Test mixed roots, hooks, missing dependencies and nested
   remote references. Verify that rejected sources cause no network requests.
5. **Release check.** Run `go test ./...` and convert each fixture with the
   built binary without upstream CLIs on its search path. Use the tools from `mise.toml`
   separately to check the outputs. Publish the tested versions and examples
   in the README only after all six input and output pairs pass.
   `test/acceptance.sh` runs the six pairs and checks two isolated edits per
   target: a Deployment replica count and a server port in Flux Helm values.
   The Flux check verifies that the ConfigMap keeps its Kustomize hash suffix
   and watch label and that the HelmRelease still references the same name.
   `mise.toml` sets tool versions by major and minor only; the versions named above are the tested ones. The `acceptance` CI job runs
   `mise run acceptance`.

## Consequences

**Positive.**

- Both formats use the same resource list, settings and verification rules.
- A new simplification rule can be tested or removed without changing a renderer.
- Users can edit the result without the original chart or overlay.

**Negative.**

- A selected render loses source comments, unused values, conditional branches
  and patch history. A new render does not merge edits to generated files.
- Fixed identities can collide across Timoni instances. Offline conversion
  excludes charts and overlays that require external services or programs.
- Rewriting Helm values loses YAML comments and can change formatting. D5
  keeps the ConfigMap name and hash suffix, the HelmRelease reference and
  any existing Flux watch label. A data change under a fixed name does not
  guarantee immediate reconciliation.
- Go dependencies increase binary size and can require coordinated upgrades.
  Compatibility tests must cover the selected versions together.

## Alternatives Considered

**A1. Run the existing CLIs.** This shortens initial development but requires
users to install matching tools. It leaves the analysis work unchanged.

**A2. Translate templates and patches.** This could preserve unselected
branches. It would require reproducing Helm and Kustomize behavior for inputs
outside the selected render.

**A3. Use an existing analyzer as the converter.** In a local test,
`cue import --list --simplify` retained five copies of the same label map
across a Service and a Deployment with CUE language version v0.16.1.
[CUE trim](https://github.com/cue-lang/cue/blob/v0.18.0/cmd/cue/cmd/trim.go) removes fields implied by constraints.
[KubeLinter](https://github.com/stackrox/kube-linter/blob/main/README.md) checks policies. Neither decides which settings
should change together.

**A4. Import the Timoni builder directly.** The
[Timoni guide](https://github.com/stefanprodan/timoni/blob/v0.38.0/docs/cue/module/import-resources.mdx) describes manual changes after CUE import.
The [module builder](https://github.com/stefanprodan/timoni/blob/v0.38.0/internal/engine/module_builder.go) is internal to Timoni. Use its
documented module format and verify it with the CLI instead of copying code.

## When this changes

- **D1, D2.** Revisit input selection if users need multiple environments in
  one module, remote sources or Helm lifecycle behavior.
- **D3, D4.** Revisit the analyzer if a public engine can infer independent
  settings and pass the same default and override tests.
- **D5.** Revisit fixed identities if users need relocatable instances and can
  supply explicit rules for references in custom resources.
- **D5, D6.** Revisit module generation when Timoni changes its schema or
  publishes a supported Go module generator.

Until one of these triggers fires, the decisions above are the intended
design, not a temporary state.