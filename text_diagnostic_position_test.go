package xsd_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestSchemaTextDiagnosticLocatedAtFirstNonWhitespaceCharacter(t *testing.T) {
	const head = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="T"><xs:sequence>`
	for _, test := range []struct {
		text         string
		line, column int
	}{
		{"x", 1, len(head) + 1},
		{"\n  x", 2, 3},
		{"\r\n\tx", 2, 2},
		{"&#32;\n x", 2, 2},
		{"<![CDATA[\n x]]>", 2, 2},
		{"\n &amp;", 2, 2},
		{"\n <!--c-->x", 2, 10},
	} {
		schema := head + test.text + `</xs:sequence></xs:complexType></xs:schema>`
		_, err := xsd.Compile(xsd.Bytes("text.xsd", []byte(schema)))
		leaves := xsderrors.Flatten(err)
		if len(leaves) != 1 {
			t.Fatalf("%q: diagnostics = %v, want one", test.text, leaves)
		}
		diagnostic, ok := errors.AsType[*xsderrors.Error](leaves[0])
		if !ok || diagnostic.Code() != xsderrors.CodeSchemaContentModel || diagnostic.Line() != test.line || diagnostic.Column() != test.column {
			t.Fatalf("%q: error = %v, want %s at %d:%d", test.text, err, xsderrors.CodeSchemaContentModel, test.line, test.column)
		}
	}
}
