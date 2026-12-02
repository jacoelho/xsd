package schema_test

import (
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"sync"
	"testing"
)

// schemaImportPath is the import path of the package the guards read.
const schemaImportPath = "github.com/jacoelho/xsd/internal/schema"

// modulePackage is one package of the module as the host build compiles it,
// tests excluded: its files parsed and type-checked.
type modulePackage struct {
	fset  *token.FileSet
	pkg   *types.Package
	info  *types.Info
	files []*ast.File
}

var schemaPackage struct {
	mu     sync.Mutex
	loaded *modulePackage
}

// loadSchemaPackage returns internal/schema. The package is checked once and
// shared by every test that reads it, so a test must not modify it.
func loadSchemaPackage(t *testing.T) modulePackage {
	t.Helper()
	schemaPackage.mu.Lock()
	defer schemaPackage.mu.Unlock()
	if schemaPackage.loaded != nil {
		return *schemaPackage.loaded
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range productionGoFiles(t, ".") {
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		files = append(files, file)
	}
	loaded, err := checkPackage(fset, importer.ForCompiler(fset, "source", nil), schemaImportPath, files)
	if err != nil {
		t.Fatalf("type-check %s: %v", schemaImportPath, err)
	}
	schemaPackage.loaded = &loaded
	return loaded
}

// checkPackage type-checks files as the package importPath.
func checkPackage(fset *token.FileSet, imp types.Importer, importPath string, files []*ast.File) (modulePackage, error) {
	info := &types.Info{
		Types:      make(map[ast.Expr]types.TypeAndValue),
		Defs:       make(map[*ast.Ident]types.Object),
		Uses:       make(map[*ast.Ident]types.Object),
		Selections: make(map[*ast.SelectorExpr]*types.Selection),
		Instances:  make(map[*ast.Ident]types.Instance),
	}
	conf := types.Config{Importer: imp}
	pkg, err := conf.Check(importPath, fset, files, info)
	if err != nil {
		return modulePackage{}, err
	}
	return modulePackage{fset: fset, pkg: pkg, info: info, files: files}, nil
}

// checkFixture type-checks one fixture file as the package importPath.
func checkFixture(t *testing.T, importPath, source string) modulePackage {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := checkPackage(fset, importer.ForCompiler(fset, "source", nil), importPath, []*ast.File{file})
	if err != nil {
		t.Fatal(err)
	}
	return fixture
}

// productionGoFiles returns the paths of the Go files in dir that the host
// build compiles, tests excluded.
func productionGoFiles(t *testing.T, dir string) []string {
	t.Helper()
	pkg, err := build.ImportDir(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	files := make([]string, len(pkg.GoFiles))
	for i, name := range pkg.GoFiles {
		files[i] = filepath.Join(dir, name)
	}
	return files
}

// fileName returns the base name of file's source file.
func (p modulePackage) fileName(file *ast.File) string {
	return filepath.Base(p.fset.Position(file.Package).Filename)
}

// receiverTypeName returns the name of fn's receiver type, without its pointer
// and type arguments, and "" for a function.
func receiverTypeName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return ""
	}
	recv := fn.Recv.List[0].Type
	if star, ok := recv.(*ast.StarExpr); ok {
		recv = star.X
	}
	switch r := recv.(type) {
	case *ast.IndexExpr:
		recv = r.X
	case *ast.IndexListExpr:
		recv = r.X
	}
	if id, ok := recv.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// funcKey names fn by its receiver's type name, if any, and its own name.
func funcKey(fn *ast.FuncDecl) string {
	if recv := receiverTypeName(fn); recv != "" {
		return recv + "." + fn.Name.Name
	}
	return fn.Name.Name
}
