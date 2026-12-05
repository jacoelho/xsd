package tests_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// forwarderSpecRules lists, per package, the forwarders whose name carries a
// specification rule that their target computes only under an invariant of
// the arguments, each with that rule. Inlining one would leave each caller
// with a bare comparison whose agreement with the rule no name states.
var forwarderSpecRules = map[string]map[string]string{
	module + "/internal/value": {
		"compareFraction": "the XSD 1.0 order of decimal, dateTime and duration values compares fraction digits as numbers, which text comparison matches only because fractions are normalized without trailing zeros",
	},
}

func TestModuleHasNoForwardingFunctions(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	sources := loadModuleBuilds(t, fset, "./...")
	dirs := modulePackageDirs(sources)
	reach := newInterfaceReach()
	found := map[string]map[forwarder]bool{}
	for _, importPath := range slices.Sorted(maps.Keys(dirs)) {
		found[importPath] = map[forwarder]bool{}
		for _, build := range parsePackageBuilds(t, fset, sources, importPath, dirs[importPath]) {
			info := newForwarderInfo()
			if _, err := build.config.Check(importPath, fset, build.files, info); err != nil {
				t.Fatalf("type-check %s for %s: %v", importPath, build.name, err)
			}
			reach.record(info, build.files)
			for _, f := range forwarders(fset, info, build.files) {
				found[importPath][f] = true
			}
		}
	}
	recordStandardAssertions(t, fset, sources[0], dirs, reach)
	reached := reach.methods()
	for _, importPath := range slices.Sorted(maps.Keys(found)) {
		unreached := unreachedForwarders(slices.Collect(maps.Keys(found[importPath])), reached)
		for _, problem := range forwarderProblems(importPath, unreached, forwarderSpecRules[importPath]) {
			t.Error(problem)
		}
	}
	for _, importPath := range slices.Sorted(maps.Keys(forwarderSpecRules)) {
		if _, ok := dirs[importPath]; !ok {
			t.Errorf("forwarderSpecRules lists %s, which is not a package of the module", importPath)
		}
	}
}

// forwarder is a function or method that only forwards its parameters. A
// method carries its key, the one interfaceReach records it under.
type forwarder struct {
	position string
	name     string
	target   string
	method   string
}

// recordStandardAssertions records the interfaces that the standard-library
// packages the module's packages import, in the host build, assert interface
// values to, the way fmt reaches String and errors reaches Unwrap.
func recordStandardAssertions(t *testing.T, fset *token.FileSet, host *buildSource, dirs map[string]string, reach *interfaceReach) {
	t.Helper()
	var imported []string
	for importPath := range dirs {
		for _, dep := range host.listed[importPath].Imports {
			if dep != module && !strings.HasPrefix(dep, module+"/") {
				imported = append(imported, dep)
			}
		}
	}
	slices.Sort(imported)
	for _, importPath := range slices.Compact(imported) {
		listed, ok := host.listed[importPath]
		if !ok || len(listed.GoFiles) == 0 {
			continue
		}
		files := make([]*ast.File, 0, len(listed.GoFiles))
		for _, name := range listed.GoFiles {
			file, err := parser.ParseFile(fset, filepath.Join(listed.Dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, file)
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}}
		conf := host.config(listed)
		conf.FakeImportC = true
		conf.Error = func(error) {}
		if _, err := conf.Check(importPath, fset, files, info); err != nil {
			t.Logf("type-check %s leniently, first ignored error: %v", importPath, err)
		}
		for _, file := range files {
			assertedInterfaceTypes(info, file, reach.assert)
		}
	}
}

// unreachedForwarders returns each of found but the methods reached holds:
// production code calls those through an interface, which fixes their name.
func unreachedForwarders(found []forwarder, reached map[string]bool) []forwarder {
	return slices.DeleteFunc(found, func(f forwarder) bool { return f.method != "" && reached[f.method] })
}

