package convert_test

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"

	"github.com/thedataflows/kube2cue/pkg/convert"
)

func loadLayout(t *testing.T, layout, input string) (cue.Value, map[string][]byte) {
	t.Helper()
	files, err := convert.GenerateLayout([]convert.Source{{Path: "in.yaml", Data: []byte(input)}}, false, layout)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &load.Config{Dir: t.TempDir(), Overlay: map[string]load.Source{}}
	for name, data := range files {
		cfg.Overlay[filepath.Join(cfg.Dir, name)] = load.FromBytes(data)
	}
	v := cuecontext.New().BuildInstance(load.Instances([]string{"."}, cfg)[0])
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	return v, files
}

func layoutResources(t *testing.T, v cue.Value) any {
	t.Helper()
	b, err := v.LookupPath(cue.ParsePath("resources")).MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	return decode(t, string(b))
}

func TestGenerateLayout_Settings(t *testing.T) {
	for _, layout := range []string{"structured", "per-object"} {
		t.Run(layout, func(t *testing.T) {
			v, files := loadLayout(t, layout, workloads)
			defs := "definitions.cue"
			if layout == "per-object" {
				defs = "definitions/deployment.cue"
				if files["cue.mod/module.cue"] == nil {
					t.Error("missing CUE module metadata")
				}
				for _, name := range []string{"deployment.web.cue", "deployment.api.cue"} {
					if !bytes.Contains(files[name], []byte(`"kube2cue.local/module/definitions"`)) {
						t.Errorf("%s does not import the definitions package", name)
					}
				}
			}
			if bytes.Count(files[defs], []byte(`"Deployment"`)) != 1 {
				t.Errorf("want one shared Deployment definition in %s", defs)
			}
			want := yamlJSON(t, workloads)
			if got := layoutResources(t, v); !reflect.DeepEqual(got, want) {
				t.Fatalf("defaults or resource order changed: %v", got)
			}
			path := cue.ParsePath("values.deployment.web.replicas")
			set(want[0], 3.0, "spec", "replicas")
			if got := layoutResources(t, v.FillPath(path, 3)); !reflect.DeepEqual(got, want) {
				t.Errorf("expected only web replicas to change: %v", got)
			}
			if v.FillPath(path, "3").Validate() == nil {
				t.Error("accepted a string for replicas")
			}
			if v.FillPath(cue.ParsePath("values.deployment.web.repilcas"), 3).Validate() == nil {
				t.Error("accepted misspelled repilcas")
			}
		})
	}
}

func TestGenerateLayout_ConflictingSettings(t *testing.T) {
	const input = `{apiVersion: apps/v1, kind: Deployment, metadata: {namespace: dev, name: dev}, spec: {replicas: 2}}
---
{apiVersion: apps/v1, kind: Deployment, metadata: {namespace: dev, name: replicas}, spec: {replicas: 2}}
---
{apiVersion: apps/v1, kind: Deployment, metadata: {namespace: prod, name: replicas}, spec: {replicas: 2}}
`
	files, err := convert.GenerateLayout([]convert.Source{{Path: "in.yaml", Data: []byte(input)}}, false, "per-object")
	if err == nil || !strings.Contains(err.Error(), "deployment.dev.replicas") || len(files) != 0 {
		t.Fatalf("want a deployment.dev.replicas conflict and no files, got %v and %d files", err, len(files))
	}
}

func TestGenerateLayout_UnnamedDeployments(t *testing.T) {
	const input = `apiVersion: apps/v1
kind: Deployment
metadata: {namespace: prod, generateName: worker-}
spec: {replicas: 2}
---
apiVersion: apps/v1
kind: Deployment
metadata: {namespace: prod, generateName: api-}
spec: {replicas: 2}
`
	v, _ := loadLayout(t, "per-object", input)
	if got := layoutResources(t, v); !reflect.DeepEqual(got, yamlJSON(t, input)) {
		t.Errorf("unnamed Deployment defaults or order changed: %v", got)
	}
}

func TestGenerateLayout_SameKindAcrossAPIs(t *testing.T) {
	const input = `apiVersion: a.example/v1
kind: Widget
metadata: {name: first}
spec: {size: 3}
---
apiVersion: b.example/v1
kind: Widget
metadata: {name: second}
spec: {size: large}
`
	v, files := loadLayout(t, "per-object", input)
	defs := files["definitions/widget.cue"]
	if !bytes.Contains(defs, []byte("a.example/v1")) || !bytes.Contains(defs, []byte("b.example/v1")) {
		t.Error("both APIs must have definitions in definitions/widget.cue")
	}
	if got := layoutResources(t, v); !reflect.DeepEqual(got, yamlJSON(t, input)) {
		t.Errorf("different Widget schemas changed: %v", got)
	}
}

func TestGenerateLayout_Flux(t *testing.T) {
	size := func(files map[string][]byte) int {
		n := 0
		for _, data := range files {
			n += len(data)
		}
		return n
	}
	distinct := strings.Replace(flux, "8080", "9090", 1)
	for _, layout := range []string{"structured", "per-object"} {
		t.Run(layout, func(t *testing.T) {
			v, shared := loadLayout(t, layout, flux)
			_, other := loadLayout(t, layout, distinct)
			if size(shared) >= size(other) {
				t.Errorf("repeated Helm values did not save space: %d bytes, distinct: %d", size(shared), size(other))
			}
			path := cue.ParsePath(`values.helm.prod["demo-f7mgt56878"]["values.yaml"].service.port`)
			got := fluxResources(t, layoutResources(t, v.FillPath(path, 9090)))
			want := fluxResources(t, yamlJSON(t, distinct))
			if !reflect.DeepEqual(got, want) {
				t.Errorf("expected only service.port to change: %v", got)
			}
		})
	}
}
