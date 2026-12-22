package cmd_test

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
	"github.com/thedataflows/kube2cue/cmd"
	"github.com/thedataflows/kube2cue/pkg/convert"
)

const twoDocs = `apiVersion: v1
kind: ConfigMap
metadata:
  name: app
data:
  enabled: "yes"
---
apiVersion: example.com/v1
kind: Widget
metadata:
  name: w
spec:
  size: null
`

const twoDocsJSON = `[
  {"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "app"}, "data": {"enabled": "yes"}},
  {"apiVersion": "example.com/v1", "kind": "Widget", "metadata": {"name": "w"}, "spec": {"size": null}}
]`

func TestRun_StdinYAMLToStdoutCUE(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := cmd.Run("dev", []string{"--layout=single"}, strings.NewReader(twoDocs), &stdout, &stderr); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
	}
	assertResources(t, writeFile(t, "resources.cue", stdout.Bytes()), twoDocsJSON)
}

func TestRun_Version(t *testing.T) {
	var stdout bytes.Buffer
	if err := cmd.Run("1.2.3", []string{"version"}, strings.NewReader(""), &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); got != "kube2cue 1.2.3\n" {
		t.Fatalf("version output = %q", got)
	}
}

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// assertResources evaluates the CUE file at path and compares its resources list with want.
func assertResources(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := cuecontext.New().CompileBytes(data).LookupPath(cue.ParsePath("resources")).MarshalJSON()
	if err != nil {
		t.Fatalf("export resources: %v\n%s", err, data)
	}
	var got, exp any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &exp); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, exp) {
		t.Fatalf("resources = %s\nwant %s", out, want)
	}
}
func TestRun_FilesAndDirectoryToStdoutCUE(t *testing.T) {
	docs := strings.SplitN(twoDocs, "---\n", 2)
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"a.yaml":        docs[0],
		"sub/b.yml":     docs[1],
		"README.txt":    "not yaml",
		".cache/x.yaml": "kind: [\n",
	})
	for name, args := range map[string][]string{
		"files":     {filepath.Join(dir, "a.yaml"), filepath.Join(dir, "sub/b.yml")},
		"directory": {dir},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if err := cmd.Run("dev", append([]string{"--layout=single"}, args...), strings.NewReader(""), &stdout, &stderr); err != nil {
				t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
			}
			assertResources(t, writeFile(t, "resources.cue", stdout.Bytes()), twoDocsJSON)
		})
	}
}

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestRun_SeveralRootsListsCandidates(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"chart/Chart.yaml":           "apiVersion: v2\nname: demo\nversion: 0.1.0\n",
		"overlay/kustomization.yaml": "resources: []\n",
	})
	var stdout, stderr bytes.Buffer
	if err := cmd.Run("dev", []string{"--layout=single", dir}, strings.NewReader(""), &stdout, &stderr); err == nil {
		t.Fatal("want error for several roots")
	}
	for _, root := range []string{filepath.Join(dir, "chart"), filepath.Join(dir, "overlay")} {
		if !strings.Contains(stderr.String(), root) {
			t.Errorf("stderr does not list %s:\n%s", root, stderr.String())
		}
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
}
func TestRun_OutputPath(t *testing.T) {
	for name, tc := range map[string]struct{ o, want string }{
		"existing directory": {o: ".", want: "resources.cue"},
		"new directory":      {o: "pkg/", want: "pkg/resources.cue"},
		"file":               {o: "out.cue", want: "out.cue"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			var stdout, stderr bytes.Buffer
			args := []string{"--layout=single", "-o", filepath.Join(dir, tc.o) + strings.Repeat("/", strings.Count(tc.o, "/"))}
			if err := cmd.Run("dev", args, strings.NewReader(twoDocs), &stdout, &stderr); err != nil {
				t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			assertResources(t, filepath.Join(dir, tc.want), twoDocsJSON)
		})
	}
}

