package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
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

func checkContentDispatchWidthFour(b *testing.B, pool *validate.SessionPool, doc string) {
	b.Helper()
	if err := pool.Validate(strings.NewReader(doc), validate.Options{}); err != nil {
		b.Fatalf("known choice document: %v", err)
	}
	if err := pool.Validate(strings.NewReader("<r><outside/></r>"), validate.Options{}); !xsderrors.IsConclusiveValidation(err) {
		b.Fatalf("undeclared choice child = %v, want semantic rejection", err)
	}
}

func BenchmarkSessionContentDispatchWidthFour(b *testing.B) {
	xsdText, doc := contentDispatchWidthFourFixture()
	pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("choice-four.xsd", []byte(xsdText))))
	checkContentDispatchWidthFour(b, pool, doc)
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	reader := strings.NewReader(doc)
	if err := session.Validate(reader); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		reader.Reset(doc)
		if err := session.Validate(reader); err != nil {
			b.Fatal(err)
		}
	}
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

func BenchmarkSessionContentDispatchWidthSixteen(b *testing.B) {
	xsdText, uniform, skew := contentDispatchWidthSixteenFixture()
	for _, test := range []struct {
		name string
		doc  string
	}{{"uniform", uniform}, {"first-skew95", skew}} {
		b.Run(test.name, func(b *testing.B) {
			pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("choice-sixteen.xsd", []byte(xsdText))))
			checkContentDispatchWidthFour(b, pool, test.doc)
			session, err := pool.NewSession(validate.Options{})
			if err != nil {
				b.Fatal(err)
			}
			reader := strings.NewReader(test.doc)
			if err := session.Validate(reader); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(test.doc)))
			b.ReportAllocs()
			for b.Loop() {
				reader.Reset(test.doc)
				if err := session.Validate(reader); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkSessionDenseChoiceBesideIdentityNames validates a choice of twenty
// elements whose rows are densely indexed, beside identity constraints that
// name one of those elements in a selector or as the constraint name.
func BenchmarkSessionDenseChoiceBesideIdentityNames(b *testing.B) {
	var fillers, choice strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&fillers, `<xs:element name="f%02d" type="xs:string"/>`, i)
	}
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&choice, `<xs:element name="a%02d" type="xs:string"/>`, i)
	}
	var doc strings.Builder
	doc.WriteString("<root>")
	for i := range 4_000 {
		fmt.Fprintf(&doc, "<a%02d>v%d</a%02d>", i%20+1, i, i%20+1)
	}
	doc.WriteString("</root>")
	for _, fixture := range []struct{ name, identity string }{
		{name: "None"},
		{name: "SelectorNamesChoiceElement", identity: `<xs:key name="k"><xs:selector xpath="a20"/><xs:field xpath="."/></xs:key>`},
		{name: "KeyNamedLikeChoiceElement", identity: `<xs:key name="a20"><xs:selector xpath="a19"/><xs:field xpath="."/></xs:key>`},
	} {
		b.Run(fixture.name, func(b *testing.B) {
			xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">` +
				`<xs:complexType name="A"><xs:sequence>` + fillers.String() + `</xs:sequence></xs:complexType>` +
				`<xs:complexType name="B"><xs:choice maxOccurs="unbounded">` + choice.String() + `</xs:choice></xs:complexType>` +
				`<xs:element name="root" type="B">` + fixture.identity + `</xs:element></xs:schema>`
			benchmarkSessionDocument(b, xsdText, doc.String())
		})
	}
}
