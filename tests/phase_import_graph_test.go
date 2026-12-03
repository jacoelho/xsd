package tests_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type listedPackage struct {
	ImportPath   string   `json:"ImportPath"`   //nolint:tagliatelle // go list -json uses exported field names.
	Name         string   `json:"Name"`         //nolint:tagliatelle // go list -json uses exported field names.
	Dir          string   `json:"Dir"`          //nolint:tagliatelle // go list -json uses exported field names.
	GoFiles      []string `json:"GoFiles"`      //nolint:tagliatelle // go list -json uses exported field names.
	CgoFiles     []string `json:"CgoFiles"`     //nolint:tagliatelle // go list -json uses exported field names.
	Imports      []string `json:"Imports"`      //nolint:tagliatelle // go list -json uses exported field names.
	TestImports  []string `json:"TestImports"`  //nolint:tagliatelle // go list -json uses exported field names.
	XTestImports []string `json:"XTestImports"` //nolint:tagliatelle // go list -json uses exported field names.
	Deps         []string `json:"Deps"`         //nolint:tagliatelle // go list -json uses exported field names.
	// ImportMap maps an import path a file spells to the package it names,
	// where the two differ: a package the standard library vendors.
	ImportMap map[string]string `json:"ImportMap"` //nolint:tagliatelle // go list -json uses exported field names.
}

const module = "github.com/jacoelho/xsd"

// importRow is the project packages one package imports: imports by its
// non-test files, which its tests may import as well, and testImports by its
// tests alone. A test-only package has no non-test file.
type importRow struct {
	imports     map[string]bool
	testImports map[string]bool
	testOnly    bool
}

func TestModuleImportAllowlist(t *testing.T) {
	rows := map[string]importRow{
		module: allowProjectImports(
			"internal/schema", "internal/source", "internal/validate", "xsderrors"),
		module + "/xsderrors": {},
		module + "/cmd/wasmxsd": allowProjectImports(
			"", "internal/format", "internal/validate", "xsderrors"),
		module + "/cmd/xmllint": allowProjectImports("", "xsderrors"),
		module + "/cmd/xsdweb":  {},
		module + "/tests": testOnlyImports(
			"", "internal/corpus", "internal/schema", "internal/validate", "xsderrors"),
		module + "/tools/oracles/measure": allowProjectImports("internal/corpus"),

		module + "/internal/corpus":         {},
		module + "/internal/diagnostictext": {},
		module + "/internal/schema": allowProjectImports(
			"internal/diagnostictext", "internal/lex", "internal/source", "internal/uriref", "internal/vocab",
			"internal/value", "internal/xmlstream", "internal/xsdregex", "xsderrors").
			withTestImports("internal/timeratio", "internal/validate"),
		module + "/internal/schema/internal/compilework": allowProjectImports(
			"internal/schema", "internal/source", "xsderrors"),
		module + "/internal/format": allowProjectImports(
			"internal/lex", "internal/vocab", "internal/xmlstream"),
		module + "/internal/lex":       {},
		module + "/internal/source":    allowProjectImports("internal/uriref", "xsderrors"),
		module + "/internal/timeratio": {},
		module + "/internal/value": allowProjectImports("internal/diagnostictext", "internal/lex", "internal/uriref", "internal/xsdregex", "xsderrors").
			withTestImports("internal/timeratio"),
		module + "/internal/valuebench": testOnlyImports("internal/value", "internal/xsdregex"),
		module + "/internal/uriref":     {},
		module + "/internal/validate": allowProjectImports(
			"internal/diagnostictext", "internal/lex", "internal/schema",
			"internal/value", "internal/vocab", "internal/xmlstream", "xsderrors").
			withTestImports("internal/source", "internal/timeratio"),
		module + "/internal/vocab":     {},
		module + "/internal/xmlstream": allowProjectImports("internal/diagnostictext", "internal/lex", "internal/vocab"),
		module + "/internal/xsdregex":  allowProjectImports("internal/lex"),
	}

	var builds []listedPackage
	for _, build := range moduleBuilds() {
		for _, pkg := range listPackagesEnv(t, build.environment(), "./...") {
			builds = append(builds, pkg)
		}
	}
	for _, problem := range checkImportAllowlist(rows, builds) {
		t.Error(problem)
	}
}

