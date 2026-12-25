package convert_test

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strconv"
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

func TestGenerateLayout_ListItems(t *testing.T) {
	const list = "apiVersion: v1\nkind: List\nitems:\n"
	targets := []struct {
		name, layout string
		timoni       bool
	}{
		{"single", "single", false}, {"structured", "structured", false}, {"per-object", "per-object", false},
		{"timoni structured", "structured", true}, {"timoni per-object", "per-object", true},
	}
	t.Run("malformed", func(t *testing.T) {
		for _, tt := range []struct{ name, in, want string }{
			{"no type metadata", list + "- {metadata: {name: demo}}\n", "missing apiVersion or kind"},
			{"missing kind", list + "- {apiVersion: v1, metadata: {name: demo}}\n", "missing apiVersion or kind"},
			{"scalar", list + "- demo\n", "not a Kubernetes object"},
			{"array", list + "- [demo]\n", "not a Kubernetes object"},
		} {
			for _, target := range targets {
				t.Run(tt.name+" "+target.name, func(t *testing.T) {
					files, err := convert.GenerateLayout([]convert.Source{{Path: "in.yaml", Data: []byte(tt.in)}}, target.timoni, target.layout)
					if err == nil || files != nil {
						t.Fatalf("want error and no output, got err=%v files=%d", err, len(files))
					}
					if !strings.Contains(err.Error(), "in.yaml: document 1 item 0") || !strings.Contains(err.Error(), tt.want) {
						t.Errorf("error %q does not name the source, document, item and problem", err)
					}
				})
			}
		}
	})
	t.Run("valid", func(t *testing.T) {
		const in = list + "- {apiVersion: v1, kind: ConfigMap, metadata: {name: a}}\n- {apiVersion: v1, kind: ConfigMap, metadata: {name: b}}\n"
		want := any(yamlJSON(t, "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: b}\n"))
		for _, target := range targets {
			t.Run(target.name, func(t *testing.T) {
				var got any
				switch {
				case target.timoni:
					got = timoniBuild(t, writeModule(t, in), "")
				case target.layout == "single":
					got = export(t, generate(t, convert.Source{Path: "in.yaml", Data: []byte(in)}))
				default:
					v, _ := loadLayout(t, target.layout, in)
					got = layoutResources(t, v)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("item order changed\n got: %v\nwant: %v", got, want)
				}
			})
		}
	})
}

func TestGenerateLayout_SubstitutedFileName(t *testing.T) {
	const role = "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata: {name: 'cert-manager-controller-approve:cert-manager-io'}\n"
	for _, tt := range []struct{ name, in, file string }{
		{"role", role, "clusterrole.cert-manager-controller-approve_cert-manager-io.cue"},
		{"each character", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: ':a:é b'}\n", "configmap._a___b.cue"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v, files := loadLayout(t, "per-object", tt.in)
			if files[tt.file] == nil {
				t.Errorf("missing %s", tt.file)
			}
			if got := layoutResources(t, v); !reflect.DeepEqual(got, yamlJSON(t, tt.in)) {
				t.Errorf("object changed: %v", got)
			}
		})
	}
	t.Run("collision", func(t *testing.T) {
		const input = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: 'a:b'}\n---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: a_b}\n"
		files, err := convert.GenerateLayout([]convert.Source{{Path: "in.yaml", Data: []byte(input)}}, false, "per-object")
		if err == nil || !strings.Contains(err.Error(), "filename collision: configmap.a_b.cue") || files != nil {
			t.Fatalf("want a configmap.a_b.cue collision and no files, got %v and %d files", err, len(files))
		}
	})
}

func dnsName(n int) string {
	var labels []string
	for n > 0 {
		size := min(n, 63)
		if n-size == 1 {
			size--
		}
		labels = append(labels, strings.Repeat("a", size))
		n -= size + 1
	}
	return strings.Join(labels, ".")
}

func TestGenerateLayout_LongResourceName(t *testing.T) {
	for _, tt := range []struct {
		size int
		fits bool
	}{{241, true}, {242, false}, {251, false}} {
		t.Run(strconv.Itoa(tt.size), func(t *testing.T) {
			name := dnsName(tt.size)
			src := []convert.Source{{Path: "in.yaml", Data: []byte("apiVersion: v1\nkind: ConfigMap\nmetadata: {name: " + name + "}\n")}}
			v, _ := loadLayout(t, "structured", string(src[0].Data))
			if got := layoutResources(t, v).([]any)[0].(map[string]any)["metadata"].(map[string]any)["name"]; got != name {
				t.Errorf("structured layout changed the name to %q", got)
			}
			for _, timoni := range []bool{false, true} {
				files, err := convert.GenerateLayout(src, timoni, "per-object")
				if !tt.fits {
					if err == nil || files != nil {
						t.Errorf("timoni=%v: want error and no output, got err=%v files=%d", timoni, err, len(files))
					} else if !strings.Contains(err.Error(), "configmap."+name+".cue") || !strings.Contains(err.Error(), "--layout=structured") {
						t.Errorf("timoni=%v: error %q does not name the file and the structured layout", timoni, err)
					}
					continue
				}
				if err != nil || files["configmap."+name+".cue"] == nil {
					t.Errorf("timoni=%v: want %s.cue, got err=%v files=%d", timoni, "configmap."+name+".cue", err, len(files))
				}
			}
			if !tt.fits {
				return
			}
			v, files := loadLayout(t, "per-object", string(src[0].Data))
			if files["configmap."+name+".cue"] == nil {
				t.Fatalf("missing configmap.%s.cue in %d files", name, len(files))
			}
			if got := layoutResources(t, v).([]any)[0].(map[string]any)["metadata"].(map[string]any)["name"]; got != name {
				t.Errorf("per-object layout changed the name to %q", got)
			}
		})
	}
}
