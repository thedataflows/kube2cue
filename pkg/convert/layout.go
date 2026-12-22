package convert

import (
	"fmt"
	"strings"

	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/format"
)

const moduleMetadata = `module: "kube2cue.local/module"
language: version: "v0.18.0"
`

func byteCount(files map[string][]byte) int {
	var n int
	for _, data := range files {
		n += len(data)
	}
	return n
}

func (m model) render() (map[string][]byte, error) {
	if !m.timoni && (m.layout == "" || m.layout == "single") {
		b, err := standard(m)
		return map[string][]byte{"resources.cue": b}, err
	}

	if m.timoni {
		m.decls = timoniDecls(m.decls)
	}
	perObject := m.layout == "per-object"
	parts := map[string][]ast.Decl{"resources.cue": m.withImports(m.decls)}
	if m.layout != "" {
		var err error
		parts, err = resourceParts(m, perObject)
		if err != nil {
			return nil, err
		}
	}

	files := map[string][]byte{}
	if m.timoni || perObject {
		files["cue.mod/module.cue"] = []byte(moduleMetadata)
	}
	if m.timoni {
		files["timoni.cue"] = []byte(timoniWorkflow)
		values := tree(m.settings, func(s setting) ast.Expr { return timoniDefault(concrete(s)) })
		parts["values.cue"] = []ast.Decl{&ast.Field{Label: ast.NewIdent("values"), Value: values}}
		parts["config.cue"] = []ast.Decl{&ast.Field{Label: ast.NewIdent("#Config"), Value: timoniConfig(m)}}
		if m.layout != "" {
			// Validate merged Timoni overrides, including nested Helm fields.
			instance := ast.NewStruct("instance", ast.NewStruct("config", ast.NewIdent("#Config")))
			parts["config.cue"] = append(parts["config.cue"], &ast.Field{Label: ast.NewIdent("timoni"), Value: instance})
		}
	} else {
		parts["config.cue"] = []ast.Decl{
			&ast.Field{Label: ast.NewIdent("#Config"), Value: m.values},
			&ast.Field{Label: ast.NewIdent("values"), Value: ast.NewIdent("#Config")},
		}
	}
	for name, decls := range parts {
		pkg := "main"
		if strings.HasPrefix(name, "definitions/") {
			pkg = "definitions"
		}
		b, err := formatPackage(pkg, decls...)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		files[name] = b
	}
	return files, nil
}

func formatPackage(pkg string, decls ...ast.Decl) ([]byte, error) {
	f := &ast.File{Decls: append([]ast.Decl{&ast.Package{Name: ast.NewIdent(pkg)}}, decls...)}
	return format.Node(f, format.Simplify())
}
