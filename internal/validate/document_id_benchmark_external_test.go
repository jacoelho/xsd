package validate_test

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkSessionValidateIDAttributeStart(b *testing.B) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="item" maxOccurs="unbounded"><xs:complexType><xs:attribute name="id" type="xs:ID" use="required"/></xs:complexType></xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`
	var doc strings.Builder
	doc.WriteString(`<root>`)
	for i := range 100 {
		fmt.Fprintf(&doc, `<item id="id%d"/>`, i)
	}
	doc.WriteString(`</root>`)
	benchmarkSessionDocument(b, xsdText, doc.String())
}

func BenchmarkSessionValidateSimpleIDEnd(b *testing.B) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="id" type="xs:ID" maxOccurs="unbounded"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`
	var doc strings.Builder
	doc.WriteString(`<root>`)
	for i := range 100 {
		fmt.Fprintf(&doc, `<id>id%d</id>`, i)
	}
	doc.WriteString(`</root>`)
	benchmarkSessionDocument(b, xsdText, doc.String())
}
