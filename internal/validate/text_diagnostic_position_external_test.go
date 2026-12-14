package validate_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestTextDiagnosticLocatedAtFirstTextByte(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="empty"><xs:complexType><xs:attribute name="a"/></xs:complexType></xs:element></xs:sequence></xs:complexType></xs:element></xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	for _, test := range []struct {
		name, content string
	}{
		{"line feed first", "\n\tElement Text\n  "},
		{"carriage return first", "\r\tElement Text\r  "},
		{"crlf first", "\r\n\tElement Text\r\n  "},
		{"text first", "Element Text\n"},
		{"reference first", "&#10;Element Text"},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := "<root>\n\t<empty a=\"v\">" + test.content + "</empty>\n</root>"
			assertStartDiagnostics(t, pool.Validate(strings.NewReader(doc), validate.Options{}), []startDiagnostic{{xsderrors.CodeValidationText, "/root/empty", 2, 15}})
		})
	}
}

func TestElementOnlyTextDiagnosticLocatedAtFirstNonWhitespaceCharacter(t *testing.T) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="child" minOccurs="0"/></xs:sequence></xs:complexType></xs:element></xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	for _, test := range []struct {
		doc          string
		line, column int64
	}{
		{"<root>x</root>", 1, 7},
		{"<root> x</root>", 1, 8},
		{"<root>\nx</root>", 2, 1},
		{"<root>\rx</root>", 2, 1},
		{"<root>\r\nx</root>", 2, 1},
		{"<root>\n\n\n   x</root>", 4, 4},
		{"<root>\n &#32;x</root>", 2, 7},
		{"<root>&#32;\n x</root>", 2, 2},
		{"<root><![CDATA[\n x]]></root>", 2, 2},
		{"<root>\n &amp;</root>", 2, 2},
	} {
		assertStartDiagnostics(t, pool.Validate(strings.NewReader(test.doc), validate.Options{}), []startDiagnostic{{xsderrors.CodeValidationText, "/root", test.line, test.column}})
	}
}