// forwarderProblems reports each of found that exempt does not list, and each
// entry of exempt that names none of found.
func forwarderProblems(importPath string, found []forwarder, exempt map[string]string) []string {
	var problems []string
	named := map[string]bool{}
	slices.SortFunc(found, func(a, b forwarder) int { return strings.Compare(a.position, b.position) })
	for _, f := range found {
		named[f.name] = true
		if _, ok := exempt[f.name]; !ok {
			problems = append(problems, fmt.Sprintf("%s: %s.%s forwards its parameters to %s; delete it and call the target",
				f.position, importPath, f.name, f.target))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(exempt)) {
		if !named[name] {
			problems = append(problems, "forwarderSpecRules lists "+importPath+"."+name+", which forwards nothing")
		}
	}
	return problems
}

// modulePackageDirs returns the directory of each package of the module that
// any of sources lists, keyed by import path.
func modulePackageDirs(sources []*buildSource) map[string]string {
	dirs := map[string]string{}
	for _, source := range sources {
		for importPath, listed := range source.listed {
			if importPath == module || strings.HasPrefix(importPath, module+"/") {
				dirs[importPath] = listed.Dir
			}
		}
	}
	return dirs
}

func newForwarderInfo() *types.Info {
	return &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Defs:       map[*ast.Ident]types.Object{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Instances:  map[*ast.Ident]types.Instance{},
	}
}

// forwarders reports each function or method of files whose body
// is one return or expression statement that calls one function with exactly
// the function's own parameters in order: a receiver the body uses counts as
// the first parameter, and a method value's receiver as the first argument.
func forwarders(fset *token.FileSet, info *types.Info, files []*ast.File) []forwarder {
	var found []forwarder
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			call, ok := soleCall(fn.Body)
			if !ok {
				continue
			}
			target := calledObject(info, call.Fun)
			switch target.(type) {
			case *types.Func, *types.Builtin:
			default:
				continue
			}
			declared, ok := declaredInputs(info, fn)
			if !ok || !slices.Equal(declared, callInputs(info, call)) {
				continue
			}
			obj, ok := info.Defs[fn.Name].(*types.Func)
			if !ok || encapsulates(info, obj, call) {
				continue
			}
			f := forwarder{position: fset.Position(fn.Name.Pos()).String(), name: forwarderName(obj), target: target.Name()}
			if fn.Recv != nil {
				f.method = methodKey(obj)
			}
			found = append(found, f)
		}
	}
	return found
}

// soleCall returns the call a body of one return or expression statement
// makes.
func soleCall(body *ast.BlockStmt) (*ast.CallExpr, bool) {
	if len(body.List) != 1 {
		return nil, false
	}
	var expr ast.Expr
	switch stmt := body.List[0].(type) {
	case *ast.ReturnStmt:
		if len(stmt.Results) != 1 {
			return nil, false
		}
		expr = stmt.Results[0]
	case *ast.ExprStmt:
		expr = stmt.X
	default:
		return nil, false
	}
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	return call, ok
}

// declaredInputs returns fn's receiver, when its body uses it, followed by
// its parameters. It returns false when a parameter has no name a call can
// pass.
func declaredInputs(info *types.Info, fn *ast.FuncDecl) ([]types.Object, bool) {
	var inputs []types.Object
	if fn.Recv != nil {
		for _, name := range fn.Recv.List[0].Names {
			if recv := info.Defs[name]; recv != nil && usesObject(info, fn.Body, recv) {
				inputs = append(inputs, recv)
			}
		}
	}
	for _, field := range fn.Type.Params.List {
		if len(field.Names) == 0 {
			return nil, false
		}
		for _, name := range field.Names {
			param := info.Defs[name]
			if param == nil || name.Name == "_" {
				return nil, false
			}
			inputs = append(inputs, param)
		}
	}
	return inputs, true
}

func usesObject(info *types.Info, body *ast.BlockStmt, obj types.Object) bool {
	used := false
	ast.Inspect(body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && info.Uses[id] == obj {
			used = true
		}
		return !used
	})
	return used
}

// callInputs returns what call passes: the receiver of a method value, then
// each argument, nil for one that is not a plain variable.
func callInputs(info *types.Info, call *ast.CallExpr) []types.Object {
	var inputs []types.Object
	fun := ast.Unparen(call.Fun)
	switch indexed := fun.(type) {
	case *ast.IndexExpr:
		fun = ast.Unparen(indexed.X)
	case *ast.IndexListExpr:
		fun = ast.Unparen(indexed.X)
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if selection := info.Selections[sel]; selection != nil && selection.Kind() == types.MethodVal {
			inputs = append(inputs, variableOf(info, fieldBase(info, sel.X)))
		}
	}
	for _, arg := range call.Args {
		inputs = append(inputs, variableOf(info, arg))
	}
	return inputs
}

