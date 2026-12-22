package convert_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"

	"github.com/thedataflows/kube2cue/pkg/convert"
)

const flux = `apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: demo, namespace: prod}
spec:
  valuesFrom:
    - {kind: ConfigMap, name: demo-f7mgt56878}
    - {kind: ConfigMap, name: demo-f7mgt56878, valuesKey: metrics.yaml}
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: demo-f7mgt56878
  namespace: prod
  labels: {reconcile.fluxcd.io/watch: Enabled}
data:
  values.yaml: |
    service: {port: 8080, type: ClusterIP, host: web.prod.svc.cluster.local, protocol: TCP}
    Config: {port: 8080, type: ClusterIP, host: web.prod.svc.cluster.local, protocol: TCP}
    ingress: {enabled: false, paths: [/, /status]}
    priority: -1
  metrics.yaml: |
    metrics: {enabled: true, interval: 30s}
  unrelated.yaml: "app:  demo # keep spacing"
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: worker, namespace: prod}
spec:
  valuesFrom:
    - {kind: ConfigMap, name: demo-f7mgt56878}
`

// Compare only the two Helm values documents as YAML. All other fields must match exactly.
func fluxResources(t *testing.T, resources any) []any {
	t.Helper()
	objects := resources.([]any)
	data := objects[1].(map[string]any)["data"].(map[string]any)
	for _, key := range []string{"values.yaml", "metrics.yaml"} {
		s, ok := data[key].(string)
		if !ok {
			t.Fatalf("data[%q] must be a string, got %T", key, data[key])
		}
		docs := yamlJSON(t, s)
		if len(docs) != 1 {
			t.Fatalf("data[%q] has %d documents, want one", key, len(docs))
		}
		data[key] = docs[0]
	}
	return objects
}

func TestGenerate_FluxValues(t *testing.T) {
	const path = `values: helm: prod: "demo-f7mgt56878": `
	data := fluxResources(t, yamlJSON(t, flux))[1].(map[string]any)["data"].(map[string]any)
	delete(data, "unrelated.yaml")
	wantHelm := map[string]any{"prod": map[string]any{"demo-f7mgt56878": data}}
	distinct := strings.Replace(flux, "8080", "9090", 1)
	check := func(t *testing.T, defaults []byte, build func(*testing.T, string) any) {
		t.Helper()
		v := cuecontext.New().CompileBytes(defaults)
		b, err := v.LookupPath(cue.ParsePath("values.helm")).MarshalJSON()
		if err != nil {
			t.Fatalf("values.helm: %v", err)
		}
		if got := decode(t, string(b)); !reflect.DeepEqual(got, wantHelm) {
			t.Errorf("values.helm = %v, want %v", got, wantHelm)
		}
		for _, tt := range []struct{ name, override, want string }{
			{"defaults", "", flux},
			{"shared source", path + `"values.yaml": service: port: 9090`, distinct},
			{"custom key", path + `"metrics.yaml": metrics: enabled: false`, strings.Replace(flux, "enabled: true", "enabled: false", 1)},
		} {
			t.Run(tt.name, func(t *testing.T) {
				want := fluxResources(t, yamlJSON(t, tt.want))
				got := fluxResources(t, build(t, tt.override))
				if !reflect.DeepEqual(got, want) {
					t.Errorf("unexpected resources\n got: %v\nwant: %v", got, want)
				}
			})
		}
	}

	t.Run("CUE", func(t *testing.T) {
		out := generate(t, convert.Source{Path: "flux.yaml", Data: []byte(flux)})
		check(t, out, func(t *testing.T, override string) any { return export(t, out, override) })

		priority := cue.ParsePath(`values.helm.prod["demo-f7mgt56878"]["values.yaml"].priority`)
		v := cuecontext.New().CompileBytes(out)
		if v.FillPath(priority, 1.5).LookupPath(priority).Err() == nil {
			t.Error("negative integer default accepted a fractional priority")
		}

		// With distinct ports the two service maps no longer match.
		other := generate(t, convert.Source{Path: "flux.yaml", Data: []byte(distinct)})
		if len(out) >= len(other) {
			t.Errorf("repeated Helm values did not save space: %d bytes, distinct: %d", len(out), len(other))
		}
	})
	t.Run("Timoni", func(t *testing.T) {
		dir := writeModule(t, flux)
		defaults, err := os.ReadFile(filepath.Join(dir, "values.cue"))
		if err != nil {
			t.Fatal(err)
		}
		check(t, defaults, func(t *testing.T, override string) any { return timoniBuild(t, dir, override) })
	})
}

func TestGenerate_FluxIndependentSources(t *testing.T) {
	other := strings.NewReplacer("name: demo", "name: second", "name: worker", "name: jobs").Replace(flux)
	dir := writeModule(t, flux+"---\n"+other)
	const override = `values: helm: prod: "demo-f7mgt56878": "values.yaml": service: port: 9090`
	got := timoniBuild(t, dir, override).([]any)
	want := yamlJSON(t, strings.Replace(flux, "8080", "9090", 1)+"---\n"+other)
	for _, resources := range [][]any{got, want} {
		fluxResources(t, resources)
		fluxResources(t, resources[3:])
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("override changed other paths\n got: %v\nwant: %v", got, want)
	}
}

