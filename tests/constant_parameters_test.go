package tests_test

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// constantParameterExceptions lists, per package, the parameters that every
// production call passes the same argument and that a test needs to vary,
// each keyed Func#param or Type.method#param, with the state or bound the test
// reaches that production can reach but a test cannot practically build.
var constantParameterExceptions = map[string]map[string]string{
	module + "/cmd/xmllint": {
		"runWithOpen#stdout":  "a writer that fails reaches the not-assessed status of help that standard output reaches once its reader has gone",
		"runWithOpen#stderr":  "a writer that fails reaches the not-assessed status of a result that standard error reaches once its reader has gone",
		"runWithOpen#openDoc": "an opener whose document fails to close, or that returns a reader with its error, reaches the failures a file system reaches only when it breaks",
	},
	module + "/cmd/xsdweb": {
		"parseCommandOptions#output": "a writer that fails reaches the refusal joined with its write error that standard error reaches once its reader has gone",
	},
	module + "/internal/timeratio": {
		"withinMeasured#measure": "a clock that states each run's duration reaches a verdict over the ratio, and one at the last round, that real timing reaches only under load",
	},
	module + "/internal/xsdregex": {
		"compileWithLimits#options": "limits below fixedCompileLimits reach each compile limit, and the matcher without a DFA, with a pattern a test can afford to compile",
	},
}

func TestModuleHasNoConstantParameters(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	sources := loadModuleBuilds(t, fset, "./...")
	dirs := modulePackageDirs(sources)
	reach := newInterfaceReach()
	found := map[string]*parameterArguments{}
	for _, importPath := range slices.Sorted(maps.Keys(dirs)) {
		found[importPath] = newParameterArguments()
		for _, build := range parsePackageBuilds(t, fset, sources, importPath, dirs[importPath]) {
			info := newForwarderInfo()
			if _, err := build.config.Check(importPath, fset, build.files, info); err != nil {
				t.Fatalf("type-check %s for %s: %v", importPath, build.name, err)
			}
			reach.record(info, build.files)
			found[importPath].record(fset, info, build.files)
		}
	}
	recordStandardAssertions(t, fset, sources[0], dirs, reach)
	reached := reach.methods()
	for _, importPath := range slices.Sorted(maps.Keys(found)) {
		for _, problem := range constantParameterProblems(importPath, found[importPath].constant(reached), constantParameterExceptions[importPath]) {
			t.Error(problem)
		}
	}
	for _, importPath := range slices.Sorted(maps.Keys(constantParameterExceptions)) {
		if _, ok := dirs[importPath]; !ok {
			t.Errorf("constantParameterExceptions lists %s, which is not a package of the module", importPath)
		}
	}
}

// parameterArguments records, for each parameter of the unexported functions
// and methods of one package, the arguments its direct production calls pass,
// across every build that compiles the package. Each build type-checks the
// package on its own, so functions and arguments are keyed by strings.
type parameterArguments struct {
	declared  map[string]declaredParameters
	arguments map[string][]map[string]bool
	valued    map[string]bool
}

// declaredParameters is where a function is declared, its method key when it
// is a method, and the names of the parameters a call fills one argument
// each: all but a variadic tail.
type declaredParameters struct {
	position token.Position
	method   string
	params   []string
}

// constantParameter is a parameter that every direct production call passes
// the same argument.
type constantParameter struct {
	position token.Position
	name     string
	argument string
}

// variableArgument keys an argument that is no package-level object, constant
// or call of a niladic function.
const variableArgument = ""

func newParameterArguments() *parameterArguments {
	return &parameterArguments{
		declared:  map[string]declaredParameters{},
		arguments: map[string][]map[string]bool{},
		valued:    map[string]bool{},
	}
}

// record records the unexported functions and methods files declare, the
// argument each direct call in files passes each of their parameters, and the
// ones files use as values. Only the package declaring an unexported function
// can call it, so every call to one is a call to a function of files.
func (p *parameterArguments) record(fset *token.FileSet, info *types.Info, files []*ast.File) {
	called := map[*ast.Ident]bool{}
	for _, file := range files {
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && !fn.Name.IsExported() {
				if obj, ok := info.Defs[fn.Name].(*types.Func); ok {
					p.declare(fset, obj)
				}
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn, ok := calledObject(info, call.Fun).(*types.Func)
			if !ok || fn.Exported() || interfaceMethod(fn.Signature()) {
				return true
			}
			called[calleeName(call.Fun)] = true
			p.call(info, fn.Origin(), call)
			return true
		})
	}
	for id, obj := range info.Uses {
		if fn, ok := obj.(*types.Func); ok && !called[id] && !fn.Exported() {
			p.valued[forwarderName(fn.Origin())] = true
		}
	}
}

