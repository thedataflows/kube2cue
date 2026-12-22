package convert_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"

	"github.com/thedataflows/kube2cue/pkg/convert"
)

// fixed has a rendered namespace that Timoni instance tags must not change.
const fixed = workloads + `---
apiVersion: v1
kind: ConfigMap
metadata: {name: shop-api, namespace: dev}
data: {target: web}
`

var timoniOverrides = []struct {
	name, values string
	change       func(objs []any)
}{
	{"web replicas", `values: deployment: web: replicas: 3`, func(o []any) { set(o[0], 3.0, "spec", "replicas") }},
	{"api image", `values: deployment: api: containers: app: image: "nginx:2"`, func(o []any) { setImage(o[1], "nginx:2") }},
	{"db image", `values: statefulset: db: containers: pg: image: "postgres:18"`, func(o []any) { setImage(o[2], "postgres:18") }},
}

// writeModule generates a Timoni module in a new directory.
func writeModule(t *testing.T, input string) string {
	t.Helper()
	files, err := convert.Generate([]convert.Source{{Path: "in.yaml", Data: []byte(input)}}, true)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	dir := t.TempDir()
	for _, name := range []string{"cue.mod/module.cue", "timoni.cue", "values.cue"} {
		if files[name] == nil {
			t.Fatalf("missing %s in %d files", name, len(files))
		}
	}
	writeFiles(t, dir, files)
	return dir
}

