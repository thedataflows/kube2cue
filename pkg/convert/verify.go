package convert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"path"
	"slices"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/load"
)

// verifyFiles loads the formatted package with its imports before publication.
func (m model) verifyFiles(files map[string][]byte) error {
	ctx := cuecontext.New()
	if len(files) == 1 {
		return verify(ctx.CompileBytes(files["resources.cue"]), m)
	}
	const dir = "/kube2cue/module"
	cfg := &load.Config{Dir: dir, Overlay: map[string]load.Source{}}
	for name, b := range files {
		cfg.Overlay[path.Join(dir, name)] = load.FromBytes(b)
	}
	build := func() cue.Value {
		return ctx.BuildInstance(load.Instances([]string{"."}, cfg)[0])
	}
	if m.timoni {
		cfg.Tags = []string{"name=demo", "namespace=prod"}
		// Check the shipped concrete values first. Timoni replaces them when
		// merging overrides, so use overridable defaults for isolated edits.
		want, err := m.reference()
		if err != nil {
			return err
		}
		if err := m.same(build(), want); err != nil {
			return fmt.Errorf("verify Timoni defaults: %w", err)
		}
		if len(m.settings) == 0 {
			return nil
		}
		b, err := formatPackage("main", &ast.Field{Label: ast.NewIdent("values"), Value: editableValues(m.settings)})
		if err != nil {
			return err
		}
		cfg.Overlay[path.Join(dir, "values.cue")] = load.FromBytes(b)
	}
	return verify(build(), m)
}

// verify checks that v exports the D3 objects as `resources` and that each
// setting changes only its target field. Errors name field paths, not values.
func verify(v cue.Value, m model) error {
	want, err := m.reference()
	if err != nil {
		return err
	}
	if err := m.same(v, want); err != nil {
		return fmt.Errorf("defaults: %w", err)
	}
	for _, s := range m.settings {
		sels := []cue.Selector{cue.Str("values")}
		for _, p := range s.path {
			sels = append(sels, cue.Str(p))
		}
		want, err := m.reference()
		if err != nil {
			return err
		}
		target := s.target.Selectors()
		if s.typ == "helm" {
			// The resource also contains fixed defaults that cannot be edited.
			visible, err := v.LookupPath(cue.MakePath(sels...)).MarshalJSON()
			if err != nil {
				return fmt.Errorf("setting values.%s: %w", strings.Join(s.path, "."), err)
			}
			path, alt := helmEdit(number(visible))
			sels = append(sels, path...)
			target = append(target, path...)
			s.alt = alt
		}
		alt, err := json.Marshal(s.alt)
		if err != nil {
			return err
		}
		set(want, cue.MakePath(target...), number(alt))
		if err := m.same(v.FillPath(cue.MakePath(sels...), s.alt), want); err != nil {
			return fmt.Errorf("setting values.%s: %w", strings.Join(s.path, "."), err)
		}
	}
	return nil
}

// reference decodes the D3 objects, keeping numbers exact.
func (m model) reference() ([]any, error) {
	out := make([]any, len(m.objects))
	for i, o := range m.objects {
		out[i] = number(o)
		if out[i] == nil {
			return nil, fmt.Errorf("object %d: invalid JSON", i)
		}
	}
	return out, m.decodeHelm(out)
}

func helmData(objects []any, s setting) map[string]any {
	obj, _ := objects[s.target.Selectors()[0].Index()].(map[string]any)
	data, _ := obj["data"].(map[string]any)
	return data
}

// decodeHelm normalizes only the string fields changed by yaml.Marshal.
func (m model) decodeHelm(objects []any) error {
	for _, s := range m.settings {
		if s.typ != "helm" {
			continue
		}
		data, key := helmData(objects, s), s.path[3]
		text, _ := data[key].(string)
		values, ok := number(helmJSON(text)).(map[string]any)
		if !ok {
			return fmt.Errorf("resources%s: expected a YAML map in a string", s.target)
		}
		data[key] = values
	}
	return nil
}

// helmEdit picks one leaf per source, so verification does not rebuild the
// entire output for each field of a large values document.
func helmEdit(v any) ([]cue.Selector, any) {
	var path []cue.Selector
	for {
		switch x := v.(type) {
		case map[string]any:
			if len(x) == 0 {
				return append(path, cue.Str("example")), true
			}
			k := slices.Sorted(maps.Keys(x))[0]
			path = append(path, cue.Str(k))
			v = x[k]
		case []any:
			if len(x) == 0 {
				return path, []any{true}
			}
			return path, []any{}
		case string:
			return path, x + "-changed"
		case json.Number:
			if x == "1" {
				return path, 2
			}
			return path, 1
		case bool:
			return path, !x
		default:
			return path, true
		}
	}
}

// number decodes JSON with json.Number so integer and float stay distinct.
func number(b []byte) any {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	return v
}

// same compares the exported list with want field by field.
func (m model) same(v cue.Value, want []any) error {
	if err := v.Validate(); err != nil {
		return err
	}
	list := "resources"
	if m.timoni {
		list = "timoni.apply.app"
	}
	b, err := v.LookupPath(cue.ParsePath(list)).MarshalJSON()
	if err != nil {
		return fmt.Errorf("export resources: %w", err)
	}
	got, _ := number(b).([]any)
	if len(got) != len(want) {
		return fmt.Errorf("got %d resources, want %d", len(got), len(want))
	}
	if err := m.decodeHelm(got); err != nil {
		return err
	}
	for i := range want {
		if p := diff(got[i], want[i], fmt.Sprintf("resources[%d]", i)); p != "" {
			return fmt.Errorf("%s differs from input", p)
		}
	}
	return nil
}

// diff returns the first path where got and want differ, or "".
func diff(got, want any, path string) string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok || len(g) != len(w) {
			return path
		}
		for _, k := range slices.Sorted(maps.Keys(w)) {
			if _, ok := g[k]; !ok {
				return path + "." + k
			}
			if p := diff(g[k], w[k], path+"."+k); p != "" {
				return p
			}
		}
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return path
		}
		for i := range w {
			if p := diff(g[i], w[i], fmt.Sprintf("%s[%d]", path, i)); p != "" {
				return p
			}
		}
	case json.Number:
		g, ok := got.(json.Number)
		if !ok {
			return path
		}
		if g == w {
			return ""
		}
		a, aok := new(big.Rat).SetString(w.String())
		b, bok := new(big.Rat).SetString(g.String())
		if !aok || !bok || a.Cmp(b) != 0 {
			return path
		}
	default:
		if got != want {
			return path
		}
	}
	return ""
}

// set writes v at path p inside the decoded resources list.
func set(list []any, p cue.Path, v any) {
	var x any = list
	sels := p.Selectors()
	for i, s := range sels {
		last := i == len(sels)-1
		if s.Type() == cue.IndexLabel {
			l := x.([]any)
			if last {
				l[s.Index()] = v
				return
			}
			x = l[s.Index()]
			continue
		}
		m := x.(map[string]any)
		if last {
			m[s.Unquoted()] = v
			return
		}
		x = m[s.Unquoted()]
	}
}
