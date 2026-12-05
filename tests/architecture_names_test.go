package tests_test

import (
	"errors"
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
	"unicode"
)

// architectureNonGoNames are the code-shaped names ARCHITECTURE.md uses for
// things the module does not declare.
var architectureNonGoNames = []string{
	// Rejected Alternatives names an API or option that does not exist.
	"Builder.ValidateUncharged",
	"CheckWellFormed",
	"MaxIdentityFieldSlots",
	"MaxSchemaLocationNamespaceBytes",
	"MaxSchemaLocationNamespaces",
	// Standard library identifiers.
	"fmt.Sprintf",
	"io.ErrShortWrite",
	"unsafe.Sizeof",
	// XSD attribute names.
	"maxOccurs",
	"minOccurs",
	// W3C corpus case names, a file and a JavaScript class.
	"addB194",
	"time_maxInclusive007_119",
	"Makefile",
	"ValidationWorkerClient",
}

var architectureNamePattern = regexp.MustCompile("`([A-Za-z_][A-Za-z0-9_]*(?:\\.[A-Za-z_][A-Za-z0-9_]*)*)`")

func TestArchitectureNamesOnlyDeclaredGoIdentifiers(t *testing.T) {
	root := repoRoot(t)
	doc, err := fs.ReadFile(os.DirFS(root), "ARCHITECTURE.md")
	if err != nil {
		t.Fatal(err)
	}
	declared := moduleDeclarations(t, root).declared
	nonGo := make(map[string]bool, len(architectureNonGoNames))
	for _, name := range architectureNonGoNames {
		nonGo[name] = true
	}

	named := architectureCodeNames(string(doc))
	for _, name := range staleArchitectureNames(named, declared, nonGo) {
		t.Errorf("ARCHITECTURE.md names `%s`, which no Go file in the module declares", name)
	}
	for _, name := range architectureNonGoNames {
		if declared[lastName(name)] {
			t.Errorf("architectureNonGoNames lists %q, which is a Go declaration", name)
		}
		if !slices.Contains(named, name) {
			t.Errorf("architectureNonGoNames lists %q, which ARCHITECTURE.md no longer names", name)
		}
	}
}

// TestDocumentsNameOnlyDeclaredGoIdentifiers holds the Markdown files other
// than ARCHITECTURE.md to the rule of qualifiedCodeNames, which needs no list
// of names the module does not declare: documents on XSD and the corpus use
// many unqualified code spans that are not Go names.
func TestDocumentsNameOnlyDeclaredGoIdentifiers(t *testing.T) {
	root := repoRoot(t)
	module := moduleDeclarations(t, root)
	documents := 0
	for _, path := range moduleMarkdownFiles(t, root) {
		if path == filepath.Join(root, "ARCHITECTURE.md") {
			continue
		}
		doc, err := os.ReadFile(path) //nolint:gosec // The test reads the Markdown files of the repository it walks.
		if err != nil {
			t.Fatal(err)
		}
		documents++
		for _, name := range staleQualifiedNames(qualifiedCodeNames(string(doc), module.packages), module.declared) {
			t.Errorf("%s names `%s`, which no Go file in the module declares", path, name)
		}
	}
	if documents == 0 {
		t.Fatal("found no Markdown file")
	}
}

func TestStaleQualifiedNamesReportsUndeclaredIdentifiers(t *testing.T) {
	doc := "`corpus.ShardName` assigns a shard; `corpus.Case.Measured` and `corpus.Case.Removed` decide; " +
		"`source.sourceFile` is a JSON path; `TestHarness` runs and `TestRemoved` ran; `BenchmarkGone` and " +
		"`FuzzKept` measure; `fmt.Sprintf`, `Testing`, `Examples`, `minOccurs` and `removedOwner` are not checked."
	packages := map[string]bool{"corpus": true, "source": true}
	declared := map[string]bool{"Case": true, "Measured": true, "TestHarness": true, "FuzzKept": true, "shardName": true}

	got := staleQualifiedNames(qualifiedCodeNames(doc, packages), declared)
	want := []string{"BenchmarkGone", "TestRemoved", "corpus.Case.Removed", "corpus.ShardName"}
	if !slices.Equal(got, want) {
		t.Fatalf("stale names = %q, want %q", got, want)
	}
}

