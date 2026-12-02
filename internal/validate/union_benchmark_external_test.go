package validate_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkSessionValidateUnionLateMember(b *testing.B) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="item" maxOccurs="unbounded"><xs:simpleType><xs:union memberTypes="xs:boolean xs:string"/></xs:simpleType></xs:element></xs:sequence></xs:complexType></xs:element></xs:schema>`
	pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("union.xsd", []byte(xsdText))))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	document := "<root>" + strings.Repeat("<item>value</item>", 256) + "</root>"
	if err := session.Validate(strings.NewReader(document)); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(document)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(document)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionValidateUnionLedByLanguageAttribute(b *testing.B) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="item" maxOccurs="unbounded"><xs:complexType><xs:attribute name="v"><xs:simpleType><xs:union memberTypes="xs:language xs:int"/></xs:simpleType></xs:attribute></xs:complexType></xs:element></xs:sequence></xs:complexType></xs:element></xs:schema>`
	pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("union.xsd", []byte(xsdText))))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	document := "<root>" + strings.Repeat(`<item v="en-GB"/><item v="42"/>`, 128) + "</root>"
	if err := session.Validate(strings.NewReader(document)); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(document)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(document)); err != nil {
			b.Fatal(err)
		}
	}
}