func TestRun_OutputNotPublishedOnError(t *testing.T) {
	for name, tc := range map[string]struct {
		input string
		keep  string // existing content that must stay unchanged
	}{
		"invalid input":   {input: "kind: [\n"},
		"existing output": {input: twoDocs, keep: "// user edits\n"},
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out.cue")
			if tc.keep != "" {
				writeTree(t, filepath.Dir(out), map[string]string{"out.cue": tc.keep})
			}
			var stderr bytes.Buffer
			if err := cmd.Run("dev", []string{"--layout=single", "-o", out}, strings.NewReader(tc.input), &bytes.Buffer{}, &stderr); err == nil {
				t.Fatal("want error")
			}
			got, err := os.ReadFile(out)
			if tc.keep == "" && !os.IsNotExist(err) {
				t.Fatalf("output exists: %q, %v", got, err)
			}
			if tc.keep != "" && string(got) != tc.keep {
				t.Fatalf("output = %q, want %q", got, tc.keep)
			}
			entries, _ := os.ReadDir(filepath.Dir(out))
			if want := min(len(tc.keep), 1); len(entries) != want {
				t.Fatalf("directory has %d entries, want %d", len(entries), want)
			}
		})
	}
}

func TestRun_DefaultLayoutRequiresOutputDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{nil, {"--timoni"}, {"-o", "-"}} {
		var stdout, stderr bytes.Buffer
		err := cmd.Run("dev", args, strings.NewReader(twoDocs), &stdout, &stderr)
		if err == nil || stdout.Len() != 0 || !strings.Contains(stderr.String(), "--output") {
			t.Errorf("%v: want an output directory error, got %v, stdout: %q, stderr: %q", args, err, stdout.String(), stderr.String())
		}
	}
}
func TestRun_TimoniWritesModuleDirectory(t *testing.T) {
	want, err := convert.GenerateLayout([]convert.Source{{Path: "-", Data: []byte(twoDocs)}}, true, "per-object")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := want["timoni.cue"]; !ok {
		t.Fatalf("convert returned no timoni.cue: %v", slices.Collect(maps.Keys(want)))
	}
	dir := filepath.Join(t.TempDir(), "module")
	var stdout, stderr bytes.Buffer
	if err := cmd.Run("dev", []string{"--timoni", "-o", dir + "/"}, strings.NewReader(twoDocs), &stdout, &stderr); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
	}
	var got int
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		data, _ := os.ReadFile(p)
		if !bytes.Equal(data, want[filepath.ToSlash(rel)]) {
			t.Errorf("%s differs from convert output", rel)
		}
		got++
		return nil
	})
	if err != nil || got != len(want) {
		t.Fatalf("wrote %d files, want %d: %v", got, len(want), err)
	}
}
func TestHelp_exitsZero(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"version", "--help"}, {"generate", "--help"}, {"convert", "--help"}} {
		if err := cmd.Run("dev", args, strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestRun_GlobalFlags(t *testing.T) {
	t.Setenv("LOG_FORMAT", "json")
	var stdout, stderr bytes.Buffer
	args := []string{"--log-level", "warn", "--no-color", "convert", "--layout=single", "-"}
	if err := cmd.Run("dev", args, strings.NewReader(twoDocs), &stdout, &stderr); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
	}
	assertResources(t, writeFile(t, "resources.cue", stdout.Bytes()), twoDocsJSON)
}

func TestRun_LogFlagsWriteLogsToStderr(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := []string{"--log-level", "debug", "--log-format", "json", "--layout=single", "-"}
	if err := cmd.Run("dev", args, strings.NewReader(twoDocs), &stdout, &stderr); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
	}
	assertResources(t, writeFile(t, "resources.cue", stdout.Bytes()), twoDocsJSON)
	if !strings.Contains(stderr.String(), `{"level":"debug","app":"kube2cue","version":"dev"`) {
		t.Fatalf("stderr lacks JSON debug log:\n%s", stderr.String())
	}
}

