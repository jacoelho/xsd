package xsd_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestNilResolverFuncReturnsSchemaMiss(t *testing.T) {
	t.Parallel()

	var resolver xsd.ResolverFunc
	_, err := resolver.ResolveSchema("root.xsd", "child.xsd")
	if !errors.Is(err, xsderrors.ErrSchemaNotFound) {
		t.Fatalf("ResolveSchema() error = %v, want schema miss", err)
	}
}

func TestNilResolversDoNotSplitPublicSourceGraph(t *testing.T) {
	t.Parallel()

	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:import namespace="urn:child"/></xs:schema>`
	dir := t.TempDir()
	rootPath := filepath.Join(dir, "root.xsd")
	if err := os.WriteFile(rootPath, []byte(schema), 0o600); err != nil {
		t.Fatal(err)
	}

	var nilResolver xsd.ResolverFunc
	var nilResolverPointer *xsd.ResolverFunc
	memory := xsd.Bytes("memory-root.xsd", []byte(schema))
	tests := []struct {
		name    string
		sources []xsd.SchemaSource
	}{
		{
			name:    "file explicit nil resolver",
			sources: []xsd.SchemaSource{xsd.File(rootPath), xsd.File(rootPath).WithResolver(nil)},
		},
		{
			name:    "typed nil resolver function",
			sources: []xsd.SchemaSource{memory, memory.WithResolver(nilResolver)},
		},
		{
			name:    "typed nil resolver function pointer",
			sources: []xsd.SchemaSource{memory, memory.WithResolver(nilResolverPointer)},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if _, err := xsd.CompileWithOptions(xsd.CompileOptions{MaxSchemaReferences: 1}, test.sources...); err != nil {
				t.Fatalf("CompileWithOptions() = %v, want equivalent nil resolver contexts to deduplicate", err)
			}
		})
	}
}
