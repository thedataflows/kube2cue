#!/usr/bin/env bash
# Acceptance checks for the six input/output pairs, layouts and isolated edits.
# The CLIs on PATH are the only authorities; kube2cue runs with
# an empty PATH, so it cannot call them. Run `mise run acceptance` to get the
# versions pinned in mise.toml.
set -euo pipefail
export LC_ALL=C

cd "$(dirname "$0")/.."
# All temporary output stays below the workspace tmp/: one unique run
# directory, removed on exit, and the Go caches next to it.
ROOT=$(pwd -P)
mkdir -p "$ROOT/tmp"
TMP=$(mktemp -d "$ROOT/tmp/acceptance.XXXXXX")
case $TMP in "$ROOT"/tmp/acceptance.??????) ;; *) echo "bad temp dir: $TMP" >&2; exit 1 ;; esac
trap 'rm -rf -- "$TMP"' EXIT
export TMPDIR=$TMP TEMP=$TMP TMP
export GOPATH=$ROOT/tmp/go GOCACHE=$ROOT/tmp/go-build GOMODCACHE=$ROOT/tmp/go/pkg/mod
export CUE_CACHE_DIR=$TMP/cue HELM_CACHE_HOME=$TMP/helm/cache HELM_CONFIG_HOME=$TMP/helm/config \
	HELM_DATA_HOME=$TMP/helm/data
FIX=$TMP/fix
OUT=$TMP/out
mkdir -p "$OUT" "$TMP/home" "$FIX/plain" "$FIX/kustomize/base" "$FIX/kustomize/overlays/prod" \
	"$FIX/helm/shop/templates" "$FIX/helm/shop/crds"
"${GO:-go}" build -o "$TMP/kube2cue" .

# timoni writes its cache below HOME, which may be read-only.
timoni() { HOME="$TMP/home" command timoni "$@"; }

# --- fixtures -------------------------------------------------------------
# Plain manifests: two Deployments so an edit of one must leave the other.
cat > "$FIX/plain/shop.yaml" <<'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: shop-api
  namespace: dev
  labels: {app: shop-api}
spec:
  replicas: 2
  selector: {matchLabels: {app: shop-api}}
  template:
    metadata: {labels: {app: shop-api}}
    spec:
      containers:
      - name: api
        image: ghcr.io/example/shop-api:1.0.0
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: shop-web
  namespace: dev
  labels: {app: shop-web}
spec:
  replicas: 2
  selector: {matchLabels: {app: shop-web}}
  template:
    metadata: {labels: {app: shop-web}}
    spec:
      containers:
      - name: web
        image: ghcr.io/example/shop-web:1.0.0
---
apiVersion: v1
kind: Service
metadata:
  name: shop-api
  namespace: dev
spec:
  selector: {app: shop-api}
  ports: [{port: 80}]
EOF
cat > "$FIX/plain/config.yaml" <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata:
  name: shop-config
  namespace: dev
data:
  LOG_LEVEL: "info"
EOF

# Kustomize: a local base under a production overlay that renames and scales.
cat > "$FIX/kustomize/base/kustomization.yaml" <<'EOF'
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources: [deployment.yaml, service.yaml, release.yaml]
configurations: [references.yaml]
configMapGenerator:
- name: shop-values
  namespace: dev
  options:
    labels: {reconcile.fluxcd.io/watch: Enabled}
  literals:
  - |
    values.yaml=server:
      port: 8080
      note: ""
      args: []
      options: {}
      tls: null
  - LOG_LEVEL=info
EOF
cat > "$FIX/kustomize/base/references.yaml" <<'EOF'
nameReference:
- kind: ConfigMap
  version: v1
  fieldSpecs:
  - kind: HelmRelease
    path: spec/valuesFrom/name
EOF
cat > "$FIX/kustomize/base/release.yaml" <<'EOF'
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: shop, namespace: dev}
spec:
  valuesFrom: [{kind: ConfigMap, name: shop-values}]
EOF
cat > "$FIX/kustomize/base/deployment.yaml" <<'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: shop-api
  namespace: dev
