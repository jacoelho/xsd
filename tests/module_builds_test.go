package tests_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// moduleBuild is one build configuration the module is built and tested for.
type moduleBuild struct {
	goos   string
	goarch string
}

// crossBuilds are the builds the module supports besides the host's: js/wasm
// (make wasm-test) and linux/386 (make test-32bit).
var crossBuilds = []moduleBuild{{goos: "js", goarch: "wasm"}, {goos: "linux", goarch: "386"}}

// moduleBuilds returns every build the module supports, the host's first.
func moduleBuilds() []moduleBuild {
	return append([]moduleBuild{{goos: runtime.GOOS, goarch: runtime.GOARCH}}, crossBuilds...)
}

func (b moduleBuild) String() string {
	return b.goos + "/" + b.goarch
}

// environment returns the variables that select b for the go command.
func (b moduleBuild) environment() []string {
	return []string{"GOOS=" + b.goos, "GOARCH=" + b.goarch}
}

// buildSource type-checks, from source, the packages one build compiles. The
// go command names the packages and the files of each, so a build constraint
// is evaluated by the tool that builds the module and nowhere else.
// importer.ForCompiler with the "source" compiler reads the host build alone.
type buildSource struct {
	build   moduleBuild
	fset    *token.FileSet
	listed  map[string]listedPackage
	checked map[string]*types.Package
}

// loadBuild lists the packages patterns match in build, with the packages
// they depend on.
func loadBuild(t *testing.T, fset *token.FileSet, build moduleBuild, patterns ...string) *buildSource {
	t.Helper()
	return &buildSource{
		build:   build,
		fset:    fset,
		listed:  listPackagesEnv(t, build.environment(), append([]string{"-deps"}, patterns...)...),
		checked: make(map[string]*types.Package),
	}
}

// loadModuleBuilds loads patterns in every build of moduleBuilds.
func loadModuleBuilds(t *testing.T, fset *token.FileSet, patterns ...string) []*buildSource {
	t.Helper()
	var sources []*buildSource
	for _, build := range moduleBuilds() {
		sources = append(sources, loadBuild(t, fset, build, patterns...))
	}
	return sources
}

// config returns the configuration that type-checks listed as the build
// compiles it.
func (s *buildSource) config(listed listedPackage) types.Config {
	return types.Config{
		Importer: buildImporter{source: s, importMap: listed.ImportMap},
		Sizes:    types.SizesFor("gc", s.build.goarch),
	}
}

// buildImporter resolves the imports of one package of a build.
type buildImporter struct {
	source    *buildSource
	importMap map[string]string
}

func (i buildImporter) Import(importPath string) (*types.Package, error) {
	if importPath == "unsafe" {
		return types.Unsafe, nil
	}
	if mapped, ok := i.importMap[importPath]; ok {
		importPath = mapped
	}
	return i.source.check(importPath)
}

// check returns the declarations of the package importPath. Function bodies
// are not read, so an import only a body uses is reported unused; that error
// and every other soft one is no defect of the package.
func (s *buildSource) check(importPath string) (*types.Package, error) {
	if pkg := s.checked[importPath]; pkg != nil {
		return pkg, nil
	}
	listed, ok := s.listed[importPath]
	if !ok {
		return nil, fmt.Errorf("the %s build does not list %s", s.build, importPath)
	}
	names := slices.Concat(listed.GoFiles, listed.CgoFiles)
	files := make([]*ast.File, 0, len(names))
	for _, name := range names {
		file, err := parser.ParseFile(s.fset, filepath.Join(listed.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	var hard error
	conf := s.config(listed)
	conf.FakeImportC = true
	conf.IgnoreFuncBodies = true
	conf.Error = func(err error) {
		if typeErr, ok := errors.AsType[types.Error](err); hard == nil && (!ok || !typeErr.Soft) {
			hard = err
		}
	}
	pkg, err := conf.Check(importPath, s.fset, files, nil)
	if err != nil && hard != nil {
		return nil, fmt.Errorf("type-check %s for %s: %w", importPath, s.build, hard)
	}
	s.checked[importPath] = pkg
	return pkg, nil
}

// moduleImportPath returns the import path of the package in dir, a directory
// of the module at root.
func moduleImportPath(t *testing.T, root, dir string) string {
	t.Helper()
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	return path.Join(module, filepath.ToSlash(rel))
}

// unbuiltFiles returns the non-test Go files of dir that none of sources
// compiles for the package importPath.
func unbuiltFiles(t *testing.T, sources []*buildSource, importPath, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var unbuilt []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if !slices.ContainsFunc(sources, func(source *buildSource) bool {
			listed := source.listed[importPath]
			return slices.Contains(listed.GoFiles, name) || slices.Contains(listed.CgoFiles, name)
		}) {
			unbuilt = append(unbuilt, name)
		}
	}
	return unbuilt
}

// packageBuild is the non-test files one build compiles for a package, with
// the configuration that type-checks them.
type packageBuild struct {
	name   string
	config types.Config
	files  []*ast.File
}

// parsePackageBuilds returns, for each of sources that compiles a file of the
// package importPath in dir, the non-test files it compiles there.
func parsePackageBuilds(t *testing.T, fset *token.FileSet, sources []*buildSource, importPath, dir string) []packageBuild {
	t.Helper()
	var builds []packageBuild
	for _, source := range sources {
		listed := source.listed[importPath]
		if len(listed.GoFiles) == 0 {
			continue
		}
		files := make([]*ast.File, 0, len(listed.GoFiles))
		for _, name := range listed.GoFiles {
			file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, file)
		}
		builds = append(builds, packageBuild{name: source.build.String(), config: source.config(listed), files: files})
	}
	return builds
}
