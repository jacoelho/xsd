package xmlstream_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/vocab"
)

// xmlPrefixComparers are the declarations that may compare a prefix with xml:
// resolvePrefix, which gives the xml prefix its namespace without a binding,
// validateNamespaceBinding, which constrains a declaration of it, and
// IsLexicalXMLSpaceName, which matches a lexical attribute name before
// namespace admission.
var xmlPrefixComparers = []string{"resolvePrefix", "validateNamespaceBinding", "IsLexicalXMLSpaceName"}

func TestOnlyResolvePrefixDecidesTheXMLPrefix(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	found := make(map[string]bool)
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			name := declarationName(decl)
			ast.Inspect(decl, func(node ast.Node) bool {
				for _, operand := range comparedOperands(node) {
					if !isXMLPrefix(operand) {
						continue
					}
					if slices.Contains(xmlPrefixComparers, name) {
						found[name] = true
						continue
					}
					t.Errorf("%s: %s compares a prefix with xml; resolve it with resolvePrefix and read the binding head", fset.Position(operand.Pos()), name)
				}
				return true
			})
		}
	}
	for _, name := range xmlPrefixComparers {
		if !found[name] {
			t.Errorf("%s is allowed to compare a prefix with xml but does not", name)
		}
	}
}

func declarationName(decl ast.Decl) string {
	if fn, ok := decl.(*ast.FuncDecl); ok {
		return fn.Name.Name
	}
	return "a declaration outside a function"
}

func comparedOperands(node ast.Node) []ast.Expr {
	switch node := node.(type) {
	case *ast.BinaryExpr:
		if node.Op == token.EQL || node.Op == token.NEQ {
			return []ast.Expr{node.X, node.Y}
		}
	case *ast.SwitchStmt:
		if node.Tag == nil {
			return nil
		}
		var operands []ast.Expr
		for _, stmt := range node.Body.List {
			if clause, ok := stmt.(*ast.CaseClause); ok {
				operands = append(operands, clause.List...)
			}
		}
		return operands
	}
	return nil
}

func isXMLPrefix(expr ast.Expr) bool {
	switch expr := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := expr.X.(*ast.Ident)
		return ok && pkg.Name == "vocab" && expr.Sel.Name == "XMLPrefix"
	case *ast.BasicLit:
		value, err := strconv.Unquote(expr.Value)
		return expr.Kind == token.STRING && err == nil && value == vocab.XMLPrefix
	}
	return false
}
