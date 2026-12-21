package render

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const baseKustomization = "resources:\n  - deployment.yaml\n"

const baseDeployment = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  replicas: 1
`

func TestKustomizeBuildsOverlayOverLocalBase(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"base/kustomization.yaml": baseKustomization,
		"base/deployment.yaml":    baseDeployment,
		"overlays/prod/kustomization.yaml": `resources:
  - ../../base
namespace: prod
patches:
  - target:
      kind: Deployment
    patch: |-
      - op: replace
        path: /spec/replicas
        value: 5
`,
	})

	out, err := Kustomize(filepath.Join(dir, "overlays", "prod"), false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: api", "namespace: prod", "replicas: 5"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
func TestKustomizeRejectsRemoteReferences(t *testing.T) {
	tests := map[string]string{
		"https file": "https://example.invalid/deployment.yaml",
		"git repo":   "github.com/example/invalid//base?ref=v1",
		"git ssh":    "git@example.invalid:org/repo.git",
	}
	for name, remote := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{
				"base/kustomization.yaml":    "resources:\n  - " + remote + "\n",
				"overlay/kustomization.yaml": "resources:\n  - ../base\n",
			})

			_, err := Kustomize(filepath.Join(dir, "overlay"), false)
			if err == nil {
				t.Fatal("want remote reference error")
			}
			for _, want := range []string{"remote", remote, "base"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error lacks %q: %v", want, err)
				}
			}
		})
	}
}

func TestKustomizeRejectsRemoteFilesWithoutRequest(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if _, err := w.Write([]byte("apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: api\nspec:\n  replicas: 9\n")); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	remote := srv.URL + "/file.yaml"
	tests := map[string]string{
		"patches":               "patches:\n  - path: " + remote + "\n",
		"patchesJson6902":       "patchesJson6902:\n  - target:\n      kind: Deployment\n      name: api\n    path: " + remote + "\n",
		"replacements":          "replacements:\n  - path: " + remote + "\n",
		"configMapGenerator":    "configMapGenerator:\n  - name: cfg\n    files:\n      - " + remote + "\n",
		"secretGenerator key":   "secretGenerator:\n  - name: cfg\n    files:\n      - key=" + remote + "\n",
		"secretGenerator envs":  "secretGenerator:\n  - name: cfg\n    envs:\n      - " + remote + "\n",
		"transformers":          "transformers:\n  - " + remote + "\n",
		"generators":            "generators:\n  - " + remote + "\n",
		"validators":            "validators:\n  - " + remote + "\n",
		"configurations":        "configurations:\n  - " + remote + "\n",
		"crds":                  "crds:\n  - " + remote + "\n",
		"openapi path":          "openapi:\n  path: " + remote + "\n",
		"patchesStrategicMerge": "patchesStrategicMerge:\n  - " + remote + "\n",
	}
	for name, field := range tests {
		t.Run(name, func(t *testing.T) {
			requests.Store(0)
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{
				"kustomization.yaml": baseKustomization + field,
				"deployment.yaml":    baseDeployment,
			})

			out, err := Kustomize(dir, false)
			if err == nil {
				t.Fatalf("want remote reference error, got:\n%s", out)
			}
			if !strings.Contains(err.Error(), remote) {
				t.Errorf("error lacks %q: %v", remote, err)
			}
			if n := requests.Load(); n != 0 {
				t.Errorf("got %d HTTP requests, want 0", n)
			}
		})
	}
}

func TestKustomizeKeepsInlineStrategicMergePatch(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"kustomization.yaml": baseKustomization + "patchesStrategicMerge:\n  - |-\n    apiVersion: apps/v1\n    kind: Deployment\n    metadata:\n      name: api\n    spec:\n      replicas: 7\n",
		"deployment.yaml":    baseDeployment,
	})

	out, err := Kustomize(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "replicas: 7") {
		t.Errorf("output lacks inline patch result:\n%s", out)
	}
}

func TestKustomizeKeepsInlineBuiltinTransformer(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"kustomization.yaml": baseKustomization + "transformers:\n  - |-\n    apiVersion: builtin\n    kind: LabelTransformer\n    metadata:\n      name: labels\n    labels:\n      team: web\n    fieldSpecs:\n      - path: metadata/labels\n        create: true\n",
		"deployment.yaml":    baseDeployment,
	})

	out, err := Kustomize(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "team: web") {
		t.Errorf("output lacks inline transformer result:\n%s", out)
	}
}

func TestKustomizeOrdersLikeKustomizeBuild(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"kustomization.yaml": "resources:\n  - deployment.yaml\n  - service.yaml\n",
		"deployment.yaml":    baseDeployment,
		"service.yaml":       "apiVersion: v1\nkind: Service\nmetadata:\n  name: api\n",
	})

	out, err := Kustomize(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	svc, dep := strings.Index(string(out), "kind: Service"), strings.Index(string(out), "kind: Deployment")
	if svc < 0 || dep < 0 || svc > dep {
		t.Errorf("want Service before Deployment, as kustomize build orders them:\n%s", out)
	}
}

const externalPatch = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  replicas: 8
`

func externalFiles(extra string) map[string]string {
	return map[string]string{
		"shared/patch.yaml":      externalPatch,
		"shared/app.properties":  "mode=external\n",
		"app/kustomization.yaml": baseKustomization + extra,
		"app/deployment.yaml":    baseDeployment,
	}
}

func TestKustomizeLoadsFilesOutsideRootOnlyWhenAllowed(t *testing.T) {
	tests := map[string]struct{ extra, want string }{
		"patch": {"patches:\n  - path: ../shared/patch.yaml\n", "replicas: 8"},
		"configMapGenerator file": {
			"configMapGenerator:\n  - name: cfg\n    files:\n      - ../shared/app.properties\n", "mode=external",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, externalFiles(tc.extra))

			out, err := Kustomize(filepath.Join(dir, "app"), false)
			if err == nil {
				t.Fatalf("want root restriction error, got:\n%s", out)
			}
			if !strings.Contains(err.Error(), "security") && !strings.Contains(err.Error(), "outside") {
				t.Errorf("error does not name the restriction: %v", err)
			}

			out, err = Kustomize(filepath.Join(dir, "app"), true)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), tc.want) {
				t.Errorf("output lacks %q:\n%s", tc.want, out)
			}
		})
	}
}

func TestKustomizeRejectsRemoteFilesEvenWhenExternalFilesAllowed(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if _, err := w.Write([]byte(externalPatch)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	remote := srv.URL + "/patch.yaml"
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"kustomization.yaml": baseKustomization + "patches:\n  - path: " + remote + "\n",
		"deployment.yaml":    baseDeployment,
	})

	out, err := Kustomize(dir, true)
	if err == nil {
		t.Fatalf("want remote reference error, got:\n%s", out)
	}
	if !strings.Contains(err.Error(), remote) {
		t.Errorf("error lacks %q: %v", remote, err)
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("got %d HTTP requests, want 0", n)
	}
}
