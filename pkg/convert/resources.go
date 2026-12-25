package convert

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/token"
)

func resourceParts(m model, perObject bool) (map[string][]ast.Decl, error) {
	parts := map[string][]ast.Decl{}
	var stems []string
	var fields map[string]string
	yaml := map[int]bool{}
	helpers := slices.Clone(m.decls[1:])
	if perObject {
		var err error
		stems, err = instanceStems(m.ids)
		if err != nil {
			return nil, err
		}
		fields = instanceFields(stems)
		for _, s := range m.settings {
			if s.typ == "helm" {
				yaml[s.target.Selectors()[0].Index()] = true
			}
		}
		parts["resources.cue"] = helpers
	} else {
		parts["definitions.cue"] = helpers
	}

	defs := resourceDefinitions(parts, m.ids, perObject)
	objects := m.decls[0].(*ast.Field).Value.(*ast.ListLit)
	resources := ast.NewList()
	for i, obj := range objects.Elts {
		id := m.ids[i]
		if id.Kind == "" || id.APIVersion == "" {
			return nil, fmt.Errorf("%s: missing apiVersion or kind", m.locs[i])
		}
		// Keep local let clauses and setting references in the instance.
		body := ast.NewStruct()
		api, kind := field(obj, "apiVersion"), field(obj, "kind")
		for _, d := range obj.(*ast.StructLit).Elts {
			if d != api && d != kind {
				body.Elts = append(body.Elts, d)
			}
		}
		name := defs[[2]string{id.Kind, id.APIVersion}]
		if !perObject {
			resources.Elts = append(resources.Elts, ast.NewBinExpr(token.AND, ast.NewIdent(name), body))
			continue
		}
		imports := &ast.ImportDecl{Specs: []*ast.ImportSpec{ast.NewImport(nil, "kube2cue.local/module/definitions")}}
		if yaml[i] {
			imports.Specs = append(imports.Specs, ast.NewImport(nil, "encoding/yaml"))
		}
		hidden := fields[stems[i]]
		ref := ast.NewSel(ast.NewIdent("definitions"), name)
		instance := &ast.Field{Label: ast.NewIdent(hidden), Value: ast.NewBinExpr(token.AND, ref, body)}
		parts[stems[i]+".cue"] = []ast.Decl{imports, instance}
		resources.Elts = append(resources.Elts, ast.NewIdent(hidden))
	}
	decls := append(parts["resources.cue"], &ast.Field{Label: ast.NewIdent("resources"), Value: resources})
	if !perObject {
		decls = m.withImports(decls)
	}
	parts["resources.cue"] = decls
	return parts, nil
}

func resourceDefinitions(parts map[string][]ast.Decl, ids []objectID, perObject bool) map[[2]string]string {
	apis := map[string]map[string]bool{}
	for _, id := range ids {
		if apis[id.Kind] == nil {
			apis[id.Kind] = map[string]bool{}
		}
		apis[id.Kind][id.APIVersion] = true
	}
	used := slices.Clone(parts["definitions.cue"])
	names := map[[2]string]string{}
	for _, kind := range slices.Sorted(maps.Keys(apis)) {
		file := "definitions.cue"
		if perObject {
			file = "definitions/" + strings.ToLower(kind) + ".cue"
		}
		for _, api := range slices.Sorted(maps.Keys(apis[kind])) {
			base := kind
			if len(apis[kind]) > 1 {
				base += "_" + strings.Join(words.FindAllString(api, -1), "_")
			}
			name := defName(used, ast.NewString(base))
			names[[2]string{kind, api}] = name
			decl := &ast.Field{Label: ast.NewIdent(name), Value: resourceSchema(kind, api)}
			used = append(used, decl)
			parts[file] = append(parts[file], decl)
		}
	}
	return names
}

// Constrain Kubernetes identity, but leave the resource and metadata open.
func resourceSchema(kind, api string) ast.Expr {
	text := ast.NewBinExpr(token.OR, ast.NewIdent("string"), ast.NewNull())
	metadata := ast.NewStruct("name", token.OPTION, text, "namespace", token.OPTION, text, &ast.Ellipsis{})
	return ast.NewStruct("apiVersion", ast.NewString(api), "kind", ast.NewString(kind),
		"metadata", token.OPTION, ast.NewBinExpr(token.OR, metadata, ast.NewNull()), &ast.Ellipsis{})
}

var words = regexp.MustCompile(`[A-Za-z0-9]+`)

// Resolve camel case collisions by filename, independently of render order.
func instanceFields(stems []string) map[string]string {
	fields := map[string]string{}
	count := map[string]int{}
	for _, stem := range slices.Sorted(slices.Values(stems)) {
		parts := words.FindAllString(stem, -1)
		for j, word := range parts[1:] {
			parts[j+1] = strings.ToUpper(word[:1]) + word[1:]
		}
		name := "_" + strings.Join(parts, "")
		count[name]++
		if n := count[name]; n > 1 {
			name += "_" + strconv.Itoa(n)
		}
		fields[stem] = name
	}
	return fields
}

var (
	fileComponent  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	unsafeNameChar = regexp.MustCompile(`[^A-Za-z0-9._-]`)
)

const fileNameLimit = 255

func cueSkips(stem string) bool {
	return strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, "_tool")
}

func instanceStems(ids []objectID) ([]string, error) {
	stems := make([]string, len(ids))
	byName := map[string]int{}
	byNamespace := map[[2]string]int{}
	for i, id := range ids {
		name := id.Metadata.Name
		if name == "" {
			name = strconv.Itoa(i + 1)
		}
		group, version, grouped := strings.Cut(id.APIVersion, "/")
		kind := strings.ToLower(id.Kind)
		if !fileComponent.MatchString(id.Kind) || strings.ContainsAny(name, `/\`) ||
			id.Metadata.Namespace != "" && !fileComponent.MatchString(id.Metadata.Namespace) ||
			!fileComponent.MatchString(group) || grouped && !fileComponent.MatchString(version) {
			return nil, fmt.Errorf("resource %d: unsafe filename component for %q", i+1, kind+"."+name+".cue")
		}
		if cueSkips(kind) {
			return nil, fmt.Errorf("CUE ignores definitions/%s.cue in normal packages", kind)
		}
		base := kind + "." + unsafeNameChar.ReplaceAllLiteralString(name, "_")
		stems[i] = base
		byName[base]++
		byNamespace[[2]string{base, id.Metadata.Namespace}]++
	}
	seen := map[string]bool{}
	for i, base := range stems {
		ns := ids[i].Metadata.Namespace
		if byName[base] > 1 && ns != "" {
			stems[i] += "-" + ns
		}
		if byNamespace[[2]string{base, ns}] > 1 {
			if group, _, ok := strings.Cut(ids[i].APIVersion, "/"); ok {
				stems[i] += "-" + group
			}
		}
		if cueSkips(stems[i]) {
			return nil, fmt.Errorf("CUE ignores %s.cue in normal packages", stems[i])
		}
		if len(stems[i])+len(".cue") > fileNameLimit {
			return nil, fmt.Errorf("resource %d: %s.cue has %d bytes, over the %d-byte filename limit; use --layout=structured", i+1, stems[i], len(stems[i])+len(".cue"), fileNameLimit)
		}
		if seen[stems[i]] {
			return nil, fmt.Errorf("filename collision: %s.cue", stems[i])
		}
		seen[stems[i]] = true
	}
	return stems, nil
}
