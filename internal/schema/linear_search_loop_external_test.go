package schema_test

import (
	"go/ast"
	"go/types"
	"testing"
)

// linearSearchesInLoops lists the functions of internal/schema whose loops
// call a linear search of package slices, each with the bound that keeps the
// loop from growing with the schema.
var linearSearchesInLoops = map[string]string{
	"particlesNeedUPACheck":       "the slice searched holds at most upaNameScanLimit names; a wider set records them in particleNameSet",
	"checkSchemaAttributesSyntax": "the slice searched is the result of allowedSchemaAttributes, at most fourteen names",
	"firstInBaseChain":            "every search charges MaxSchemaDependencySteps one step for each unionMembersPerStep members it can read",
}

// TestLinearSearchesInLoopsAreBounded rejects a call of slices.Contains,
// slices.ContainsFunc, slices.Index or slices.IndexFunc inside a for or range
// statement of the non-test files of internal/schema, unless its function is
// listed in linearSearchesInLoops with the bound that makes the product of the
// loop and the search independent of the schema's size. A search inside a
// loop charged to no budget is work that grows with the product of two
// component counts. The guard sees only a search written in the loop, not one
// in a function the loop calls, and a listed function that no longer searches
// in a loop fails as stale.
func TestLinearSearchesInLoopsAreBounded(t *testing.T) {
	t.Parallel()
	schema := loadSchemaPackage(t)
	searches := map[string]bool{"Contains": true, "ContainsFunc": true, "Index": true, "IndexFunc": true}
	isSearch := func(call *ast.CallExpr) bool {
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			if index, isIndex := call.Fun.(*ast.IndexExpr); isIndex {
				selector, ok = index.X.(*ast.SelectorExpr)
			}
		}
		if !ok || !searches[selector.Sel.Name] {
			return false
		}
		fn, ok := schema.info.Uses[selector.Sel].(*types.Func)
		return ok && fn.Pkg() != nil && fn.Pkg().Path() == "slices"
	}
	seen := make(map[string]bool)
	for _, file := range schema.files {
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := functionName(fn)
			var visit func(n ast.Node, inLoop bool)
			visit = func(n ast.Node, inLoop bool) {
				ast.Inspect(n, func(child ast.Node) bool {
					switch child := child.(type) {
					case *ast.ForStmt:
						if child != n {
							visit(child.Body, true)
							return false
						}
					case *ast.RangeStmt:
						if child != n {
							visit(child.Body, true)
							return false
						}
					case *ast.CallExpr:
						if inLoop && isSearch(child) {
							seen[name] = true
							if _, allowed := linearSearchesInLoops[name]; !allowed {
								t.Errorf("%s: %s searches a slice inside a loop; index the search or list the bound that makes it safe", schema.fset.Position(child.Pos()), name)
							}
						}
					}
					return true
				})
			}
			visit(fn.Body, false)
		}
	}
	for name := range linearSearchesInLoops {
		if !seen[name] {
			t.Errorf("%s is listed in linearSearchesInLoops but searches no slice inside a loop", name)
		}
	}
}

func functionName(fn *ast.FuncDecl) string {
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