func TestRun_InvalidLogLevelFails(t *testing.T) {
	if err := cmd.Run("dev", []string{"--log-level", "loud", "--layout=single"}, strings.NewReader(twoDocs), &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("want error")
	}
}
func TestRun_RendersChartAndKustomization(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"chart/Chart.yaml":        "apiVersion: v2\nname: demo\nversion: 0.1.0\n",
		"chart/values.yaml":       "color: red\n",
		"chart/templates/cm.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: {{ .Release.Name }}-cm\n  namespace: {{ .Release.Namespace }}\ndata:\n  color: {{ .Values.color }}\n",
		"prod.yaml":               "color: blue\n",
		"kust/kustomization.yaml": "namespace: dev\nresources:\n- cm.yaml\n",
		"kust/cm.yaml":            "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: k\n",
	})
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"chart": {
			args: []string{"-v", filepath.Join(dir, "prod.yaml"), "--helm-name", "shop", "--helm-namespace", "prod", filepath.Join(dir, "chart")},
			want: `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "shop-cm", "namespace": "prod"}, "data": {"color": "blue"}}]`,
		},
		"chart long values flag": {
			args: []string{"--helm-values", filepath.Join(dir, "prod.yaml"), "--helm-name", "shop", "--helm-namespace", "prod", filepath.Join(dir, "chart")},
			want: `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "shop-cm", "namespace": "prod"}, "data": {"color": "blue"}}]`,
		},
		"kustomization": {
			args: []string{filepath.Join(dir, "kust")},
			want: `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "k", "namespace": "dev"}}]`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if err := cmd.Run("dev", append([]string{"--layout=single"}, tc.args...), strings.NewReader(""), &stdout, &stderr); err != nil {
				t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
			}
			assertResources(t, writeFile(t, "resources.cue", stdout.Bytes()), tc.want)
		})
	}
}
func TestHelp_listsVersion(t *testing.T) {
	var stdout bytes.Buffer
	if err := cmd.Run("dev", []string{"--help"}, strings.NewReader(""), &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "version") {
		t.Fatalf("help does not list version:\n%s", stdout.String())
	}
}

