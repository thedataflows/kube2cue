package render

import (
	"helm.sh/helm/v4/pkg/chart/loader"
	chartv2 "helm.sh/helm/v4/pkg/chart/v2"
	chartutil "helm.sh/helm/v4/pkg/chart/v2/util"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFiles creates files (relative path -> content) under dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const chartYAML = "apiVersion: v2\nname: shop\nversion: 0.1.0\n"

const deploymentTemplate = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ .Release.Name }}-api
  namespace: {{ .Release.Namespace }}
spec:
  replicas: {{ .Values.replicas }}
`

func TestHelmRendersChartWithValuesFilesInOrder(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"chart/Chart.yaml":                chartYAML,
		"chart/values.yaml":               "replicas: 1\n",
		"chart/templates/deployment.yaml": deploymentTemplate,
		"a.yaml":                          "replicas: 2\n",
		"b.yaml":                          "replicas: 3\n",
	})

	out, err := Helm(filepath.Join(dir, "chart"), []string{filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")}, "demo", "prod")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"name: demo-api", "namespace: prod", "replicas: 3"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
func TestHelmRejectsHooks(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"chart/Chart.yaml":                chartYAML,
		"chart/values.yaml":               "replicas: 1\n",
		"chart/templates/deployment.yaml": deploymentTemplate,
		"chart/templates/migrate.yaml": `apiVersion: batch/v1
kind: Job
metadata:
  name: migrate
  annotations:
    "helm.sh/hook": pre-install
`,
	})

	_, err := Helm(filepath.Join(dir, "chart"), nil, "demo", "prod")
	if err == nil {
		t.Fatal("want hook error")
	}
	for _, want := range []string{"shop/templates/migrate.yaml", "pre-install"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
}
func TestHelmIncludesCRDs(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"chart/Chart.yaml":                chartYAML,
		"chart/values.yaml":               "replicas: 1\n",
		"chart/templates/deployment.yaml": deploymentTemplate,
		"chart/crds/widget.yaml": `apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: widgets.example.com
`,
	})

	out, err := Helm(filepath.Join(dir, "chart"), nil, "demo", "prod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "name: widgets.example.com") {
		t.Errorf("output lacks the CRD:\n%s", out)
	}
}

func TestHelmOmitsDisabledIngress(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"chart/Chart.yaml":                chartYAML,
		"chart/values.yaml":               "replicas: 1\ningress:\n  enabled: true\n",
		"chart/templates/deployment.yaml": deploymentTemplate,
		"chart/templates/ingress.yaml": `{{ if .Values.ingress.enabled }}
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: web
{{ end }}`,
		"off.yaml": "ingress:\n  enabled: false\n",
	})
	chart := filepath.Join(dir, "chart")

	on, err := Helm(chart, nil, "demo", "prod")
	if err != nil || !strings.Contains(string(on), "kind: Ingress") {
		t.Fatalf("default render lacks Ingress: %v\n%s", err, on)
	}
	off, err := Helm(chart, []string{filepath.Join(dir, "off.yaml")}, "demo", "prod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(off), "Ingress") {
		t.Errorf("Ingress not disabled:\n%s", off)
	}
}

func TestHelmRejectsMissingDependency(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"chart/Chart.yaml":                chartYAML + "dependencies:\n  - name: child\n    version: 0.1.0\n    repository: https://example.invalid/charts\n",
		"chart/values.yaml":               "replicas: 1\n",
		"chart/templates/deployment.yaml": deploymentTemplate,
	})

	out, err := Helm(filepath.Join(dir, "chart"), nil, "demo", "prod")
	if err == nil {
		t.Fatalf("want missing dependency error, got:\n%s", out)
	}
	if !strings.Contains(err.Error(), "child") {
		t.Errorf("error lacks %q: %v", "child", err)
	}
}

func TestHelmRendersPackagedChart(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"chart/Chart.yaml":                chartYAML,
		"chart/values.yaml":               "replicas: 4\n",
		"chart/templates/deployment.yaml": deploymentTemplate,
	})
	ch, err := loader.Load(filepath.Join(dir, "chart"))
	if err != nil {
		t.Fatal(err)
	}
	archive, err := chartutil.Save(ch.(*chartv2.Chart), dir)
	if err != nil {
		t.Fatal(err)
	}

	out, err := Helm(archive, nil, "demo", "prod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "replicas: 4") {
		t.Errorf("unexpected output:\n%s", out)
	}
}
