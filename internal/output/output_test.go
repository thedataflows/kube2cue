package output_test

import (
	"io"
	"os"
	"path/filepath"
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
