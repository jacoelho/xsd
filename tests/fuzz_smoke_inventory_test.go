package tests_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestFuzzSmokeRunsEveryFuzzTarget(t *testing.T) {
	root := repoRoot(t)
	makefile, err := os.ReadFile(filepath.Join(root, "Makefile")) //nolint:gosec // The test reads the Makefile of the repository it walks.
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range fuzzSmokeProblems(fuzzSmokeRecipe(string(makefile)), declaredFuzzTargets(t, root)) {
		t.Error(problem)
	}
}

func TestFuzzSmokeProblemsReportsEachMismatch(t *testing.T) {
	recipe := []string{
		"go test -run '^$$' -fuzz='^FuzzListed$$' -fuzztime=10s ./internal/a",
		"go test -run '^$$' -fuzz='^FuzzListed$$' -fuzztime=10s ./internal/a",
		"go test -run '^$$' -fuzz='^FuzzGone$$' -fuzztime=10s ./internal/a",
		"go test -run '^$$' -fuzz='^FuzzMoved$$' -fuzztime=10s ./internal/a",
		"go test -run '^$$' -fuzz=Fuzz -fuzztime=10s ./internal/a",
	}
	declared := []fuzzTarget{
		{pkg: "./internal/a", name: "FuzzListed"},
		{pkg: "./internal/a", name: "FuzzUnlisted"},
		{pkg: "./internal/b", name: "FuzzMoved"},
	}
	want := []string{
		"fuzz-smoke runs FuzzGone in ./internal/a, which declares no such fuzz target",
		"fuzz-smoke runs FuzzListed in ./internal/a more than once",
		"fuzz-smoke runs FuzzMoved in ./internal/a, which declares no such fuzz target",
		"fuzz-smoke does not run FuzzMoved of ./internal/b: add a line for it to the Makefile",
		"fuzz-smoke does not run FuzzUnlisted of ./internal/a: add a line for it to the Makefile",
		"fuzz-smoke recipe line is not one anchored fuzz target of one package: go test -run '^$$' -fuzz=Fuzz -fuzztime=10s ./internal/a",
	}
	slices.Sort(want)
	if got := fuzzSmokeProblems(recipe, declared); !slices.Equal(got, want) {
		t.Fatalf("fuzzSmokeProblems() =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := fuzzSmokeProblems(nil, nil); !slices.Equal(got, []string{"the Makefile has no fuzz-smoke recipe"}) {
		t.Fatalf("fuzzSmokeProblems() of an empty recipe = %q", got)
	}
}

type fuzzTarget struct {
	pkg  string
	name string
}

var fuzzSmokeLine = regexp.MustCompile(`^go test -run '\^\$\$' -fuzz='\^(Fuzz\w+)\$\$' -fuzztime=\S+ (\./\S+)$`)

// fuzzSmokeRecipe returns the recipe lines of the fuzz-smoke target.
func fuzzSmokeRecipe(makefile string) []string {
	_, rest, found := strings.Cut(makefile, "\nfuzz-smoke:\n")
	if !found {
		return nil
	}
	var recipe []string
	for line := range strings.SplitSeq(rest, "\n") {
		command, ok := strings.CutPrefix(line, "\t")
		if !ok {
			break
		}
		recipe = append(recipe, command)
	}
	return recipe
}

// fuzzSmokeProblems reports each declared fuzz target the recipe does not run,
// each recipe line that runs a target its package does not declare or runs
// one twice, and each line that is not one anchored target of one package. A
// line naming a missing target would otherwise pass while fuzzing nothing.
func fuzzSmokeProblems(recipe []string, declared []fuzzTarget) []string {
	if len(recipe) == 0 {
		return []string{"the Makefile has no fuzz-smoke recipe"}
	}
	var problems []string
	runs := make(map[fuzzTarget]int)
	for _, line := range recipe {
		match := fuzzSmokeLine.FindStringSubmatch(line)
		if match == nil {
			problems = append(problems, "fuzz-smoke recipe line is not one anchored fuzz target of one package: "+line)
			continue
		}
		runs[fuzzTarget{pkg: match[2], name: match[1]}]++
	}
	for _, target := range declared {
		if _, ok := runs[target]; !ok {
			problems = append(problems, fmt.Sprintf("fuzz-smoke does not run %s of %s: add a line for it to the Makefile", target.name, target.pkg))
		}
	}
	for target, count := range runs {
		if !slices.Contains(declared, target) {
			problems = append(problems, fmt.Sprintf("fuzz-smoke runs %s in %s, which declares no such fuzz target", target.name, target.pkg))
		}
		if count > 1 {
			problems = append(problems, fmt.Sprintf("fuzz-smoke runs %s in %s more than once", target.name, target.pkg))
		}
	}
	slices.Sort(problems)
	return problems
}

// declaredFuzzTargets returns every fuzz target a test file of the module
// declares, under any build constraint, with its package directory relative
// to root.
func declaredFuzzTargets(t *testing.T, root string) []fuzzTarget {
	t.Helper()
	var declared []fuzzTarget
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && (skippedDirectory(entry.Name()) || entry.Name() == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Fuzz") && isTestFunctionName(fn.Name.Name) {
				declared = append(declared, fuzzTarget{pkg: "./" + filepath.ToSlash(dir), name: fn.Name.Name})
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return declared
}