func (p *parameterArguments) declare(fset *token.FileSet, fn *types.Func) {
	name := forwarderName(fn)
	if _, ok := p.declared[name]; ok {
		return
	}
	sig := fn.Signature()
	declared := declaredParameters{position: fset.Position(fn.Pos())}
	if sig.Recv() != nil {
		declared.method = methodKey(fn)
	}
	for i, param := range slices.Collect(sig.Params().Variables()) {
		paramName := param.Name()
		if paramName == "" || paramName == "_" {
			paramName = strconv.Itoa(i)
		}
		declared.params = append(declared.params, paramName)
	}
	if sig.Variadic() {
		declared.params = declared.params[:len(declared.params)-1]
	}
	p.declared[name] = declared
}

func (p *parameterArguments) call(info *types.Info, fn *types.Func, call *ast.CallExpr) {
	name := forwarderName(fn)
	params := fn.Signature().Params().Len()
	if fn.Signature().Variadic() {
		params--
	}
	if p.arguments[name] == nil {
		p.arguments[name] = make([]map[string]bool, params)
		for i := range params {
			p.arguments[name][i] = map[string]bool{}
		}
	}
	args := call.Args
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if selection := info.Selections[sel]; selection != nil && selection.Kind() == types.MethodExpr {
			args = args[1:]
		}
	}
	if len(args) != fn.Signature().Params().Len() && !fn.Signature().Variadic() {
		for i := range params {
			p.arguments[name][i][variableArgument] = true
		}
		return
	}
	for i := range params {
		p.arguments[name][i][argumentKey(info, args[i])] = true
	}
}

// constant returns each parameter that every direct call passes the same
// argument, of the functions no code uses as a value and the methods reached
// does not hold.
func (p *parameterArguments) constant(reached map[string]bool) []constantParameter {
	var found []constantParameter
	for name, declared := range p.declared {
		arguments, ok := p.arguments[name]
		if !ok || p.valued[name] || declared.method != "" && reached[declared.method] {
			continue
		}
		for i, param := range declared.params {
			if len(arguments[i]) != 1 || arguments[i][variableArgument] {
				continue
			}
			for argument := range arguments[i] {
				found = append(found, constantParameter{position: declared.position, name: name + "#" + param, argument: argument})
			}
		}
	}
	return found
}

// argumentKey identifies the value arg passes, the same for every call that
// passes it: a constant, nil, a package-level object or a call of a niladic
// function. Any other argument is variableArgument.
func argumentKey(info *types.Info, arg ast.Expr) string {
	arg = ast.Unparen(arg)
	tv := info.Types[arg]
	if tv.Value != nil {
		return "the constant " + tv.Value.ExactString()
	}
	if tv.IsNil() {
		return "nil"
	}
	switch arg := arg.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		if obj := qualifiedObject(info, arg); obj != nil {
			return obj.Pkg().Path() + "." + obj.Name()
		}
	case *ast.CallExpr:
		fn, ok := calledObject(info, arg.Fun).(*types.Func)
		if ok && len(arg.Args) == 0 && fn.Signature().Recv() == nil && fn.Pkg() != nil {
			return "a call of " + fn.Pkg().Path() + "." + fn.Name()
		}
	}
	return variableArgument
}

// qualifiedObject returns the package-level variable or function that an
// identifier or qualified identifier names, or nil.
func qualifiedObject(info *types.Info, expr ast.Expr) types.Object {
	var id *ast.Ident
	switch expr := expr.(type) {
	case *ast.Ident:
		id = expr
	case *ast.SelectorExpr:
		pkg, ok := expr.X.(*ast.Ident)
		if !ok {
			return nil
		}
		if _, ok := info.Uses[pkg].(*types.PkgName); !ok {
			return nil
		}
		id = expr.Sel
	}
	obj := info.Uses[id]
	switch obj.(type) {
	case *types.Var, *types.Func:
	default:
		return nil
	}
	if obj.Pkg() == nil || obj.Parent() != obj.Pkg().Scope() {
		return nil
	}
	return obj
}

