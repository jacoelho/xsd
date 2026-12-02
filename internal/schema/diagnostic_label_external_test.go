package schema_test

import (
	"go/ast"
	"go/types"
	"testing"
)

// TestDiagnosticLabelsAreNotBoundToVariables requires the non-test files of
// internal/schema to format a name for a diagnostic where the diagnostic is
// built: no assignment or variable declaration binds the result of
// schemaBuild.formatName or nameTable.Format. A label bound at the top of a
// function is formatted, one string allocation, for every reference and
// declaration that reports nothing. The guard does not see a label formatted
// as the argument of a call that reports only on some path.
func TestDiagnosticLabelsAreNotBoundToVariables(t *testing.T) {
	t.Parallel()
	schema := loadSchemaPackage(t)
	formats := func(expr ast.Expr) bool {
		call, ok := ast.Unparen(expr).(*ast.CallExpr)
		if !ok {
			return false
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		method, ok := schema.info.Uses[selector.Sel].(*types.Func)
		if !ok || method.Pkg() != schema.pkg {
			return false
		}
		receiver := method.Signature().Recv()
		if receiver == nil {
			return false
		}
		typ := receiver.Type()
		if pointer, isPointer := typ.(*types.Pointer); isPointer {
			typ = pointer.Elem()
		}
		named, ok := typ.(*types.Named)
		if !ok {
			return false
		}
		owner := named.Obj().Name()
		return owner == "schemaBuild" && method.Name() == "formatName" || owner == "nameTable" && method.Name() == "Format"
	}
	found := false
	for _, file := range schema.files {
		ast.Inspect(file, func(n ast.Node) bool {
			var values []ast.Expr
			switch n := n.(type) {
			case *ast.AssignStmt:
				values = n.Rhs
			case *ast.ValueSpec:
				values = n.Values
			}
			for _, value := range values {
				if formats(value) {
					t.Errorf("%s: a formatted name is bound to a variable; format it in the branch that reports it", schema.fset.Position(value.Pos()))
				}
			}
			if call, ok := n.(*ast.CallExpr); ok && formats(call) {
				found = true
			}
			return true
		})
	}
	if !found {
		t.Error("no call of schemaBuild.formatName or nameTable.Format found; the guard no longer recognises them")
	}
}
