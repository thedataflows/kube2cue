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
- Writes a CUE package (`resources` list) or a Timoni module.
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
  ↓ Add editable settings
  ↓ Share repeated structures only if this reduces the CUE size
  ↓ Check the defaults and one edit per setting
  │
  │ kube2cue writes                        You run separately
  ├─→ CUE (-o app.cue): values, resources  → cue export app.cue -e resources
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
kube2cue [generate] [<paths> ...] [flags]
kube2cue version
```

`generate` is the default command. `convert` is an alias for it. Put flags before the paths. Run `kube2cue -h` or `kube2cue generate -h` for the full list.

**Input.** A `-` path always reads stdin. With no path, kube2cue reads stdin only if data is piped in. If stdin is a terminal, or the piped data is empty, kube2cue prints the help text and does not wait for input.

#### Output flags

| Flag | Meaning |
| --- | --- |
| `--timoni` | Write a Timoni module. Needs `--output`. |
| `-o`, `--output=PATH` | Output file or directory. A trailing `/` creates a new directory. Default: stdout. |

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

Other flags also read `K2C_<FLAG>` variables, for example `K2C_OUTPUT`. kube2cue loads `.env`, `.local.env` and `.dev.env` from the current directory. Generated CUE goes to stdout. Logs and errors go to stderr.

### Plain YAML to CUE

```bash
kube2cue app.yaml > app.cue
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

A workload setting has the key `values.<kind>.<name>`. If the input has the same kind and name in more than one namespace, the key is `values.<kind>.<namespace>.<name>`.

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

### Timoni module

```bash
kube2cue --timoni -o module/ app.yaml
timoni build demo ./module -n prod
```

The module has `timoni.cue`, `values.cue`, `config.cue`, `resources.cue` and `cue.mod/module.cue`.

### Helm chart and Kustomize overlay

```bash
kube2cue -v prod.yaml -v no-ingress.yaml --helm-name shop --helm-namespace prod ./chart > shop.cue
kube2cue ./overlays/prod > prod.cue
```

If a directory holds more than one chart or Kustomization, kube2cue lists them on stderr and stops. Pass the path of the one you want.

A Kustomization can name a local base, patch or file outside its own directory. kube2cue rejects this by default. To allow it for local files you trust, add `--kustomize-allow-external`:

```bash
kube2cue --kustomize-allow-external ./overlays/prod > prod.cue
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
