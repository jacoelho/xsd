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

// rootFacadeTestFiles lists the root test files that test or benchmark the
// facade. No other root file declares a test, example, fuzz target or
// benchmark; ARCHITECTURE.md (Tests And Enforcement) owns the rule.
var rootFacadeTestFiles = []string{
	"compile_test.go",
	"engine_benchmark_test.go",
	"external_api_smoke_test.go",
	"public_diagnostic_types_test.go",
	"session_ownership_benchmark_test.go",
	"session_test.go",
	"source_test.go",
	"unsupported_classification_test.go",
	"xsd_example_test.go",
}

func TestRootTestFilesTargetTheFacade(t *testing.T) {
	listed := make(map[string]bool, len(rootFacadeTestFiles))
	for _, name := range rootFacadeTestFiles {
		listed[name] = false
	}
	for name, targets := range declaredTestTargets(t, repoRoot(t)) {
		if _, ok := listed[name]; ok {
			listed[name] = true
			continue
		}
		if len(targets) != 0 {
			t.Errorf("%s is not a facade test file and holds %s: a root test or benchmark targets the facade and lives in a file rootFacadeTestFiles lists; any other test is a corpus case or lives in the package it tests, and any other benchmark lives in the package it measures", name, strings.Join(targets, ", "))
		}
	}
	for name, found := range listed {
		if !found {
			t.Errorf("rootFacadeTestFiles lists %s, which is not a root test file", name)
		}
	}
}

// declaredTestTargets returns the tests, examples, fuzz targets and benchmarks
// each test file of dir declares, under any build constraint.
func declaredTestTargets(t *testing.T, dir string) map[string][]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	fset := token.NewFileSet()
	declared := make(map[string][]string)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		declared[name] = nil
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil {
				continue
			}
			for _, prefix := range []string{"Test", "Example", "Fuzz", "Benchmark"} {
				if strings.HasPrefix(fn.Name.Name, prefix) {
					declared[name] = append(declared[name], fn.Name.Name)
				}
			}
		}
	}
	return declared
}

// testsFileClass is the reason a test file lives in tests and not in the
// package it tests.
type testsFileClass string

const (
	corpusHarness          testsFileClass = "corpus harness"
	moduleWideGuard        testsFileClass = "module-wide guard"
	largeDocumentBenchmark testsFileClass = "large-document benchmark"
)

// testsTestFiles lists every file of tests that declares a test, example,
// fuzz target or benchmark, with its class. ARCHITECTURE.md (Tests And
// Enforcement) owns the classes.
var testsTestFiles = map[string]testsFileClass{
	"architecture_names_test.go":         moduleWideGuard,
	"ci_workflow_test.go":                moduleWideGuard,
	"constant_parameters_test.go":        moduleWideGuard,
	"diagnostic_code_producers_test.go":  moduleWideGuard,
	"empty_switch_default_test.go":       moduleWideGuard,
	"facade_diagnostic_names_test.go":    moduleWideGuard,
	"forwarding_functions_test.go":       moduleWideGuard,
	"guard_directory_walk_test.go":       moduleWideGuard,
	"fuzz_smoke_inventory_test.go":       moduleWideGuard,
	"harness_allowlist_test.go":          corpusHarness,
	"harness_error_test.go":              corpusHarness,
	"harness_manifest_test.go":           corpusHarness,
	"harness_test.go":                    corpusHarness,
	"internal_invariant_cause_test.go":   moduleWideGuard,
	"large_benchmark_test.go":            largeDocumentBenchmark,
	"namespace_text_fixtures_test.go":    moduleWideGuard,
	"namespace_text_readers_test.go":     moduleWideGuard,
	"nil_dependency_test.go":             moduleWideGuard,
	"oracle_observations_check_test.go":  corpusHarness,
	"oracle_observations_test.go":        corpusHarness,
	"payments_benchmark_test.go":         largeDocumentBenchmark,
	"phase_boundary_test.go":             moduleWideGuard,
	"phase_import_graph_test.go":         moduleWideGuard,
	"resource_limits_doc_test.go":        moduleWideGuard,
	"stream_borrow_fixtures_test.go":     moduleWideGuard,
	"stream_boundary_test.go":            moduleWideGuard,
	"test_file_placement_test.go":        moduleWideGuard,
	"test_only_exports_fixtures_test.go": moduleWideGuard,
	"test_only_exports_test.go":          moduleWideGuard,
}

