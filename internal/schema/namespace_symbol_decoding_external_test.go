package schema_test

import (
	"go/ast"
	"go/types"
	"slices"
	"testing"
)

func TestOnlyNamespaceOfSymbolDecodesANamespaceSymbol(t *testing.T) {
	t.Parallel()
	schema := loadSchemaPackage(t)
	id, ok := schema.pkg.Scope().Lookup("namespaceID").(*types.TypeName)
	if !ok {
		t.Fatal("internal/schema declares no namespaceID type")
	}
	var decoders []string
	for _, file := range schema.files {
		for _, unit := range declarationUnits(file) {
			decodes := false
			ast.Inspect(unit.node, func(n ast.Node) bool {
				call, isCall := n.(*ast.CallExpr)
				if !isCall || len(call.Args) != 1 {
					return true
				}
				fun := schema.info.Types[call.Fun]
				operand, computed := ast.Unparen(call.Args[0]).(*ast.BinaryExpr)
				if fun.IsType() && types.Identical(fun.Type, id.Type()) && computed && isArithmetic(operand.Op) {
					decodes = true
				}
				return true
			})
			if decodes {
				decoders = append(decoders, unit.name)
			}
		}
	}
	slices.Sort(decoders)
	if want := []string{"namespaceOfSymbol"}; !slices.Equal(decoders, want) {
		t.Fatalf("declarations converting arithmetic to a namespaceID = %v, want %v: a namespace symbol has one decoding", decoders, want)
	}
}
