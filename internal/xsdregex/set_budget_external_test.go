package xsdregex_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"
)

// unmeteredSetBuilders names the functions that build a set
// without charging a pattern, each with the only functions that may name it.
// A use outside every function declaration initialises a fixed set of the
// package. The kernels of the charged union and subtraction take no budget
// either: only the operation that charges for one may name it.
var unmeteredSetBuilders = map[string][]string{
	"setFromRanges":    {"setFromLexRanges", "unionSets"},
	"setFromLexRanges": {},
	"unionSets":        {},
	"withoutRunes":     {},
	"mergeRangeSets":   {"unionMany"},
	"subtractRange":    {"subtractSets"},
}

const budgetType = "buildBudget"

// budgetOwners names the functions that may create a budget.
var budgetOwners = []string{"newParser", "compileDFA", "withoutRunes"}

// TestSetWorkAlwaysHasABudget fails a function of the package that reaches a
// set constructor taking no budget, or that creates a budget of its own, so
// the set work of a parse can only run through the operations that charge the
// parser's budget.
func TestSetWorkAlwaysHasABudget(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	declared := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, violation := range setBudgetViolations(fset, file, declared) {
			t.Error(violation)
		}
	}
	listed := append([]string{budgetType}, budgetOwners...)
	for builder, callers := range unmeteredSetBuilders {
		listed = append(append(listed, builder), callers...)
	}
	for _, name := range listed {
		if !declared[name] {
			t.Errorf("the package declares no %s; the guard lists a name it does not have", name)
		}
	}
}

func TestSetBudgetLintFixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		bad  bool
	}{
		{"fixed set", "var fixed = setFromRanges(nil)", false},
		{"fixed set built by a literal function", "var fixed = func() rangeSet { return unionSets(a, withoutRunes(b, 'x')) }()", false},
		{"charged operation", "func (p *parser) f() { intersectSets(a, b, &p.sets) }", false},
		{"budget passed on", "func f(budget *buildBudget) { subtractSets(a, b, budget) }", false},
		{"listed caller", "func unionSets(a, b rangeSet) rangeSet { return setFromRanges(nil) }", false},
		{"listed owner", "func newParser() parser { return parser{sets: buildBudget{remaining: 1}} }", false},
		{"kernel in the operation that charges for it", "func unionMany(sets []rangeSet, budget *buildBudget) rangeSet { return rangeSet{ranges: mergeRangeSets(sets, len(sets))} }", false},
		{"merge kernel in a parser method", "func (p *parser) f(sets []rangeSet) rangeSet { return rangeSet{ranges: mergeRangeSets(sets, len(sets))} }", true},
		{"subtraction kernel in a parser method", "func (p *parser) f(a, b rangeSet) (out []runeRange) { for _, ar := range a.ranges { out, _ = subtractRange(out, ar, b.ranges, 0) }; return out }", true},
		{"constructor in a parser method", "func (p *parser) f() rangeSet { return setFromRanges(nil) }", true},
		{"unmetered union in a function", "func f() rangeSet { return unionSets(a, b) }", true},
		{"constructor in a closure of a function", "func f() func() rangeSet { return func() rangeSet { return setFromLexRanges(nil) } }", true},
		{"constructor taken as a value", "func f() { build := withoutRunes; build(a) }", true},
		{"budget literal", "func f() { budget := buildBudget{remaining: 1}; intersectSets(a, b, &budget) }", true},
		{"zero budget", "func f() { var budget buildBudget; intersectSets(a, b, &budget) }", true},
		{"allocated budget", "func f() { intersectSets(a, b, new(buildBudget)) }", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "fixture.go", "package fixture\n\n"+tt.body, 0)
			if err != nil {
				t.Fatal(err)
			}
			violations := setBudgetViolations(fset, file, map[string]bool{})
			if bad := len(violations) != 0; bad != tt.bad {
				t.Errorf("violations = %v, want some: %v", violations, tt.bad)
			}
		})
	}
}

// setBudgetViolations reports each use, in the body of a function
// declaration of file, of an unmetered set builder or of the budget type by a
// function not listed for it. It records in declared the functions and types
// file declares.
func setBudgetViolations(fset *token.FileSet, file *ast.File, declared map[string]bool) []string {
	var violations []string
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if spec, ok := spec.(*ast.TypeSpec); ok {
					declared[spec.Name.Name] = true
				}
			}
		case *ast.FuncDecl:
			function := decl.Name.Name
			declared[function] = true
			if decl.Body == nil {
				continue
			}
			ast.Inspect(decl.Body, func(n ast.Node) bool {
				used, ok := n.(*ast.Ident)
				if !ok {
					return true
				}
				position := fset.Position(used.Pos()).String()
				if callers, unmetered := unmeteredSetBuilders[used.Name]; unmetered && !slices.Contains(callers, function) {
					violations = append(violations, position+": "+function+" uses "+used.Name+", which charges no budget; a parse builds sets with the operations that take one")
				}
				if used.Name == budgetType && !slices.Contains(budgetOwners, function) {
					violations = append(violations, position+": "+function+" creates a "+budgetType+"; a set operation charges the budget its caller passes")
				}
				return true
			})
		}
	}
	return violations
}
