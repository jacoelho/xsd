package tests_test

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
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
	for _, importPath := range slices.Sorted(maps.Keys(dirs)) {
		found := map[forwarder]bool{}
		for _, build := range parsePackageBuilds(t, fset, sources, importPath, dirs[importPath]) {
			info := newForwarderInfo()
			pkg, err := build.config.Check(importPath, fset, build.files, info)
			if err != nil {
				t.Fatalf("type-check %s for %s: %v", importPath, build.name, err)
			}
			for _, f := range forwarders(fset, pkg, info, build.files) {
				found[f] = true
			}
		}
		for _, problem := range forwarderProblems(importPath, slices.Collect(maps.Keys(found)), forwarderSpecRules[importPath]) {
			t.Error(problem)
		}
	}
	for _, importPath := range slices.Sorted(maps.Keys(forwarderSpecRules)) {
		if _, ok := dirs[importPath]; !ok {
			t.Errorf("forwarderSpecRules lists %s, which is not a package of the module", importPath)
		}
	}
}

// forwarder is a function or method that only forwards its parameters.
type forwarder struct {
	position string
	name     string
	target   string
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
	}
}

// forwarders reports each unexported function or method of files whose body
// is one return or expression statement that calls one function with exactly
// the function's own parameters in order: a receiver the body uses counts as
// the first parameter, and a method value's receiver as the first argument.
// A method that satisfies an interface is not reported, since the interface
// fixes its name.
func forwarders(fset *token.FileSet, pkg *types.Package, info *types.Info, files []*ast.File) []forwarder {
	interfaces := reachableInterfaces(pkg, info)
	var found []forwarder
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Name.IsExported() {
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
			if !ok || satisfiesInterface(obj, interfaces) {
				continue
			}
			found = append(found, forwarder{position: fset.Position(fn.Name.Pos()).String(), name: forwarderName(obj), target: target.Name()})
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
			inputs = append(inputs, variableOf(info, sel.X))
		}
	}
	for _, arg := range call.Args {
		inputs = append(inputs, variableOf(info, arg))
	}
	return inputs
}

func variableOf(info *types.Info, expr ast.Expr) types.Object {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return nil
	}
	return info.Uses[id]
}

// reachableInterfaces returns the interface types pkg's code can satisfy: the
// non-generic named interfaces of the universe, of pkg and of every package
// it imports, directly or not, and each interface type pkg's code spells.
func reachableInterfaces(pkg *types.Package, info *types.Info) []*types.Interface {
	interfaces := namedInterfaces(nil, types.Universe)
	seen := map[*types.Package]bool{}
	var visit func(*types.Package)
	visit = func(p *types.Package) {
		if seen[p] {
			return
		}
		seen[p] = true
		interfaces = namedInterfaces(interfaces, p.Scope())
		for _, imported := range p.Imports() {
			visit(imported)
		}
	}
	visit(pkg)
	for _, tv := range info.Types {
		if iface, ok := tv.Type.Underlying().(*types.Interface); ok && tv.IsType() {
			interfaces = append(interfaces, iface)
		}
	}
	return interfaces
}

// namedInterfaces appends to interfaces the non-generic interface types that
// scope declares by name.
func namedInterfaces(interfaces []*types.Interface, scope *types.Scope) []*types.Interface {
	for _, name := range scope.Names() {
		named, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || named.IsAlias() {
			continue
		}
		if generic, ok := named.Type().(*types.Named); ok && generic.TypeParams().Len() > 0 {
			continue
		}
		if iface, ok := named.Type().Underlying().(*types.Interface); ok {
			interfaces = append(interfaces, iface)
		}
	}
	return interfaces
}

// satisfiesInterface reports whether method f is a method of one of
// interfaces that f's receiver type, or a pointer to it, implements.
func satisfiesInterface(f *types.Func, interfaces []*types.Interface) bool {
	recv, ok := receiverType(f)
	if !ok {
		return false
	}
	for _, iface := range interfaces {
		for method := range iface.Methods() {
			if method.Id() != f.Id() {
				continue
			}
			if types.Implements(recv.Type(), iface) || types.Implements(types.NewPointer(recv.Type()), iface) {
				return true
			}
		}
	}
	return false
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
		"forwarderSpecRules lists fixture.gone, which forwards nothing",
	}
	if got := forwarderProblems(pkg.Path(), forwarders(fset, pkg, info, []*ast.File{file}), exempt); !slices.Equal(got, want) {
		t.Errorf("forwarders =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
