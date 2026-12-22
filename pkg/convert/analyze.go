package convert

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/format"
	"cuelang.org/go/cue/literal"
	"cuelang.org/go/cue/token"
	cuejson "cuelang.org/go/encoding/json"
)

// model is the analyzed conversion shared by both output targets.
type model struct {
	objects  [][]byte       // D3 reference JSON, in order
	ids      []objectID     // identities before simplification
	locs     []string       // input location per object, parallel to objects
	settings []setting      // editable settings, in source order
	values   *ast.StructLit // editable defaults, including shared definitions
	decls    []ast.Decl     // helpers plus `resources: [...]`; refers to settings as values.<path>
	timoni   bool
	layout   string
	files    map[string][]byte // last verified output
}

// setting is one typed value under `values` and the single resource field it controls.
type setting struct {
	path   []string // under values, e.g. {"deployment", "web", "replicas"}
	typ    string   // CUE scalar type, or "helm" for a YAML map
	value  any      // rendered default
	alt    any      // a different valid value, for the change check
	target cue.Path // field inside resources that must follow the setting
}

// analyze decodes sources and exposes workload and Helm settings.
func (o Options) analyze(sources []Source) (model, error) {
	objs, err := parseAll(sources)
	if err != nil {
		return model{}, err
	}
	ids, err := objectIDs(objs)
	if err != nil {
		return model{}, err
	}
	m := model{ids: ids}
	list := make([]ast.Expr, 0, len(objs))
	names := map[[2]string]int{} // kind and name
	unnamed := map[objectID]int{}
	for i, o := range objs {
		x, err := cuejson.Extract(o.loc, o.json)
		if err != nil {
			return model{}, fmt.Errorf("%s: %w", o.loc, err)
		}
		m.objects = append(m.objects, o.json)
		m.locs = append(m.locs, o.loc)
		list = append(list, x)
		names[[2]string{ids[i].Kind, ids[i].Metadata.Name}]++
		if ids[i].Metadata.Name == "" {
			unnamed[ids[i]]++
		}
	}
	for i, x := range list {
		id := ids[i]
		name := id.Metadata.Name
		byNamespace := names[[2]string{id.Kind, name}] > 1
		if unnamed[id] > 1 {
			name = fmt.Sprintf("@%d", i+1) // Render position, not a Kubernetes name.
		}
		m.settings = append(m.settings, o.workloadSettings(i, x, name, byNamespace)...)
	}
	m.settings = append(m.settings, o.helmSettings(list)...)
	if err := checkSettingPaths(m.settings); err != nil {
		return model{}, err
	}
	m.values = tree(m.settings, func(s setting) ast.Expr {
		if s.typ == "helm" {
			return helmDefaults(concrete(s))
		}
		return defaultValue(concrete(s), ast.NewIdent(s.typ))
	})
	m.decls = []ast.Decl{&ast.Field{Label: ast.NewIdent("resources"), Value: ast.NewList(list...)}}
	return m, nil
}

// workloadSettings replaces existing replicas and container images of
// Deployments and StatefulSets with references to settings. Settings live
// under values.<kind>.<name>, or values.<kind>.<namespace>.<name> when the
// same kind and name exist in several namespaces.
func (o Options) workloadSettings(i int, obj ast.Expr, name string, byNamespace bool) []setting {
	kind := str(get(obj, "kind"))
	if get(obj, "apiVersion") == nil || str(get(obj, "apiVersion")) != "apps/v1" || (kind != "Deployment" && kind != "StatefulSet") {
		return nil
	}
	base := []string{strings.ToLower(kind), name}
	if byNamespace {
		base = []string{base[0], str(get(obj, "metadata", "namespace")), name}
	}
	at := func(sel ...cue.Selector) cue.Path {
		return cue.MakePath(append([]cue.Selector{cue.Index(i)}, sel...)...)
	}
	var out []setting
	if f := field(get(obj, "spec"), "replicas"); f != nil {
		if lit, ok := f.Value.(*ast.BasicLit); ok && lit.Kind == token.INT {
			n, err := strconv.ParseInt(lit.Value, 0, 64)
			if err == nil {
				s := setting{path: append(base, "replicas"), typ: "int", value: n, alt: n + 1, target: at(cue.Str("spec"), cue.Str("replicas"))}
				f.Value = ref(s.path)
				out = append(out, s)
			}
		}
	}
	cs, _ := get(obj, "spec", "template", "spec", "containers").(*ast.ListLit)
	if cs == nil {
		return out
	}
	for j, c := range cs.Elts {
		f := field(c, "image")
		name := str(get(c, "name"))
		if f == nil || name == "" {
			continue
		}
		img := str(f.Value)
		if img == "" && (!o.OutputEmptyValues || !equal(f.Value, ast.NewString(""))) {
			continue
		}
		s := setting{
			path: append(append([]string{}, base...), "containers", name, "image"), typ: "string", value: img, alt: img + "-changed",
			target: at(cue.Str("spec"), cue.Str("template"), cue.Str("spec"), cue.Str("containers"), cue.Index(j), cue.Str("image")),
		}
		f.Value = ref(s.path)
		out = append(out, s)
	}
	return out
}

