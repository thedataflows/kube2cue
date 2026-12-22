package render

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/kustomize/api/konfig"
	"sigs.k8s.io/kustomize/api/krusty"
	"sigs.k8s.io/kustomize/api/provider"
	"sigs.k8s.io/kustomize/api/types"
	"sigs.k8s.io/kustomize/kyaml/filesys"
	"sigs.k8s.io/yaml"
)

// Kustomize builds the kustomization in the directory path.
// It rejects remote references, including those in nested bases, before it builds.
// Default options keep root-only file loading and disable external plugins;
// allowExternalFiles lets local files outside the root load. Remote references stay rejected.
// Resources use the legacy order of `kustomize build`.
func Kustomize(path string, allowExternalFiles bool) ([]byte, error) {
	if err := rejectRemote(path, map[string]bool{}); err != nil {
		return nil, err
	}
	opts := krusty.MakeDefaultOptions()
	opts.Reorder = krusty.ReorderOptionLegacy // same order as `kustomize build`
	if allowExternalFiles {
		opts.LoadRestrictions = types.LoadRestrictionsNone
	}
	resMap, err := krusty.MakeKustomizer(opts).Run(filesys.MakeFsOnDisk(), path)
	if err != nil {
		return nil, fmt.Errorf("kustomize: build %s: %w", path, err)
	}
	out, err := resMap.AsYaml()
	if err != nil {
		return nil, fmt.Errorf("kustomize: write %s: %w", path, err)
	}
	return out, nil
}

// rejectRemote fails if the kustomization in dir, or a local base below it,
// names an entry that is not a local path. Kustomize would fetch such an entry.
func rejectRemote(dir string, seen map[string]bool) error {
	dir = filepath.Clean(dir)
	if seen[dir] {
		return nil
	}
	seen[dir] = true

	var data []byte
	for _, name := range konfig.RecognizedKustomizationFileNames() {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			data = b
			break
		}
	}
	if data == nil {
		return nil // kustomize reports the missing file
	}
	type pathField struct{ Path string }
	type generator struct {
		Files, Envs []string
		Env         string
	}
	var k struct {
		Resources, Bases, Components         []string
		Transformers, Generators, Validators []string
		Configurations, Crds                 []string
		PatchesStrategicMerge                []string
		OpenAPI                              map[string]string
		Patches, Replacements                []pathField
		PatchesJSON6902                      []pathField `json:"patchesJson6902"`
		ConfigMapGenerator, SecretGenerator  []generator
	}
	if err := yaml.Unmarshal(data, &k); err != nil {
		return fmt.Errorf("kustomize: %s: %w", dir, err)
	}
	// Also check the file fields that the kustomize loader reads; it can fetch URLs.
	entries := slices.Concat(k.Resources, k.Bases, k.Components, k.Configurations, k.Crds)
	if p := k.OpenAPI["path"]; p != "" {
		entries = append(entries, p)
	}
	// Like kustomize, treat an entry that parses as YAML resources as inline, not a path.
	rf := provider.NewDefaultDepProvider().GetResourceFactory()
	for _, p := range slices.Concat(k.Transformers, k.Generators, k.Validators, k.PatchesStrategicMerge) {
		if _, err := rf.SliceFromBytes([]byte(p)); err != nil {
			entries = append(entries, p)
		}
	}
	for _, p := range slices.Concat(k.Patches, k.PatchesJSON6902, k.Replacements) {
		if p.Path != "" {
			entries = append(entries, p.Path)
		}
	}
	for _, g := range slices.Concat(k.ConfigMapGenerator, k.SecretGenerator) {
		for _, f := range g.Files {
			if _, file, ok := strings.Cut(f, "="); ok {
				f = file // key=path
			}
			entries = append(entries, f)
		}
		entries = append(entries, g.Envs...)
		if g.Env != "" {
			entries = append(entries, g.Env)
		}
	}
	for _, entry := range entries {
		local := entry
		if !filepath.IsAbs(entry) {
			local = filepath.Join(dir, entry)
		}
		info, err := os.Stat(local)
		if err != nil {
			return fmt.Errorf("kustomize: %s: remote or missing reference %q; use a local path", dir, entry)
		}
		if info.IsDir() {
			if err := rejectRemote(local, seen); err != nil {
				return err
			}
		}
	}
	return nil
}
