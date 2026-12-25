---
type: README
title: kube2cue
description: Convert rendered Kubernetes resources to editable CUE or a Timoni module.
tags: [kube2cue, kubernetes, cue, timoni]
---

# kube2cue

A CLI tool to convert Kubernetes resources into editable [CUE](https://cuelang.org) files or [Timoni](https://timoni.sh) modules.

- Renders the input once and needs no `helm`, `kustomize`, `cue` or `timoni` program.
- Design: [ADR 0001](docs/adr/0001-generate-cue-from-rendered-kubernetes-resources.md). Related records: [decision index](docs/adr/README.md).

## Features

- Converts plain YAML, local Helm charts and local Kustomizations.
- Adds replica count and container image settings for Deployments and StatefulSets.
- Makes Helm values in ConfigMaps editable when a Flux HelmRelease references them.
- Removes repeated structure and checks the CUE against the input before it writes.

```text
Plain Kubernetes YAML (stdin, files, directories) ──┐
Local Helm chart + values → render locally ─────────┤
Kustomize overlay         → build locally ──────────┤
  ┌─────────────────────────────────────────────────┘
  ↓
One Kubernetes resource list
  ↓ Add editable settings and select the target and layout
  ↓ Share repeated structures only if this reduces the total CUE size
  ↓ Check the defaults and one edit per setting
  │
  │ kube2cue writes                        You run separately
  ├─→ -o objects (default: per-object)     → (cd objects && cue export . -e resources)
  ├─→ --layout=single -o app.cue           → cue export app.cue -e resources
  ├─→ --layout=structured -o shop          → (cd shop && cue export . -e resources)
  └─→ Timoni module (--timoni -o module/)  → timoni build demo ./module -n prod
```

## Installation

### From a release (recommended)

Install the **latest** release to `~/.local/bin`. The installer verifies the SHA-256 checksum:

```bash
curl -fsSL https://raw.githubusercontent.com/thedataflows/kube2cue/main/install.sh | bash
```

Pin a release or change the directory:

```bash
curl -fsSL https://raw.githubusercontent.com/thedataflows/kube2cue/main/install.sh | bash -s v0.1.0
curl -fsSL https://raw.githubusercontent.com/thedataflows/kube2cue/main/install.sh | KUBE2CUE_BINDIR=/usr/local/bin bash
```

- From a clone, run `./install.sh [version]`.
- The installer needs `curl` or `wget`, plus `tar` and `sha256sum`. It supports Linux on `amd64` and `arm64`.
- It rejects a directory at the binary destination.
- Each release archive has a binary, this README and the MIT License.

### From source

Use the [Go](https://go.dev) version in the `go` directive of [go.mod](go.mod):

```bash
go install github.com/thedataflows/kube2cue@latest
```

## Usage

```text
kube2cue [generate] [flags] [<paths> ...]
kube2cue version
```

- `generate` is the default command. `convert` is its alias.
- Put flags before the paths.
- For all flags, run `kube2cue generate -h`.

### Input

- A `-` path always reads stdin.
- With no path, kube2cue reads piped stdin. For a terminal or empty pipe, it prints the help text.
- kube2cue follows a directory symlink that you pass, but not directory symlinks below it. To include one, pass it.

Each path must select one root: a chart, a Kustomization or a set of plain YAML files. If roots compete, kube2cue lists them on stderr and stops. Pass the paths that you want.

- These compete: `Chart.yaml` and a Kustomization marker in one directory, several charts or Kustomizations, or a child chart next to loose YAML files in a parent directory.
- YAML files and subcharts inside a chart root belong to the chart and do not compete.

### Output flags

| Flag | Meaning |
| --- | --- |
| `--timoni` | Write a Timoni module. Requires a new output directory. |
| `--layout=LAYOUT` | Choose `single`, `structured` or `per-object` (default). |
| `-o`, `--output=PATH` | Specify a new directory. Only `--layout=single` accepts a file or stdout. |
| `--output-empty-values` | Include explicit empty defaults in editable `values`. Off by default. |

The [layout choices](docs/adr/0014-select-the-output-layout-with-a-strategy.md) apply to all input types. They change file placement only, not settings or object order.

| `--layout` | Standard CUE | With `--timoni` |
| --- | --- | --- |
| Omitted | `per-object` | `per-object` |
| `single` | One file or stdout | Not supported |
| `structured` | Configuration, definitions and resources in separate files | Module with a separate `definitions.cue` |
| `per-object` | One instance file per object and one definition file per kind | Module with the same instance and definition files |

- `per-object` and `structured` require `-o NEW_DIR`. The directory must not exist.
  - `-o shop` and `-o shop/` work. `-o -` and `-o shop.cue` are rejected.
  - For a directory name that ends in `.cue`, use `-o shop.cue/`.
- `single` writes to stdout without `-o`, or to a file with `-o app.cue`. An existing directory, or a new path that ends in `/`, gets `resources.cue`.

### Helm flags

| Flag | Meaning |
| --- | --- |
| `-v`, `--helm-values=FILE` | Helm values file. Repeat to apply in order. |
| `--helm-name=release` | Helm release name. |
| `--helm-namespace=default` | Helm release namespace. |

### Kustomize flags

| Flag | Meaning |
| --- | --- |
| `--kustomize-allow-external` | Let a Kustomization read local files outside its root. Off by default. Use it only for files you trust. Remote sources are still rejected. |

### Logging and profiling flags

| Flag | Meaning |
| --- | --- |
| `--log-level`, `--log-format` | Log level (`trace` to `error`, default `info`) and format (`console`, `json`). Env: `LOG_LEVEL`, `LOG_FORMAT`. |
| `--no-color` | Disable colored logs. Env: `NO_COLOR`. |
| `--p-prof`, `--p-prof-listen-on` | Start a pprof server (default `127.0.0.1:6060`). |

- Other flags also read `K2C_<FLAG>` variables, for example `K2C_OUTPUT`.
- kube2cue loads `.env`, `.local.env` and `.dev.env` from the current directory.
- Logs and errors go to stderr.

### Plain YAML to CUE

```bash
kube2cue --layout=single app.yaml > app.cue
```

Output for a Deployment `web` and a Service `web` in namespace `shop`:

```cue
values: deployment: web: {
	replicas: *2 | int
	containers: web: image: *"nginx:1.27" | string
}
resources: [
	{
		apiVersion: "apps/v1"
		kind:       "Deployment"
		metadata:   #metadata
		spec: {
			replicas: values.deployment.web.replicas
			selector: matchLabels: app: "web"
			template: {
				metadata: labels: app: "web"
				spec: containers: [{
					image: values.deployment.web.containers.web.image
					name:  "web"
				}]
			}
		}
	},
	{
		apiVersion: "v1"
		kind:       "Service"
		metadata:   #metadata
		spec: {
			ports: [{port: 80}]
			selector: app: "web"
		}
	}
]
#metadata: {
	name:      "web"
	namespace: "shop"
}
```

Edit `values`, or override it from a second file:

```bash
echo 'values: deployment: web: replicas: 3' > override.cue
cue export app.cue override.cue -e resources
```

Setting keys for workloads:

- Usual key: `values.<kind>.<name>`.
- Same kind and name in more than one namespace: `values.<kind>.<namespace>.<name>`.
- Two or more unnamed workloads with the same kind and namespace: `values.<kind>.<namespace>["@<one-based position>"]`, in render order. Their resource identities do not change.

### Multi-file CUE

Run `cue export` on the package, not on one file. `-e resources` exports only the ordered list.

```bash
kube2cue --layout=structured -o shop app.yaml
(cd shop && cue export . -e resources)

kube2cue -o objects/ app.yaml
(cd objects && cue export . -e resources)
```

```text
shop/                       objects/
  config.cue                  config.cue
  definitions.cue             cue.mod/module.cue
  resources.cue               definitions/deployment.cue
                              definitions/service.cue
                              deployment.web.cue
                              service.web.cue
                              resources.cue
```

- In `per-object`, each instance imports its kind definition. `resources.cue` lists the instances in render order.
- Definitions check common structure, not the full schema of a custom resource.

Instance filenames:

- Lowercase kind, a dot and the full rendered name, with any Kustomize hash: `configmap.web-config-k7t8m9.cue`.
- In the filename, each character of the name outside ASCII letters, digits, dots, underscores and hyphens becomes one underscore. The object keeps its full rendered name. A ClusterRole `cert-manager-controller-approve:cert-manager-io` uses `clusterrole.cert-manager-controller-approve_cert-manager-io.cue`. kube2cue rejects a name with `/` or `\`.
- On a filename collision, kube2cue adds the namespace, then the API group if needed: `deployment.web-dev.cue`.
- Unnamed objects use their one-based render position: `deployment.1.cue`.

Filename limits for `per-object` (`--layout=structured` does not have them):

- The kind, namespace (if supplied), API group and version must each start with an ASCII letter or digit and contain only ASCII letters, digits, dots, underscores and hyphens.
- kube2cue rejects `*_test.cue` and `*_tool.cue`, because CUE skips them in normal packages.
- It rejects an instance filename longer than 255 bytes before it writes output.

Both layouts use a closed `#Config` with typed defaults. Example from `config.cue`:

```cue
package main

#Config: deployment: web: replicas: *2 | int
values: #Config
```

Keep `override.cue` outside the generated package:

```bash
(cd shop && cue export . ../override.cue -e resources)
(cd objects && cue export . ../override.cue -e resources)
```

- `#Config` rejects unknown fields, such as `repilcas`, and wrong types, such as `replicas: "3"`.
- Single-file CUE checks the type but has no closed `#Config`.

### Flux Helm values

The example omits the hash suffix of `web-config`. The real reference must match the full rendered name.

```text
Kustomize configMapGenerator → creates web-config in shop
HelmRelease.spec.valuesFrom  → references web-config in shop
  ↓
ConfigMap data["values.yaml"] is a YAML string
  ↓ kube2cue reads the YAML map
values.helm.shop["web-config"]["values.yaml"]  ← edit image.tag here
  ↓ yaml.Marshal
ConfigMap data["values.yaml"] is a string again
  ↓ The HelmRelease still references web-config
After you apply the resources, Flux renders the chart, not kube2cue.
```

What kube2cue reads:

- Put the Flux `helm.toolkit.fluxcd.io/v2` HelmRelease and its `v1` ConfigMap in the same input. kube2cue matches `spec.valuesFrom` by name and namespace.
- It reads the YAML map in `data["values.yaml"]`, or in the key that `valuesKey` names.
- It skips Secrets, missing sources, invalid maps and references with a nonempty `targetPath`.
- If any release uses a ConfigMap data key with `targetPath`, that key stays unchanged and is not under `values.helm`, even if a different release uses it as whole Helm values. Other values-only keys stay editable.

How to edit:

- Edit `values.helm.<namespace>.<configmap-name>.<data-key>`. If both resources omit the namespace, use `""`.
- Releases that reference the same key share one setting.

What kube2cue writes:

- The map goes back into a YAML string. Comments are lost and formatting can change.
- The ConfigMap name, reference and any `reconcile.fluxcd.io/watch` label stay.
- A data change alone does not guarantee immediate Flux reconciliation.

### Empty settings

- By default, editable `values` omit `null`, `""`, `[]` and `{}` in every layout. They keep `false`, `0` and strings with only whitespace.
- For Flux Helm values, kube2cue also omits nested maps that become empty. It keeps each nonempty list intact, with its empty items and fields.
- To edit an explicit empty value, use `--output-empty-values`. A Deployment container with `image: ""` then gets an image setting with default `""`. A container without `image` gets no image setting.

```bash
kube2cue --output-empty-values -o objects-with-empty app.yaml
kube2cue --timoni --output-empty-values -o module-with-empty app.yaml
```

- For an editable empty list, kube2cue writes `*[] | _` in the Timoni module `values.cue`. You can override it with a nonempty list. `#Config` checks that the override is a list.
- The flag changes only which settings you can edit. Exported resources always keep explicit empty values.

### Timoni module

```bash
kube2cue --timoni -o module/ app.yaml
timoni build demo ./module -n prod
```

A module adds `timoni.cue` and `values.cue` to the selected layout.

Check a structured module, then override a setting in a per-object module:

```bash
kube2cue --timoni --layout=structured -o shop-module app.yaml
timoni mod vet ./shop-module

kube2cue --timoni --layout=per-object -o objects-module app.yaml
echo 'values: deployment: web: replicas: 3' > web-values.cue
timoni build demo ./objects-module -n prod -f web-values.cue -o json | jq .items
```

- `values.cue` holds concrete defaults. Timoni checks `-f` overrides against `#Config` in `config.cue`.
- The JSON build returns a Kubernetes `List` with the ordered resources in `items`.
- kube2cue expands a core `v1` `List` into its objects. `--timoni` rejects any remaining object with a top-level `items` list, even an empty one, because Timoni replaces the object with its items. Use standard CUE instead.

List overrides:

- A list in an override file replaces the whole default list, including its length and item fields.
- Put each complete list in one override file only. Timoni merges lists from repeated `-f` files by index, so split lists can keep old item fields.
- `#Config` requires a list. It still checks map fields and scalar types outside the replaced list.

### Helm chart and Kustomize overlay

```bash
kube2cue --layout=single -v prod.yaml -v no-ingress.yaml --helm-name shop --helm-namespace prod ./chart > shop.cue
kube2cue --layout=single ./overlays/prod > prod.cue
```

If a Kustomization uses trusted local bases, patches or files outside its own directory, add the flag:

```bash
kube2cue --layout=single --kustomize-allow-external ./overlays/prod > prod.cue
```

- An absolute file path inside the root needs no flag.
- Missing local files and absolute base directories fail, even with the flag.

## Tested versions

`test/acceptance.sh` converts all input types to both targets and compares the results with these tools:

| Tool | Tested version |
| --- | --- |
| CUE (`cue export`) | v0.18 |
| Timoni (`mod vet`, `build`) | v0.38 |
| Helm (`template --include-crds`) | v4.3 |
| Kustomize (`build`) | v5.8 |

`mise.toml` sets only the major and minor version of each tool, so a patch release can differ. In a project that you trust, run `mise trust` once. Then run:

```bash
mise install go cue timoni helm kustomize jq
mise run test
mise run acceptance
```

- `mise run test` runs the Go tests with the race detector.
- `mise run build` writes a local snapshot to `tmp/dist/` and does not change the release directory `dist/`.
- The acceptance script runs kube2cue with an empty `PATH`. CI runs the same task.

## Limitations

### Fixed names

- Resources keep their rendered names and namespaces. The Timoni instance name and namespace do not change them.
- Two instances of one module can collide.

### Offline

- kube2cue does not contact a cluster, fetch chart dependencies or run external programs.
- A chart with a missing declared dependency fails. Put dependencies in the chart first with `helm dependency build`.
- kube2cue rejects Helm charts that render hooks.
- For Kustomize, it rejects a missing or non-local path in these fields:
  - `resources`, `bases`, `components`
  - `transformers`, `generators`, `validators`
  - `configurations`, `crds`, `openapi.path`
  - `patches`, `patchesJson6902`, `replacements`, deprecated `patchesStrategicMerge`
  - file and env inputs of `configMapGenerator` and `secretGenerator`
- Inline patch YAML is allowed. The check covers only these fields and is not a sandbox.

### One render

- The output has only the rendered resources. Unused values, templates and patches are lost.
- A new run does not merge edits to earlier output or overwrite an existing output file.

### Secrets

Generated files can contain Secret data. Treat them as sensitive.

## License

[MIT License](LICENSE)
