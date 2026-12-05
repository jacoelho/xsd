package value_test

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// toleratedTypeLookupMisses lists the functions of internal/value that read the
// miss flag of a type lookup other than to report the miss, each with the
// contract that permits the miss.
var toleratedTypeLookupMisses = map[string]string{
	"value.Builder.admissionNamespaces": "base is the caller's (AdmitEnumeration); a base the builder does not hold needs no namespace table, and evaluating the literal against it fails with ErrMetadata",
}

// TestTypeLookupMissesAreReported rejects, in the non-test files of
// internal/value, a type lookup (a call returning a *typeDef and a bool) whose
// bool is discarded with _, and any read of that bool other than a !ok
// condition, alone or as an operand of ||, of an if whose body is a single
// return reporting the miss (a non-nil error result, or false as the last
// result of a function without one), or a return passing it on as the last
// result. A type the program recorded (a base, list item or union member, or
// the type under evaluation after a lookup admitted it) is read with
// recordedTypeDef, which has no miss; a lookup of a caller's ID reports its
// miss. A function reading the flag otherwise must be listed in
// toleratedTypeLookupMisses with the contract that permits the miss; a listed
// function with no such read fails as stale.
func TestTypeLookupMissesAreReported(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	pkg, err := build.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range pkg.GoFiles {
		file, parseErr := parser.ParseFile(fset, name, nil, 0)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		files = append(files, file)
	}
	info, err := checkTypeLookupPackage(fset, importer.ForCompiler(fset, "source", nil), "github.com/jacoelho/xsd/internal/value", files)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	for _, miss := range toleratedLookupMisses(fset, files, info) {
		seen[miss.function] = true
		if _, listed := toleratedTypeLookupMisses[miss.function]; !listed {
			t.Errorf("%s: %s %s; read a type the program recorded with recordedTypeDef, report the miss of a caller's ID, or list the function in toleratedTypeLookupMisses with the contract that permits the miss", miss.position, miss.function, miss.reason)
		}
	}
	for name := range toleratedTypeLookupMisses {
		if !seen[name] {
			t.Errorf("%s is listed in toleratedTypeLookupMisses but tolerates no type lookup miss", name)
		}
	}
}

func checkTypeLookupPackage(fset *token.FileSet, imp types.Importer, path string, files []*ast.File) (*types.Info, error) {
	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
		Defs:  make(map[*ast.Ident]types.Object),
		Uses:  make(map[*ast.Ident]types.Object),
	}
	conf := types.Config{Importer: imp}
	if _, err := conf.Check(path, fset, files, info); err != nil {
		return nil, err
	}
	return info, nil
}

type toleratedLookupMiss struct {
	position token.Position
	function string
	reason   string
}

func toleratedLookupMisses(fset *token.FileSet, files []*ast.File, info *types.Info) []toleratedLookupMiss {
	var misses []toleratedLookupMiss
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := file.Name.Name + "." + lookupFunctionName(fn)
			report := func(pos token.Pos, reason string) {
				misses = append(misses, toleratedLookupMiss{position: fset.Position(pos), function: name, reason: reason})
			}
			var visit func(body *ast.BlockStmt, results *ast.FieldList)
			visit = func(body *ast.BlockStmt, results *ast.FieldList) {
				flags := make(map[types.Object]bool)
				reported := make(map[*ast.Ident]bool)
				ast.Inspect(body, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.FuncLit:
						visit(n.Body, n.Type.Results)
						return false
					case *ast.AssignStmt:
						if len(n.Lhs) != 2 || len(n.Rhs) != 1 || !isTypeLookup(n.Rhs[0], info) {
							return true
						}
						ident, ok := n.Lhs[1].(*ast.Ident)
						if !ok || ident.Name == "_" {
							report(n.Pos(), "discards the miss of a type lookup")
							return true
						}
						if object := info.ObjectOf(ident); object != nil {
							flags[object] = true
							reported[ident] = true
						}
					case *ast.IfStmt:
						if negations := negatedFlags(n.Cond, flags, info); len(negations) != 0 && reportsMiss(n.Body, results, info) {
							for _, ident := range negations {
								reported[ident] = true
							}
						}
					case *ast.ReturnStmt:
						if len(n.Results) != 0 {
							if ident, ok := ast.Unparen(n.Results[len(n.Results)-1]).(*ast.Ident); ok && flags[info.Uses[ident]] {
								reported[ident] = true
							}
						}
					case *ast.Ident:
						if flags[info.Uses[n]] && !reported[n] {
							report(n.Pos(), "answers the miss of a type lookup without reporting it")
						}
					}
					return true
				})
			}
			visit(fn.Body, fn.Type.Results)
		}
	}
	return misses
}