spec:
  replicas: 2
  selector: {matchLabels: {app: shop-api}}
  template:
    metadata: {labels: {app: shop-api}}
    spec:
      containers: [{name: api, image: ghcr.io/example/shop-api:1.0.0}]
EOF
cat > "$FIX/kustomize/base/service.yaml" <<'EOF'
apiVersion: v1
kind: Service
metadata: {name: shop-api, namespace: dev}
spec:
  selector: {app: shop-api}
  ports: [{port: 80}]
EOF
cat > "$FIX/kustomize/overlays/prod/kustomization.yaml" <<'EOF'
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources: [../../base]
namePrefix: prod-
replicas: [{name: shop-api, count: 3}]
images: [{name: ghcr.io/example/shop-api, newTag: 1.2.3}]
EOF

# Helm: a chart with an Ingress switch and a CRD; values scale and disable it.
cat > "$FIX/helm/shop/Chart.yaml" <<'EOF'
apiVersion: v2
name: shop
version: 0.1.0
EOF
cat > "$FIX/helm/shop/values.yaml" <<'EOF'
replicaCount: 2
image: {repository: ghcr.io/example/shop-api, tag: 1.0.0}
ingress: {enabled: true, host: shop.example.com}
EOF
cat > "$FIX/helm/shop/templates/deployment.yaml" <<'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ .Release.Name }}
  namespace: {{ .Release.Namespace }}
  labels: {app: {{ .Release.Name }}}
spec:
  replicas: {{ .Values.replicaCount }}
  selector: {matchLabels: {app: {{ .Release.Name }}}}
  template:
    metadata: {labels: {app: {{ .Release.Name }}}}
    spec:
      containers:
      - name: api
        image: {{ .Values.image.repository }}:{{ .Values.image.tag }}
EOF
cat > "$FIX/helm/shop/templates/service.yaml" <<'EOF'
apiVersion: v1
kind: Service
metadata:
  name: {{ .Release.Name }}
  namespace: {{ .Release.Namespace }}
spec:
  selector: {app: {{ .Release.Name }}}
  ports: [{port: 80}]
EOF
cat > "$FIX/helm/shop/templates/ingress.yaml" <<'EOF'
{{- if .Values.ingress.enabled }}
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: {{ .Release.Name }}
  namespace: {{ .Release.Namespace }}
spec:
  rules:
  - host: {{ .Values.ingress.host }}
    http:
      paths:
      - path: /
        pathType: Prefix
        backend: {service: {name: {{ .Release.Name }}, port: {number: 80}}}
{{- end }}
EOF
cat > "$FIX/helm/shop/crds/crd.yaml" <<'EOF'
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.com
spec:
  group: example.com
  scope: Namespaced
  names: {kind: Widget, plural: widgets, singular: widget}
  versions: [{name: v1, served: true, storage: true}]
EOF
cat > "$FIX/helm/prod.yaml" <<'EOF'
replicaCount: 3
EOF
cat > "$FIX/helm/no-ingress.yaml" <<'EOF'
ingress: {enabled: false}
EOF

convert() {
	local name=$1
	shift
	case $name in
	plain) set -- "$@" "$FIX/plain" ;;
	kustomize) set -- "$@" "$FIX/kustomize/overlays/prod" ;;
	helm) set -- "$@" -v "$FIX/helm/prod.yaml" --helm-values "$FIX/helm/no-ingress.yaml" \
		--helm-name shop-api --helm-namespace dev "$FIX/helm/shop" ;;
	*) echo "unknown input: $name" >&2; return 1 ;;
	esac
	PATH='' "$TMP/kube2cue" "$@"
}

# --- authorities ----------------------------------------------------------
kustomize build "$FIX/kustomize/overlays/prod" > "$OUT/kustomize.yaml"
helm template shop-api "$FIX/helm/shop" -n dev --include-crds \
	-f "$FIX/helm/prod.yaml" -f "$FIX/helm/no-ingress.yaml" > "$OUT/helm.yaml"