func TestTestsFilesHaveAListedClass(t *testing.T) {
	declared := declaredTestTargets(t, filepath.Join(repoRoot(t), "tests"))
	for _, problem := range testsFileClassProblems(testsTestFiles, declared) {
		t.Error(problem)
	}
}

func TestTestsFileClassProblems(t *testing.T) {
	t.Parallel()
	listed := map[string]testsFileClass{
		"guard_test.go":     moduleWideGuard,
		"workload_test.go":  largeDocumentBenchmark,
		"gone_test.go":      corpusHarness,
		"helpers_test.go":   moduleWideGuard,
		"mislabel_test.go":  testsFileClass("package test"),
		"benchmark_test.go": moduleWideGuard,
	}
	declared := map[string][]string{
		"guard_test.go":     {"TestGuard"},
		"workload_test.go":  {"BenchmarkWorkload", "TestWorkloadIsFrozen"},
		"helpers_test.go":   nil,
		"mislabel_test.go":  {"TestMislabel"},
		"benchmark_test.go": {"TestGuard", "BenchmarkGuard"},
		"package_test.go":   {"TestOnePackage", "FuzzOnePackage"},
		"support_test.go":   nil,
	}
	want := []string{
		"benchmark_test.go holds BenchmarkGuard and is listed as module-wide guard: a benchmark in tests is a large-document workload in a file listed as large-document benchmark, and any other benchmark lives in the package it measures",
		"package_test.go holds TestOnePackage, FuzzOnePackage and is not in testsTestFiles: a test file in tests is listed with its class, and a test of one package lives in that package",
		"testsTestFiles lists gone_test.go, which is not a test file of tests",
		"testsTestFiles lists helpers_test.go, which declares no test, example, fuzz target or benchmark",
		"testsTestFiles lists mislabel_test.go as package test, which is not a class",
	}
	if got := testsFileClassProblems(listed, declared); !slices.Equal(got, want) {
		t.Fatalf("testsFileClassProblems() =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// testsFileClassProblems reports each file of declared that holds a target and
// has no class in listed, each listed file that is missing, holds no target or
// has an unknown class, and each benchmark outside a large-document benchmark
// file. declared maps every test file of the directory to its targets.
func testsFileClassProblems(listed map[string]testsFileClass, declared map[string][]string) []string {
	var problems []string
	for name, targets := range declared {
		class, ok := listed[name]
		if !ok {
			if len(targets) != 0 {
				problems = append(problems, fmt.Sprintf("%s holds %s and is not in testsTestFiles: a test file in tests is listed with its class, and a test of one package lives in that package", name, strings.Join(targets, ", ")))
			}
			continue
		}
		if len(targets) == 0 {
			problems = append(problems, fmt.Sprintf("testsTestFiles lists %s, which declares no test, example, fuzz target or benchmark", name))
		}
		benchmarks := slices.DeleteFunc(slices.Clone(targets), func(target string) bool {
			return !strings.HasPrefix(target, "Benchmark")
		})
		if len(benchmarks) != 0 && class != largeDocumentBenchmark {
			problems = append(problems, fmt.Sprintf("%s holds %s and is listed as %s: a benchmark in tests is a large-document workload in a file listed as %s, and any other benchmark lives in the package it measures", name, strings.Join(benchmarks, ", "), class, largeDocumentBenchmark))
		}
	}
	for name, class := range listed {
		if _, ok := declared[name]; !ok {
			problems = append(problems, fmt.Sprintf("testsTestFiles lists %s, which is not a test file of tests", name))
		}
		switch class {
		case corpusHarness, moduleWideGuard, largeDocumentBenchmark:
		default:
			problems = append(problems, fmt.Sprintf("testsTestFiles lists %s as %s, which is not a class", name, class))
		}
	}
	slices.Sort(problems)
	return problems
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
