package schema_test

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestCompileRejectsUnsupportedSchemaXML(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		code   xsderrors.Code
	}{
		{
			name:   "XML 1.1",
			schema: `<?xml version="1.1"?><xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`,
			code:   xsderrors.CodeUnsupportedXMLVersion,
		},
		{
			name:   "non-UTF-8",
			schema: `<?xml version="1.0" encoding="ISO-8859-1"?><xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`,
			code:   xsderrors.CodeUnsupportedNonUTF8,
		},
	}
	sources := []struct {
		name   string
		create func(*testing.T, string) source.Source
	}{
		{name: "Bytes", create: func(_ *testing.T, xsdText string) source.Source {
			return source.Bytes("schema.xsd", []byte(xsdText))
		}},
		{name: "Open", create: func(_ *testing.T, xsdText string) source.Source {
			return source.Opener("schema.xsd", func() (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader(xsdText)), nil
			})
		}},
		{name: "File", create: func(t *testing.T, xsdText string) source.Source {
			t.Helper()
			path := filepath.Join(t.TempDir(), "schema.xsd")
			writeCompileTestFile(t, path, xsdText)
			return source.File(path)
		}},
	}
	for _, test := range tests {
		for _, sourceKind := range sources {
			t.Run(test.name+"/"+sourceKind.name, func(t *testing.T) {
				rt, err := schema.Compile(schema.Options{}, []source.Source{sourceKind.create(t, test.schema)})
				if rt != nil {
					t.Fatal("compile returned a schema for unsupported schema XML")
				}
				expectCategoryCode(t, err, xsderrors.CategoryUnsupported, test.code)
			})
		}
	}
}
