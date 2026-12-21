package convert

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"cuelang.org/go/cue"
)

// verify checks that v exports the D3 objects as `resources` and that each
// setting changes only its target field. Errors name field paths, not values.
func verify(v cue.Value, m model) error {
	want, err := reference(m.objects)
	if err != nil {
		return err
	}
	if err := same(v, want); err != nil {
		return fmt.Errorf("defaults: %w", err)
	}
	for _, s := range m.settings {
		sels := []cue.Selector{cue.Str("values")}
		for _, p := range s.path {
			sels = append(sels, cue.Str(p))
		}
		want, err := reference(m.objects)
		if err != nil {
			return err
		}
		alt, err := json.Marshal(s.alt)
		if err != nil {
			return err
		}
		set(want, s.target, number(alt))
		if err := same(v.FillPath(cue.MakePath(sels...), s.alt), want); err != nil {
			return fmt.Errorf("setting values.%s: %w", strings.Join(s.path, "."), err)
		}
	}
	return nil
}

// reference decodes the D3 objects, keeping numbers exact.
func reference(objects [][]byte) ([]any, error) {
	out := make([]any, len(objects))
	for i, o := range objects {
		out[i] = number(o)
		if out[i] == nil {
			return nil, fmt.Errorf("object %d: invalid JSON", i)
		}
	}
	return out, nil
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

// same exports v.resources and compares it with want field by field.
func same(v cue.Value, want []any) error {
	b, err := v.LookupPath(cue.ParsePath("resources")).MarshalJSON()
	if err != nil {
		return fmt.Errorf("export resources: %w", err)
	}
	got, _ := number(b).([]any)
	if len(got) != len(want) {
		return fmt.Errorf("got %d resources, want %d", len(got), len(want))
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