# Only the Flux ConfigMap entry can change YAML spelling and key order.
helm_entry='.[] | select(.kind == "ConfigMap").data["values.yaml"]'
sorted_resources() {
	if [[ $1 != kustomize* ]]; then jq -S .; return; fi
	local resources values
	resources=$(jq -c .) &&
	values=$(jq -er "$helm_entry" <<< "$resources" | cue export yaml: -) &&
	jq -S --argjson values "$values" "($helm_entry) = \$values" <<< "$resources"
}

# ref decodes a YAML stream with cue to the sorted JSON list D3 must reproduce.
ref() {
	cue import --list -o - "$2" | cue export - | jq 'map(select(. != null))' |
		sorted_resources "$1" > "$OUT/$1.ref.json"
}
for f in "$FIX"/plain/*.yaml; do cat "$f"; echo ---; done > "$OUT/plain.yaml"
ref plain "$OUT/plain.yaml"
ref kustomize "$OUT/kustomize.yaml"
ref helm "$OUT/helm.yaml"

# --- the six pairs --------------------------------------------------------
# to_cue NAME: convert the input with an empty PATH, then compare
# `cue export -e resources` with the reference.
to_cue() {
	convert "$1" --layout=single > "$OUT/$1.cue" &&
	check_cue "$1" "$OUT/$1.cue"
}
check_cue() {
	local name=$1; shift
	cue export "$@" -e resources | sorted_resources "$name" > "$OUT/$name.json" &&
	diff -u "$OUT/$name.ref.json" "$OUT/$name.json"
}
# to_timoni NAME: convert the input to a module, then compare
# `timoni build demo -n prod` with the reference.
to_timoni() {
	local dir="$OUT/$1-mod"
	convert "$1" --timoni -o "$dir" &&
	timoni mod vet "$dir" &&
	check_timoni "$1" "$dir"
}
check_timoni() {
	local name=$1; shift
	timoni build demo "$@" -n prod -o json | jq .items | sorted_resources "$name" > "$OUT/$name.json" &&
	diff -u "$OUT/$name.ref.json" "$OUT/$name.json"
}

# --- isolated edits: shop-api replicas 3, shop-web and the Service unchanged
printf 'values: deployment: "shop-api": replicas: 3\n' > "$OUT/plain-edit.cue"
jq 'map(if .kind == "Deployment" and .metadata.name == "shop-api" then .spec.replicas = 3 else . end)' \
	"$OUT/plain.ref.json" > "$OUT/plain-edit.ref.json"

# Use the name Kustomize wrote in the reference. Each edit changes one server field.
cm=$(jq -er '(.[] | select(.kind == "HelmRelease").spec.valuesFrom[0].name) as $name |
	.[] | select(.kind == "ConfigMap" and .metadata.name == $name) |
	.metadata.name | select(test("^prod-shop-values-[a-z0-9]{10}$"))' "$OUT/kustomize.ref.json")
printf 'values: helm: dev: "%s": "values.yaml": server: port: 9090\n' "$cm" > "$OUT/kustomize-edit.cue"
jq "($helm_entry).server.port = 9090" \
	"$OUT/kustomize.ref.json" > "$OUT/kustomize-edit.ref.json"
printf 'values: helm: dev: "%s": "values.yaml": server: args: ["--debug"]\n' "$cm" > "$OUT/kustomize-args.cue"
jq "($helm_entry).server.args = [\"--debug\"]" \
	"$OUT/kustomize.ref.json" > "$OUT/kustomize-args.ref.json"

cue_edit() {
	check_cue "$1-edit" "$OUT/$1.cue" "$OUT/$1-edit.cue"
}
timoni_edit() {
	check_timoni "$1-edit" "$OUT/$1-mod" -f "$OUT/$1-edit.cue"
}

# Both targets must reject wrong types and misspelled fields.
reject_invalid() {
	local edit error prefix='deployment: "shop-api"'
	local edits=('replicas: "3"' 'repilcas: 3')
	if [[ $1 == kustomize ]]; then
		prefix="helm: dev: \"$cm\": \"values.yaml\": server"
		edits=('portTypo: 9090')
	fi
	shift
	for edit in "${edits[@]}"; do
		printf 'values: %s: %s\n' "$prefix" "$edit" > "$OUT/invalid.cue" || return 1
		if error=$("$@" "$OUT/invalid.cue" 2>&1); then
			echo "accepted invalid override: $edit" >&2
			return 1
		elif [[ $error != *"${edit%%:*}"* ]]; then
			echo "unexpected error for $edit: $error" >&2
			return 1
		fi
	done
}

# Both per-object packages expose editable defaults under values.
check_values() (
	local expected='{"server":{"port":8080}}'
	if [[ ${3:-} == --output-empty-values ]]; then
		expected=$(jq "$helm_entry" "$OUT/kustomize.ref.json") || return 1
	fi
	cd "$1" && test -f "configmap.$cm.cue" &&
	cue export "$2" -e values | jq -S --arg cm "$cm" '.helm.dev[$cm]["values.yaml"]' |
		diff -u <(jq -S . <<< "$expected") -
)

# Load the package at its root so CUE resolves local imports.
layout_cue() (
	local layout=$1 name=$2
	local dir="$OUT/$layout-$name${3:+-empty}"
	convert "$name" --layout="$layout" "${@:3}" -o "$dir" &&
	cd "$dir" &&
	check_cue "$name" . &&
	check_cue "$name-edit" . "$OUT/$name-edit.cue" &&
	reject_invalid "$name" cue export . -e resources || return 1
	if [[ $layout == per-object && $name == kustomize ]]; then
		check_values . . "${@:3}"
	fi
)
layout_timoni() {
	local layout=$1 name=$2
	local dir="$OUT/$layout-$name-mod${3:+-empty}"
	convert "$name" --timoni --layout="$layout" "${@:3}" -o "$dir" &&
	timoni mod vet "$dir" &&
	check_timoni "$name" "$dir" &&
	check_timoni "$name-edit" "$dir" -f "$OUT/$name-edit.cue" &&
	timoni mod build "$dir" -v 1.0.0 -o "$dir.oci.tar" &&
	test -s "$dir.oci.tar" &&
	reject_invalid "$name" timoni build demo "$dir" -n prod -o json -f || return 1
	if [[ $layout == per-object && $name == kustomize ]]; then
		check_values "$dir" values.cue "${@:3}"
	fi
}

# pair NAME CHECK... prints ok or FAIL and keeps going.
pair() { local name=$1; shift; if "$@"; then echo "ok   $name"; else echo "FAIL $name" >&2; fail=1; fi; }
fail=0
set +e
pair "plain yaml -> cue" to_cue plain
pair "plain yaml -> timoni" to_timoni plain
pair "kustomize -> cue" to_cue kustomize
pair "kustomize -> timoni" to_timoni kustomize
pair "helm -> cue" to_cue helm
pair "helm -> timoni" to_timoni helm
pair "plain yaml -> cue edit" cue_edit plain
pair "plain yaml -> timoni edit" timoni_edit plain
pair "Flux values -> cue edit" cue_edit kustomize
pair "Flux values -> timoni edit" timoni_edit kustomize
for layout in structured per-object; do
	pair "$layout plain -> cue" layout_cue "$layout" plain
	pair "$layout plain -> timoni" layout_timoni "$layout" plain
	pair "$layout Flux values -> cue" layout_cue "$layout" kustomize
	pair "$layout Flux values -> timoni" layout_timoni "$layout" kustomize
done
pair "empty Flux values -> cue" layout_cue per-object kustomize --output-empty-values
pair "empty Flux values -> timoni" layout_timoni per-object kustomize --output-empty-values
pair "empty Flux list -> timoni edit" check_timoni kustomize-args "$OUT/per-object-kustomize-mod-empty" \
	-f "$OUT/kustomize-args.cue"
pair "default plain -> cue" convert plain -o "$OUT/plain-default"
pair "default cue layout" diff -ru "$OUT/per-object-plain" "$OUT/plain-default"
pair "default timoni layout" diff -ru "$OUT/per-object-plain-mod" "$OUT/plain-mod"
[ "$fail" = 0 ] && echo "acceptance: all checks pass"
exit "$fail"
