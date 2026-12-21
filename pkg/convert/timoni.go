package convert

import (
	"encoding/json"
	"fmt"
	"path"

	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/format"
	"cuelang.org/go/cue/load"
)

const timoniModule = `module: "kube2cue.local/module"
language: version: "v0.18.0"
`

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

// generateTimoni writes m as a Timoni module: metadata, the workflow,
// concrete default values, the values schema and the resources.
func generateTimoni(m model) (map[string][]byte, error) {
	for i, o := range m.objects {
		var x struct{ Items []json.RawMessage }
		if json.Unmarshal(o, &x) == nil && x.Items != nil {
			return nil, fmt.Errorf("%s: Timoni replaces an object that has an items list with its items; remove items or use the standard output", m.locs[i])
		}
	}
	files := map[string][]byte{
		"cue.mod/module.cue": []byte(timoniModule),
		"timoni.cue":         []byte(timoniWorkflow),
	}
	config := tree(m.settings, func(s setting) ast.Expr {
		if s.typ == "helm" {
			return nil
		}
		return ast.NewIdent(s.typ)
	})
	// A shared definition can replace any parent below helm.
	if helm := field(m.values, "helm"); helm != nil {
		config.Elts = append(config.Elts, helm)
	}
	parts := map[string][]ast.Decl{
		"values.cue":    {&ast.Field{Label: ast.NewIdent("values"), Value: tree(m.settings, concrete)}},
		"config.cue":    {&ast.Field{Label: ast.NewIdent("#Config"), Value: config}},
		"resources.cue": m.withImports(m.decls),
	}
	for name, decls := range parts {
		f := &ast.File{Decls: append([]ast.Decl{&ast.Package{Name: ast.NewIdent("main")}}, decls...)}
		b, err := format.Node(f, format.Simplify())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		files[name] = b
	}
	if err := verifyTimoni(files, m); err != nil {
		return nil, fmt.Errorf("verify generated Timoni module: %w", err)
	}
	return files, nil
}

// verifyTimoni loads the module in memory with instance tags, as
// `timoni build demo -n prod` does. User values replace the concrete
// defaults in Timoni, so values.cue is swapped for overridable defaults.
func verifyTimoni(files map[string][]byte, m model) error {
	const dir = "/kube2cue/module"
	overlay := map[string]load.Source{}
	for name, b := range files {
		overlay[path.Join(dir, name)] = load.FromBytes(b)
	}
	b, err := format.Node(&ast.File{Decls: []ast.Decl{&ast.Package{Name: ast.NewIdent("main")}, &ast.Field{Label: ast.NewIdent("values"), Value: m.values}}})
	if err != nil {
		return err
	}
	overlay[path.Join(dir, "values.cue")] = load.FromBytes(b)
	// verify reads `resources`; make it the list Timoni applies.
	overlay[path.Join(dir, "kube2cue_verify.cue")] = load.FromString("package main\nresources: timoni.apply.app\n")
	cfg := &load.Config{Dir: dir, Overlay: overlay, Tags: []string{"name=demo", "namespace=prod"}}
	v := cuecontext.New().BuildInstance(load.Instances([]string{"."}, cfg)[0])
	if v.Err() != nil {
		return v.Err()
	}
	return verify(v, m)
}
