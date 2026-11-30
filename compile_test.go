package xsd_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestCompileRequiresExplicitSchemaSource(t *testing.T) {
	tests := []struct {
		name    string
		compile func() (*xsd.Engine, error)
	}{
		{name: "Compile", compile: func() (*xsd.Engine, error) { return xsd.Compile() }},
		{name: "CompileWithOptions", compile: func() (*xsd.Engine, error) { return xsd.CompileWithOptions(xsd.CompileOptions{}) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			engine, err := test.compile()
			if engine != nil {
				t.Fatal("compile returned an engine without a schema source")
			}
			expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaNoSources)
		})
	}
}

func TestCompileMatchesZeroOptionCompileWithOptions(t *testing.T) {
	t.Parallel()

	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:int"/></xs:schema>`
	plain, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(schema)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	explicit, err := xsd.CompileWithOptions(xsd.CompileOptions{}, xsd.Bytes("schema.xsd", []byte(schema)))
	if err != nil {
		t.Fatalf("CompileWithOptions() error = %v", err)
	}
	for _, document := range []string{`<root>7</root>`, `<root>bad</root>`} {
		plainErr := plain.Validate(strings.NewReader(document))
		explicitErr := explicit.Validate(strings.NewReader(document))
		if fmt.Sprint(plainErr) != fmt.Sprint(explicitErr) {
			t.Fatalf("validation errors for %q = %v / %v", document, plainErr, explicitErr)
		}
	}
}

func TestLibraryDoesNotLoadSchemasOverNetwork(t *testing.T) {
	t.Run("schema include", func(t *testing.T) {
		var requests atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()

		root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="` + server.URL + `/child.xsd"/></xs:schema>`
		engine, err := xsd.Compile(xsd.Bytes("root.xsd", []byte(root)))
		if got := requests.Load(); got != 0 {
			t.Fatalf("Compile() made %d network requests", got)
		}
		if err != nil || engine == nil {
			t.Fatalf("Compile() with an unavailable optional include = %v, engine nil = %t", err, engine == nil)
		}
	})

	t.Run("file schema include", func(t *testing.T) {
		var requests atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()

		rootPath := filepath.Join(t.TempDir(), "root.xsd")
		root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xml:base="` + server.URL + `/schemas/"><xs:include schemaLocation="child.xsd"/></xs:schema>`
		writeTestFile(t, rootPath, root)
		engine, err := xsd.Compile(xsd.File(rootPath))
		if got := requests.Load(); got != 0 {
			t.Fatalf("Compile(File) made %d network requests", got)
		}
		if err != nil || engine == nil {
			t.Fatalf("Compile(File) with an unavailable optional include = %v, engine nil = %t", err, engine == nil)
		}
	})

	t.Run("validation hint", func(t *testing.T) {
		var requests atomic.Int64
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			requests.Add(1)
		}))
		defer server.Close()

		engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:known"><xs:element name="known"/></xs:schema>`)))
		if err != nil {
			t.Fatal(err)
		}
		doc := `<missing xmlns="urn:missing" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="urn:missing ` + server.URL + `/missing.xsd"/>`
		err = engine.Validate(strings.NewReader(doc))
		if got := requests.Load(); got != 0 {
			t.Fatalf("Validate() made %d network requests", got)
		}
		expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationRoot)
	})
}

func writeTestFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func expectCategoryCode(t *testing.T, err error, category xsderrors.Category, code xsderrors.Code) {
	t.Helper()
	x, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("error %v is not *xsderrors.Error", err)
	}
	if x.Category() != category || x.Code() != code {
		t.Fatalf("error = %s/%s, want %s/%s; err=%v", x.Category(), x.Code(), category, code, err)
	}
}
