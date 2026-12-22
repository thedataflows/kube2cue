// Package output publishes generated files to stdout, a file or a directory.
package output

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Write publishes files without overwriting existing files. Multiple files or a
// trailing slash require a new directory. For a single file, an empty path means
// stdout and an existing directory receives resources.cue.
func Write(path string, files map[string][]byte, stdout io.Writer) error {
	switch {
	case path == "" && len(files) > 1:
		return errors.New("multiple files require an output directory")
	case path == "":
		_, err := stdout.Write(files["resources.cue"])
		return err
	case len(files) > 1 || os.IsPathSeparator(path[len(path)-1]):
		return publishDir(path, files)
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		dir, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		path = filepath.Join(dir, "resources.cue")
	}
	return publishFile(path, files["resources.cue"])
}

// publishFile stages data next to path and links it into place.
// The link fails if path exists, so user edits are never overwritten.
func publishFile(path string, data []byte) (err error) {
	path, err = resolved(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".kube2cue-*")
	if err != nil {
		return err
	}
	defer func() { err = cleanup(err, os.Remove(tmp.Name())) }()
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Link(tmp.Name(), path)
}

// publishDir stages files in a sibling directory and renames it to dir.
// The rename fails if dir exists.
func publishDir(dir string, files map[string][]byte) (err error) {
	dir, err = resolved(dir)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".kube2cue-*")
	if err != nil {
		return err
	}
	defer func() { err = cleanup(err, os.RemoveAll(tmp)) }()
	for name, data := range files {
		path := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		// Distinct names can refer to the same file on this filesystem.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, writeErr := f.Write(data)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dir)
}

func resolved(path string) (string, error) {
	end := len(path)
	for end > 0 && os.IsPathSeparator(path[end-1]) {
		end--
	}
	if end == 0 {
		return filepath.Clean(path), nil
	}
	parent, name := filepath.Split(path[:end])
	if parent == "" {
		parent = "."
	}
	dest, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(dest, name), nil
}

// cleanup adds a staging cleanup error to a failed publish.
// After a successful publish it drops the cleanup error, because the output is in place.
func cleanup(err, cleanupErr error) error {
	if err == nil {
		return nil
	}
	return errors.Join(err, cleanupErr)
}
