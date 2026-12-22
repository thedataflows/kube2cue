package output_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thedataflows/kube2cue/internal/output"
)

func TestWriteRejectsAliasedPaths(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{"a.cue": []byte("first"), "./a.cue": []byte("second")}
	if err := output.Write(filepath.Join(dir, "out"), files, io.Discard); err == nil {
		t.Error("want error for two paths to the same file")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("want no published or staged output, got %v: %v", entries, err)
	}
}

func symlinkedParent(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "actual", "child"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("actual", "child"), filepath.Join(dir, "shortcut")); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return dir
}

func TestWriteDirThroughSymlinkedParent(t *testing.T) {
	dir := symlinkedParent(t)
	files := map[string][]byte{"a.cue": []byte("a"), "sub/b.cue": []byte("b")}
	if err := output.Write("shortcut/../generated", files, io.Discard); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(dir, "actual", "generated", filepath.FromSlash(name)))
		if err != nil || string(got) != string(want) {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "generated")); !os.IsNotExist(err) {
		t.Errorf("lexical destination exists: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "actual"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".kube2cue-") {
			t.Errorf("staging entry remains: %s", entry.Name())
		}
	}
}

func TestWriteSingleFileThroughSymlinkedParent(t *testing.T) {
	dir := symlinkedParent(t)
	if err := os.Mkdir(filepath.Join(dir, "actual", "existing"), 0o750); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"resources.cue": []byte("resources")}
	if err := output.Write("shortcut/../existing", files, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := output.Write("shortcut/../out.cue", files, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(dir, "actual", "existing", "resources.cue"),
		filepath.Join(dir, "actual", "out.cue"),
	} {
		if got, err := os.ReadFile(path); err != nil || string(got) != "resources" {
			t.Errorf("%s = %q, %v", path, got, err)
		}
	}
	for _, path := range []string{filepath.Join(dir, "existing"), filepath.Join(dir, "out.cue")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("lexical destination %s exists: %v", path, err)
		}
	}
}

func TestWriteRejectsUnresolvableParent(t *testing.T) {
	single := map[string][]byte{"resources.cue": []byte("new")}
	multi := map[string][]byte{"a.cue": []byte("a"), "b.cue": []byte("b")}
	for _, tc := range []struct {
		name, path string
		files      map[string][]byte
	}{
		{"missing parent, single file", "missing/../out", single},
		{"missing parent, directory", "missing/../out", multi},
		{"missing parent, trailing slash", "missing/../out/", single},
		{"file as parent", "file/../out", single},
		{"missing parent of existing name", "missing/../taken", single},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			if err := os.WriteFile("file", nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir("taken", 0o750); err != nil {
				t.Fatal(err)
			}
			if err := output.Write(tc.path, tc.files, io.Discard); err == nil {
				t.Error("want error for an unresolvable parent")
			}
			for path, want := range map[string]int{".": 2, "taken": 0} {
				if entries, err := os.ReadDir(path); err != nil || len(entries) != want {
					t.Errorf("%s: want %d entries, got %v: %v", path, want, entries, err)
				}
			}
		})
	}
}

func TestWriteTrailingSeparatorThroughSymlinkedParent(t *testing.T) {
	dir := symlinkedParent(t)
	files := map[string][]byte{"resources.cue": []byte("resources")}
	if err := output.Write("shortcut/../generated//", files, io.Discard); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "actual", "generated", "resources.cue")
	if got, err := os.ReadFile(path); err != nil || string(got) != "resources" {
		t.Errorf("%s = %q, %v", path, got, err)
	}
}

func TestWriteThroughSymlinkedParentKeepsExisting(t *testing.T) {
	dir := symlinkedParent(t)
	keep := filepath.Join(dir, "actual", "keep.cue")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	single := map[string][]byte{"resources.cue": []byte("new")}
	if err := output.Write("shortcut/../keep.cue", single, io.Discard); err == nil {
		t.Error("want error for an existing file")
	}
	if got, err := os.ReadFile(keep); err != nil || string(got) != "keep" {
		t.Errorf("existing file = %q, %v", got, err)
	}
	taken := filepath.Join(dir, "actual", "taken")
	if err := os.Mkdir(taken, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taken, "mine.cue"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	multi := map[string][]byte{"a.cue": []byte("a"), "b.cue": []byte("b")}
	if err := output.Write("shortcut/../taken", multi, io.Discard); err == nil {
		t.Error("want error for an existing directory")
	}
	if got, err := os.ReadFile(filepath.Join(taken, "mine.cue")); err != nil || string(got) != "mine" {
		t.Errorf("existing directory content = %q, %v", got, err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "actual"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".kube2cue-") {
			t.Errorf("staging entry remains: %s", entry.Name())
		}
	}
}
