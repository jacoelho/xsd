package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkSessionValidateRepeatedXSIType(b *testing.B) {
	const depth = 256
	var xsdText strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:t" xmlns:t="urn:t" elementFormDefault="qualified">`)
	xsdText.WriteString(`<xs:complexType name="T0"/>`)
	for i := 1; i < depth; i++ {
		fmt.Fprintf(&xsdText, `<xs:complexType name="T%d"><xs:complexContent><xs:extension base="t:T%d"/></xs:complexContent></xs:complexType>`, i, i-1)
	}
	xsdText.WriteString(`<xs:element name="root"><xs:complexType><xs:sequence><xs:element name="item" type="t:T0" maxOccurs="unbounded"/></xs:sequence></xs:complexType></xs:element></xs:schema>`)
	pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("xsi-type.xsd", []byte(xsdText.String()))))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	var doc strings.Builder
	doc.WriteString(`<t:root xmlns:t="urn:t" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`)
	for range 100 {
		fmt.Fprintf(&doc, `<t:item xsi:type="t:T%d"/>`, depth-1)
	}
	doc.WriteString(`</t:root>`)
	instance := doc.String()
	b.SetBytes(int64(len(instance)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(instance)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionValidateUndeclaredRootXSIType(b *testing.B) {
	pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("root-xsi.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`))))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	const doc = `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xs="http://www.w3.org/2001/XMLSchema" xsi:type="xs:string">value</root>`
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(doc)); err != nil {
			b.Fatal(err)
		}
	}
}
