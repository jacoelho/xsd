package validate

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// Simple-value diagnostics name the nearest built-in type (xs:int, not the
// xs:integer lexical family), report integer-family syntax as integer, and
// keep QName syntax errors distinct from unbound prefixes.
func TestSimpleValueDiagnosticNamesNearestBuiltin(t *testing.T) {
	t.Parallel()

	const qnameList = `<xs:simpleType><xs:list itemType="xs:QName"/></xs:simpleType>`

	for _, test := range []struct {
		name, typeAttr, simpleType, input, want string
	}{
		{name: "int control", typeAttr: `type="xs:int"`, input: "1"},
		{name: "anonymous int", simpleType: `<xs:simpleType><xs:restriction base="xs:int"/></xs:simpleType>`, input: "x", want: `value "x" is not valid for xs:int: invalid integer`},
		{name: "anonymous ID", simpleType: `<xs:simpleType><xs:restriction base="xs:ID"/></xs:simpleType>`, input: "1x", want: `value "1x" is not valid for xs:ID: invalid NCName`},
		{name: "int", typeAttr: `type="xs:int"`, input: "x", want: `value "x" is not valid for xs:int: invalid integer`},
		{name: "byte", typeAttr: `type="xs:byte"`, input: "x", want: `value "x" is not valid for xs:byte: invalid integer`},
		{name: "unsignedShort", typeAttr: `type="xs:unsignedShort"`, input: "x", want: `value "x" is not valid for xs:unsignedShort: invalid integer`},
		{name: "nonNegativeInteger", typeAttr: `type="xs:nonNegativeInteger"`, input: "x", want: `value "x" is not valid for xs:nonNegativeInteger: invalid integer`},
		{name: "long", typeAttr: `type="xs:long"`, input: "x", want: `value "x" is not valid for xs:long: invalid integer`},
		{name: "integer", typeAttr: `type="xs:integer"`, input: "x", want: `value "x" is not valid for xs:integer: invalid integer`},
		{name: "decimal", typeAttr: `type="xs:decimal"`, input: "x", want: `value "x" is not valid for xs:decimal: invalid decimal`},
		{name: "QName list syntax", simpleType: qnameList, input: "a 1x", want: `value "a 1x" is not a valid list of xs:QName: invalid QName syntax; expected a local name or prefix:local name`},
		{name: "QName list unbound prefix", simpleType: qnameList, input: "a p:b", want: `value "a p:b" is not a valid list of xs:QName: unresolved QName`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			element := `<xs:element name="root" ` + test.typeAttr + `/>`
			if test.simpleType != "" {
				element = `<xs:element name="root">` + test.simpleType + `</xs:element>`
			}
			rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`+element+`</xs:schema>`)
			err := NewSessionPool(rt).Validate(strings.NewReader(`<root>`+test.input+`</root>`), Options{})
			if test.want == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want valid", err)
				}
				return
			}
			var x *xsderrors.Error
			if !errors.As(err, &x) || x.Message() != "invalid simple content: "+test.want {
				t.Fatalf("Validate() = %v, want %q", err, test.want)
			}
		})
	}
}

func TestTerminalValueErrorKeepsValueMetadataFailure(t *testing.T) {
	t.Parallel()

	err := terminalValueError(identityTestContext("", 0, 0), value.ErrMetadata, testEval())
	if xerr := requireDiagnostic(t, err, xsderrors.CodeInternalInvariant); !errors.Is(xerr, value.ErrMetadata) {
		t.Fatalf("terminalValueError(ErrMetadata) = %v, want it to wrap value.ErrMetadata", err)
	}
}
