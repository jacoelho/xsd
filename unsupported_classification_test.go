package xsd_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestReadFailureCarryingAnUnsupportedDiagnosticIsNotUnsupported(t *testing.T) {
	t.Parallel()

	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`)))
	if err != nil {
		t.Fatal(err)
	}
	earlier := engine.Validate(strings.NewReader("<!DOCTYPE r><r/>"))
	expectCategoryCode(t, earlier, xsderrors.CategoryUnsupported, xsderrors.CodeUnsupportedDTD)
	if !xsderrors.IsUnsupported(earlier) {
		t.Fatalf("IsUnsupported(%v) = false, want true for the document that uses a DTD", earlier)
	}
	upstream := fmt.Errorf("upstream stage: %w", earlier)

	tests := []struct {
		name string
		run  func() error
		code xsderrors.Code
	}{
		{
			name: "instance reader",
			run: func() error {
				return engine.Validate(io.MultiReader(strings.NewReader("<r>text"), iotest.ErrReader(upstream)))
			},
			code: xsderrors.CodeValidationRead,
		},
		{
			name: "schema opener",
			run: func() error {
				_, compileErr := xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
					return nil, upstream
				}))
				return compileErr
			},
			code: xsderrors.CodeSchemaRead,
		},
		{
			name: "schema reader",
			run: func() error {
				_, compileErr := xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
					return io.NopCloser(io.MultiReader(strings.NewReader("<xs:schema"), iotest.ErrReader(upstream))), nil
				}))
				return compileErr
			},
			code: xsderrors.CodeSchemaRead,
		},
		{
			name: "schema resolver",
			run: func() error {
				const importing = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="other.xsd"/></xs:schema>`
				resolver := xsd.ResolverFunc(func(string, string) (xsd.SchemaSource, error) {
					return xsd.SchemaSource{}, upstream
				})
				_, compileErr := xsd.Compile(xsd.Bytes("schema.xsd", []byte(importing)).WithResolver(resolver))
				return compileErr
			},
			code: xsderrors.CodeSchemaRead,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			err := test.run()
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Code() != test.code {
				t.Fatalf("error = %v, want code %s", err, test.code)
			}
			if !errors.Is(err, earlier) {
				t.Fatalf("errors.Is(%v, earlier diagnostic) = false, want the caller's error kept as cause", err)
			}
			if xsderrors.IsUnsupported(err) {
				t.Fatalf("IsUnsupported(%v) = true, want false: the read failed, the input was not found unsupported", err)
			}
		})
	}
}
