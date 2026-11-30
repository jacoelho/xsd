package xsd_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
)

const nameResolutionSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:a" xmlns:a="urn:a" elementFormDefault="qualified">
  <xs:element name="root"><xs:complexType>
    <xs:sequence><xs:element name="item" type="xs:string" maxOccurs="unbounded"/></xs:sequence>
    <xs:attribute name="item" type="xs:int"/>
    <xs:attribute ref="a:code"/>
  </xs:complexType></xs:element>
  <xs:attribute name="code" type="xs:int"/>
</xs:schema>`

func TestSessionResolvesNamesAfreshInEachDocument(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("names.xsd", []byte(nameResolutionSchema)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	documents := []struct {
		document string
		invalid  bool
	}{
		{document: `<a:root xmlns:a="urn:a" item="1"><a:item>x</a:item></a:root>`},
		{document: `<a:root xmlns:a="urn:b" item="1"><a:item>x</a:item></a:root>`, invalid: true},
		{document: `<root xmlns="urn:a" a:code="1" xmlns:a="urn:a"><item>x</item></root>`},
		{document: `<root xmlns="urn:a" a:code="1" xmlns:a="urn:b"><item>x</item></root>`, invalid: true},
		{document: `<a:root xmlns:a="urn:a"><a:item>x</a:item></a:root>`},
	}
	for i, test := range documents {
		err := session.Validate(strings.NewReader(test.document))
		if (err != nil) != test.invalid {
			t.Fatalf("document %d: Validate() error = %v, want invalid = %v", i, err, test.invalid)
		}
	}
}