func TestStaleArchitectureNamesReportsUndeclaredIdentifiers(t *testing.T) {
	doc := "`declaredOwner` charges `removedOwner`; `pkg.MissingRead` and `pkg.DeclaredRead` " +
		"are reads; `minOccurs` is XSD; `go.mod`, `XSD` and `ID` are not identifiers."
	declared := map[string]bool{"declaredOwner": true, "DeclaredRead": true}
	nonGo := map[string]bool{"minOccurs": true}

	got := staleArchitectureNames(architectureCodeNames(doc), declared, nonGo)
	want := []string{"pkg.MissingRead", "removedOwner"}
	if !slices.Equal(got, want) {
		t.Fatalf("stale names = %q, want %q", got, want)
	}
}

// architectureCodeNames returns the distinct code spans of doc shaped like a
// Go identifier or selector whose last element mixes case, which is how Go
// names are written and acronyms, file names and spec terms are not.
func architectureCodeNames(doc string) []string {
	var names []string
	for _, match := range architectureNamePattern.FindAllStringSubmatch(doc, -1) {
		name := match[1]
		last := lastName(name)
		if strings.ToUpper(last) == last || strings.ToLower(last) == last {
			continue
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// qualifiedCodeNames returns the distinct code spans of doc that can only be
// Go names: a test, benchmark, fuzz target or example name, or a selector of
// an exported identifier on a package of the module.
func qualifiedCodeNames(doc string, packages map[string]bool) []string {
	var names []string
	for _, match := range architectureNamePattern.FindAllStringSubmatch(doc, -1) {
		name := match[1]
		pkg, rest, qualified := strings.Cut(name, ".")
		if qualified {
			if !packages[pkg] || !ast.IsExported(rest) {
				continue
			}
		} else if !isTestFunctionName(name) {
			continue
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// isTestFunctionName follows the go command: a prefix and then a character
// that is not a lower-case letter.
func isTestFunctionName(name string) bool {
	for _, prefix := range []string{"Test", "Benchmark", "Fuzz", "Example"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok && rest != "" && !unicode.IsLower(rune(rest[0])) {
			return true
		}
	}
	return false
}

// staleQualifiedNames returns the names with an undeclared element after the
// package.
func staleQualifiedNames(named []string, declared map[string]bool) []string {
	var stale []string
	for _, name := range named {
		elements := strings.Split(name, ".")
		if len(elements) > 1 {
			elements = elements[1:]
		}
		if slices.ContainsFunc(elements, func(element string) bool { return !declared[element] }) {
			stale = append(stale, name)
		}
	}
	return stale
}

func lastName(name string) string {
	return name[strings.LastIndexByte(name, '.')+1:]
}

func staleArchitectureNames(named []string, declared, nonGo map[string]bool) []string {
	var stale []string
	for _, name := range named {
		if !declared[lastName(name)] && !nonGo[name] {
			stale = append(stale, name)
		}
	}
	return stale
}

// moduleNames are the package names of the module and every name a Go file of
// it declares at package level: functions, methods, types, constants,
// variables, and the fields and methods of declared struct and interface
// types, in production and test files of every build constraint. Parameters
// and locals are not declarations a document names.
type moduleNames struct {
	packages map[string]bool
	declared map[string]bool
}

func moduleDeclarations(t *testing.T, root string) moduleNames {
	t.Helper()
	packages := make(map[string]bool)
	declared := make(map[string]bool)
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && goCommandIgnores(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		packages[strings.TrimSuffix(file.Name.Name, "_test")] = true
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				declared[decl.Name.Name] = true
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						declared[spec.Name.Name] = true
						addMemberNames(declared, spec.Type)
					case *ast.ValueSpec:
						for _, name := range spec.Names {
							declared[name.Name] = true
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return moduleNames{packages: packages, declared: declared}
}

func TestGuardsReadEveryDirectoryOfTheModule(t *testing.T) {
	root := t.TempDir()
	built := []string{"internal/validate/bin", "internal/validate/node_modules/dep", "xsderrors/bin"}
	ignored := []string{"internal/.cache", "internal/_draft", "internal/validate/testdata"}
	dirOf := make(map[string]string)
	for i, dir := range slices.Concat(built, ignored) {
		name := fmt.Sprintf("Fixture%d", i)
		dirOf[name] = dir
		writeTestFile(t, filepath.Join(root, dir, "fixture.go"), "package fixture\n\nimport (\n\t_ \""+xmlStreamImport+"\"\n\t_ \""+xsderrorsImport+"\"\n)\n\nfunc "+name+"() {}\n")
		writeTestFile(t, filepath.Join(root, dir, "fixture_test.go"), "package fixture\n\nimport \"testing\"\n\nfunc Fuzz"+name+"(*testing.F) {}\n")
		writeTestFile(t, filepath.Join(root, dir, "notes.md"), "notes\n")
	}
	writeTestFile(t, filepath.Join(root, ".gitignore"), "/*.test\nbin/*\nnode_modules/\ntest-results/\n")
	writeTestFile(t, filepath.Join(root, "web", "js", "node_modules", "dep", "notes.md"), "notes\n")
	writeTestFile(t, filepath.Join(root, "test-results", "run", "notes.md"), "notes\n")
	for _, command := range testCommands {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(command)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	relative := func(paths []string) []string {
		dirs := make([]string, 0, len(paths))
		for _, p := range paths {
			rel, err := filepath.Rel(root, p)
			if err != nil {
				t.Fatal(err)
			}
			dirs = append(dirs, filepath.ToSlash(rel))
		}
		return dirs
	}
	parents := func(files []string) []string {
		dirs := make([]string, 0, len(files))
		for _, file := range files {
			dirs = append(dirs, filepath.Dir(file))
		}
		return dirs
	}
	for _, guard := range []struct {
		name string
		read func() []string
		// want, when set, replaces built for a guard that also skips the
		// directories .gitignore names.
		want []string
	}{
		{"moduleDeclarations", func() []string {
			var dirs []string
			for name := range moduleDeclarations(t, root).declared {
				if dir, ok := dirOf[name]; ok {
					dirs = append(dirs, dir)
				}
			}
			return dirs
		}, nil},
		{"moduleGoPackageDirs", func() []string {
			return relative(moduleGoPackageDirs(t, root))
		}, nil},
		{"internalInvariantCallerDirs", func() []string {
			return relative(internalInvariantCallerDirs(t, root))
		}, nil},
		{"declaredFuzzTargets", func() []string {
			var dirs []string
			for _, target := range declaredFuzzTargets(t, root) {
				dirs = append(dirs, strings.TrimPrefix(target.pkg, "./"))
			}
			return dirs
		}, nil},
		{"collectXMLStreamPackages", func() []string {
			var dirs []string
			for _, pkg := range collectXMLStreamPackages(t, root, token.NewFileSet()) {
				dirs = append(dirs, pkg.dir)
			}
			return dirs
		}, nil},
		{"productionLibraryGoFiles", func() []string {
			return relative(parents(productionLibraryGoFiles(t, root)))
		}, nil},
		{"moduleMarkdownFiles", func() []string {
			return relative(parents(moduleMarkdownFiles(t, root)))
		}, []string{"internal/validate/bin", "xsderrors/bin"}},
	} {
		want := built
		if guard.want != nil {
			want = guard.want
		}
		got := guard.read()
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s read the directories %q, want %q", guard.name, got, want)
		}
	}
}

// goCommandIgnores reports a directory name the go command leaves out of a
// module's packages: one starting with "." or "_", and testdata. A guard that
// walks Go source skips these directories and no other, so it reads every
// package the go command builds.
func goCommandIgnores(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata"
}

// moduleMarkdownFiles returns the Markdown files under root, outside the
// directories the go command ignores and those root's .gitignore ignores by
// name, such as installed dependencies and test reports.
func moduleMarkdownFiles(t *testing.T, root string) []string {
	t.Helper()
	ignored := gitIgnoredDirectoryNames(t, root)
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && (goCommandIgnores(entry.Name()) || ignored[entry.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) == ".md" {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// gitIgnoredDirectoryNames returns the names that root's .gitignore lists as
// a bare directory pattern, "name/", which git ignores at any depth. Other
// patterns name no directory of Markdown files and are not read.
func gitIgnoredDirectoryNames(t *testing.T, root string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".gitignore")) //nolint:gosec // The test reads the ignore file of the repository it walks.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool)
	for line := range strings.Lines(string(data)) {
		name, ok := strings.CutSuffix(strings.TrimRight(line, " \r\n"), "/")
		if ok && name != "" && !strings.ContainsAny(name, "/*?[!#\\") {
			names[name] = true
		}
	}
	return names
}

// addMemberNames adds the fields and methods of the struct and interface types
// in expr, including nested ones, but not the parameters of function types.
func addMemberNames(declared map[string]bool, expr ast.Expr) {
	ast.Inspect(expr, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.FuncType:
			return false
		case *ast.Field:
			for _, name := range node.Names {
				declared[name.Name] = true
			}
		}
		return true
	})
}