func TestRun_VersionWithGlobalFlags(t *testing.T) {
	var stdout bytes.Buffer
	args := []string{"--log-level", "debug", "--log-format", "json", "version"}
	if err := cmd.Run("1.2.3", args, strings.NewReader(""), &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := stdout.String(); got != "kube2cue 1.2.3\n" {
		t.Fatalf("version output = %q", got)
	}
}

func TestRun_VersionHasNoLogs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := []string{"--log-level", "debug", "version"}
	if err := cmd.Run("1.2.3", args, strings.NewReader(""), &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "kube2cue 1.2.3\n" || stderr.Len() != 0 {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

func TestRun_ParseErrorPrintsUsageOnStderr(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := cmd.Run("dev", []string{"--bogus"}, strings.NewReader(twoDocs), &stdout, &stderr); err == nil {
		t.Fatal("want error")
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout = %q, want empty", stdout.String())
	}
	if !strings.Contains(stderr.String(), "Usage:") || !strings.Contains(stderr.String(), "--bogus") {
		t.Errorf("stderr lacks usage or error:\n%s", stderr.String())
	}
}

func TestRun_ConversionErrorHasNoUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := cmd.Run("dev", []string{"--layout=single"}, strings.NewReader("kind: [\n"), &stdout, &stderr); err == nil {
		t.Fatal("want error")
	}
	if stdout.Len() != 0 || strings.Contains(stderr.String(), "Usage:") {
		t.Errorf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

func TestHelp_groupsGenerateFlags(t *testing.T) {
	for _, args := range [][]string{{"generate", "--help"}, {"convert", "--help"}} {
		var stdout bytes.Buffer
		if err := cmd.Run("dev", args, strings.NewReader(""), &stdout, &bytes.Buffer{}); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		help := stdout.String()
		if !strings.Contains(help, `--layout="per-object"`) || strings.Contains(help, "Default: stdout") {
			t.Errorf("%v: help must show per-object as the default output layout:\n%s", args, help)
		}
		helm, kust := strings.Index(help, "\nHelm:\n"), strings.Index(help, "\nKustomize:\n")
		if helm < 0 || kust < helm {
			t.Fatalf("%v: help lacks Helm section before Kustomize section:\n%s", args, help)
		}
		// A flag name ends at "=" (flag with value) or a space (switch), so a
		// longer name such as --helm-namespace does not match --helm-name.
		for _, flag := range []string{"-v, --helm-values=", "--helm-name=", "--helm-namespace="} {
			if !strings.Contains(help[helm:kust], flag) {
				t.Errorf("%v: %s is not in the Helm section:\n%s", args, flag, help)
			}
		}
		if !strings.Contains(help[kust:], "--kustomize-allow-external ") {
			t.Errorf("%v: --kustomize-allow-external is not in the Kustomize section:\n%s", args, help)
		}
	}
}

func TestHelp_rootListsGenerateWithConvertAlias(t *testing.T) {
	var stdout bytes.Buffer
	if err := cmd.Run("dev", []string{"--help"}, strings.NewReader(""), &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "\n  generate") || !strings.Contains(stdout.String(), "convert") {
		t.Fatalf("help does not list generate with convert alias:\n%s", stdout.String())
	}
}

func TestRun_KustomizeAllowExternal(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"shared/patch.yaml":      "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: k\ndata:\n  from: shared\n",
		"app/kustomization.yaml": "resources:\n- cm.yaml\npatches:\n- path: ../shared/patch.yaml\n",
		"app/cm.yaml":            "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: k\n",
	})
	app := filepath.Join(dir, "app")
	var stderr bytes.Buffer
	if err := cmd.Run("dev", []string{"--layout=single", app}, strings.NewReader(""), &bytes.Buffer{}, &stderr); err == nil {
		t.Fatal("want error for a patch outside the overlay without the flag")
	}
	for _, args := range [][]string{{"--layout=single", "--kustomize-allow-external", app}, {"generate", "--layout=single", "--kustomize-allow-external", app}} {
		var stdout bytes.Buffer
		stderr.Reset()
		if err := cmd.Run("dev", args, strings.NewReader(""), &stdout, &stderr); err != nil {
			t.Fatalf("%v: %v\nstderr: %s", args, err, stderr.String())
		}
		assertResources(t, writeFile(t, "resources.cue", stdout.Bytes()),
			`[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "k"}, "data": {"from": "shared"}}]`)
	}
}

// TestRun_NoInputShowsHelp checks that a missing input prints generate help
// on stderr and exits 0. /dev/null is a character device, as a terminal is,
// so the command must not read it.
func TestRun_NoInputShowsHelp(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = devNull.Close() })
	for name, tc := range map[string]struct {
		args  []string
		stdin io.Reader
	}{
		"character device":        {nil, devNull},
		"explicit generate":       {[]string{"generate"}, devNull},
		"empty stream":            {nil, strings.NewReader("")},
		"empty stream with alias": {[]string{"convert"}, strings.NewReader("")},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if err := cmd.Run("dev", tc.args, tc.stdin, &stdout, &stderr); err != nil {
				t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			if !strings.Contains(stderr.String(), "Usage:") || !strings.Contains(stderr.String(), "Helm:") {
				t.Errorf("stderr lacks generate help:\n%s", stderr.String())
			}
		})
	}
}

func TestRun_ReadsPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	go func() {
		_, _ = io.WriteString(w, twoDocs)
		_ = w.Close()
	}()
	var stdout, stderr bytes.Buffer
	if err := cmd.Run("dev", []string{"--layout=single"}, r, &stdout, &stderr); err != nil {
		t.Fatalf("run: %v\nstderr: %s", err, stderr.String())
	}
	assertResources(t, writeFile(t, "resources.cue", stdout.Bytes()), twoDocsJSON)
}