// simplify removes repeated structure. Inside each workload it binds identical
// selector and Pod labels; across resources it moves identical literal structs
// into definitions. Settings stay out of shared structure, so each workload
// keeps its own. Keep only smaller outputs that pass all verification checks.
func simplify(m *model) error {
	return simplifyWithVerifier(m, m.verifyFiles)
}

func simplifyWithVerifier(m *model, verifyFiles func(map[string][]byte) error) error {
	files, err := m.render()
	if err != nil {
		return err
	}
	if err := verifyFiles(files); err != nil {
		return fmt.Errorf("verify generated CUE: %w", err)
	}
	m.files = files
	keep := func(undo func()) bool {
		candidate, err := m.render()
		if err == nil && byteCount(candidate) < byteCount(m.files) && verifyFiles(candidate) == nil {
			m.files = candidate
			return true
		}
		undo() // keep the last verified form
		return false
	}
	list := m.decls[0].(*ast.Field).Value.(*ast.ListLit)
	size := byteCount(m.files)
	var apply, undo []func()
	for _, x := range list.Elts {
		obj, _ := x.(*ast.StructLit)
		sel := field(get(x, "spec", "selector"), "matchLabels")
		pod := field(get(x, "spec", "template", "metadata"), "labels")
		if obj == nil || sel == nil || pod == nil || !equal(sel.Value, pod.Value) {
			continue
		}
		elts, selV, podV := obj.Elts, sel.Value, pod.Value
		rewrite := func() {
			obj.Elts = append([]ast.Decl{&ast.LetClause{Ident: ast.NewIdent("selectorLabels"), Expr: selV}}, elts...)
			sel.Value, pod.Value = ast.NewIdent("selectorLabels"), ast.NewIdent("selectorLabels")
		}
		revert := func() { obj.Elts, sel.Value, pod.Value = elts, selV, podV }
		rewrite()
		candidate, err := m.render()
		if err != nil || byteCount(candidate) >= size {
			revert()
			continue
		}
		size = byteCount(candidate)
		apply, undo = append(apply, rewrite), append(undo, revert)
	}
	if len(apply) > 0 && !keep(func() {
		for _, revert := range undo {
			revert()
		}
	}) {
		for i, rewrite := range apply {
			rewrite()
			keep(undo[i])
		}
	}
	// Shared defaults are independent at each use, unlike references to other settings.
	roots := ast.NewList(list, get(m.values, "helm"))
	tried := map[string]bool{}
	for {
		fields := largestRepeat(roots, tried)
		if fields == nil {
			return nil
		}
		olds := make([]ast.Expr, len(fields))
		name := defName(m.decls, fields[0].Label)
		for i, f := range fields {
			olds[i], f.Value = f.Value, ast.NewIdent(name)
		}
		m.decls = append(m.decls, &ast.Field{Label: ast.NewIdent(name), Value: olds[0]})
		keep(func() {
			for i, f := range fields {
				f.Value = olds[i]
			}
			m.decls = m.decls[:len(m.decls)-1]
		})
	}
}

// largestRepeat returns the fields that hold the largest literal struct found
// at least twice, in source order, and marks it as tried.
func largestRepeat(list *ast.ListLit, tried map[string]bool) []*ast.Field {
	groups := map[string][]*ast.Field{}
	var order []string
	var walk func(x ast.Expr)
	walk = func(x ast.Expr) {
		switch x := x.(type) {
		case *ast.ListLit:
			for _, e := range x.Elts {
				walk(e)
			}
		case *ast.StructLit:
			for _, d := range x.Elts {
				f, ok := d.(*ast.Field)
				if !ok {
					continue
				}
				if s, ok := f.Value.(*ast.StructLit); ok && len(s.Elts) > 0 && constant(s) {
					b, _ := format.Node(s)
					if k := string(b); !tried[k] {
						if groups[k] == nil {
							order = append(order, k)
						}
						groups[k] = append(groups[k], f)
					}
				}
				walk(f.Value)
			}
		}
	}
	for _, e := range list.Elts {
		walk(e)
	}
	best := ""
	for _, k := range order {
		if len(groups[k]) > 1 && len(k) > len(best) {
			best = k
		}
	}
	if best == "" {
		return nil
	}
	tried[best] = true
	return groups[best]
}