// checkImportAllowlist reports each package without a row, each project import
// of a non-test file outside its package's row, each project import of a test
// file, internal or external, that is neither in the row nor among the row's
// test imports, each non-test file of a test-only package, each row no package
// has, and each row entry that no build of its package imports: an import
// entry by a non-test file, a test-import entry by a test of a package whose
// non-test files may not import it. packages holds one record for each build
// of a package.
func checkImportAllowlist(rows map[string]importRow, packages []listedPackage) []string {
	var problems []string
	imported := make(map[string]map[string]bool)
	testImported := make(map[string]map[string]bool)
	for _, pkg := range packages {
		row, ok := rows[pkg.ImportPath]
		if !ok {
			problems = append(problems, pkg.ImportPath+" has no row in the import allowlist")
			continue
		}
		if imported[pkg.ImportPath] == nil {
			imported[pkg.ImportPath] = make(map[string]bool)
			testImported[pkg.ImportPath] = make(map[string]bool)
		}
		if row.testOnly && len(pkg.GoFiles) != 0 {
			problems = append(problems, pkg.ImportPath+" is test-only and has non-test files "+strings.Join(pkg.GoFiles, ", "))
		}
		for _, imp := range pkg.Imports {
			if !otherProjectPackage(pkg.ImportPath, imp) {
				continue
			}
			imported[pkg.ImportPath][imp] = true
			if !row.imports[imp] {
				problems = append(problems, pkg.ImportPath+" imports "+imp+" outside its row")
			}
		}
		for _, imp := range slices.Concat(pkg.TestImports, pkg.XTestImports) {
			if !otherProjectPackage(pkg.ImportPath, imp) || row.imports[imp] {
				continue
			}
			testImported[pkg.ImportPath][imp] = true
			if !row.testImports[imp] {
				problems = append(problems, "tests of "+pkg.ImportPath+" import "+imp+" outside its row")
			}
		}
	}
	for path, row := range rows {
		used, listed := imported[path]
		if !listed {
			problems = append(problems, "import allowlist row "+path+" names no package")
			continue
		}
		for imp := range row.imports {
			if !used[imp] {
				problems = append(problems, path+" does not import "+imp+", which its row allows")
			}
		}
		for imp := range row.testImports {
			if !testImported[path][imp] {
				problems = append(problems, "tests of "+path+" do not import "+imp+", which its row allows to tests alone")
			}
		}
	}
	slices.Sort(problems)
	return slices.Compact(problems)
}

func otherProjectPackage(pkg, imp string) bool {
	return imp != pkg && (imp == module || strings.HasPrefix(imp, module+"/"))
}

