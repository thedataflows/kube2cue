package convert_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"sigs.k8s.io/yaml"

	"github.com/thedataflows/kube2cue/pkg/convert"
)

// export compiles generated CUE plus optional overrides and returns the
// JSON of the resources list, as `cue export -e resources` would.
func export(t *testing.T, out []byte, overrides ...string) any {
	t.Helper()
	ctx := cuecontext.New()
	v := ctx.CompileBytes(out)
	for _, o := range overrides {
		v = v.Unify(ctx.CompileString(o))
	}
	b, err := v.LookupPath(cue.ParsePath("resources")).MarshalJSON()
	if err != nil {
		t.Fatalf("export resources: %v\n%s", err, out)
	}
	var got any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func decode(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func generate(t *testing.T, sources ...convert.Source) []byte {
	t.Helper()
	files, err := convert.Generate(sources, false)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(files) != 1 || files["resources.cue"] == nil {
		t.Fatalf("want only resources.cue, got %d files", len(files))
	}
	return files["resources.cue"]
}

func TestGenerate_PlainManifests(t *testing.T) {
	a := convert.Source{Path: "a.yaml", Data: []byte(`
apiVersion: example.com/v1
kind: Widget
metadata:
  name: w
spec:
  enabled: yes
  quoted: "yes"
  number: "1"
  none: null
  list: []
  obj: {}
---
---
apiVersion: v1
kind: List
items:
- apiVersion: v1
  kind: ConfigMap
  metadata: {name: a}
- apiVersion: v1
  kind: ConfigMap
  metadata: {name: b}
`)}
	b := convert.Source{Path: "b.yaml", Data: []byte("apiVersion: v1\nkind: Namespace\nmetadata: {name: dev}\n")}

	got := export(t, generate(t, a, b))

	want := decode(t, `[
		{"apiVersion": "example.com/v1", "kind": "Widget", "metadata": {"name": "w"},
		 "spec": {"enabled": true, "quoted": "yes", "number": "1", "none": null, "list": [], "obj": {}}},
		{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "a"}},
		{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "b"}},
		{"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": "dev"}}
	]`)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("resources mismatch\n got: %v\nwant: %v", got, want)
	}
}

func TestGenerate_NonListItems(t *testing.T) {
	const baskets = `apiVersion: example.io/v1
kind: Basket
metadata: {name: demo}
items: {apples: 2}
---
apiVersion: example.io/v1
kind: Basket
metadata: {name: scalar}
items: 3
`
	const list = `---
apiVersion: v1
kind: List
items:
- apiVersion: v1
  kind: ConfigMap
  metadata: {name: a}
- apiVersion: v1
  kind: ConfigMap
  metadata: {name: b}
`
	want := any(yamlJSON(t, baskets+"---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: b}\n"))
	if got := export(t, generate(t, convert.Source{Path: "basket.yaml", Data: []byte(baskets + list)})); !reflect.DeepEqual(got, want) {
		t.Errorf("resources mismatch\n got: %v\nwant: %v", got, want)
	}
	if got := timoniBuild(t, writeModule(t, baskets+list), ""); !reflect.DeepEqual(got, want) {
		t.Errorf("Timoni resources mismatch\n got: %v\nwant: %v", got, want)
	}
}

func TestGenerate_InvalidInput(t *testing.T) {
	cm := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: dev}\n"
	tests := map[string]string{
		"empty":             "---\n",
		"missing kind":      "apiVersion: v1\nmetadata: {name: a}\n",
		"not a mapping":     "- a\n- b\n",
		"duplicate key":     "apiVersion: v1\nkind: ConfigMap\nkind: Secret\n",
		"duplicate name":    cm + "---\n" + cm,
		"list items map":    "apiVersion: v1\nkind: List\nitems: {a: 1}\n",
		"list items scalar": "apiVersion: v1\nkind: List\nitems: 3\n",
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			files, err := convert.Generate([]convert.Source{{Path: "in.yaml", Data: []byte(in)}}, false)
			if err == nil || files != nil {
				t.Fatalf("want error and no output, got err=%v files=%d", err, len(files))
			}
		})
	}
}

