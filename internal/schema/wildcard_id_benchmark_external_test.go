package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

func BenchmarkCompileWildcardAttributeUses(b *testing.B) {
	var xsdText strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:attribute name="extra" type="xs:int"/>`)
	for i := range 64 {
		fmt.Fprintf(&xsdText, `<xs:complexType name="T%d"><xs:attribute name="id" type="xs:ID"/><xs:anyAttribute processContents="strict"/></xs:complexType><xs:element name="e%d" type="T%d"/>`, i, i, i)
	}
	xsdText.WriteString(`</xs:schema>`)
	src := source.Bytes("wildcard-attribute-uses.xsd", []byte(xsdText.String()))
	rt, err := schema.Compile(schema.Options{}, []source.Source{src})
	if err != nil {
		b.Fatal(err)
	}
	if validationErr := validateWithRuntime(rt, `<e63 id="id63" extra="63"/>`); validationErr != nil {
		b.Fatal(validationErr)
	}
	b.ReportAllocs()
	for b.Loop() {
		rt, err = schema.Compile(schema.Options{}, []source.Source{src})
		if err != nil || rt == nil {
			b.Fatalf("Compile(): schema nil=%t error=%v", rt == nil, err)
		}
	}
}
