package cmd_test

import (
	"reflect"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
	"sigs.k8s.io/yaml"
)

func TestRun_OutputEmptyValues(t *testing.T) {
	const mixed = `{service: {port: 80, host: "", enabled: false, count: 0, space: " "}, nested: {drop: {a: null, b: [], c: {}}}, list: [null, "", [], {}, {key: ""}]}`
	const empty = `{only: {a: null, b: "", c: [], d: {}}}`
	const items = `
- apiVersion: helm.toolkit.fluxcd.io/v2
  kind: HelmRelease
  metadata: {name: demo, namespace: prod}
  spec:
    valuesFrom:
    - {kind: ConfigMap, name: settings}
    - {kind: ConfigMap, name: settings, valuesKey: empty.yaml}
    - {kind: Secret, name: private}
- apiVersion: v1
  kind: ConfigMap
  metadata: {name: settings, namespace: prod}
  data:
    values.yaml: '` + mixed + `'
    empty.yaml: '` + empty + `'
- apiVersion: apps/v1
  kind: Deployment
  metadata: {name: web}
  spec:
    replicas: 0
    template: {spec: {containers: [{name: app, image: ""}, {name: missing}]}}
- apiVersion: v1
  kind: Secret
  metadata: {name: private, namespace: prod}
  data: {token: ""}
  extra: {a: null, b: "", c: [], d: {}}
`
	const filtered = `
deployment: {web: {replicas: 0}}
helm: {prod: {settings: {values.yaml: {service: {port: 80, enabled: false, count: 0, space: " "}, list: [null, "", [], {}, {key: ""}]}}}}`
	const complete = `
deployment: {web: {replicas: 0, containers: {app: {image: ""}}}}
helm: {prod: {settings: {values.yaml: ` + mixed + `, empty.yaml: ` + empty + `}}}`

	for _, tc := range []struct{ name, args, want string }{
		{"default", "", filtered},
		{"false", "--output-empty-values=false --layout=structured", filtered},
		{"true", "--output-empty-values=true", complete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const input = "apiVersion: v1\nkind: List\nitems:" + items
			dir := t.TempDir()
			writeTree(t, dir, layoutFiles(t, input, "out", strings.Fields(tc.args)...))
			v := cuecontext.New().BuildInstance(load.Instances([]string{"."}, &load.Config{Dir: dir})[0])

			check := func(v cue.Value, path, want string) {
				t.Helper()
				b, err := v.LookupPath(cue.ParsePath(path)).MarshalJSON()
				if err != nil {
					t.Fatal(err)
				}
				got := decodeExport(t, b, tc.want == complete)
				exp := decodeExport(t, []byte(want), tc.want == complete)
				if !reflect.DeepEqual(got, exp) {
					t.Fatalf("%s = %s\nwant %s", path, b, want)
				}
			}
			check(v, "values", tc.want)
			check(v, "resources", items)
			port := cue.ParsePath(`values.helm.prod.settings["values.yaml"].service.port`)
			check(v.FillPath(port, 81), "resources", strings.Replace(items, "port: 80", "port: 81", 1))
			if tc.want == complete {
				image := cue.ParsePath("values.deployment.web.containers.app.image")
				check(v.FillPath(image, "web:1"), "resources", strings.Replace(items, `image: ""`, `image: "web:1"`, 1))
			}
		})
	}
}

// Only editable ConfigMap entries may change YAML formatting.
func decodeExport(t *testing.T, data []byte, includeEmpty bool) any {
	t.Helper()
	decode := func(b []byte) any {
		t.Helper()
		var v any
		if err := yaml.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := decode(data)
	if resources, ok := v.([]any); ok {
		entries := resources[1].(map[string]any)["data"].(map[string]any)
		entries["values.yaml"] = decode([]byte(entries["values.yaml"].(string)))
		if includeEmpty {
			entries["empty.yaml"] = decode([]byte(entries["empty.yaml"].(string)))
		}
	}
	return v
}
