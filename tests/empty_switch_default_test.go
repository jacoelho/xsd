package tests_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestModuleHasNoEmptySwitchDefault(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	fset := token.NewFileSet()
	var problems []string
	for _, dir := range moduleGoPackageDirs(t, root) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			problems = append(problems, emptySwitchDefaults(fset, file)...)
		}
	}
	for _, problem := range problems {
		t.Error(problem)
	}
}

// emptySwitchDefaults reports each default clause of a switch or type switch
// in file that holds no statement. A select's default is not reported: an
// empty one makes the select non-blocking.
func emptySwitchDefaults(fset *token.FileSet, file *ast.File) []string {
	var problems []string
	ast.Inspect(file, func(n ast.Node) bool {
		var body *ast.BlockStmt
		switch stmt := n.(type) {
		case *ast.SwitchStmt:
			body = stmt.Body
		case *ast.TypeSwitchStmt:
			body = stmt.Body
		default:
			return true
		}
		for _, clause := range body.List {
			if clause, ok := clause.(*ast.CaseClause); ok && clause.List == nil && len(clause.Body) == 0 {
				problems = append(problems, fmt.Sprintf("%s: empty default clause; delete it, since a switch without a matching case does nothing", fset.Position(clause.Pos())))
			}
		}
		return true
	})
	return problems
}

const emptySwitchDefaultFixture = `package fixture

func classify(v any, n int, done chan struct{}) int {
	switch n {
	case 1:
		return 1
	default:
	}
	switch v.(type) {
	case int:
		return 2
	default:
	}
	switch {
	case n > 2:
	default:
		return 3
	}
	switch n {
	case 4:
	}
	select {
	case <-done:
	default:
	}
	return 0
}
`

func TestEmptySwitchDefaultsReportsSwitchAndTypeSwitchButNotSelect(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", emptySwitchDefaultFixture, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"fixture.go:7:2: empty default clause; delete it, since a switch without a matching case does nothing",
		"fixture.go:12:2: empty default clause; delete it, since a switch without a matching case does nothing",
	}
	if got := emptySwitchDefaults(fset, file); !slices.Equal(got, want) {
		t.Errorf("emptySwitchDefaults = %q, want %q", got, want)
	}
}
