package schema_test

import (
	"go/ast"
	"go/types"
	"slices"
	"testing"
)

// contentCompletion is the function validation calls at every element end.
const contentCompletion = "Schema.CompleteContent"

// TestContentCompletionWorkIsConstant requires an element end to cost the same
// for every content model, whatever its width.
func TestContentCompletionWorkIsConstant(t *testing.T) {
	t.Parallel()
	requireLoopFreeWork(t, contentCompletion)
}

// requireLoopFreeWork follows each call from entry that statically names a
// function of internal/schema and reports a for or range statement, a call
// back into a function being followed, and any other call than a conversion,
// len, panic, which ends the call, or one of boundedCalls, whose work it does
// not see.
func requireLoopFreeWork(t *testing.T, entry string, boundedCalls ...string) {
	t.Helper()
	schema := loadSchemaPackage(t)
	bodies := map[*types.Func]*ast.FuncDecl{}
	var entryFunc *types.Func
	for _, file := range schema.files {
		for _, fn := range functionBodies(file) {
			declared, ok := schema.info.Defs[fn.Name].(*types.Func)
			if !ok {
				continue
			}
			bodies[declared] = fn
			if funcKey(fn) == entry {
				entryFunc = declared
			}
		}
	}
	if entryFunc == nil {
		t.Fatalf("internal/schema declares no %s", entry)
	}
	following := map[*types.Func]bool{}
	var follow func(fn *types.Func)
	follow = func(fn *types.Func) {
		following[fn] = true
		defer delete(following, fn)
		ast.Inspect(bodies[fn].Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ForStmt, *ast.RangeStmt:
				t.Errorf("%s: %s loops on the way from %s", schema.fset.Position(n.Pos()), funcKey(bodies[fn]), entry)
			case *ast.CallExpr:
				if schema.info.Types[n.Fun].IsType() {
					return true
				}
				var callee types.Object
				switch fun := ast.Unparen(n.Fun).(type) {
				case *ast.Ident:
					callee = schema.info.Uses[fun]
				case *ast.SelectorExpr:
					callee = schema.info.Uses[fun.Sel]
				}
				if callee == types.Universe.Lookup("len") || callee == types.Universe.Lookup("panic") {
					return true
				}
				called, isFunc := callee.(*types.Func)
				if isFunc {
					called = called.Origin()
				}
				switch {
				case isFunc && called.Pkg() != nil && slices.Contains(boundedCalls, called.Pkg().Path()+"."+called.Name()):
				case !isFunc || bodies[called] == nil:
					t.Errorf("%s: %s makes a call whose work the guard does not see", schema.fset.Position(n.Pos()), funcKey(bodies[fn]))
				case following[called]:
					t.Errorf("%s: %s calls %s, which is calling it", schema.fset.Position(n.Pos()), funcKey(bodies[fn]), funcKey(bodies[called]))
				default:
					follow(called)
				}
			}
			return true
		})
	}
	follow(entryFunc)
}
