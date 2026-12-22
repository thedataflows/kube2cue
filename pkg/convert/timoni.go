package convert

import (
	"encoding/json"
	"fmt"

	"cuelang.org/go/cue/ast"
)

const timoniWorkflow = `package main

// Timoni merges user-supplied values with the defaults in values.cue.
values: #Config

timoni: {
	apiVersion: "v1alpha1"
	// The instance name and namespace identify the instance only.
	// Resources keep their rendered names and namespaces.
	instance: {
		metadata: {
			name:      string @tag(name)
			namespace: string @tag(namespace)
		}
		config: values
	}
	apply: app: resources
}
`

func checkTimoniObjects(m model) error {
	for i, o := range m.objects {
		var x struct{ Items []json.RawMessage }
		if json.Unmarshal(o, &x) == nil && x.Items != nil {
			return fmt.Errorf("%s: Timoni replaces an object that has an items list with its items; remove items or use the standard output", m.locs[i])
		}
	}
	return nil
}

// Timoni merges lists by index. Let an override replace the whole list instead.
// #Config still requires a list after the merge.
func timoniDefault(x ast.Expr) ast.Expr {
	switch v := x.(type) {
	case *ast.StructLit:
		out := ast.NewStruct()
		for _, d := range v.Elts {
			f := d.(*ast.Field)
			out.Elts = append(out.Elts, &ast.Field{Label: f.Label, Value: timoniDefault(f.Value)})
		}
		return out
	case *ast.ListLit:
		return defaultValue(v, ast.NewIdent("_"))
	}
	return x
}

// Timoni merges overrides into concrete values before applying this schema.
func timoniConfig(m model) *ast.StructLit {
	config := tree(m.settings, func(s setting) ast.Expr {
		if s.typ == "helm" {
			return nil
		}
		return ast.NewIdent(s.typ)
	})
	// A shared definition can replace any parent below helm.
	if helm := field(m.values, "helm"); helm != nil {
		config.Elts = append(config.Elts, &ast.Field{Label: helm.Label, Value: withoutListDefaults(helm.Value)})
	}
	return config
}
