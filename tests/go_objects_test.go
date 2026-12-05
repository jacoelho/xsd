package tests_test

import (
	"go/ast"
	"go/types"
)

// calledObject returns the object the function expression of a call names,
// through parentheses and type arguments: a function, method, builtin,
// variable or field, or the type of a conversion. It returns nil for a function
// literal or a call result.
func calledObject(info *types.Info, fun ast.Expr) types.Object {
	switch fun := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return info.Uses[fun]
	case *ast.SelectorExpr:
		if obj := info.Uses[fun.Sel]; obj != nil {
			return obj
		}
		if selection := info.Selections[fun]; selection != nil {
			return selection.Obj()
		}
	case *ast.IndexExpr:
		return calledObject(info, fun.X)
	case *ast.IndexListExpr:
		return calledObject(info, fun.X)
	}
	return nil
}

// receiverType returns the declared type that the receiver of method f
// names, or false for a function or a receiver that names none.
func receiverType(f *types.Func) (*types.TypeName, bool) {
	recv := f.Signature().Recv()
	if recv == nil {
		return nil, false
	}
	t := recv.Type()
	if p, pointer := t.(*types.Pointer); pointer {
		t = p.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil, false
	}
	return named.Obj(), true
}