// encapsulates reports whether fn is callable outside its package and reaches
// its target through an unexported field: deleting it would leave those
// callers no way to make the call without exposing the field.
func encapsulates(info *types.Info, fn *types.Func, call *ast.CallExpr) bool {
	if !fn.Exported() {
		return false
	}
	if recv := fn.Signature().Recv(); recv != nil {
		if named, ok := types.Unalias(derefType(recv.Type())).(*types.Named); !ok || !named.Obj().Exported() {
			return false
		}
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	for {
		field, ok := ast.Unparen(sel.X).(*ast.SelectorExpr)
		if !ok {
			return false
		}
		selection := info.Selections[field]
		if selection == nil || selection.Kind() != types.FieldVal {
			return false
		}
		if !field.Sel.IsExported() {
			return true
		}
		sel = field
	}
}

func derefType(t types.Type) types.Type {
	if ptr, ok := t.(*types.Pointer); ok {
		return ptr.Elem()
	}
	return t
}

// fieldBase returns the operand a chain of field selections starts from.
func fieldBase(info *types.Info, expr ast.Expr) ast.Expr {
	for {
		sel, ok := ast.Unparen(expr).(*ast.SelectorExpr)
		if !ok {
			return expr
		}
		selection := info.Selections[sel]
		if selection == nil || selection.Kind() != types.FieldVal {
			return expr
		}
		expr = sel.X
	}
}

func variableOf(info *types.Info, expr ast.Expr) types.Object {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return nil
	}
	return info.Uses[id]
}

// interfaceReach records the methods production code calls through an
// interface: each method of an interface it converts a concrete value to, or
// that constrains a type parameter it instantiates with a concrete type, that
// the value's type supplies; and each method of an interface it asserts an
// interface value to, supplied by a type it converts to any interface that
// implements that interface, whether the module's code or a standard-library
// package asserts it. Each package is type-checked on its own, so types and
// methods are keyed by strings.
type interfaceReach struct {
	reached  map[string]bool
	boxed    map[string]map[requiredMethod]string
	asserted [][]requiredMethod
}

// requiredMethod identifies a method an interface can require: its
// package-qualified name and its shape.
type requiredMethod struct {
	id    string
	shape string
}

func newInterfaceReach() *interfaceReach {
	return &interfaceReach{reached: map[string]bool{}, boxed: map[string]map[requiredMethod]string{}}
}

// record records the conversions, instantiations and assertions files make.
func (r *interfaceReach) record(info *types.Info, files []*ast.File) {
	for _, file := range files {
		interfaceConversions(info, file, r.convert)
		assertedInterfaceTypes(info, file, r.assert)
	}
	for id, instance := range info.Instances {
		params := typeParamsOf(info.Uses[id])
		for i := range instance.TypeArgs.Len() {
			if params != nil && i < params.Len() {
				r.reach(instance.TypeArgs.At(i), params.At(i).Constraint())
			}
		}
	}
}

func typeParamsOf(obj types.Object) *types.TypeParamList {
	switch obj := obj.(type) {
	case *types.Func:
		return obj.Signature().TypeParams()
	case *types.TypeName:
		if named, ok := obj.Type().(*types.Named); ok {
			return named.TypeParams()
		}
	}
	return nil
}

// convert records a conversion of a value of type from to type to.
func (r *interfaceReach) convert(from, to types.Type) {
	if r.reach(from, to) {
		r.box(from)
	}
}

// reach records each method of the interface to that the concrete type from
// supplies, and reports whether from is concrete and to an interface.
func (r *interfaceReach) reach(from, to types.Type) bool {
	if from == nil || to == nil || types.IsInterface(from) {
		return false
	}
	if _, param := types.Unalias(to).(*types.TypeParam); param {
		return false
	}
	iface, ok := to.Underlying().(*types.Interface)
	if !ok {
		return false
	}
	methods := types.NewMethodSet(from)
	for required := range iface.Methods() {
		if sel := methods.Lookup(required.Pkg(), required.Name()); sel != nil {
			if method, ok := sel.Obj().(*types.Func); ok {
				r.reached[methodKey(method)] = true
			}
		}
	}
	return true
}

func (r *interfaceReach) box(t types.Type) {
	id := types.TypeString(t, nil)
	if _, ok := r.boxed[id]; ok {
		return
	}
	methods := map[requiredMethod]string{}
	for sel := range types.NewMethodSet(t).Methods() {
		if method, ok := sel.Obj().(*types.Func); ok {
			methods[requiredMethod{id: method.Id(), shape: methodShape(method)}] = methodKey(method)
		}
	}
	r.boxed[id] = methods
}

func (r *interfaceReach) assert(t types.Type) {
	if t == nil {
		return
	}
	if _, param := types.Unalias(t).(*types.TypeParam); param {
		return
	}
	iface, ok := t.Underlying().(*types.Interface)
	if !ok || iface.NumMethods() == 0 {
		return
	}
	var required []requiredMethod
	for method := range iface.Methods() {
		required = append(required, requiredMethod{id: method.Id(), shape: methodShape(method)})
	}
	r.asserted = append(r.asserted, required)
}

// methods returns the key of every method production code calls through an
// interface.
func (r *interfaceReach) methods() map[string]bool {
	reached := maps.Clone(r.reached)
	for _, boxed := range r.boxed {
		for _, required := range r.asserted {
			if !slices.ContainsFunc(required, func(m requiredMethod) bool { _, ok := boxed[m]; return !ok }) {
				for _, m := range required {
					reached[boxed[m]] = true
				}
			}
		}
	}
	return reached
}