func TestCheckImportAllowlist(t *testing.T) {
	t.Parallel()
	const m = module
	rows := map[string]importRow{
		m:                 allowProjectImports("internal/a", "xsderrors"),
		m + "/xsderrors":  {},
		m + "/internal/a": allowProjectImports().withTestImports("xsderrors"),
		m + "/internal/b": testOnlyImports("internal/a"),
		m + "/cmd/c":      allowProjectImports("", "internal/a"),
	}
	conforming := []listedPackage{
		{ImportPath: m, Imports: []string{"fmt", m + "/internal/a", m + "/xsderrors"}, XTestImports: []string{m, m + "/xsderrors"}},
		{ImportPath: m + "/xsderrors", Imports: []string{"errors"}},
		{ImportPath: m + "/internal/a", TestImports: []string{m + "/xsderrors"}},
		{ImportPath: m + "/internal/b", TestImports: []string{m + "/internal/a"}, XTestImports: []string{m + "/internal/b"}},
		{ImportPath: m + "/cmd/c", Imports: []string{m}},
		{ImportPath: m + "/cmd/c", Imports: []string{m + "/internal/a"}},
	}
	replaced := func(pkg listedPackage) []listedPackage {
		packages := slices.Clone(conforming)
		packages[slices.IndexFunc(packages, func(p listedPackage) bool { return p.ImportPath == pkg.ImportPath })] = pkg
		return packages
	}
	tests := []struct {
		name     string
		packages []listedPackage
		want     []string
	}{
		{
			name:     "every import in its row and every row entry imported by some build",
			packages: conforming,
		},
		{
			name: "facade imports a package outside its row",
			packages: replaced(listedPackage{
				ImportPath: m,
				Imports:    []string{m + "/internal/a", m + "/internal/format", m + "/xsderrors"},
			}),
			want: []string{m + " imports " + m + "/internal/format outside its row"},
		},
		{
			name:     "package with an empty row imports the facade",
			packages: replaced(listedPackage{ImportPath: m + "/xsderrors", Imports: []string{m}}),
			want:     []string{m + "/xsderrors imports " + m + " outside its row"},
		},
		{
			name: "test-only package has a non-test file",
			packages: replaced(listedPackage{
				ImportPath:  m + "/internal/b",
				GoFiles:     []string{"b.go"},
				TestImports: []string{m + "/internal/a"},
			}),
			want: []string{m + "/internal/b is test-only and has non-test files b.go"},
		},
		{
			name: "test-only package's external tests import outside its row",
			packages: replaced(listedPackage{
				ImportPath:   m + "/internal/b",
				TestImports:  []string{m + "/internal/a"},
				XTestImports: []string{m + "/xsderrors"},
			}),
			want: []string{"tests of " + m + "/internal/b import " + m + "/xsderrors outside its row"},
		},
		{
			name:     "tests of a library package import a package outside its row",
			packages: replaced(listedPackage{ImportPath: m + "/xsderrors", Imports: []string{"errors"}, TestImports: []string{m}}),
			want:     []string{"tests of " + m + "/xsderrors import " + m + " outside its row"},
		},
		{
			name: "non-test file imports a package its row allows to tests alone",
			packages: replaced(listedPackage{
				ImportPath:  m + "/internal/a",
				Imports:     []string{m + "/xsderrors"},
				TestImports: []string{m + "/xsderrors"},
			}),
			want: []string{m + "/internal/a imports " + m + "/xsderrors outside its row"},
		},
		{
			name:     "test-import entry no test imports",
			packages: replaced(listedPackage{ImportPath: m + "/internal/a"}),
			want:     []string{"tests of " + m + "/internal/a do not import " + m + "/xsderrors, which its row allows to tests alone"},
		},
		{
			name:     "package without a row",
			packages: append(slices.Clone(conforming), listedPackage{ImportPath: m + "/internal/new"}),
			want:     []string{m + "/internal/new has no row in the import allowlist"},
		},
		{
			name:     "row entry no build imports",
			packages: replaced(listedPackage{ImportPath: m, Imports: []string{m + "/xsderrors"}}),
			want:     []string{m + " does not import " + m + "/internal/a, which its row allows"},
		},
		{
			name:     "row of a package that is not listed",
			packages: conforming[:3],
			want: []string{
				"import allowlist row " + m + "/cmd/c names no package",
				"import allowlist row " + m + "/internal/b names no package",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := checkImportAllowlist(rows, tt.packages); !slices.Equal(got, tt.want) {
				t.Fatalf("checkImportAllowlist() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLibraryPackagesAreContextFree(t *testing.T) {
	fset := token.NewFileSet()
	for _, path := range productionLibraryGoFiles(t, repoRoot(t)) {
		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		if importsPath(parsed, "context") {
			t.Fatalf("library file %s imports context", path)
		}
	}
}

func TestLibraryPackagesAreReflectionFree(t *testing.T) {
	fset := token.NewFileSet()
	for _, path := range productionLibraryGoFiles(t, repoRoot(t)) {
		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		if importsPath(parsed, "reflect") {
			t.Fatalf("library file %s imports reflect", path)
		}
	}
}

func TestSchemaSourceIOOwnership(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	sourceDir := filepath.Join(root, "internal", "source")
	fset := token.NewFileSet()
	var consumers []string
	for _, path := range productionLibraryGoFiles(t, root) {
		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		dir := filepath.Dir(path)
		for _, imp := range parsed.Imports {
			imported, ok := goImportPath(imp)
			if !ok {
				t.Fatalf("decode import path %s in %s", imp.Path.Value, path)
			}
			switch {
			case isSchemaFileIOImport(imported):
				if dir != sourceDir {
					t.Fatalf("library file %s imports source I/O package %s outside internal/source", path, imported)
				}
			case isNetworkTransportImport(imported):
				t.Fatalf("library file %s imports network-capable package %s", path, imported)
			}
		}
		if dir != sourceDir && !slices.Contains(consumers, dir) {
			consumers = append(consumers, dir)
		}
	}

	sources := loadModuleBuilds(t, fset, "./...")
	checked := make(map[string]bool, len(consumers))
	for _, dir := range consumers {
		importPath := moduleImportPath(t, root, dir)
		checked[importPath] = true
		problems, err := sourceUseProblems(fset, importPath, parsePackageBuilds(t, fset, sources, importPath, dir), sourceUses[importPath])
		if err != nil {
			t.Fatal(err)
		}
		for _, problem := range problems {
			t.Errorf("%s: %s", importPath, problem)
		}
		for _, name := range unbuiltFiles(t, sources, importPath, dir) {
			t.Errorf("%s: no build of the module compiles %s, so the names it uses are not read", importPath, name)
		}
	}
	for importPath := range sourceUses {
		if !checked[importPath] {
			t.Errorf("sourceUses has a row for %s, which is not a library package that consumes internal/source", importPath)
		}
	}
}

func TestSourceOwnershipSeesAReceiverDeclaredInAnotherFile(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		allowed []string
		want    []string
	}{
		{
			name:    "method outside the row",
			allowed: []string{"Source.Name"},
			want:    []string{"use.go:6:16: names internal/source Source.WithResolver, which its row of sourceUses does not list"},
		},
		{
			name:    "every method in the row",
			allowed: []string{"Source.Name", "Source.WithResolver"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := sourceUseFixtureProblems(t, tt.allowed, map[string]string{
				"declare.go": `package fixture

import "github.com/jacoelho/xsd/internal/source"

type request struct{ src source.Source }
`,
				"use.go": `package fixture

func name(r request) string { return r.src.Name() }

func rebind(r request) request {
	r.src = r.src.WithResolver(nil)
	return r
}
`,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("sourceUseProblems() =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestSourceOwnershipReadsAFileOnlyOneBuildCompiles(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	dir := filepath.Join(root, "tests", "testdata", "sourcebuilds")
	fset := token.NewFileSet()
	importPath := moduleImportPath(t, root, dir)
	sources := loadModuleBuilds(t, fset, "./tests/testdata/sourcebuilds")
	got, err := sourceUseProblems(fset, importPath, parsePackageBuilds(t, fset, sources, importPath, dir), []string{"File", "Key"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(dir, "bytes_386.go") + ":5:20: names internal/source Bytes, which its row of sourceUses does not list",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("sourceUseProblems() =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got, want := unbuiltFiles(t, sources, importPath, dir), []string{"opener_plan9.go"}; !slices.Equal(got, want) {
		t.Fatalf("unbuiltFiles() = %q, want %q", got, want)
	}
}

func TestSourceUseProblemsReportsEachMismatch(t *testing.T) {
	t.Parallel()
	got, err := sourceUseFixtureProblems(t, []string{"File", "Source.OpenInput"}, map[string]string{
		"fixture.go": `package fixture

import "github.com/jacoelho/xsd/internal/source"

var (
	file  = source.File
	bytes = source.Bytes
)
`,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"fixture.go:7:17: names internal/source Bytes, which its row of sourceUses does not list",
		"its row of sourceUses lists Source.OpenInput, which the package does not name",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("sourceUseProblems() =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestSourceUseProblemsRejectsAPackageThatDoesNotTypeCheck(t *testing.T) {
	t.Parallel()
	got, err := sourceUseFixtureProblems(t, nil, map[string]string{
		"fixture.go": `package fixture

func rebind(r request) request {
	r.src = r.src.WithResolver(nil)
	return r
}
`,
	})
	if err == nil {
		t.Fatalf("sourceUseProblems() = %q for a package with an undeclared type, want an error", got)
	}
}

func sourceUseFixtureProblems(t *testing.T, allowed []string, sources map[string]string) ([]string, error) {
	t.Helper()
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		file, err := parser.ParseFile(fset, name, sources[name], 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	host := packageBuild{name: "host", config: types.Config{Importer: importer.ForCompiler(fset, "source", nil)}, files: files}
	return sourceUseProblems(fset, "fixture", []packageBuild{host}, allowed)
}

const sourceImport = module + "/internal/source"

// sourceUses lists, for each library package that may name them, the
// functions and methods of internal/source its production code names. A
// library package without a row names none.
var sourceUses = map[string][]string{
	module: {"Bytes", "File", "Opener", "Source.WithResolver"},
	module + "/internal/schema": {
		"Key", "ResolverFailure",
		"Input.Discard", "Input.Finish",
		"ReferenceBase.CompositionBytes", "ReferenceBase.WithXMLBase",
		"Resolution.Source", "Resolution.Target",
		"Source.ContentFixedByName", "Source.Name", "Source.OpenInput", "Source.ReferenceBase",
		"Source.ResolveFrom", "Source.SameResolutionContext", "Source.SharesContent",
	},
}

// sourceUseProblems type-checks each build of the one package importPath and
// returns each function or method of internal/source a build names that
// allowed does not list, and each name allowed lists that no build names. A
// type error fails the check: an expression without a type would hide the
// methods called on it.
func sourceUseProblems(fset *token.FileSet, importPath string, builds []packageBuild, allowed []string) ([]string, error) {
	var problems []string
	named := make(map[string]bool)
	for _, b := range builds {
		info := &types.Info{Uses: make(map[*ast.Ident]types.Object)}
		if _, err := b.config.Check(importPath, fset, b.files, info); err != nil {
			return nil, fmt.Errorf("type-check %s for %s: %w", importPath, b.name, err)
		}
		for ident, obj := range info.Uses {
			fn, ok := obj.(*types.Func)
			if !ok || fn.Pkg() == nil || fn.Pkg().Path() != sourceImport {
				continue
			}
			name := fn.Name()
			if receiver := methodReceiverName(fn); receiver != "" {
				name = receiver + "." + name
			}
			named[name] = true
			if !slices.Contains(allowed, name) {
				problems = append(problems, fmt.Sprintf("%s: names internal/source %s, which its row of sourceUses does not list", fset.Position(ident.Pos()), name))
			}
		}
	}
	for _, name := range allowed {
		if !named[name] {
			problems = append(problems, fmt.Sprintf("its row of sourceUses lists %s, which the package does not name", name))
		}
	}
	slices.Sort(problems)
	return slices.Compact(problems), nil
}

func methodReceiverName(fn *types.Func) string {
	signature, ok := fn.Type().(*types.Signature)
	if !ok || signature.Recv() == nil {
		return ""
	}
	receiver := signature.Recv().Type()
	if pointer, pointerOK := receiver.(*types.Pointer); pointerOK {
		receiver = pointer.Elem()
	}
	named, namedOK := receiver.(*types.Named)
	if !namedOK {
		return ""
	}
	return named.Obj().Name()
}

func isSchemaFileIOImport(path string) bool {
	return path == "os" || strings.HasPrefix(path, "os/") ||
		path == "io/ioutil" || path == "syscall" ||
		path == "golang.org/x/sys" || strings.HasPrefix(path, "golang.org/x/sys/")
}

func isNetworkTransportImport(path string) bool {
	return path == "net" || path == "net/smtp" || path == "crypto/tls" ||
		path == "net/http" || strings.HasPrefix(path, "net/http/") ||
		path == "net/rpc" || strings.HasPrefix(path, "net/rpc/")
}

// testCommands are the commands under internal that only tests build and run,
// by module-relative directory. Their files are test code: no library file,
// and no production use of an internal export.
var testCommands = []string{"internal/schema/internal/compilework"}

// productionLibraryGoFiles returns the non-test Go files of the facade,
// xsderrors and the internal packages of the module at root, the test
// commands excluded.
func productionLibraryGoFiles(t *testing.T, root string) []string {
	t.Helper()
	files := productionRootFiles(t, root)
	skipped := make(map[string]bool, len(testCommands))
	for _, dir := range []string{"internal", "xsderrors"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if goCommandIgnores(entry.Name()) {
					return filepath.SkipDir
				}
				rel, relErr := filepath.Rel(root, path)
				if relErr != nil {
					return relErr
				}
				if slices.Contains(testCommands, filepath.ToSlash(rel)) {
					skipped[filepath.ToSlash(rel)] = true
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			files = append(files, path)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	for _, command := range testCommands {
		if !skipped[command] {
			t.Fatalf("testCommands lists %s, which is not a directory of the library tree", command)
		}
	}
	return files
}

// allowProjectImports returns the row of module-relative paths; the empty path
// is the root package.
func allowProjectImports(paths ...string) importRow {
	return importRow{imports: projectPackages(paths)}
}

func (r importRow) withTestImports(paths ...string) importRow {
	r.testImports = projectPackages(paths)
	return r
}

func testOnlyImports(paths ...string) importRow {
	return importRow{testOnly: true}.withTestImports(paths...)
}

func projectPackages(paths []string) map[string]bool {
	packages := make(map[string]bool, len(paths))
	for _, path := range paths {
		packages[strings.TrimSuffix(module+"/"+path, "/")] = true
	}
	return packages
}

func TestInternalPhasePackageImportGraph(t *testing.T) {
	packages := listPackages(t, "./internal/...")

	for _, path := range []string{
		"github.com/jacoelho/xsd/internal/schema",
		"github.com/jacoelho/xsd/internal/validate",
	} {
		if _, ok := packages[path]; !ok {
			t.Fatalf("phase package %s is missing", path)
		}
	}

	assertNoDeps(t, packages["github.com/jacoelho/xsd/internal/schema"],
		"github.com/jacoelho/xsd",
		"github.com/jacoelho/xsd/internal/validate",
	)
	assertNoDeps(t, packages["github.com/jacoelho/xsd/internal/validate"],
		"github.com/jacoelho/xsd",
	)
}

func TestValidationInputPackageImportGraph(t *testing.T) {
	packages := listPackages(t, "./internal/validate", "./internal/xmlstream")
	assertImports(t, packages["github.com/jacoelho/xsd/internal/validate"],
		"github.com/jacoelho/xsd/internal/xmlstream",
	)
	assertNoDeps(t, packages["github.com/jacoelho/xsd/internal/xmlstream"],
		"github.com/jacoelho/xsd/internal/validate",
		"github.com/jacoelho/xsd",
	)
}

func TestFormatPackageImportGraph(t *testing.T) {
	packages := listPackages(t, "./internal/format")
	assertImports(t, packages["github.com/jacoelho/xsd/internal/format"],
		"github.com/jacoelho/xsd/internal/xmlstream",
	)
	assertNoDeps(t, packages["github.com/jacoelho/xsd/internal/format"],
		"github.com/jacoelho/xsd",
		"github.com/jacoelho/xsd/internal/schema",
		"github.com/jacoelho/xsd/internal/validate",
	)
}

func TestPublicLibraryPackageSurface(t *testing.T) {
	t.Parallel()
	packages := listPackages(t, "./...")
	allowed := map[string]bool{
		"github.com/jacoelho/xsd":           true,
		"github.com/jacoelho/xsd/xsderrors": true,
	}
	for path, pkg := range packages {
		switch {
		case allowed[path]:
			continue
		case strings.Contains(path, "/internal/"):
			continue
		case strings.Contains(path, "/cmd/"):
			continue
		case strings.Contains(path, "/tools/") && pkg.Name == "main":
			continue
		case path == "github.com/jacoelho/xsd/tests":
			continue
		default:
			t.Fatalf("unexpected public library package %s", path)
		}
	}
}

func TestSourcePackageImportGraph(t *testing.T) {
	packages := listPackages(t, ".", "./internal/source")
	assertImports(t, packages["github.com/jacoelho/xsd"],
		"github.com/jacoelho/xsd/internal/source",
	)
	assertNoDeps(t, packages["github.com/jacoelho/xsd/internal/source"],
		"github.com/jacoelho/xsd",
		"github.com/jacoelho/xsd/internal/schema",
		"github.com/jacoelho/xsd/internal/validate",
		"github.com/jacoelho/xsd/internal/vocab",
	)
}

func listPackages(t *testing.T, patterns ...string) map[string]listedPackage {
	t.Helper()
	return listPackagesEnv(t, nil, patterns...)
}

// listPackagesEnv runs go list with env added to the environment and returns
// the packages it reports by import path; args are its flags and patterns.
func listPackagesEnv(t *testing.T, env []string, args ...string) map[string]listedPackage {
	t.Helper()
	args = append([]string{"list", "-json"}, args...)
	//nolint:gosec // test-controlled go list patterns only.
	cmd := exec.CommandContext(t.Context(), "go", args...)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(append(os.Environ(), "GOWORK=off"), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	packages := make(map[string]listedPackage)
	for dec.More() {
		var pkg listedPackage
		if err := dec.Decode(&pkg); err != nil {
			t.Fatalf("decode go list JSON: %v", err)
		}
		packages[pkg.ImportPath] = pkg
	}
	return packages
}

func assertImports(t *testing.T, pkg listedPackage, required ...string) {
	t.Helper()
	for _, want := range required {
		if !slices.Contains(pkg.Imports, want) {
			t.Fatalf("%s does not import required package %s", pkg.ImportPath, want)
		}
	}
}

func assertNoDeps(t *testing.T, pkg listedPackage, forbidden ...string) {
	t.Helper()
	for _, dep := range pkg.Deps {
		for _, bad := range forbidden {
			if forbiddenDependency(dep, bad) {
				t.Fatalf("%s depends on forbidden phase package %s via %s", pkg.ImportPath, bad, dep)
			}
		}
	}
}

func forbiddenDependency(dep, forbidden string) bool {
	if forbidden == "github.com/jacoelho/xsd" {
		return dep == forbidden
	}
	return dep == forbidden || strings.HasPrefix(dep, forbidden+"/")
}
