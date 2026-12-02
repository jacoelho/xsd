package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func contentDispatchWidthFourFixture() (schemaText, documentText string) {
	var xsdText, doc strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r"><xs:complexType><xs:choice minOccurs="0" maxOccurs="unbounded">`)
	for i := range 4 {
		fmt.Fprintf(&xsdText, `<xs:element name="n%d" type="xs:string"/>`, i)
	}
	xsdText.WriteString(`</xs:choice></xs:complexType></xs:element></xs:schema>`)
	doc.WriteString("<r>")
	for i := range 4_000 {
		fmt.Fprintf(&doc, "<n%d/>", i%4)
	}
	doc.WriteString("</r>")
	return xsdText.String(), doc.String()
}

func checkContentDispatchWidthFour(b *testing.B, rt *schema.Schema, doc string) {
	b.Helper()
	if err := validateWithRuntime(rt, doc); err != nil {
		b.Fatalf("known choice document: %v", err)
	}
	if err := validateWithRuntime(rt, "<r><outside/></r>"); !xsderrors.IsConclusiveValidation(err) {
		b.Fatalf("undeclared choice child = %v, want semantic rejection", err)
	}
}

func BenchmarkCompileContentDispatchWidthFour(b *testing.B) {
	xsdText, doc := contentDispatchWidthFourFixture()
	data := []byte(xsdText)
	rt, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("choice-four.xsd", data)})
	if err != nil {
		b.Fatal(err)
	}
	checkContentDispatchWidthFour(b, rt, doc)
	b.ReportAllocs()
	for b.Loop() {
		rt, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("choice-four.xsd", data)})
		if err != nil || rt == nil {
			b.Fatalf("compile: schema nil=%t error=%v", rt == nil, err)
		}
	}
	checkContentDispatchWidthFour(b, rt, doc)
}

func contentDispatchWidthSixteenFixture() (schemaText, uniformText, skewText string) {
	var xsdText, uniform, skew strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r"><xs:complexType><xs:choice minOccurs="0" maxOccurs="unbounded">`)
	for i := range 16 {
		fmt.Fprintf(&xsdText, `<xs:element name="n%d" type="xs:string"/>`, i)
	}
	xsdText.WriteString(`</xs:choice></xs:complexType></xs:element></xs:schema>`)
	uniform.WriteString("<r>")
	skew.WriteString("<r>")
	for i := range 4_000 {
		fmt.Fprintf(&uniform, "<n%d/>", i%16)
		selected := 0
		if i%20 == 19 {
			selected = 1 + (i/20)%15
		}
		fmt.Fprintf(&skew, "<n%d/>", selected)
	}
	uniform.WriteString("</r>")
	skew.WriteString("</r>")
	return xsdText.String(), uniform.String(), skew.String()
}

func BenchmarkCompileContentDispatchWidthSixteen(b *testing.B) {
	xsdText, uniform, skew := contentDispatchWidthSixteenFixture()
	data := []byte(xsdText)
	rt, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("choice-sixteen.xsd", data)})
	if err != nil {
		b.Fatal(err)
	}
	checkContentDispatchWidthFour(b, rt, uniform)
	checkContentDispatchWidthFour(b, rt, skew)
	b.ReportAllocs()
	for b.Loop() {
		rt, err = schema.Compile(schema.Options{}, []source.Source{source.Bytes("choice-sixteen.xsd", data)})
		if err != nil || rt == nil {
			b.Fatalf("compile: schema nil=%t error=%v", rt == nil, err)
		}
	}
	checkContentDispatchWidthFour(b, rt, uniform)
	checkContentDispatchWidthFour(b, rt, skew)
}