func writeFiles(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, b := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// timoniBuild evaluates the module as `timoni build demo -n prod` does:
// user values replace the matching defaults in values.cue, then the
// instance tags are injected and timoni.apply.app is exported.
func timoniBuild(t *testing.T, dir, override string) any {
	t.Helper()
	ctx := cuecontext.New()
	defaults, err := os.ReadFile(filepath.Join(dir, "values.cue"))
	if err != nil {
		t.Fatal(err)
	}
	var values, user map[string]any
	if err := ctx.CompileBytes(defaults).LookupPath(cue.ParsePath("values")).Decode(&values); err != nil {
		t.Fatalf("values.cue: %v", err)
	}
	if err := ctx.CompileString("values: {}\n" + override).LookupPath(cue.ParsePath("values")).Decode(&user); err != nil {
		t.Fatal(err)
	}
	merge(values, user)
	b, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &load.Config{
		Dir:     dir,
		Tags:    []string{"name=demo", "namespace=prod"},
		Overlay: map[string]load.Source{filepath.Join(dir, "values.cue"): load.FromString("package main\nvalues: " + string(b))},
	}
	v := ctx.BuildInstance(load.Instances([]string{"."}, cfg)[0])
	out, err := v.LookupPath(cue.ParsePath("timoni.apply.app")).MarshalJSON()
	if err != nil {
		t.Fatalf("timoni.apply.app: %v", err)
	}
	var got any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// merge replaces the leaves of dst with those of src, as Timoni merges values.
func merge(dst, src map[string]any) {
	for k, v := range src {
		d, ok1 := dst[k].(map[string]any)
		s, ok2 := v.(map[string]any)
		if ok1 && ok2 {
			merge(d, s)
			continue
		}
		dst[k] = v
	}
}

func TestGenerate_Timoni(t *testing.T) {
	dir := writeModule(t, fixed)

	if got, want := timoniBuild(t, dir, ""), yamlJSON(t, fixed); !reflect.DeepEqual(got, any(want)) {
		t.Fatalf("defaults or identities differ from input\n got: %v\nwant: %v", got, want)
	}
	for _, tt := range timoniOverrides {
		t.Run(tt.name, func(t *testing.T) {
			want := yamlJSON(t, fixed)
			tt.change(want)
			if got := timoniBuild(t, dir, tt.values); !reflect.DeepEqual(got, any(want)) {
				t.Errorf("override changed other paths\n got: %v\nwant: %v", got, want)
			}
		})
	}
}

// Timoni replaces any object with an items list by its items, so an empty
// list would vanish from the build.
func TestGenerate_TimoniRejectsItems(t *testing.T) {
	in := "apiVersion: example.com/v1\nkind: Widget\nmetadata: {name: w}\nitems: []\n"
	files, err := convert.Generate([]convert.Source{{Path: "in.yaml", Data: []byte(in)}}, true)
	if err == nil || files != nil || !strings.Contains(err.Error(), "in.yaml") {
		t.Fatalf("want error with source location and no output, got err=%v files=%d", err, len(files))
	}
}

const fluxLists = `apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: {name: demo, namespace: prod}
spec: {valuesFrom: [{kind: ConfigMap, name: demo}]}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: demo, namespace: prod}
data:
  values.yaml: |
    web: {port: 8080, env: [{name: FOO, value: retained}, {name: BAR}], volumes: [{name: tmp, items: []}]}
    job: {port: 8080, env: [{name: FOO, value: retained}, {name: BAR}], volumes: [{name: tmp, items: []}]}
`

func TestGenerate_TimoniReplacesLists(t *testing.T) {
	for _, layout := range []string{"", "structured", "per-object"} {
		files, err := convert.GenerateLayout([]convert.Source{{Path: "in.yaml", Data: []byte(fluxLists)}}, true, layout)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		writeFiles(t, dir, files)
		if all := bytes.Join(slices.Collect(maps.Values(files)), nil); !bytes.Contains(all, []byte("#job: {")) {
			t.Errorf("layout %q: repeated Helm maps with lists are not shared", layout)
		}
		for _, tt := range []struct{ name, key, list string }{
			{"default", "", ""},
			{"shorter", "env", `[{"name": "NEW"}]`},
			{"fewer fields", "env", `[{"name": "FOO"}, {"name": "BAR"}]`},
			{"other fields", "env", `[{"name": "FOO", "valueFrom": {"secretKeyRef": {"name": "s", "key": "k"}}}]`},
			{"longer", "env", `[{"name": "A"}, {"name": "B"}, {"name": "C"}]`},
			{"empty", "env", `[]`},
			{"nested empty", "volumes", `[{"name": "tmp", "items": [{"key": "a"}]}]`},
		} {
			t.Run(layout+"/"+tt.name, func(t *testing.T) {
				values := func(resources any) any {
					data := resources.([]any)[1].(map[string]any)["data"].(map[string]any)
					return yamlJSON(t, data["values.yaml"].(string))[0]
				}
				want, override := values(any(yamlJSON(t, fluxLists))), ""
				if tt.key != "" {
					set(want, decode(t, tt.list), "web", tt.key)
					override = `values: helm: prod: demo: "values.yaml": web: ` + tt.key + ": " + tt.list
				}
				if got := values(timoniBuild(t, dir, override)); !reflect.DeepEqual(got, want) {
					t.Errorf("unexpected Helm values\n got: %v\nwant: %v", got, want)
				}
			})
		}
	}
}

// TestGenerate_TimoniCLI checks the module with the pinned Timoni binary.
// It runs when timoni is on PATH, for example via .cache/bin/timoni-0.38.0.
func TestGenerate_TimoniCLI(t *testing.T) {
	if _, err := exec.LookPath("timoni"); err != nil {
		t.Skip("timoni not on PATH")
	}
	dir := writeModule(t, fixed)
	timoni := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("timoni", args...)
		cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("timoni %v: %v\n%s", args, err, err.(*exec.ExitError).Stderr)
		}
		return out
	}
	timoni("mod", "vet", dir)

	build := func(t *testing.T, args ...string) any {
		var list struct{ Items []any }
		if err := json.Unmarshal(timoni(append([]string{"build", "demo", dir, "-n", "prod", "-o", "json"}, args...)...), &list); err != nil {
			t.Fatal(err)
		}
		return list.Items
	}
	if got, want := build(t), yamlJSON(t, fixed); !reflect.DeepEqual(got, any(want)) {
		t.Fatalf("defaults or identities differ from input\n got: %v\nwant: %v", got, want)
	}
	for _, tt := range timoniOverrides {
		t.Run(tt.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "values.cue")
			if err := os.WriteFile(f, []byte(tt.values), 0o644); err != nil {
				t.Fatal(err)
			}
			want := yamlJSON(t, fixed)
			tt.change(want)
			if got := build(t, "-f", f); !reflect.DeepEqual(got, any(want)) {
				t.Errorf("override changed other paths\n got: %v\nwant: %v", got, want)
			}
		})
	}
}
