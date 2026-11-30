package schema_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

// XML 1.0 section 2.2 excludes U+0001, U+FFFE and bytes that are not UTF-8
// from every document, by reference as well as literally.
var forbiddenXMLText = []struct{ name, text string }{
	{name: "control character reference", text: "&#x1;"},
	{name: "noncharacter reference", text: "&#xFFFE;"},
	{name: "literal control character", text: "\x01"},
	{name: "literal noncharacter", text: "\xef\xbf\xbe"},
	{name: "byte that is not UTF-8", text: "\xff"},
}

func TestSchemaReaderRejectsForbiddenCharactersInValueLiterals(t *testing.T) {
	t.Parallel()

	const head = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`
	literals := []struct{ name, before, after string }{
		{
			name:   "enumeration",
			before: head + `<xs:simpleType name="T"><xs:restriction base="xs:string"><xs:enumeration value="a`,
			after:  `"/></xs:restriction></xs:simpleType></xs:schema>`,
		},
		{
			name:   "bound",
			before: head + `<xs:simpleType name="T"><xs:restriction base="xs:int"><xs:minInclusive value="1`,
			after:  `"/></xs:restriction></xs:simpleType></xs:schema>`,
		},
		{name: "element fixed", before: head + `<xs:element name="e" type="xs:string" fixed="a`, after: `"/></xs:schema>`},
		{name: "attribute default", before: head + `<xs:attribute name="a" type="xs:string" default="a`, after: `"/></xs:schema>`},
	}
	for _, literal := range literals {
		for _, forbidden := range forbiddenXMLText {
			t.Run(literal.name+"/"+forbidden.name, func(t *testing.T) {
				t.Parallel()
				_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(literal.before+forbidden.text+literal.after))})
				diagnostic, ok := errors.AsType[*xsderrors.Error](err)
				if !ok || diagnostic.Code() != xsderrors.CodeSchemaXML {
					t.Fatalf("Compile() error = %v, want code %s", err, xsderrors.CodeSchemaXML)
				}
			})
		}
	}
}

func TestInstanceReaderRejectsForbiddenCharactersInValues(t *testing.T) {
	t.Parallel()

	rt, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:element name="e" nillable="true"><xs:complexType><xs:simpleContent><xs:extension base="xs:string">
<xs:attribute name="a" type="xs:string"/></xs:extension></xs:simpleContent></xs:complexType></xs:element></xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	const open = `<e xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`
	values := []struct{ name, before, after string }{
		{name: "xsi:type", before: open + ` xsi:type="a`, after: `"/>`},
		{name: "xsi:nil", before: open + ` xsi:nil="a`, after: `"/>`},
		{name: "xsi:schemaLocation", before: open + ` xsi:schemaLocation="a`, after: `"/>`},
		{name: "xsi:noNamespaceSchemaLocation", before: open + ` xsi:noNamespaceSchemaLocation="a`, after: `"/>`},
		{name: "declared attribute", before: open + ` a="a`, after: `"/>`},
		{name: "element text", before: open + `>a`, after: `</e>`},
	}
	for _, value := range values {
		for _, forbidden := range forbiddenXMLText {
			t.Run(value.name+"/"+forbidden.name, func(t *testing.T) {
				t.Parallel()
				err := validateWithRuntime(rt, value.before+forbidden.text+value.after)
				diagnostic, ok := errors.AsType[*xsderrors.Error](err)
				if !ok || diagnostic.Code() != xsderrors.CodeValidationXML {
					t.Fatalf("Validate() error = %v, want code %s", err, xsderrors.CodeValidationXML)
				}
			})
		}
	}
}