// calleeName returns the identifier that names the function a call calls.
func calleeName(fun ast.Expr) *ast.Ident {
	switch fun := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return fun
	case *ast.SelectorExpr:
		return fun.Sel
	case *ast.IndexExpr:
		return calleeName(fun.X)
	case *ast.IndexListExpr:
		return calleeName(fun.X)
	}
	return nil
}

// constantParameterProblems reports each of found that exempt does not list,
// and each entry of exempt that names none of found.
func constantParameterProblems(importPath string, found []constantParameter, exempt map[string]string) []string {
	var problems []string
	named := map[string]bool{}
	slices.SortFunc(found, func(a, b constantParameter) int {
		return cmp.Or(
			strings.Compare(a.position.Filename, b.position.Filename),
			cmp.Compare(a.position.Line, b.position.Line),
			cmp.Compare(a.position.Column, b.position.Column),
			strings.Compare(a.name, b.name),
		)
	})
	for _, f := range found {
		named[f.name] = true
		if _, ok := exempt[f.name]; !ok {
			problems = append(problems, fmt.Sprintf("%s: every production call of %s.%s passes %s; drop the parameter and use the value inside",
				f.position, importPath, f.name, f.argument))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(exempt)) {
		if !named[name] {
			problems = append(problems, "constantParameterExceptions lists "+importPath+"."+name+", which is no constant parameter")
		}
	}
	return problems
}

const constantParameterFixture = `package fixture

import "io"

var shared = 3

func seed() int { return 7 }

func scaled(n, factor int) int { return n * factor }

func offset(n int, err error) int { return n }

func seeded(n, s int) int { return n + s }

func optional(p *int, n int) int { return n }

func varied(n int) int { return n }

func local(n int) int { return n }

func joined(sep string, parts ...string) int { return len(sep) + len(parts) }

func passed(n int) int { return n }

func unused(n int) int { return n }

func Exported(n int) int { return n }

func listed(n int) int { return n }

type sizer interface{ size(n int) int }

type box struct{}

func (box) size(n int) int { return n }

func (box) grow(n int) int { return n }

func (box) shrink(n int) int { return n }

var _ sizer = box{}

func use(f func(int) int) int { return f(1) }

func calls() int {
	v := 5
	var b box
	return scaled(1, shared) + scaled(2, shared) +
		offset(1, io.EOF) + offset(2, io.EOF) +
		seeded(1, seed()) + seeded(2, seed()) +
		optional(nil, 1) + optional(nil, 2) +
		varied(1) + varied(2) +
		local(v) + local(v) +
		joined(",", "a") + joined(",", "b", "c") +
		passed(1) + use(passed) +
		Exported(1) + Exported(1) +
		listed(4) + listed(4) +
		b.size(1) + b.size(1) +
		b.grow(9) + b.grow(9) +
		box.shrink(b, 3) + box.shrink(b, 3)
}
`

func TestConstantParameterProblemsReportUnlistedParametersAndStaleExceptions(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", constantParameterFixture, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := newForwarderInfo()
	pkg, err := (&types.Config{Importer: importer.Default()}).Check("fixture", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	exempt := map[string]string{"listed#n": "a listed reason", "gone#n": "a stale reason"}
	want := []string{
		"fixture.go:9:6: every production call of fixture.scaled#factor passes fixture.shared; drop the parameter and use the value inside",
		"fixture.go:11:6: every production call of fixture.offset#err passes io.EOF; drop the parameter and use the value inside",
		"fixture.go:13:6: every production call of fixture.seeded#s passes a call of fixture.seed; drop the parameter and use the value inside",
		"fixture.go:15:6: every production call of fixture.optional#p passes nil; drop the parameter and use the value inside",
		"fixture.go:21:6: every production call of fixture.joined#sep passes the constant \",\"; drop the parameter and use the value inside",
		"fixture.go:37:12: every production call of fixture.box.grow#n passes the constant 9; drop the parameter and use the value inside",
		"fixture.go:39:12: every production call of fixture.box.shrink#n passes the constant 3; drop the parameter and use the value inside",
		"fixture.go:43:6: every production call of fixture.use#f passes fixture.passed; drop the parameter and use the value inside",
		"constantParameterExceptions lists fixture.gone#n, which is no constant parameter",
	}
	reach := newInterfaceReach()
	reach.record(info, []*ast.File{file})
	found := newParameterArguments()
	found.record(fset, info, []*ast.File{file})
	if got := constantParameterProblems(pkg.Path(), found.constant(reach.methods()), exempt); !slices.Equal(got, want) {
		t.Errorf("constant parameters =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
