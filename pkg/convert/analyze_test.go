package convert

import (
	"bytes"
	"fmt"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
)

func TestVerify(t *testing.T) {
	src := `
values: a: *2 | int
resources: [{r: values.a}, {r: values.a}]
`
	m := model{
		objects:  [][]byte{[]byte(`{"r": 2}`), []byte(`{"r": 2}`)},
		settings: []setting{{path: []string{"a"}, typ: "int", value: int64(2), alt: int64(3), target: cue.MakePath(cue.Index(0), cue.Str("r"))}},
	}
	v := cuecontext.New().CompileString(src)
	if err := verify(v, model{objects: m.objects}); err != nil {
		t.Fatalf("defaults match, want no error: %v", err)
	}
	if err := verify(v, m); err == nil {
		t.Error("linked setting changes resources[1].r, want error")
	}
	m.objects[1] = []byte(`{"r": 3}`)
	if err := verify(v, model{objects: m.objects}); err == nil {
		t.Error("default differs from input, want error")
	}
}

const repeated = `
apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec:
  replicas: 2
  selector:
    matchLabels: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: web}
  template:
    metadata:
      labels: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: web}
    spec:
      containers: [{name: app, image: "shop:1"}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: worker}
spec:
  replicas: 2
  selector:
    matchLabels: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: worker}
  template:
    metadata:
      labels: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: worker, extra: "yes"}
    spec:
      containers: [{name: app, image: "shop:1"}]
---
apiVersion: v1
kind: Service
metadata: {name: web}
spec:
  selector: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: web}
`

func TestSimplify_RepeatedLabels(t *testing.T) {
	m, err := (Options{}).analyze([]Source{{Path: "r.yaml", Data: []byte(repeated)}})
	if err != nil {
		t.Fatal(err)
	}
	before, err := standard(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := simplify(&m); err != nil {
		t.Fatal(err)
	}
	after, err := standard(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) >= len(before) {
		t.Errorf("want smaller output, before %d bytes, after %d bytes\n%s", len(before), len(after), after)
	}
	if err := verify(cuecontext.New().CompileBytes(after), m); err != nil {
		t.Errorf("simplified output: %v\n%s", err, after)
	}
}

func TestSimplifyBatchesIndependentLabels(t *testing.T) {
	m, err := (Options{}).analyze([]Source{{Path: "deployments.yaml", Data: benchmarkDeployments(8, false)}})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	if err := simplifyWithVerifier(&m, func(files map[string][]byte) error {
		calls++
		return m.verifyFiles(files)
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("got %d package verifications, want initial and grouped checks only", calls)
	}
}

func TestSimplifyDiscardsGrowingRewriteFromGroup(t *testing.T) {
	const deployment = `apiVersion: apps/v1
kind: Deployment
metadata: {name: %s}
spec:
  selector: {matchLabels: %s}
  template:
    metadata: {labels: %s}
    spec:
      containers: [{name: app, image: "shop:1"}]
`
	const long = "{app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: web}"
	const short = "{a: b0}"
	web := fmt.Sprintf(deployment, "web", long, long)
	api := fmt.Sprintf(deployment, "api", short, short)
	for _, layout := range []string{"single", "per-object"} {
		for _, tt := range []struct{ name, src string }{
			{"growing last", web + "---\n" + api},
			{"growing first", api + "---\n" + web},
		} {
			t.Run(layout+"/"+tt.name, func(t *testing.T) {
				m, err := (Options{}).analyze([]Source{{Path: "mixed.yaml", Data: []byte(tt.src)}})
				if err != nil {
					t.Fatal(err)
				}
				m.layout = layout
				calls := 0
				if err := simplifyWithVerifier(&m, func(files map[string][]byte) error {
					calls++
					return m.verifyFiles(files)
				}); err != nil {
					t.Fatal(err)
				}
				var out []byte
				for _, b := range m.files {
					out = append(out, b...)
				}
				if n := bytes.Count(out, []byte("let selectorLabels")); n != 1 {
					t.Errorf("got %d label rewrites, want only the one that saves bytes\n%s", n, out)
				}
				if n := bytes.Count(out, []byte(`"b0"`)); n != 2 {
					t.Errorf("got %d copies of the short label, want both kept inline\n%s", n, out)
				}
				if calls != 2 {
					t.Errorf("got %d package verifications, want initial and grouped checks only", calls)
				}
			})
		}
	}
}

func TestGenerate_Deterministic(t *testing.T) {
	src := []Source{{Path: "r.yaml", Data: []byte(repeated)}}
	a, err := Generate(src, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Generate(src, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a["resources.cue"], b["resources.cue"]) {
		t.Error("same input gave different output")
	}
}

// TestSimplify_DiscardsFailedRewrite checks that a rewrite whose output does
// not export the input is discarded. The let name collides with a field.
func TestSimplify_DiscardsFailedRewrite(t *testing.T) {
	src := `
apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
selectorLabels: {app: other}
spec:
  replicas: 2
  selector:
    matchLabels: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: web}
  template:
    metadata:
      labels: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: web}
    spec:
      containers: [{name: app, image: "shop:1"}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: api}
spec:
  replicas: 2
  selector:
    matchLabels: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: api}
  template:
    metadata:
      labels: {app.kubernetes.io/name: shop, app.kubernetes.io/instance: prod, app.kubernetes.io/component: api}
    spec:
      containers: [{name: app, image: "shop:1"}]
`
	files, err := Generate([]Source{{Path: "c.yaml", Data: []byte(src)}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(files["resources.cue"], []byte("let selectorLabels")); n != 1 {
		t.Errorf("got %d label rewrites, want only the valid workload\n%s", n, files["resources.cue"])
	}
}

const sharedSpec = `
apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec:
  replicas: 2
  selector: {matchLabels: {app: web}}
  template:
    metadata: {labels: {app: web}}
    spec:
      securityContext: {runAsNonRoot: true, runAsUser: 10001, fsGroup: 10001, seccompProfile: {type: RuntimeDefault}}
      containers: [{name: app, image: "shop:1"}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: worker}
spec:
  replicas: 2
  selector: {matchLabels: {app: worker}}
  template:
    metadata: {labels: {app: worker}}
    spec:
      securityContext: {runAsNonRoot: true, runAsUser: 10001, fsGroup: 10001, seccompProfile: {type: RuntimeDefault}}
      containers: [{name: app, image: "shop:1"}]
`

func TestSimplify_SharedAcrossWorkloads(t *testing.T) {
	m, err := (Options{}).analyze([]Source{{Path: "s.yaml", Data: []byte(sharedSpec)}})
	if err != nil {
		t.Fatal(err)
	}
	before, err := standard(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := simplify(&m); err != nil {
		t.Fatal(err)
	}
	after, err := standard(m)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(after, []byte("RuntimeDefault")); n != 1 {
		t.Errorf("want the security context once, got %d copies\n%s", n, after)
	}
	if len(after) >= len(before) {
		t.Errorf("want smaller output, before %d bytes, after %d bytes", len(before), len(after))
	}
	// verify also fills each replicas and image setting and checks that only its own workload changes.
	if err := verify(cuecontext.New().CompileBytes(after), m); err != nil {
		t.Errorf("simplified output: %v\n%s", err, after)
	}
	if len(m.settings) != 4 {
		t.Errorf("want 4 independent settings, got %d", len(m.settings))
	}
}