// methodKey identifies a method across type-checks: its package, receiver
// type and name.
func methodKey(f *types.Func) string {
	if f.Pkg() == nil {
		return forwarderName(f)
	}
	return f.Pkg().Path() + "." + forwarderName(f)
}

func forwarderName(f *types.Func) string {
	if recv, ok := receiverType(f); ok {
		return recv.Name() + "." + f.Name()
	}
	return f.Name()
}

const forwarderFixture = `package fixture

import "strconv"

type store struct{ items []int }

type sizer interface{ size() int }

var _ sizer = (*store)(nil)

func lookup(s *store, i int) int { return s.items[i] }

func get(s *store, i int) int { return lookup(s, i) }

func (s *store) at(i int) int { return lookup(s, i) }

func (s *store) item(i int) int { return (s.at)(i) }

func (s *store) size() int { return length(s) }

func length(s *store) int { return len(s.items) }

func format(n int) string { return strconv.Itoa(n) }

func discard(s *store, i int) { lookup(s, i) }

func total(xs ...int) int { return sum(xs...) }

func sum(xs ...int) int { return len(xs) + 1 }

func count(xs []int) int { return len(xs) }

func first[T any](xs []T) T { return head[T](xs) }

func head[T any](xs []T) T { return xs[0] }

func (*store) double(i int) int { return twice(i) }

func twice(i int) int { return i * 2 }

func reordered(i int, s *store) int { return lookup(s, i) }

func converted(n int) int64 { return int64(n) }

func narrowed(n int64) string { return strconv.Itoa(int(n)) }

func located(s *store, i int) int { return lookupAt(s, i, 0) }

func lookupAt(s *store, i, offset int) int { return lookup(s, i+offset) }

func dropped(s *store, i, unused int) int { return lookup(s, i) }

func stored(s *store, i int) int {
	v := lookup(s, i)
	return v
}

func unnamed(*store, int) int { return lookup(nil, 0) }

func Exported(s *store, i int) int { return lookup(s, i) }

func called(f func(int) int, i int) int { return f(i) }

type spanner interface{ span() int }

func (s *store) span() int { return length(s) }

type widther interface{ width() int }

func (s *store) width() int { return length(s) }

var boxed any = &store{}

func widthOf(v any) int {
	if w, ok := v.(widther); ok {
		return w.width() + 1
	}
	return 0
}

type depther interface{ depth() int }

func (s *store) depth() int { return length(s) }

func depthOf[T depther](v T) int { return v.depth() + 1 }

var storeDepth = depthOf(&store{})

type cursor struct{ line int }

func (c *cursor) pos() int { return c.line }

type reader struct{ c cursor }

func (r *reader) pos() int { return r.c.pos() }

type Reader struct{ c cursor }

func (r *Reader) Pos() int { return r.c.pos() }
`

func TestForwarderProblemsReportUnlistedForwardersAndStaleRules(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", forwarderFixture, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := newForwarderInfo()
	pkg, err := (&types.Config{Importer: importer.Default()}).Check("fixture", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	exempt := map[string]string{"format": "a listed rule", "gone": "a stale rule"}
	want := []string{
		"fixture.go:13:6: fixture.get forwards its parameters to lookup; delete it and call the target",
		"fixture.go:15:17: fixture.store.at forwards its parameters to lookup; delete it and call the target",
		"fixture.go:17:17: fixture.store.item forwards its parameters to at; delete it and call the target",
		"fixture.go:25:6: fixture.discard forwards its parameters to lookup; delete it and call the target",
		"fixture.go:27:6: fixture.total forwards its parameters to sum; delete it and call the target",
		"fixture.go:31:6: fixture.count forwards its parameters to len; delete it and call the target",
		"fixture.go:33:6: fixture.first forwards its parameters to head; delete it and call the target",
		"fixture.go:37:15: fixture.store.double forwards its parameters to twice; delete it and call the target",
		"fixture.go:60:6: fixture.Exported forwards its parameters to lookup; delete it and call the target",
		"fixture.go:66:17: fixture.store.span forwards its parameters to length; delete it and call the target",
		"fixture.go:95:18: fixture.reader.pos forwards its parameters to pos; delete it and call the target",
		"forwarderSpecRules lists fixture.gone, which forwards nothing",
	}
	reach := newInterfaceReach()
	reach.record(info, []*ast.File{file})
	found := unreachedForwarders(forwarders(fset, info, []*ast.File{file}), reach.methods())
	if got := forwarderProblems(pkg.Path(), found, exempt); !slices.Equal(got, want) {
		t.Errorf("forwarders =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
