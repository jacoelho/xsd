package schema_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"
)

// toleratedMisses lists the functions of internal/schema that answer a failed
// lookup with success, each with the contract that permits the miss.
var toleratedMisses = map[string]string{
	"schema.childOrderState.acceptFacet":             "acceptFacet sees every admitted child of a restriction step, and a child that is not a facet has no facet mask to record",
	"schema.substitutionCompilation.linkAffiliation": "an unresolved substitutionGroup head loads and leaves the member without an affiliation (I-023, W3C saxonMeta missing002)",
	"schema.deriveTypeMask":                          "a simple type derives from no complex type but anyType, which the function decides before this branch (Type Derivation OK (Simple))",
	"schema.componentReach.markSimpleType":           "reachability tracks only user-defined simple types; a builtin or an empty slot (NoSimpleType, as the text type of a complex type without simple content) has no user index",
	"schema.checkValueConstraintAttributes":          "default is optional on xs:element and xs:attribute, and without it src-element.1 and src-attribute.1 and 2 do not apply",
	"schema.checkAttributeDeclarationName":           "an attribute reference has no name attribute, and xmlns Not Allowed constrains only a declared name",
	"schema.schemaReferenceOf":                       "schemaReferenceOf sees every child of xs:schema, and only xs:include and xs:import are schema references",
	"schema.loadedSchemaGraph.validateViewReference": "a source the resolver names but whose open reports not found loads no document, and the reference stays unresolved without invalidating the schema (src-include, src-import)",
}

// TestLookupMissesThatReturnSuccessAreListed rejects, in the non-test files of
// internal/schema, an if statement whose condition is !ok, alone or as an
// operand of ||, where ok is the second value of a two-value assignment from a
// call, a map index or a type assertion, and whose body is a single return
// that reports success: a bare return in a function with an error result, or
// a return whose error result is nil and whose other results are zero
// literals. Such a branch tolerates a state that admission or compile order
// may already exclude, where an excluded state is an internal invariant; a
// function answering a miss that way must be listed in toleratedMisses with
// the contract that permits it. A listed function with no such branch fails as
// stale. The guard does not see a miss flag copied to another variable, one
// tested by == false, or a success return that names a variable. Sentinel
// comparisons and flags that answer a question are out of its scope: in this
// package they mostly encode an absence the schema allows.
func TestLookupMissesThatReturnSuccessAreListed(t *testing.T) {
	t.Parallel()
	schema := loadSchemaPackage(t)
	seen := make(map[string]bool)
	for _, miss := range successfulMisses(schema.fset, schema.files, schema.info) {
		seen[miss.function] = true
		if _, listed := toleratedMisses[miss.function]; !listed {
			t.Errorf("%s: %s answers a failed lookup with success; report the excluded state as an internal invariant, or list the function in toleratedMisses with the contract that permits the miss", miss.position, miss.function)
		}
	}
	for name := range toleratedMisses {
		if !seen[name] {
			t.Errorf("%s is listed in toleratedMisses but answers no failed lookup with success", name)
		}
	}
}

type successfulMiss struct {
	position token.Position
	function string
}

