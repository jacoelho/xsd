package schema_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestCompileValueFailuresCarryValueReason(t *testing.T) {
	t.Parallel()

	const head = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	tests := []struct {
		name     string
		schema   string
		code     xsderrors.Code
		contains string
	}{
		{
			name: "enumeration literal outside base",
			schema: head + `<xs:simpleType name="T"><xs:restriction base="xs:int">
<xs:enumeration value="abc"/></xs:restriction></xs:simpleType></xs:schema>`,
			code: xsderrors.CodeSchemaFacet, contains: "invalid integer",
		},
		{
			name:   "element fixed outside type",
			schema: head + `<xs:element name="e" type="xs:int" fixed="abc"/></xs:schema>`,
			code:   xsderrors.CodeSchemaFacet, contains: "invalid",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(tt.schema))})
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || diagnostic.Code() != tt.code {
				t.Fatalf("Compile() error = %v, want code %s", err, tt.code)
			}
			if !strings.Contains(diagnostic.Message(), tt.contains) {
				t.Fatalf("message = %q, want it to contain %q", diagnostic.Message(), tt.contains)
			}
		})
	}
}
