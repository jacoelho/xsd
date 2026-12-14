package validate

import (
	"errors"
	"sync"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

// emptySchemaForTest returns a schema that declares nothing, for tests of
// state whose diagnostics name no declaration.
var emptySchemaForTest = sync.OnceValue(func() *schema.Schema {
	rt, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`))})
	if err != nil {
		panic(err)
	}
	return rt
})

func expectXSDCode(t *testing.T, err error, code xsderrors.Code) {
	t.Helper()
	var x *xsderrors.Error
	if !errors.As(err, &x) {
		t.Fatalf("error = %v, want *xsderrors.Error", err)
	}
	if x.Code() != code {
		t.Fatalf("error code = %s, want %s", x.Code(), code)
	}
}

func compileRuntimeForTest(t *testing.T, xsdText string) *schema.Schema {
	t.Helper()
	rt, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func resolveKnownNameForTest(tb testing.TB, rt *schema.Schema, ns, local string) schema.RuntimeName {
	tb.Helper()
	name := rt.ResolveName(ns, local)
	if _, ok := name.LookupQName(); !ok {
		tb.Fatalf("ResolveName(%q, %q) is not known to the schema", ns, local)
	}
	return name
}

func expectXSDMessage(t *testing.T, err error, message string) {
	t.Helper()
	var x *xsderrors.Error
	if !errors.As(err, &x) {
		t.Fatalf("error = %v, want *xsderrors.Error", err)
	}
	if x.Message() != message {
		t.Fatalf("error message = %q, want %q", x.Message(), message)
	}
}

func expectXSDLocation(t *testing.T, err error, path string, line, col int64) {
	t.Helper()
	var x *xsderrors.Error
	if !errors.As(err, &x) {
		t.Fatalf("error = %v, want *xsderrors.Error", err)
	}
	if x.Path() != path || x.Line() != line || x.Column() != col {
		t.Fatalf("error location = %s %d:%d, want %s %d:%d", x.Path(), x.Line(), x.Column(), path, line, col)
	}
}
