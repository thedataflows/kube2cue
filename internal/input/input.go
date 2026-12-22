// Package input selects input roots and reads them as conversion sources.
package input

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/thedataflows/kube2cue/internal/render"
	"github.com/thedataflows/kube2cue/pkg/convert"
)

// Options holds the render options for chart and Kustomization roots.
type Options struct {
	Values             []string // Helm values files, applied in order after chart defaults
	Name, Namespace    string   // Helm release name and namespace
	AllowExternalFiles bool     // let a Kustomization load local files outside its root
}

// Load reads each path in order. "-" reads stdin; no paths reads stdin.
// A directory must hold exactly one root: a chart, a Kustomization or loose manifests.
func Load(paths []string, stdin io.Reader, opts Options) ([]convert.Source, error) {
	if len(paths) == 0 {
		paths = []string{"-"}
	}
	var sources []convert.Source
	for _, p := range paths {
		src, err := load(p, stdin, opts)
		if err != nil {
			return nil, err
		}
		sources = append(sources, src...)
	}
	return sources, nil
}

// root is one input selected before rendering: a chart, a Kustomization or plain manifests.
type root struct {
	kind  string // "yaml", "helm" or "kustomize"
	path  string
	files []string // manifest files of a "yaml" root, in walk order
}

func load(path string, stdin io.Reader, opts Options) ([]convert.Source, error) {
	if path == "-" {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read stdin: %w", err)
		}
		return []convert.Source{{Path: "-", Data: data}}, nil
	}
	roots, err := discover(path)
	if err != nil {
		return nil, err
	}
	if len(roots) > 1 {
		var b strings.Builder
		for _, r := range roots {
			b.WriteString("\n  " + r.path)
		}
		return nil, fmt.Errorf("%s: found several input roots; pass the intended paths:%s", path, b.String())
	}
	if len(roots) == 0 {
		return nil, fmt.Errorf("%s: no Kubernetes manifests, charts or Kustomizations found", path)
	}
	r := roots[0]
	if r.kind != "yaml" {
		var data []byte
		if r.kind == "helm" {
			data, err = render.Helm(r.path, opts.Values, opts.Name, opts.Namespace)
		} else {
			data, err = render.Kustomize(r.path, opts.AllowExternalFiles)
		}
		if err != nil {
			return nil, err
		}
		return []convert.Source{{Path: r.path, Data: data}}, nil
	}
	var sources []convert.Source
	for _, f := range r.files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		sources = append(sources, convert.Source{Path: f, Data: data})
	}
	return sources, nil
}

// discover returns the roots under path. Loose manifests form one root.
// The walk stops at charts and Kustomizations so their files stay with their renderer.
func discover(path string) ([]root, error) {
	info, err := os.Stat(path)
	if err != nil {
		if link, lerr := os.Lstat(filepath.Clean(path)); lerr == nil && link.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s: broken symlink: %w", path, err)
		}
		return nil, err
	}
	if !info.IsDir() {
		if kind := marker(path); kind != "" {
			dir, name := filepath.Split(path)
			if dir != "" {
				dir, err = filepath.EvalSymlinks(dir)
				if err != nil {
					return nil, err
				}
				path = filepath.Join(dir, name)
			}
			if !isChartArchive(path) {
				path = filepath.Dir(path)
			}
			return []root{{kind: kind, path: path}}, nil
		}
		return []root{{kind: "yaml", path: path, files: []string{path}}}, nil
	}
	var roots []root
	dir, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if dir != filepath.Clean(path) {
		path = dir
	}
	loose := root{kind: "yaml", path: path}
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != path && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir // .git, .cache and other tool state
			}
			if found := dirRoots(p); len(found) > 0 {
				roots = append(roots, found...)
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case isChartArchive(p):
			roots = append(roots, root{kind: "helm", path: p})
		case strings.HasSuffix(p, ".yaml") || strings.HasSuffix(p, ".yml"):
			loose.files = append(loose.files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(loose.files) > 0 {
		if len(roots) > 0 {
			// List loose files separately so the user can select them.
			for _, f := range loose.files {
				roots = append(roots, root{kind: "yaml", path: f, files: []string{f}})
			}
		} else {
			roots = append(roots, loose)
		}
	}
	return roots, nil
}

// marker returns the root kind that a single file selects, or "".
func marker(path string) string {
	switch filepath.Base(path) {
	case "Chart.yaml":
		return "helm"
	case "kustomization.yaml", "kustomization.yml", "Kustomization":
		return "kustomize"
	}
	if isChartArchive(path) {
		return "helm"
	}
	return ""
}

func dirRoots(dir string) []root {
	var roots []root
	for _, name := range []string{"Chart.yaml", "kustomization.yaml", "kustomization.yml", "Kustomization"} {
		file := filepath.Join(dir, name)
		if _, err := os.Stat(file); err != nil {
			continue
		}
		if kind := marker(name); len(roots) == 0 || roots[len(roots)-1].kind != kind {
			roots = append(roots, root{kind: kind, path: file})
		}
	}
	if len(roots) == 1 {
		roots[0].path = dir
	}
	return roots
}

func isChartArchive(path string) bool {
	return strings.HasSuffix(path, ".tgz") || strings.HasSuffix(path, ".tar.gz")
}