func successfulMisses(fset *token.FileSet, files []*ast.File, info *types.Info) []successfulMiss {
	var misses []successfulMiss
	for _, file := range files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := file.Name.Name + "." + functionName(fn)
			flags := lookupMissFlags(fn.Body, info)
			var visit func(body *ast.BlockStmt, results *ast.FieldList)
			visit = func(body *ast.BlockStmt, results *ast.FieldList) {
				ast.Inspect(body, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.FuncLit:
						visit(n.Body, n.Type.Results)
						return false
					case *ast.IfStmt:
						if testsMissFlag(n.Cond, flags, info) && returnsSuccess(n.Body, results, info) {
							misses = append(misses, successfulMiss{position: fset.Position(n.Pos()), function: name})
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

// lookupMissFlags returns the variables that hold the second value of a
// two-value assignment from a call, a map index or a type assertion in body.
func lookupMissFlags(body *ast.BlockStmt, info *types.Info) map[types.Object]bool {
	flags := make(map[types.Object]bool)
	ast.Inspect(body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 2 || len(assign.Rhs) != 1 {
			return true
		}
		switch ast.Unparen(assign.Rhs[0]).(type) {
		case *ast.CallExpr, *ast.IndexExpr, *ast.TypeAssertExpr:
		default:
			return true
		}
		ident, ok := assign.Lhs[1].(*ast.Ident)
		if !ok {
			return true
		}
		if object := info.ObjectOf(ident); object != nil {
			flags[object] = true
		}
		return true
	})
	return flags
}

func testsMissFlag(cond ast.Expr, flags map[types.Object]bool, info *types.Info) bool {
	cond = ast.Unparen(cond)
	if binary, ok := cond.(*ast.BinaryExpr); ok && binary.Op == token.LOR {
		return testsMissFlag(binary.X, flags, info) || testsMissFlag(binary.Y, flags, info)
	}
	not, ok := cond.(*ast.UnaryExpr)
	if !ok || not.Op != token.NOT {
		return false
	}
	ident, ok := ast.Unparen(not.X).(*ast.Ident)
	return ok && flags[info.ObjectOf(ident)]
}

func returnsSuccess(body *ast.BlockStmt, results *ast.FieldList, info *types.Info) bool {
	if len(body.List) != 1 || results == nil {
		return false
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	if !ok {
		return false
	}
	var resultTypes []types.Type
	for _, field := range results.List {
		count := max(len(field.Names), 1)
		for range count {
			resultTypes = append(resultTypes, info.TypeOf(field.Type))
		}
	}
	errorType := types.Universe.Lookup("error").Type()
	errorAt := slices.IndexFunc(resultTypes, func(typ types.Type) bool { return types.Identical(typ, errorType) })
	if errorAt < 0 {
		return false
	}
	if len(ret.Results) == 0 {
		return true
	}
	if len(ret.Results) != len(resultTypes) {
		return false
	}
	for i, result := range ret.Results {
		if i == errorAt {
			if !isNilIdent(result, info) {
				return false
			}
			continue
		}
		if !isZeroLiteral(result, info) {
			return false
		}
	}
	return true
}

func isNilIdent(expr ast.Expr, info *types.Info) bool {
	ident, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok {
		return false
	}
	_, isNil := info.ObjectOf(ident).(*types.Nil)
	return isNil
}

func isZeroLiteral(expr ast.Expr, info *types.Info) bool {
	expr = ast.Unparen(expr)
	if isNilIdent(expr, info) {
		return true
	}
	switch expr := expr.(type) {
	case *ast.Ident:
		return info.ObjectOf(expr) == types.Universe.Lookup("false")
	case *ast.BasicLit:
		return expr.Value == "0" || expr.Value == "\"\"" || expr.Value == "``"
	case *ast.CompositeLit:
		return len(expr.Elts) == 0
	}
	return false
}

const passSevenMissFixture = `package fixture

type typeRef struct{ id int }

func (t typeRef) complexID() (int, bool) { return t.id, t.id > 0 }

type complexType struct{ Base typeRef }

func validateBase(ct complexType) error {
	base, ok := ct.Base.complexID()
	if !ok {
		return nil
	}
	_ = base
	return nil
}

func lookup(m map[string]int, key string) (int, bool, error) {
	v, found := m[key]
	if !found || v < 0 {
		return 0, false, nil
	}
	return v, true, nil
}

func assert(v any) (n int, err error) {
	s, isString := v.(string)
	if !isString {
		return
	}
	return len(s), nil
}

func reported(m map[string]int, key string) error {
	if _, ok := m[key]; !ok {
		return errMissing
	}
	return nil
}

func valueReturned(m map[string]int, key string) (int, error) {
	v, ok := m[key]
	if !ok {
		return v, nil
	}
	return v, nil
}

func noErrorResult(m map[string]int, key string) bool {
	_, ok := m[key]
	if !ok {
		return false
	}
	return true
}

type missing struct{}

func (missing) Error() string { return "missing" }

var errMissing error = missing{}
`

func TestSuccessfulMissesReportsMissesAnsweredWithSuccess(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", passSevenMissFixture, 0)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := checkPackage(fset, nil, "fixture", []*ast.File{file})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, miss := range successfulMisses(checked.fset, checked.files, checked.info) {
		got = append(got, fmt.Sprintf("%d %s", miss.position.Line, miss.function))
	}
	want := []string{"11 fixture.validateBase", "20 fixture.lookup", "28 fixture.assert"}
	if !slices.Equal(got, want) {
		t.Errorf("successfulMisses = %q, want %q", got, want)
	}
}
