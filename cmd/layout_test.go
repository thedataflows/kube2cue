package cmd_test

import (
	"bytes"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thedataflows/kube2cue/cmd"
	"github.com/thedataflows/kube2cue/pkg/convert"
)

func TestRun_LayoutSingle(t *testing.T) {
	want, err := convert.Generate([]convert.Source{{Path: "-", Data: []byte(twoDocs)}}, false)
	if err != nil {
		t.Fatal(err)
	}
	var single bytes.Buffer
	if err := cmd.Run("dev", []string{"--layout=single"}, strings.NewReader(twoDocs), &single, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want["resources.cue"], single.Bytes()) || strings.Contains(single.String(), "#Config:") {
		t.Fatal("single must preserve the library default output without a closed #Config")
	}
}

func layoutFiles(t *testing.T, input, dest string, args ...string) map[string]string {
	t.Helper()
	dir := t.TempDir() + "/" + dest
	var stdout bytes.Buffer
	if err := cmd.Run("dev", append(args, "-o", dir), strings.NewReader(input), &stdout, io.Discard); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 {
		t.Error("directory output wrote to stdout")
	}
	files := map[string]string{}
	root := os.DirFS(dir)
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(root, path)
		files[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestRun_LayoutFiles(t *testing.T) {
	structured := "config.cue definitions.cue resources.cue"
	objects := "config.cue configmap.app.cue cue.mod/module.cue definitions/configmap.cue definitions/widget.cue resources.cue widget.w.cue"
	for name, tc := range map[string]struct {
		dest, args, want string
	}{
		"default":           {"out", "", objects},
		"structured":        {"out", "--layout=structured", structured},
		"per-object":        {"out", "--layout=per-object", objects},
		"timoni default":    {"out", "--timoni", objects + " timoni.cue values.cue"},
		"timoni structured": {"out.cue/", "--timoni --layout=structured", structured + " cue.mod/module.cue timoni.cue values.cue"},
		"timoni per-object": {"out", "--timoni --layout=per-object", objects + " timoni.cue values.cue"},
	} {
		t.Run(name, func(t *testing.T) {
			files := layoutFiles(t, twoDocs, tc.dest, strings.Fields(tc.args)...)
			got := slices.Sorted(maps.Keys(files))
			want := strings.Fields(tc.want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("files = %v, want %v", got, want)
			}
		})
	}
}

func TestRun_LayoutPerObject(t *testing.T) {
	const named = `
{apiVersion: v1, kind: ConfigMap, metadata: {name: web-config-k7t8m9}}
---
{apiVersion: example.org/v1, kind: Widget, metadata: {name: app, namespace: dev}}
---
{apiVersion: example.net/v1, kind: Widget, metadata: {name: app, namespace: dev}}
---
{apiVersion: example.org/v1, kind: Widget, metadata: {name: app, namespace: prod}}
---
{apiVersion: example.org/v1, kind: Widget, metadata: {name: app}}
`
	const unnamed = "apiVersion: v1\nkind: Service\n"
	const input = named + "---\n" + unnamed
	got := layoutFiles(t, input, "out", "--layout=per-object")
	if !maps.Equal(got, layoutFiles(t, input, "out", "--layout=per-object")) {
		t.Error("repeated generation changed the files")
	}
	for _, name := range []string{"configmap.web-config-k7t8m9.cue", "widget.app-dev-example.org.cue", "widget.app-dev-example.net.cue", "widget.app-prod.cue"} {
		if got[name] == "" {
			t.Errorf("missing %s in %v", name, slices.Sorted(maps.Keys(got)))
		}
	}
	moved := layoutFiles(t, unnamed+"---\n"+named, "out", "--layout=per-object")
	var widgets, services int
	for name := range got {
		if strings.HasPrefix(name, "widget.") {
			widgets++
		}
		if strings.HasPrefix(name, "service.") && moved[name] == "" {
			services++
		}
	}
	if widgets != 4 || services != 1 {
		t.Errorf("want distinct widgets and a position-based Service filename, got %v", slices.Sorted(maps.Keys(got)))
	}
}

func TestRun_LayoutRejected(t *testing.T) {
	for name, tc := range map[string]struct {
		args, dest, input string
	}{
		"unknown":           {"--layout=other", "out", twoDocs},
		"default file":      {"", "out.cue", twoDocs},
		"timoni file":       {"--timoni", "out.cue", twoDocs},
		"single module":     {"--timoni --layout=single", "out", twoDocs},
		"structured stdout": {"--layout=structured", "", twoDocs},
		"per-object stdout": {"--layout=per-object", "", twoDocs},
		"structured file":   {"--layout=structured", "out.cue", twoDocs},
		"per-object file":   {"--layout=per-object", "out.cue", twoDocs},
		"empty directory":   {"--layout=structured", ".", twoDocs},
		"path separator":    {"--layout=per-object", "out", strings.Replace(twoDocs, "name: app", "name: ../app", 1)},
		"colliding paths":   {"--layout=per-object", "out", twoDocs + "---\napiVersion: v1\nkind: CONFIGMAP\nmetadata: {name: app}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			args := strings.Fields(tc.args)
			if tc.dest != "" {
				args = append(args, "-o", filepath.Join(dir, tc.dest))
			}
			var stdout, stderr bytes.Buffer
			if err := cmd.Run("dev", args, strings.NewReader(tc.input), &stdout, &stderr); err == nil || stderr.Len() == 0 {
				t.Errorf("want error and diagnostic, got %v, stderr: %q", err, stderr.String())
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 || stdout.Len() != 0 {
				t.Errorf("want no output, got %v and %d stdout bytes: %v", entries, stdout.Len(), err)
			}
		})
	}
}

func TestRun_InvalidLayoutWithoutInput(t *testing.T) {
	t.Chdir(t.TempDir())
	for args, want := range map[string]string{
		"--layout=other":                 "--layout other single structured per-object",
		"--timoni --layout=single":       "--timoni single",
		"--layout=structured -o app.cue": "--output",
		"--layout=per-object -o -":       "--output",
	} {
		var stdout, stderr bytes.Buffer
		err := cmd.Run("dev", strings.Fields(args), strings.NewReader(""), &stdout, &stderr)
		if err == nil || stdout.Len() != 0 {
			t.Errorf("%s: want error without stdout, got %v, stdout: %q", args, err, stdout.String())
		}
		for _, word := range strings.Fields(want) {
			if !strings.Contains(stderr.String(), word) {
				t.Errorf("%s: stderr lacks %q:\n%s", args, word, stderr.String())
			}
		}
	}
}

func TestRun_LayoutRejectsExcludedCUEFilenames(t *testing.T) {
	for _, name := range []string{"project_test", "project_tool"} {
		t.Run(name, func(t *testing.T) {
			input := "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata: {name: " + name + "}\n"
			dir := t.TempDir()
			args := []string{"--layout=per-object", "-o", filepath.Join(dir, "out")}
			var stdout, stderr bytes.Buffer
			err := cmd.Run("dev", args, strings.NewReader(input), &stdout, &stderr)
			if err == nil || !strings.Contains(stderr.String(), "clusterrole."+name+".cue") {
				t.Errorf("want error naming the excluded CUE file, got %v, stderr: %s", err, stderr.String())
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 || stdout.Len() != 0 {
				t.Errorf("want no output, got %v and %d stdout bytes: %v", entries, stdout.Len(), err)
			}
		})
	}
}

func TestRun_LayoutPreservesEdits(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"configmap.app.cue": "// user edits"})
	for _, args := range [][]string{{"-o", dir}, {"--timoni", "-o", dir}, {"--layout=per-object", "-o", dir}} {
		if err := cmd.Run("dev", args, strings.NewReader(twoDocs), io.Discard, io.Discard); err == nil {
			t.Errorf("%v: want error for existing output", args)
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, "configmap.app.cue")); err != nil || string(got) != "// user edits" {
		t.Errorf("existing file changed or missing: %v", err)
	}
}
