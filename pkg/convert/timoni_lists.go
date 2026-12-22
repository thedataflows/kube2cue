package convert

import (
	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/token"
)

func editableValues(settings []setting) *ast.StructLit {
	return tree(settings, func(s setting) ast.Expr {
		if s.typ == "helm" {
			return helmDefaults(concrete(s))
		}
		return defaultValue(concrete(s), ast.NewIdent(s.typ))
	})
}

func timoniDecls(decls []ast.Decl) []ast.Decl {
	out := []ast.Decl{decls[0]}
	for _, d := range decls[1:] {
		f := d.(*ast.Field)
		out = append(out, &ast.Field{Label: f.Label, Value: withoutListDefaults(f.Value)})
	}
	return out
}

func withoutListDefaults(x ast.Expr) ast.Expr {
	switch v := x.(type) {
	case *ast.StructLit:
		out := ast.NewStruct()
		for _, d := range v.Elts {
			if f, ok := d.(*ast.Field); ok {
				d = &ast.Field{Label: f.Label, Value: withoutListDefaults(f.Value)}
			}
			out.Elts = append(out.Elts, d)
		}
		return out
	case *ast.BinaryExpr:
		if def, ok := v.X.(*ast.UnaryExpr); ok && v.Op == token.OR && def.Op == token.MUL {
			if _, ok := def.X.(*ast.ListLit); ok {
				return v.Y
			}
		}
	}
	return x
}
