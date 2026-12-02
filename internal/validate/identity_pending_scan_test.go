package validate

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// pendingScans lists the functions that may loop to the end of the pending
// selections or field slots, each with what bounds the loop.
var pendingScans = map[string]string{
	"identityEvaluation.finishSelections":     "starts at the run of the ending element's depth, which that element's end finishes",
	"identityEvaluation.unlinkSelectionsFrom": "starts at the run of the ending element's depth, called by finishSelections",
}

// TestIdentityCodeDoesNotScanPendingSelections requires every loop over the
// pending selections or field slots to be one pendingScans lists: a range over
// either, or a for statement whose condition reads the length of either. A
// node that pays for every pending selection makes a document cost its nodes
// times MaxIdentityEntries. It reads the names selections and fieldValues, so
// a loop over an alias of them passes.
func TestIdentityCodeDoesNotScanPendingSelections(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	scanned := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			key := funcKey(fn)
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if !scansPendingIdentityState(n) {
					return true
				}
				scanned[key] = true
				if _, listed := pendingScans[key]; !listed {
					t.Errorf("%s: %s loops over the pending selections or field slots", fset.Position(n.Pos()), key)
				}
				return true
			})
		}
	}
	for key := range pendingScans {
		if !scanned[key] {
			t.Errorf("pendingScans lists %s, which has no such loop", key)
		}
	}
}

func funcKey(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return fn.Name.Name
	}
	recv := fn.Recv.List[0].Type
	if star, ok := recv.(*ast.StarExpr); ok {
		recv = star.X
	}
	if ident, ok := recv.(*ast.Ident); ok {
		return ident.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

func scansPendingIdentityState(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.RangeStmt:
		return namesPendingIdentityState(n.X)
	case *ast.ForStmt:
		if n.Cond == nil {
			return false
		}
		scans := false
		ast.Inspect(n.Cond, func(c ast.Node) bool {
			call, ok := c.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			if fun, ok := call.Fun.(*ast.Ident); ok && fun.Name == "len" && namesPendingIdentityState(call.Args[0]) {
				scans = true
			}
			return true
		})
		return scans
	}
	return false
}

func namesPendingIdentityState(expr ast.Expr) bool {
	var name string
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		name = expr.Name
	case *ast.SelectorExpr:
		name = expr.Sel.Name
	}
	return name == "selections" || name == "fieldValues"
}
