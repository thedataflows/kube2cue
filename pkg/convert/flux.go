package convert

import (
	"bufio"
	"io"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/token"
	cuejson "cuelang.org/go/encoding/json"
	utilyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// helmSettings collects references first, then visits each ConfigMap key once.
// A release can precede its ConfigMap, and several releases can share it.
func (o Options) helmSettings(objects []ast.Expr) []setting {
	type source struct{ namespace, name, key string }
	refs, targets := map[source]bool{}, map[source]bool{}
	for _, obj := range objects {
		if str(get(obj, "apiVersion")) != "helm.toolkit.fluxcd.io/v2" || str(get(obj, "kind")) != "HelmRelease" {
			continue
		}
		from, _ := get(obj, "spec", "valuesFrom").(*ast.ListLit)
		if from == nil {
			continue
		}
		ns := str(get(obj, "metadata", "namespace"))
		for _, entry := range from.Elts {
			name := str(get(entry, "name"))
			if str(get(entry, "kind")) != "ConfigMap" || name == "" {
				continue
			}
			key := "values.yaml"
			if k := get(entry, "valuesKey"); k != nil {
				key = str(k)
			}
			if target := get(entry, "targetPath"); target != nil && !equal(target, ast.NewString("")) {
				targets[source{ns, name, key}] = true
				continue
			}
			refs[source{ns, name, key}] = true
		}
	}
	var out []setting
	for i, obj := range objects {
		if str(get(obj, "apiVersion")) != "v1" || str(get(obj, "kind")) != "ConfigMap" {
			continue
		}
		data, _ := get(obj, "data").(*ast.StructLit)
		if data == nil {
			continue
		}
		ns, name := str(get(obj, "metadata", "namespace")), str(get(obj, "metadata", "name"))
		for _, d := range data.Elts {
			f := d.(*ast.Field)
			key, _, _ := ast.LabelName(f.Label)
			// Quoted labels cannot shadow yaml.Marshal or values.
			if key == "yaml" || key == "values" {
				f.Label = ast.NewString(key)
			}
			if s := (source{ns, name, key}); !refs[s] || targets[s] {
				continue
			}
			x, err := cuejson.Extract(key, helmJSON(str(f.Value)))
			values, ok := x.(*ast.StructLit)
			if err != nil || !ok {
				continue
			}
			path := []string{"helm", ns, name, key}
			complete := ref(path)
			if !o.OutputEmptyValues {
				fixed := takeEmptyValues(values)
				if len(values.Elts) == 0 {
					continue // Keep the original string if nothing is editable.
				}
				if len(fixed.Elts) != 0 {
					complete = ast.NewBinExpr(token.AND, complete, fixed)
				}
			}
			f.Value = ast.NewCall(ast.NewSel(ast.NewIdent("yaml"), "Marshal"), complete)
			out = append(out, setting{path: path, typ: "helm", value: values,
				target: cue.MakePath(cue.Index(i), cue.Str("data"), cue.Str(key))})
		}
	}
	return out
}

// takeEmptyValues moves empty defaults out of the editable map. Lists stay intact.
func takeEmptyValues(values *ast.StructLit) *ast.StructLit {
	fixed := ast.NewStruct()
	editable := values.Elts[:0]
	for _, d := range values.Elts {
		f := d.(*ast.Field)
		switch v := f.Value.(type) {
		case *ast.StructLit:
			child := takeEmptyValues(v)
			if len(child.Elts) != 0 || len(v.Elts) == 0 {
				fixed.Elts = append(fixed.Elts, &ast.Field{Label: f.Label, Value: child})
			}
			if len(v.Elts) == 0 {
				continue
			}
		case *ast.ListLit:
			if len(v.Elts) == 0 {
				fixed.Elts = append(fixed.Elts, f)
				continue
			}
		case *ast.BasicLit:
			if v.Kind == token.NULL || v.Kind == token.STRING && str(v) == "" {
				fixed.Elts = append(fixed.Elts, f)
				continue
			}
		}
		editable = append(editable, f)
	}
	values.Elts = editable
	return fixed
}

// helmJSON accepts a single document under the same YAML rules as Kubernetes.
func helmJSON(text string) []byte {
	r := utilyaml.NewYAMLReader(bufio.NewReader(strings.NewReader(text)))
	doc, err := r.Read()
	if err != nil {
		return nil
	}
	if _, err := r.Read(); err != io.EOF {
		return nil
	}
	b, err := yaml.YAMLToJSONStrict(doc)
	if err != nil {
		return nil
	}
	return b
}

// helmDefaults keeps maps open to partial edits. Lists are replaced as a unit.
func helmDefaults(x ast.Expr) ast.Expr {
	literal := x
	if unary, ok := x.(*ast.UnaryExpr); ok {
		literal = unary.X // The sign is separate from the numeric literal.
	}
	switch v := literal.(type) {
	case *ast.StructLit:
		out := ast.NewStruct()
		for _, d := range v.Elts {
			f := d.(*ast.Field)
			// Let format.Simplify unquote labels that cannot shadow a type.
			key, _, _ := ast.LabelName(f.Label)
			out.Elts = append(out.Elts, &ast.Field{Label: ast.NewString(key), Value: helmDefaults(f.Value)})
		}
		if len(v.Elts) == 0 {
			out.Elts = append(out.Elts, &ast.Ellipsis{})
		}
		return out
	case *ast.ListLit:
		return defaultValue(x, ast.NewList(&ast.Ellipsis{}))
	case *ast.BasicLit:
		switch v.Kind {
		case token.STRING:
			return defaultValue(x, ast.NewIdent("string"))
		case token.TRUE, token.FALSE:
			return defaultValue(x, ast.NewIdent("bool"))
		case token.NULL:
			return defaultValue(x, ast.NewIdent("_"))
		case token.INT:
			return defaultValue(x, ast.NewIdent("int"))
		}
	}
	return defaultValue(x, ast.NewIdent("number"))
}

func (m model) withImports(decls []ast.Decl) []ast.Decl {
	if field(m.values, "helm") == nil {
		return decls
	}
	imp := &ast.ImportDecl{Specs: []*ast.ImportSpec{ast.NewImport(nil, "encoding/yaml")}}
	return append([]ast.Decl{imp}, decls...)
}
