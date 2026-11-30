package tests_test

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"testing"
)

func TestSchemaHasNoExportedField(t *testing.T) {
	t.Parallel()
	fset := token.NewFileSet()
	var files []*ast.File
	for _, path := range productionGoFiles(t, filepath.Join(repoRoot(t), "internal", "schema")) {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		files = append(files, file)
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("github.com/jacoelho/xsd/internal/schema", fset, files, &types.Info{})
	if err != nil {
		t.Fatalf("type-check internal/schema: %v", err)
	}
	schema, ok := pkg.Scope().Lookup("Schema").Type().Underlying().(*types.Struct)
	if !ok {
		t.Fatal("schema.Schema is not a struct")
	}
	for field := range schema.Fields() {
		if field.Exported() {
			t.Errorf("schema.Schema exports field %s; a published schema is read only through its package's functions", field.Name())
		}
	}
}

func fieldByName(structType *types.Struct, name string) *types.Var {
	for field := range structType.Fields() {
		if field.Name() == name {
			return field
		}
	}
	return nil
}
