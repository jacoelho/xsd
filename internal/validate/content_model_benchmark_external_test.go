package validate_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
)

func wideChoiceSchema(width int, extraParticles string) string {
	var sb strings.Builder
	sb.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="r">
    <xs:complexType>
      <xs:choice minOccurs="0" maxOccurs="unbounded">
	`)
	for i := range width {
		sb.WriteString(`        <xs:element name="f`)
		sb.WriteString(strconv.Itoa(i))
		sb.WriteString(`" type="xs:string"/>`)
		sb.WriteByte('\n')
	}
	sb.WriteString(extraParticles)
	sb.WriteString(`      </xs:choice>
    </xs:complexType>
  </xs:element>
</xs:schema>`)
	return sb.String()
}

func BenchmarkSessionValidateRepeatedLaxWildcard(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:any processContents="lax" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
  </xs:element>
</xs:schema>`))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	doc := `<root><o:unknown xmlns:o="urn:other"/></root>`
	if err := session.Validate(strings.NewReader(doc)); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(doc)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionValidateWideChoice(b *testing.B) {
	const width = 200
	pool := validate.NewSessionPool(compileSchema(b, wideChoiceSchema(width, "")))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	var sb strings.Builder
	sb.WriteString("<r>")
	for i := range 4000 {
		name := "f" + strconv.Itoa(i%width)
		sb.WriteByte('<')
		sb.WriteString(name)
		sb.WriteString(">x</")
		sb.WriteString(name)
		sb.WriteByte('>')
	}
	sb.WriteString("</r>")
	doc := sb.String()
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(doc)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkValidateSubstitutionGroup(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, substitutionBenchmarkSchema(16)))
	doc := substitutionBenchmarkDoc(1000, 16)
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := pool.Validate(strings.NewReader(doc), validate.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

func substitutionBenchmarkSchema(members int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	b.WriteString(`<xs:element name="head" type="xs:string"/>`)
	for i := range members {
		fmt.Fprintf(&b, `<xs:element name="m%d" substitutionGroup="head" type="xs:string"/>`, i)
	}
	b.WriteString(`<xs:element name="rows"><xs:complexType><xs:sequence><xs:element ref="head" maxOccurs="unbounded"/></xs:sequence></xs:complexType></xs:element>`)
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func substitutionBenchmarkDoc(rows, members int) string {
	var b strings.Builder
	b.WriteString("<rows>")
	for i := range rows {
		fmt.Fprintf(&b, `<m%d>x</m%d>`, i%members, i%members)
	}
	b.WriteString("</rows>")
	return b.String()
}
