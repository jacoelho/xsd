package value

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestBenchmarksCallUnexportedCode keeps in this package only the benchmarks
// that need it: each calls an unexported function or method that a non-test
// file of the package declares. Any other benchmark can be written against
// the exported interface and belongs in internal/valuebench. Calls are matched
// by name: a call reached only through a test helper fails, and a call of
// another type's method that shares an unexported name passes.
func TestBenchmarksCallUnexportedCode(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	sources := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		data, readErr := os.ReadFile(entry.Name())
		if readErr != nil {
			t.Fatal(readErr)
		}
		sources[entry.Name()] = string(data)
	}
	declared, misplaced, err := benchmarkPlacement(sources)
	if err != nil {
		t.Fatal(err)
	}
	if declared == 0 {
		t.Fatal("the package declares no benchmark, so this test checks nothing; delete it with the rule it enforces")
	}
	for _, name := range misplaced {
		t.Errorf("%s calls no unexported function of the package; move it to internal/valuebench", name)
	}
}

func TestBenchmarkPlacementFixtures(t *testing.T) {
	t.Parallel()
	declared, misplaced, err := benchmarkPlacement(map[string]string{
		"parse.go": `package value

type Program struct{}

func parseThing(string) int { return 0 }

func (*Program) weigh() int { return 0 }

func (*Program) Requirements() int { return 0 }
`,
		"parse_test.go": `package value

import "testing"

func BenchmarkFunction(b *testing.B) {
	for b.Loop() {
		parseThing("1")
	}
}

func BenchmarkMethodInSubBenchmark(b *testing.B) {
	p := new(Program)
	b.Run("row", func(b *testing.B) {
		for b.Loop() {
			p.weigh()
		}
	})
}

func BenchmarkExportedMethod(b *testing.B) {
	p := new(Program)
	for b.Loop() {
		p.Requirements()
	}
}

func BenchmarkThroughTestHelper(b *testing.B) {
	for b.Loop() {
		parseForTest()
	}
}

func parseForTest() int { return parseThing("1") }
`,
		"external_test.go": `package value_test

import "testing"

func BenchmarkExternal(b *testing.B) {
	parseThing := func() {}
	for b.Loop() {
		parseThing()
	}
}
`,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"BenchmarkExportedMethod", "BenchmarkExternal", "BenchmarkThroughTestHelper"}
	if declared != 5 || !slices.Equal(misplaced, want) {
		t.Fatalf("benchmarkPlacement() = %d declared, misplaced %v; want 5 and %v", declared, misplaced, want)
	}
}

// benchmarkPlacement parses the files of one directory, keyed by file
// name, and returns how many benchmarks they declare and the sorted names of
// those that call no unexported function or method declared by a non-test
// file. A benchmark of an external test package is always one of those.
func benchmarkPlacement(sources map[string]string) (declared int, misplaced []string, err error) {
	fset := token.NewFileSet()
	unexported := make(map[string]bool)
	var testFiles []*ast.File
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		file, err := parser.ParseFile(fset, name, sources[name], parser.SkipObjectResolution)
		if err != nil {
			return 0, nil, err
		}
		if strings.HasSuffix(name, "_test.go") {
			testFiles = append(testFiles, file)
			continue
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && !fn.Name.IsExported() {
				unexported[fn.Name.Name] = true
			}
		}
	}
	for _, file := range testFiles {
		external := strings.HasSuffix(file.Name.Name, "_test")
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Benchmark") {
				continue
			}
			declared++
			if external || !callsAny(fn.Body, unexported) {
				misplaced = append(misplaced, fn.Name.Name)
			}
		}
	}
	slices.Sort(misplaced)
	return declared, misplaced, nil
}

// callsAny reports whether body calls a function or method named in names.
func callsAny(body *ast.BlockStmt, names map[string]bool) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			found = found || names[fun.Name]
		case *ast.SelectorExpr:
			found = found || names[fun.Sel.Name]
		}
		return !found
	})
	return found
}