func runSingle(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err = cmd.Run("dev", append([]string{"--layout=single"}, args...), strings.NewReader(""), &out, &errOut)
	return out.String(), errOut.String(), err
}

func assertRun(t *testing.T, want string, args ...string) {
	t.Helper()
	stdout, stderr, err := runSingle(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\nstderr: %s", args, err, stderr)
	}
	assertResources(t, writeFile(t, "resources.cue", []byte(stdout)), want)
}

func TestRun_CompetingMarkersNeedExplicitSelection(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"Chart.yaml":         "apiVersion: v2\nname: demo\nversion: 0.1.0\n",
		"templates/cm.yaml":  "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: helm-name\n",
		"kustomization.yaml": "resources:\n- yaml-cm.yaml\n",
		"yaml-cm.yaml":       "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: yaml-name\n",
	})
	chart, kust := filepath.Join(dir, "Chart.yaml"), filepath.Join(dir, "kustomization.yaml")
	stdout, stderr, err := runSingle(t, dir)
	if err == nil || stdout != "" || !strings.Contains(stderr, chart) || !strings.Contains(stderr, kust) {
		t.Fatalf("want an error that lists both markers, got %v\nstdout: %s\nstderr: %s", err, stdout, stderr)
	}
	assertRun(t, `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "helm-name"}}]`, chart)
	assertRun(t, `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "yaml-name"}}]`, kust)
}

func TestRun_KustomizeAbsolutePaths(t *testing.T) {
	dir := t.TempDir()
	cm := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: k\n"
	inside, outside := filepath.Join(dir, "app", "cm.yaml"), filepath.Join(dir, "shared", "cm.yaml")
	writeTree(t, dir, map[string]string{
		"app/cm.yaml":                 cm,
		"shared/cm.yaml":              cm,
		"app/kustomization.yaml":      "resources:\n- " + inside + "\n",
		"external/kustomization.yaml": "resources:\n- " + outside + "\n",
		"missing/kustomization.yaml":  "resources:\n- " + filepath.Join(dir, "absent.yaml") + "\n",
	})
	want := `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "k"}}]`
	assertRun(t, want, filepath.Join(dir, "app"))
	external := filepath.Join(dir, "external")
	assertRun(t, want, "--kustomize-allow-external", external)
	stdout, stderr, err := runSingle(t, external)
	if err == nil || stdout != "" || !strings.Contains(stderr, "security") {
		t.Errorf("want root restriction error, got %v, stdout: %q, stderr: %s", err, stdout, stderr)
	}
	_, stderr, err = runSingle(t, "--kustomize-allow-external", filepath.Join(dir, "missing"))
	if err == nil || !strings.Contains(stderr, "missing reference") {
		t.Errorf("want missing reference error, got %v, stderr: %s", err, stderr)
	}
}

func TestRun_DirectorySymlinkInput(t *testing.T) {
	dir := t.TempDir()
	cm := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: k\n"
	writeTree(t, dir, map[string]string{
		"target/cm.yaml":             cm,
		"elsewhere/other.yaml":       strings.Replace(cm, "name: k", "name: other", 1),
		"overlay/kustomization.yaml": "resources:\n- cm.yaml\n",
		"overlay/cm.yaml":            cm,
	})
	for link, target := range map[string]string{
		"current":       "target",
		"current-kust":  "overlay",
		"target/nested": "../elsewhere",
		"broken":        "absent",
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	want := `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "k"}}]`
	for _, input := range []string{"target", "current", "current/", "current-kust", "current-kust/"} {
		assertRun(t, want, dir+"/"+input)
	}
	for _, input := range []string{"broken", "broken/"} {
		stdout, stderr, err := runSingle(t, dir+"/"+input)
		if err == nil || stdout != "" || !strings.Contains(stderr, "broken symlink") {
			t.Errorf("%s: want a broken symlink error, got %v, stdout: %q, stderr: %s", input, err, stdout, stderr)
		}
	}
}
