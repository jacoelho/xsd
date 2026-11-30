package tests_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rootFacadeTestFiles lists the root test files that test or benchmark the
// facade. No other root file declares a test, example, fuzz target or
// benchmark; ARCHITECTURE.md (Tests And Enforcement) owns the rule.
var rootFacadeTestFiles = []string{
	"compile_test.go",
	"engine_benchmark_test.go",
	"public_api_test.go",
	"session_ownership_benchmark_test.go",
	"session_test.go",
	"source_test.go",
	"unsupported_classification_test.go",
	"xsd_example_test.go",
}

func TestRootTestFilesTargetTheFacade(t *testing.T) {
	root := repoRoot(t)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read root: %v", err)
	}
	listed := make(map[string]bool, len(rootFacadeTestFiles))
	for _, name := range rootFacadeTestFiles {
		listed[name] = false
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, "_test.go") {
			continue
		}
		if _, ok := listed[name]; ok {
			listed[name] = true
			continue
		}
		parsed, err := parser.ParseFile(fset, filepath.Join(root, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		var tests []string
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			for _, prefix := range []string{"Test", "Example", "Fuzz", "Benchmark"} {
				if strings.HasPrefix(fn.Name.Name, prefix) {
					tests = append(tests, fn.Name.Name)
				}
			}
		}
		if len(tests) != 0 {
			t.Errorf("%s is not a facade test file and holds %s: a root test or benchmark targets the facade and lives in a file rootFacadeTestFiles lists; any other test is a corpus case or lives in the package it tests, and any other benchmark lives in the package it measures", name, strings.Join(tests, ", "))
		}
	}
	for name, found := range listed {
		if !found {
			t.Errorf("rootFacadeTestFiles lists %s, which is not a root test file", name)
		}
	}
}

func TestRootTestsUsePublicPackage(t *testing.T) {
	root := repoRoot(t)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read root: %v", err)
	}
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(root, name)
		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		if parsed.Name.Name != "xsd_test" {
			t.Fatalf("%s package = %s, want xsd_test", path, parsed.Name.Name)
		}
		for _, imp := range parsed.Imports {
			importPath, ok := goImportPath(imp)
			if !ok {
				t.Fatalf("decode import path %s in %s", imp.Path.Value, path)
			}
			if strings.Contains(importPath, "/internal/") {
				t.Fatalf("%s imports internal package %s", path, importPath)
			}
		}
	}
}