// constant allows literals and generated defaults, but never a setting reference.
func constant(x ast.Expr) bool {
	switch x := x.(type) {
	case *ast.BasicLit, *ast.BinaryExpr: // the only generated binary expressions are defaults
		return true
	case *ast.ListLit:
		for _, e := range x.Elts {
			if !constant(e) {
				return false
			}
		}
		return true
	case *ast.StructLit:
		for _, d := range x.Elts {
			f, ok := d.(*ast.Field)
			if !ok || !constant(f.Value) {
				return false
			}
		}
		return true
	}
	return false
}

// defName derives a definition name from a field label that no top-level
// declaration uses yet.
func defName(decls []ast.Decl, label ast.Label) string {
	base, _, _ := ast.LabelName(label)
	if !ast.IsValidIdent("#" + base) {
		base = "shared"
	}
	used := map[string]bool{"#Config": true} // Timoni declares its schema in a separate file.
	for _, d := range decls {
		if f, ok := d.(*ast.Field); ok {
			n, _, _ := ast.LabelName(f.Label)
			used[n] = true
		}
	}
	name := "#" + base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("#%s%d", base, i)
	}
	return name
}

// equal reports whether two literal expressions format identically.
func equal(a, b ast.Expr) bool {
	fa, errA := format.Node(a)
	fb, errB := format.Node(b)
	return errA == nil && errB == nil && bytes.Equal(fa, fb)
}

func defaultValue(value, typ ast.Expr) ast.Expr {
	return ast.NewBinExpr(token.OR, &ast.UnaryExpr{Op: token.MUL, X: value}, typ)
}

// A setting must be a unique leaf. Sorting paths puts each prefix next to
// a descendant without changing the order of the generated settings.
func checkSettingPaths(settings []setting) error {
	paths := make([][]string, len(settings))
	for i, s := range settings {
		paths[i] = s.path
	}
	slices.SortFunc(paths, slices.Compare)
	for i := 1; i < len(paths); i++ {
		p, next := paths[i-1], paths[i]
		if len(p) <= len(next) && slices.Equal(p, next[:len(p)]) {
			return fmt.Errorf("conflicting setting path values.%s", strings.Join(p, "."))
		}
	}
	return nil
}

// tree nests the settings by path, skipping settings where leaf returns nil.
func tree(settings []setting, leaf func(setting) ast.Expr) *ast.StructLit {
	root := ast.NewStruct()
	for _, s := range settings {
		value := leaf(s)
		if value == nil {
			continue
		}
		st := root
		for _, p := range s.path[:len(s.path)-1] {
			f := field(st, p)
			if f == nil {
				f = &ast.Field{Label: ast.NewString(p), Value: ast.NewStruct()}
				st.Elts = append(st.Elts, f)
			}
			st = f.Value.(*ast.StructLit)
		}
		st.Elts = append(st.Elts, &ast.Field{Label: ast.NewString(s.path[len(s.path)-1]), Value: value})
	}
	return root
}

// concrete returns the rendered default of s as a literal.
func concrete(s setting) ast.Expr {
	if s.typ == "helm" {
		return s.value.(*ast.StructLit)
	}
	if s.typ == "int" {
		return ast.NewLit(token.INT, fmt.Sprint(s.value))
	}
	return ast.NewString(fmt.Sprint(s.value))
}

// ref returns the reference values.<path>.
func ref(path []string) ast.Expr {
	var x ast.Expr = ast.NewIdent("values")
	for _, p := range path {
		if !ast.StringLabelNeedsQuoting(p) {
			x = &ast.SelectorExpr{X: x, Sel: ast.NewIdent(p)}
		} else {
			x = &ast.IndexExpr{X: x, Index: ast.NewString(p)}
		}
	}
	return x
}

// field returns the field called name in struct literal x, or nil.
func field(x ast.Expr, name string) *ast.Field {
	s, _ := x.(*ast.StructLit)
	if s == nil {
		return nil
	}
	for _, d := range s.Elts {
		if f, ok := d.(*ast.Field); ok {
			if n, _, _ := ast.LabelName(f.Label); n == name {
				return f
			}
		}
	}
	return nil
}

// get follows nested struct fields and returns the value, or nil.
func get(x ast.Expr, path ...string) ast.Expr {
	for _, p := range path {
		f := field(x, p)
		if f == nil {
			return nil
		}
		x = f.Value
	}
	return x
}

// str returns the value of a string literal, or "".
func str(x ast.Expr) string {
	lit, ok := x.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	s, _ := literal.Unquote(lit.Value)
	return s
}
