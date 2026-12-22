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

type objectID struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
}

// Generate converts the Kubernetes objects in sources to CUE files keyed by
// relative path. The standard target writes only "resources.cue"; the
// Timoni target writes a module directory.
func Generate(sources []Source, timoni bool) (map[string][]byte, error) {
	return GenerateLayout(sources, timoni, "")
}

// GenerateLayout selects single, structured or per-object output. An empty
// layout keeps the target default: one CUE file or a five-file Timoni module.
func GenerateLayout(sources []Source, timoni bool, layout string) (map[string][]byte, error) {
	return Options{Timoni: timoni, Layout: layout}.Generate(sources)
}

// Options selects the output target, layout and editable defaults.
type Options struct {
	Timoni            bool
	Layout            string // Empty uses the target default, as in GenerateLayout.
	OutputEmptyValues bool   // Include explicit nulls, empty strings, lists and maps.
}

// Generate converts sources to files keyed by relative path.
func (o Options) Generate(sources []Source) (map[string][]byte, error) {
	switch o.Layout {
	case "", "structured", "per-object":
	case "single":
		if o.Timoni {
			return nil, errors.New("--layout=single is incompatible with --timoni")
		}
	default:
		return nil, fmt.Errorf("unsupported layout %q", o.Layout)
	}
	m, err := o.analyze(sources)
	if err != nil {
		return nil, err
	}
	m.timoni, m.layout = o.Timoni, o.Layout
	if o.Timoni {
		if err := checkTimoniObjects(m); err != nil {
			return nil, err
		}
	}
	if err := simplify(&m); err != nil {
		return nil, err
	}
	return m.files, nil
}

// standard formats m as one CUE file with values and resources.
func standard(m model) ([]byte, error) {
	values := &ast.Field{Label: ast.NewIdent("values"), Value: m.values}
	f := &ast.File{Decls: m.withImports(append([]ast.Decl{values}, m.decls...))}
	return format.Node(f, format.Simplify())
}

// parseAll decodes all sources in order and rejects empty input.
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
	return objs, nil
}

// objectIDs rejects named objects with the same API group, kind,
// supplied namespace and name. Unnamed objects stay distinct by position.
func objectIDs(objs []object) ([]objectID, error) {
	ids := make([]objectID, len(objs))
	seen := map[[4]string]string{}
	for i, o := range objs {
		id := &ids[i]
		if err := json.Unmarshal(o.json, id); err != nil {
			return nil, fmt.Errorf("%s: %w", o.loc, err)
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
			return nil, fmt.Errorf("%s: duplicate %s %q, first defined at %s", o.loc, id.Kind, id.Metadata.Name, prev)
		}
		seen[key] = o.loc
	}
	return ids, nil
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
		apiVersion, kind, err := typeMeta(loc, j)
		if err != nil {
			return nil, err
		}
		if apiVersion != "v1" || kind != "List" {
			objs = append(objs, object{loc: loc, json: j})
			continue
		}
		var list struct {
			Items []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(j, &list); err != nil {
			return nil, fmt.Errorf("%s: items must be a list: %w", loc, err)
		}
		for i, item := range list.Items {
			at := fmt.Sprintf("%s item %d", loc, i)
			if _, _, err := typeMeta(at, item); err != nil {
				return nil, err
			}
			objs = append(objs, object{loc: at, json: item})
		}
	}
}

func typeMeta(loc string, j []byte) (string, string, error) {
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if err := json.Unmarshal(j, &head); err != nil {
		return "", "", fmt.Errorf("%s: not a Kubernetes object: %w", loc, err)
	}
	if head.APIVersion == "" || head.Kind == "" {
		return "", "", fmt.Errorf("%s: missing apiVersion or kind", loc)
	}
	return head.APIVersion, head.Kind, nil
}
