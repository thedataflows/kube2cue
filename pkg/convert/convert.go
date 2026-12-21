// Package convert generates CUE, or a Timoni module, from Kubernetes YAML resources.
package convert

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/format"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// Source is one input document stream and the path used in diagnostics.
type Source struct {
	Path string
	Data []byte
}

// object is one Kubernetes object with its decoded JSON and input location.
type object struct {
	loc  string
	json []byte
}

// Generate converts the Kubernetes objects in sources to CUE files keyed by
// relative path. The standard target writes only "resources.cue"; the
// Timoni target writes a module directory.
func Generate(sources []Source, timoni bool) (map[string][]byte, error) {
	m, err := analyze(sources)
	if err != nil {
		return nil, err
	}
	if err := simplify(&m); err != nil {
		return nil, err
	}
	if timoni {
		return generateTimoni(m)
	}
	b, err := standard(m)
	if err != nil {
		return nil, err
	}
	if err := verify(cuecontext.New().CompileBytes(b), m); err != nil {
		return nil, fmt.Errorf("verify generated CUE: %w", err)
	}
	return map[string][]byte{"resources.cue": b}, nil
}

// standard formats m as one CUE file with values and resources.
func standard(m model) ([]byte, error) {
	values := &ast.Field{Label: ast.NewIdent("values"), Value: m.values}
	f := &ast.File{Decls: m.withImports(append([]ast.Decl{values}, m.decls...))}
	return format.Node(f, format.Simplify())
}

// parseAll decodes all sources in order and rejects empty input and duplicates.
func parseAll(sources []Source) ([]object, error) {
	var objs []object
	for _, s := range sources {
		o, err := parse(s)
		if err != nil {
			return nil, err
		}
		objs = append(objs, o...)
	}
	if len(objs) == 0 {
		return nil, errors.New("no Kubernetes objects in input")
	}
	return objs, checkDuplicates(objs)
}

// checkDuplicates rejects named objects with the same API group, kind,
// supplied namespace and name. Unnamed objects stay distinct by position.
func checkDuplicates(objs []object) error {
	seen := map[[4]string]string{}
	for _, o := range objs {
		var id struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Metadata   struct {
				Name      string `json:"name"`
				Namespace string `json:"namespace"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal(o.json, &id); err != nil {
			return fmt.Errorf("%s: %w", o.loc, err)
		}
		if id.Metadata.Name == "" {
			continue
		}
		group, _, _ := strings.Cut(id.APIVersion, "/")
		if !strings.Contains(id.APIVersion, "/") {
			group = ""
		}
		key := [4]string{group, id.Kind, id.Metadata.Namespace, id.Metadata.Name}
		if prev, ok := seen[key]; ok {
			return fmt.Errorf("%s: duplicate %s %q, first defined at %s", o.loc, id.Kind, id.Metadata.Name, prev)
		}
		seen[key] = o.loc
	}
	return nil
}

// parse splits a YAML stream into objects and expands v1 List items in order.
func parse(s Source) ([]object, error) {
	var objs []object
	r := utilyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(s.Data)))
	for doc := 1; ; doc++ {
		raw, err := r.Read()
		if errors.Is(err, io.EOF) {
			return objs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s: document %d: %w", s.Path, doc, err)
		}
		j, err := yaml.YAMLToJSONStrict(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: document %d: %w", s.Path, doc, err)
		}
		if string(bytes.TrimSpace(j)) == "null" {
			continue // empty document
		}
		loc := fmt.Sprintf("%s: document %d", s.Path, doc)
		var head struct {
			APIVersion string            `json:"apiVersion"`
			Kind       string            `json:"kind"`
			Items      []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(j, &head); err != nil {
			return nil, fmt.Errorf("%s: not a Kubernetes object: %w", loc, err)
		}
		if head.APIVersion == "" || head.Kind == "" {
			return nil, fmt.Errorf("%s: missing apiVersion or kind", loc)
		}
		if head.APIVersion != "v1" || head.Kind != "List" {
			objs = append(objs, object{loc: loc, json: j})
			continue
		}
		for i, item := range head.Items {
			objs = append(objs, object{loc: fmt.Sprintf("%s item %d", loc, i), json: item})
		}
	}
}