func TestGenerate_FluxOmittedNamespace(t *testing.T) {
	const input = `apiVersion: v1
kind: ConfigMap
metadata: {name: settings}
data: {values.yaml: "replicas: 2"}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: app}
spec:
  valuesFrom: [{kind: ConfigMap, name: settings}]
`
	out := generate(t, convert.Source{Path: "app.yaml", Data: []byte(input)})
	v := cuecontext.New().CompileBytes(out)
	path := cue.ParsePath(`values.helm[""].settings["values.yaml"].replicas`)
	if got, err := v.LookupPath(path).Int64(); err != nil || got != 2 {
		t.Fatalf("%s = %d, want 2: %v", path, got, err)
	}
}

func TestGenerate_FluxExclusions(t *testing.T) {
	const input = `apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: app, namespace: prod}
spec:
  valuesFrom:
    - {kind: Secret, name: private}
    - {kind: ConfigMap, name: settings, targetPath: service}
    - {kind: ConfigMap, name: settings, valuesKey: missing.yaml}
    - {kind: ConfigMap, name: settings, valuesKey: invalid.yaml}
    - {kind: ConfigMap, name: settings, valuesKey: list.yaml}
    - {kind: ConfigMap, name: remote}
    - {kind: ConfigMap, name: absent, optional: true}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: private, namespace: prod}
data: {values.yaml: "enabled:  true"}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: settings, namespace: prod}
data:
  values.yaml: "port:  80"
  invalid.yaml: "port: ["
  list.yaml: "[1,  2]"
---
apiVersion: v1
kind: ConfigMap
metadata: {name: remote, namespace: dev}
data: {values.yaml: "port:  80"}
`
	out := generate(t, convert.Source{Path: "app.yaml", Data: []byte(input)})
	if cuecontext.New().CompileBytes(out).LookupPath(cue.ParsePath("values.helm")).Exists() {
		t.Error("unexpected Helm settings for unsupported or unresolved references")
	}
	if !reflect.DeepEqual(export(t, out), yamlJSON(t, input)) {
		t.Error("unsupported or unresolved references changed the input")
	}
}

func configMapData(t *testing.T, resources any) map[string]any {
	t.Helper()
	for _, o := range resources.([]any) {
		if obj := o.(map[string]any); obj["kind"] == "ConfigMap" {
			return obj["data"].(map[string]any)
		}
	}
	t.Fatal("no ConfigMap in resources")
	return nil
}

func TestGenerate_FluxMixedTargetPath(t *testing.T) {
	const cm = `---
apiVersion: v1
kind: ConfigMap
metadata: {name: settings, namespace: prod}
data:
  values.yaml: "message:   hello  # sample"
  other.yaml: "message:   hello  # sample"
`
	const target = `---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: nested, namespace: prod}
spec:
  valuesFrom: [{kind: ConfigMap, name: settings, targetPath: extra}]
`
	const values = `---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: full, namespace: prod}
spec:
  valuesFrom: [{kind: ConfigMap, name: settings}, {kind: ConfigMap, name: settings, valuesKey: other.yaml}]
`
	check := func(t *testing.T, data map[string]any) {
		t.Helper()
		if got := data["values.yaml"]; got != "message:   hello  # sample" {
			t.Errorf("mixed-use key changed to %q", got)
		}
		if got := data["other.yaml"]; got != "message: hello\n" {
			t.Errorf("values-only key = %q, want the yaml.Marshal form", got)
		}
	}
	for _, tt := range []struct{ name, input string }{
		{"target first", cm + target + values},
		{"values first", cm + values + target},
		{"configmap last", target + values + cm},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out := generate(t, convert.Source{Path: "flux.yaml", Data: []byte(tt.input)})
			check(t, configMapData(t, export(t, out)))
			v := cuecontext.New().CompileBytes(out)
			if v.LookupPath(cue.ParsePath(`values.helm.prod.settings["values.yaml"]`)).Exists() {
				t.Error("mixed-use key became a setting")
			}
			if !v.LookupPath(cue.ParsePath(`values.helm.prod.settings["other.yaml"]`)).Exists() {
				t.Error("values-only key is not a setting")
			}
			check(t, configMapData(t, timoniBuild(t, writeModule(t, tt.input), "")))
		})
	}
}

func TestGenerate_FluxTargetPathOtherNamespace(t *testing.T) {
	const input = `apiVersion: v1
kind: ConfigMap
metadata: {name: settings, namespace: prod}
data: {values.yaml: "message:   hello  # sample"}
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: nested, namespace: dev}
spec:
  valuesFrom: [{kind: ConfigMap, name: settings, targetPath: extra}]
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: full, namespace: prod}
spec:
  valuesFrom: [{kind: ConfigMap, name: settings}]
`
	out := generate(t, convert.Source{Path: "flux.yaml", Data: []byte(input)})
	if got := configMapData(t, export(t, out))["values.yaml"]; got != "message: hello\n" {
		t.Errorf("values.yaml = %q, want the yaml.Marshal form", got)
	}
}