const workloads = `
apiVersion: apps/v1
kind: Deployment
metadata: {name: web, labels: {app: web}}
spec:
  replicas: 2
  selector: {matchLabels: {app: web}}
  template:
    metadata: {labels: {app: web}}
    spec:
      containers:
      - {name: app, image: "nginx:1"}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: api, labels: {app: api}}
spec:
  replicas: 2
  selector: {matchLabels: {app: api}}
  template:
    metadata: {labels: {app: api, tier: backend}}
    spec:
      containers:
      - {name: app, image: "nginx:1"}
---
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: db}
spec:
  serviceName: db
  selector: {matchLabels: {app: db}}
  template:
    metadata: {labels: {app: db}}
    spec:
      containers:
      - {name: pg, image: "postgres:17"}
---
apiVersion: v1
kind: Service
metadata: {name: web, labels: {app: web}}
spec:
  selector: {app: web}
  ports: [{port: 80}]
`

// yamlJSON decodes a YAML stream as the D3 reference list.
func yamlJSON(t *testing.T, s string) []any {
	t.Helper()
	var out []any
	for _, doc := range strings.Split(s, "\n---\n") {
		j, err := yaml.YAMLToJSON([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, decode(t, string(j)))
	}
	return out
}

func TestGenerate_Settings(t *testing.T) {
	out := generate(t, convert.Source{Path: "w.yaml", Data: []byte(workloads)})
	want := yamlJSON(t, workloads)

	if got := export(t, out); !reflect.DeepEqual(got, any(want)) {
		t.Fatalf("defaults differ from input\n got: %v\nwant: %v\n%s", got, want, out)
	}

	tests := []struct {
		name, override string
		change         func(objs []any)
	}{
		{"web replicas", `values: deployment: web: replicas: 3`, func(o []any) { set(o[0], 3.0, "spec", "replicas") }},
		{"api image", `values: deployment: api: containers: app: image: "nginx:2"`, func(o []any) { setImage(o[1], "nginx:2") }},
		{"db image", `values: statefulset: db: containers: pg: image: "postgres:18"`, func(o []any) { setImage(o[2], "postgres:18") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := yamlJSON(t, workloads)
			tt.change(want)
			if got := export(t, out, tt.override); !reflect.DeepEqual(got, any(want)) {
				t.Errorf("override changed other paths\n got: %v\nwant: %v", got, want)
			}
		})
	}

	t.Run("absent replicas stays absent", func(t *testing.T) {
		v := cuecontext.New().CompileBytes(out)
		if v.LookupPath(cue.ParsePath("values.statefulset.db.replicas")).Exists() {
			t.Error("db has no replicas in input but got a replicas setting")
		}
	})
}

func set(obj any, v any, path ...string) {
	m := obj.(map[string]any)
	for _, p := range path[:len(path)-1] {
		m = m[p].(map[string]any)
	}
	m[path[len(path)-1]] = v
}

func setImage(obj any, image string) {
	spec := obj.(map[string]any)["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	set(spec["containers"].([]any)[0], image, "image")
}
func TestGenerate_SameNameInTwoNamespaces(t *testing.T) {
	in := `
apiVersion: apps/v1
kind: Deployment
metadata: {name: web, namespace: dev}
spec:
  replicas: 2
  template: {spec: {containers: [{name: app, image: "nginx:1"}]}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: web, namespace: prod}
spec:
  replicas: 2
  template: {spec: {containers: [{name: app, image: "nginx:1"}]}}
`
	out := generate(t, convert.Source{Path: "ns.yaml", Data: []byte(in)})
	if got, want := export(t, out), any(yamlJSON(t, in)); !reflect.DeepEqual(got, want) {
		t.Fatalf("defaults differ from input\n got: %v\nwant: %v", got, want)
	}
	want := yamlJSON(t, in)
	set(want[1], 3.0, "spec", "replicas")
	if got := export(t, out, `values: deployment: prod: web: replicas: 3`); !reflect.DeepEqual(got, any(want)) {
		t.Errorf("prod override must change only prod/web\n got: %v\nwant: %v\n%s", got, want, out)
	}
}
