package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkSessionValidateRepeatedQNameValues(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="value" type="xs:QName" maxOccurs="unbounded"/>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	doc := benchmarkQNameDoc()
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(doc)); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkQNameDoc() string {
	var b strings.Builder
	b.WriteString(`<root xmlns:p="urn:bench">`)
	for range benchmarkDocRows {
		b.WriteString(`<value>p:item</value>`)
	}
	b.WriteString(`</root>`)
	return b.String()
}

func BenchmarkSessionValidateStringLengthFacet(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, `
	<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
	  <xs:element name="root">
	    <xs:simpleType>
	      <xs:restriction base="xs:string">
	        <xs:minLength value="1024"/>
	      </xs:restriction>
	    </xs:simpleType>
	  </xs:element>
	</xs:schema>`))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	doc := `<root>` + strings.Repeat("é", 1024) + `</root>`
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(doc)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionValidateDateDecimalRows(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="rows">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="row" maxOccurs="unbounded">
          <xs:complexType>
            <xs:sequence>
              <xs:element name="when" type="xs:dateTime"/>
              <xs:element name="amount" type="xs:decimal"/>
            </xs:sequence>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	var doc strings.Builder
	doc.WriteString("<rows>")
	for i := range 100 {
		fmt.Fprintf(&doc, "<row><when>12026-05-%02dT23:59:59.123456789123+14:00</when><amount>+000%d.4500</amount></row>", i%28+1, i)
	}
	doc.WriteString("</rows>")
	text := doc.String()
	b.SetBytes(int64(len(text)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(text)); err != nil {
			b.Fatal(err)
		}
	}
}
