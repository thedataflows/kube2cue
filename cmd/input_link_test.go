package cmd_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRun_DotDotAfterDirectorySymlink(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"d/cm.yaml":        "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: wrong\n",
		"real/cm.yaml":     "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: right\n",
		"real/child/.keep": "",
	})
	if err := os.Symlink("../real/child", filepath.Join(dir, "d", "sc")); err != nil {
		t.Fatal(err)
	}
	want := `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "right"}}]`
	for _, input := range []string{"/d/sc/..", "/d/sc/../"} {
		assertRun(t, want, dir+input)
	}
}

func TestRun_DotDotAfterDirectorySymlinkMarker(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"d/kustomization.yaml":    "resources:\n- cm.yaml\n",
		"d/cm.yaml":               "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: wrong\n",
		"real/kustomization.yaml": "resources:\n- cm.yaml\n",
		"real/cm.yaml":            "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: right\n",
		"real/child/.keep":        "",
	})
	if err := os.Symlink("../real/child", filepath.Join(dir, "d", "sc")); err != nil {
		t.Fatal(err)
	}
	want := `[{"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "right"}}]`
	assertRun(t, want, dir+"/d/sc/../kustomization.yaml")
}