// isTypeLookup reports whether expr is a call returning a *typeDef and a bool.
func isTypeLookup(expr ast.Expr, info *types.Info) bool {
	if _, ok := ast.Unparen(expr).(*ast.CallExpr); !ok {
		return false
	}
	tuple, ok := info.TypeOf(expr).(*types.Tuple)
	if !ok || tuple.Len() != 2 {
		return false
	}
	pointer, ok := tuple.At(0).Type().(*types.Pointer)
	if !ok {
		return false
	}
	named, ok := pointer.Elem().(*types.Named)
	if !ok || named.Obj().Name() != "typeDef" {
		return false
	}
	return types.Identical(tuple.At(1).Type(), types.Typ[types.Bool])
}

// negatedFlags returns the flags cond negates, alone or as operands of ||, and
// nil when cond has another form.
func negatedFlags(cond ast.Expr, flags map[types.Object]bool, info *types.Info) []*ast.Ident {
	cond = ast.Unparen(cond)
	if binary, ok := cond.(*ast.BinaryExpr); ok && binary.Op == token.LOR {
		return append(negatedFlags(binary.X, flags, info), negatedFlags(binary.Y, flags, info)...)
	}
	not, ok := cond.(*ast.UnaryExpr)
	if !ok || not.Op != token.NOT {
		return nil
	}
	ident, ok := ast.Unparen(not.X).(*ast.Ident)
	if !ok || !flags[info.Uses[ident]] {
		return nil
	}
	return []*ast.Ident{ident}
}

// reportsMiss reports whether body is a single return that reports a miss: a
// non-nil error result, or false as the last result of a function without an
// error result.
func reportsMiss(body *ast.BlockStmt, results *ast.FieldList, info *types.Info) bool {
	if len(body.List) != 1 || results == nil {
		return false
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) == 0 {
		return false
	}
	var resultTypes []types.Type
	for _, field := range results.List {
		for range max(len(field.Names), 1) {
			resultTypes = append(resultTypes, info.TypeOf(field.Type))
		}
	}
	if len(ret.Results) != len(resultTypes) {
		return false
	}
	errorType := types.Universe.Lookup("error").Type()
	if at := slices.IndexFunc(resultTypes, func(typ types.Type) bool { return types.Identical(typ, errorType) }); at >= 0 {
		ident, isIdent := ast.Unparen(ret.Results[at]).(*ast.Ident)
		if !isIdent {
			return true
		}
		_, isNil := info.ObjectOf(ident).(*types.Nil)
		return !isNil
	}
	last, ok := ast.Unparen(ret.Results[len(ret.Results)-1]).(*ast.Ident)
	return ok && info.ObjectOf(last) == types.Universe.Lookup("false")
}

func lookupFunctionName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	typ := fn.Recv.List[0].Type
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	switch receiver := typ.(type) {
	case *ast.IndexExpr:
		typ = receiver.X
	case *ast.IndexListExpr:
		typ = receiver.X
	}
	if ident, ok := typ.(*ast.Ident); ok {
		return ident.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

const typeLookupMissFixture = `package fixture

import "errors"

type typeDef struct{ base int }

type program struct{ types []typeDef }

func (p *program) typeDef(id int) (*typeDef, bool) {
	if id >= len(p.types) {
		return nil, false
	}
	return &p.types[id], true
}

var errMetadata = errors.New("metadata")

func discarded(p *program, id int) int {
	t, _ := p.typeDef(id)
	return t.base
}

func conjoined(p *program, id int) bool {
	t, ok := p.typeDef(id)
	return ok && t.base == 0
}

func placeholder(p *program, id int) string {
	t, ok := p.typeDef(id)
	if !ok {
		return "the declared type"
	}
	_ = t
	return "a type"
}

func nilError(p *program, id int) error {
	t, ok := p.typeDef(id)
	if !ok {
		return nil
	}
	_ = t
	return nil
}

func reportedError(p *program, id int) (int, error) {
	t, ok := p.typeDef(id)
	if !ok || t.base < 0 {
		return 0, errMetadata
	}
	return t.base, nil
}

func reportedFalse(p *program, id int) (int, bool) {
	t, ok := p.typeDef(id)
	if !ok {
		return 0, false
	}
	return t.base, true
}

func passedOn(p *program, id int) (*typeDef, bool) {
	t, ok := p.typeDef(id)
	return t, ok
}
`

func TestToleratedLookupMissesReportsUnreportedMisses(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", typeLookupMissFixture, 0)
	if err != nil {
		t.Fatal(err)
	}
	files := []*ast.File{file}
	info, err := checkTypeLookupPackage(fset, importer.ForCompiler(fset, "source", nil), "fixture", files)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, miss := range toleratedLookupMisses(fset, files, info) {
		got = append(got, fmt.Sprintf("%d %s", miss.position.Line, miss.function))
	}
	want := []string{"19 fixture.discarded", "25 fixture.conjoined", "30 fixture.placeholder", "39 fixture.nilError"}
	if !slices.Equal(got, want) {
		t.Errorf("toleratedLookupMisses = %q, want %q", got, want)
	}
}
