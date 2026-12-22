---
type: README
title: kube2cue
description: Convert rendered Kubernetes resources to editable CUE or a Timoni module.
tags: [kube2cue, kubernetes, cue, timoni]
---

# kube2cue

A CLI tool to convert Kubernetes resources into editable [CUE](https://cuelang.org) files or [Timoni](https://timoni.sh) modules.

kube2cue renders its input once, then writes the result as CUE. It needs no `helm`, `kustomize`, `cue` or `timoni` program. See [ADR 0001](docs/adr/0001-generate-cue-from-rendered-kubernetes-resources.md) for the design and the
[decision index](docs/adr/README.md) for related records.

## Features

- Reads plain YAML (stdin, files, directories), local Helm charts and local Kustomizations.
- Writes a CUE package (`resources` list) or a Timoni module. By default, both use one file per object in a new directory.
- Adds settings for the replica count and container images of Deployments and StatefulSets, and removes repeated structure.
- Makes Helm values in ConfigMaps editable when a Flux HelmRelease references them.
- Checks the generated CUE against the input before it writes anything.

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

Run the installer with `curl | bash`. It resolves the **latest** release, verifies the SHA-256 checksum, and installs the binary to `~/.local/bin`:

```bash
curl -fsSL https://raw.githubusercontent.com/thedataflows/kube2cue/main/install.sh | bash
```

Pin a specific release, or install somewhere else:

```bash
curl -fsSL https://raw.githubusercontent.com/thedataflows/kube2cue/main/install.sh | bash -s v0.1.0
curl -fsSL https://raw.githubusercontent.com/thedataflows/kube2cue/main/install.sh | KUBE2CUE_BINDIR=/usr/local/bin bash
```

From a clone, run it directly: `./install.sh [version]`. It needs `curl`, `tar`, and `sha256sum`, and supports Linux on `amd64`/`arm64`. Each release ships prebuilt binaries with an SHA-256 checksum.

### From source

With [Go](https://go.dev) at the version in the `go` directive of [go.mod](go.mod):

```bash
go install github.com/thedataflows/kube2cue@latest
```

## Usage

```text
kube2cue [generate] [flags] [<paths> ...]
kube2cue version
```

`generate` is the default command. `convert` is an alias for it. Put flags before the paths. Run `kube2cue -h` or `kube2cue generate -h` for the full list.

**Input.** A `-` path always reads stdin. With no path, kube2cue reads stdin only if data is piped in. If stdin is a terminal, or the piped data is empty, kube2cue prints the help text and does not wait for input.

#### Output flags

| Flag | Meaning |
| --- | --- |
| `--timoni` | Write a Timoni module. Requires a new output directory. |
| `--layout=LAYOUT` | Choose `single`, `structured` or `per-object` (default). |
| `-o`, `--output=PATH` | Specify a new directory. Only `--layout=single` accepts a file or stdout. |
| `--output-empty-values` | Include explicit empty defaults in editable `values`. Off by default. |

The same [layout choices](docs/adr/0014-select-the-output-layout-with-a-strategy.md) apply to plain YAML, Helm charts and Kustomize overlays. The layout changes file placement, not the settings or the order of the rendered objects.

| `--layout` | Standard CUE | With `--timoni` |
| --- | --- | --- |
| Omitted | `per-object` | `per-object` |
| `single` | One file or stdout | Not supported |
| `structured` | Configuration, definitions and resources in separate files | Module with a separate `definitions.cue` |
| `per-object` | One instance file per object and one definition file per kind | Module with the same instance and definition files |

The default `per-object` layout and `structured` require `-o NEW_DIR`. The directory must not exist. Use `-o shop` or `-o shop/`. Both layouts reject `-o -` and `-o shop.cue`. Use `-o shop.cue/` if the directory name must end in `.cue`.

With `--layout=single`, omit `-o` for stdout or use `-o app.cue` for a file. If you specify an existing directory or a new path ending in `/`, kube2cue writes `resources.cue` there.

#### Helm flags

These flags apply to Helm charts.

| Flag | Meaning |
| --- | --- |
| `-v`, `--helm-values=FILE` | Helm values file. Repeat to apply in order. |
| `--helm-name=release` | Helm release name. |
| `--helm-namespace=default` | Helm release namespace. |

#### Kustomize flags

| Flag | Meaning |
| --- | --- |
| `--kustomize-allow-external` | Let a Kustomization read local files outside its root. Off by default. Use it only for files you trust. Remote sources are still rejected. |

#### Logging and profiling flags

| Flag | Meaning |
| --- | --- |
| `--log-level`, `--log-format` | Log level (`trace` to `error`, default `info`) and format (`console`, `json`). Env: `LOG_LEVEL`, `LOG_FORMAT`. |
| `--no-color` | Disable colored logs. Env: `NO_COLOR`. |
| `--p-prof`, `--p-prof-listen-on` | Start a pprof server (default `127.0.0.1:6060`). |

Other flags also read `K2C_<FLAG>` variables, for example `K2C_OUTPUT`. kube2cue loads `.env`, `.local.env` and `.dev.env` from the current directory. Logs and errors go to stderr.

### Plain YAML to CUE

```bash
kube2cue --layout=single app.yaml > app.cue
```

For a Deployment `web` and a Service `web` in namespace `shop`, the output is:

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

Edit `values` in the file, or override it from a second file:

```bash
echo 'values: deployment: web: replicas: 3' > override.cue
cue export app.cue override.cue -e resources
```

A workload setting has the key `values.<kind>.<name>`. If the input has the same kind and name in more than one namespace, the key is `values.<kind>.<namespace>.<name>`. If two or more unnamed workloads share a kind and namespace, their settings use `values.<kind>.<namespace>["@<one-based position>"]` in render order without changing their resource identities.

### Multi-file CUE

Use the same `app.yaml` to generate either layout. Run `cue export` on the package, not on an individual file. Select `resources` to export only the ordered list.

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

In `structured`, `definitions.cue` holds reusable templates. In `per-object`, each instance imports its kind definition. The root `resources.cue` lists the instances in render order, regardless of filename. The definitions check common structure, not the full schema of a custom resource.

Instance filenames use the lowercase kind, a dot and the full rendered name. For example, `configmap.web-config-k7t8m9.cue` keeps the Kustomize hash. If names collide, kube2cue adds the namespace, then the API group if needed. Two Deployments named `web` in `dev` and `prod` get `deployment.web-dev.cue` and `deployment.web-prod.cue`. Unnamed objects use their one-based render position, for example `deployment.1.cue`.

For `per-object`, the kind, name, namespace if supplied, API group and version must each start with an ASCII letter or digit and contain only ASCII letters, digits, dots, underscores or hyphens. Colons are not allowed. kube2cue rejects `*_test.cue` and `*_tool.cue` because CUE skips them in normal packages. Use `--layout=structured` if a filename is unsupported.

Both layouts use a closed `#Config` with typed defaults. For example, the replica setting in `config.cue` has this form:

```cue
package main

#Config: deployment: web: replicas: *2 | int
values: #Config
```

Use the same `override.cue` as for single-file CUE. Keep it outside the generated package so you can export either the defaults or the overrides:

```bash
(cd shop && cue export . ../override.cue -e resources)
(cd objects && cue export . ../override.cue -e resources)
```

Only the Deployment replica count changes. `#Config` rejects unknown fields such as `repilcas` and wrong types such as `replicas: "3"`. Single-file CUE checks the type but has no closed `#Config`.

### Flux Helm values

This example shows the rendered ConfigMap name `web-config` without its hash suffix for readability. The HelmRelease reference must match the full rendered name.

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

Include the Flux `helm.toolkit.fluxcd.io/v2` HelmRelease and its `v1` ConfigMap in the same input. kube2cue matches `spec.valuesFrom` by name and namespace without a flag. It reads the YAML map in `data["values.yaml"]` or the key named by `valuesKey`. It skips Secrets, references with a nonempty `targetPath`, missing sources and invalid maps.

In CUE or Timoni, edit `values.helm.<namespace>.<configmap-name>.<data-key>`. For example, edit `values.helm.shop["web-config"]["values.yaml"].image.tag`. Releases that reference the same key share one setting. Use `""` for the namespace if both resources omit it.

kube2cue writes the map back as a YAML string. Comments are lost and formatting can change. The ConfigMap name, including any hash suffix, stays fixed. kube2cue keeps the reference and any existing `reconcile.fluxcd.io/watch` label. A data change alone does not guarantee immediate Flux reconciliation.

### Empty settings

By default, kube2cue omits `null`, `""`, `[]` and `{}` from editable `values` in every CUE and Timoni layout. It keeps `false`, `0` and strings that contain only whitespace.

For Flux Helm values, kube2cue checks nested maps and omits maps left empty. It keeps each nonempty list intact, including empty items and empty fields inside items.

Use `--output-empty-values` to edit an explicit empty value. For example, a named Deployment container with `image: ""` gets an image setting with `""` as its default. A container without `image` gets no image setting.

```bash
kube2cue --output-empty-values -o objects-with-empty app.yaml
kube2cue --timoni --output-empty-values -o module-with-empty app.yaml
```

For an editable empty list, kube2cue writes `*[] | _` in the Timoni module's `values.cue`. Timoni exports `[]` by default. You can override it with a nonempty list. `#Config` checks that the override is a list.

The flag changes only which settings you can edit. With or without it, the exported resources keep explicit empty values, even when you override another setting.

### Timoni module

```bash
kube2cue --timoni -o module/ app.yaml
timoni build demo ./module -n prod
```

The default module uses the `per-object` layout and adds `timoni.cue` and `values.cue`. Use `--layout=structured` to keep the instances together in `resources.cue`. The following examples check a structured module and override a setting in a per-object module:

```bash
kube2cue --timoni --layout=structured -o shop-module app.yaml
timoni mod vet ./shop-module

kube2cue --timoni --layout=per-object -o objects-module app.yaml
echo 'values: deployment: web: replicas: 3' > web-values.cue
timoni build demo ./objects-module -n prod -f web-values.cue -o json | jq .items
```

Timoni uses concrete defaults in `values.cue` and checks overrides against `#Config` in `config.cue`. Pass overrides with `-f`. The JSON build returns a Kubernetes `List`. Its `items` field contains the ordered resources.

### Helm chart and Kustomize overlay

```bash
kube2cue --layout=single -v prod.yaml -v no-ingress.yaml --helm-name shop --helm-namespace prod ./chart > shop.cue
kube2cue --layout=single ./overlays/prod > prod.cue
```

If a directory holds more than one chart or Kustomization, kube2cue lists them on stderr and stops. Pass the path of the one you want.

A Kustomization can name a local base, patch or file outside its own directory. kube2cue rejects this by default. To allow it for local files you trust, add `--kustomize-allow-external`:

```bash
kube2cue --layout=single --kustomize-allow-external ./overlays/prod > prod.cue
```

## Tested versions

`test/acceptance.sh` converts plain YAML, a Kustomize overlay and a Helm chart to both targets. It compares the result with these tools:

| Tool | Tested version |
| --- | --- |
| CUE (`cue export`) | v0.18 |
| Timoni (`mod vet`, `build`) | v0.38 |
| Helm (`template --include-crds`) | v4.3 |
| Kustomize (`build`) | v5.8 |

`mise.toml` sets only the major and minor version of each tool (for example, `cue = '0.18'`), so a patch release can differ from the table. In a project you trust, run `mise trust` once. Then run:

```bash
mise install go cue timoni helm kustomize jq
mise run acceptance
```

The script uses the tools it finds on `PATH`. kube2cue itself runs with an empty `PATH` during the check. The `acceptance` CI job installs the same tools with mise and runs the same task.

## Limitations

- **Fixed names.** Resources keep the names and namespaces from the render. The Timoni instance name and namespace do not rename or move them. Two instances of one module can collide.
- **Offline.** kube2cue does not contact a cluster, fetch chart dependencies or run external programs. Put chart dependencies in the chart first. A chart with a missing declared dependency fails with a message to vendor it (`helm dependency build`). It rejects Helm charts that render hooks. For Kustomize, it rejects a missing or non-local path in `resources`, `bases`, `components`, `transformers`, `generators`, `validators`, `configurations`, `crds`, `openapi.path`, `patches`, `patchesJson6902`, `replacements` and the deprecated `patchesStrategicMerge`, and in the file and env inputs of `configMapGenerator` and `secretGenerator`. Inline patch YAML is allowed. This is a check of these fields, not a sandbox. Other fields are not checked. `--kustomize-allow-external` allows only trusted local files outside the Kustomization root. It does not allow remote sources, and kube2cue stays offline.
- **One render.** The output has only the resources of the selected render. Unused values, templates and patches are lost. A new run does not merge edits to earlier output. It does not overwrite an existing output file.
- **Secrets.** Generated files can contain Secret data. Treat them as sensitive.

## License

[MIT License](LICENSE)
