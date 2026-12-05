package tests_test

import (
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// goCommandIgnores reports a directory name the go command leaves out of a
// module's packages: one starting with "." or "_", and testdata. A guard that
// walks Go source skips these directories and no other, so it reads every
// package the go command builds.
func goCommandIgnores(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata"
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
