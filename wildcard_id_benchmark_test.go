package xsd_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
)

func BenchmarkCompileWildcardAttributeUses(b *testing.B) {
	var schema strings.Builder
	schema.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:attribute name="extra" type="xs:int"/>`)
	for i := range 64 {
		fmt.Fprintf(&schema, `<xs:complexType name="T%d"><xs:attribute name="id" type="xs:ID"/><xs:anyAttribute processContents="strict"/></xs:complexType><xs:element name="e%d" type="T%d"/>`, i, i, i)
	}
	schema.WriteString(`</xs:schema>`)
	source := xsd.Bytes("wildcard-attribute-uses.xsd", []byte(schema.String()))
	engine, err := xsd.Compile(source)
	if err != nil {
		b.Fatal(err)
	}
	if validationErr := engine.Validate(strings.NewReader(`<e63 id="id63" extra="63"/>`)); validationErr != nil {
		b.Fatal(validationErr)
	}
	b.ReportAllocs()
	for b.Loop() {
		engine, err = xsd.Compile(source)
		if err != nil || engine == nil {
			b.Fatalf("Compile() = %v, %v", engine, err)
		}
	}
}
