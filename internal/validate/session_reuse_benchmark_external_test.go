package validate_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
)

const benchmarkSchema = `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="rows">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="row" maxOccurs="unbounded">
          <xs:complexType>
            <xs:sequence>
              <xs:element name="id" type="xs:int"/>
              <xs:element name="name" type="xs:string"/>
              <xs:element name="amount">
                <xs:simpleType>
                  <xs:restriction base="xs:decimal">
                    <xs:minInclusive value="0"/>
                    <xs:maxInclusive value="999999"/>
                  </xs:restriction>
                </xs:simpleType>
              </xs:element>
            </xs:sequence>
            <xs:attribute name="code" use="required">
              <xs:simpleType>
                <xs:restriction base="xs:string">
                  <xs:pattern value="[A-Z]{2}\d{4}"/>
                </xs:restriction>
              </xs:simpleType>
            </xs:attribute>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`

// BenchmarkNewSessionPerOperation creates a fresh session per operation, so
// per-session setup such as the input buffer is charged on every document.
func BenchmarkNewSessionPerOperation(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, benchmarkSchema))
	doc := benchmarkDoc()
	invalid := strings.Replace(doc, `code="AB1234"`, `code="ab1234"`, 1)
	for _, document := range []struct {
		text  string
		valid bool
	}{{doc, true}, {invalid, false}} {
		session, err := pool.NewSession(validate.Options{})
		if err != nil {
			b.Fatal(err)
		}
		if err := session.Validate(strings.NewReader(document.text)); (err == nil) != document.valid {
			b.Fatalf("fresh session valid=%t document: %v", document.valid, err)
		}
	}
	b.Run("new_only", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := pool.NewSession(validate.Options{}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("new_validate_small", func(b *testing.B) {
		b.SetBytes(int64(len(doc)))
		b.ReportAllocs()
		for b.Loop() {
			session, err := pool.NewSession(validate.Options{})
			if err != nil {
				b.Fatal(err)
			}
			if err := session.Validate(strings.NewReader(doc)); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkValidateRepeatedSmallDocument(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, benchmarkSchema))
	doc := benchmarkDoc()
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := pool.Validate(strings.NewReader(doc), validate.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionValidateRepeatedSmallDocument(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, benchmarkSchema))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	doc := benchmarkDoc()
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(doc)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSessionValidateDeepThenShallow(b *testing.B) {
	pool := validate.NewSessionPool(compileSchema(b, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:anyType"/></xs:schema>`))
	const depth = 4096
	session, err := pool.NewSession(validate.Options{MaxInstanceDepth: depth + 1})
	if err != nil {
		b.Fatal(err)
	}
	deep := `<root>` + strings.Repeat(`<a>`, depth) + strings.Repeat(`</a>`, depth) + `</root>`
	if err := session.Validate(strings.NewReader(deep)); err != nil {
		b.Fatal(err)
	}
	shallow := `<root/>`
	b.SetBytes(int64(len(shallow)))
	b.ReportAllocs()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(shallow)); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkSessionDocument(b *testing.B, xsdText, doc string) {
	b.Helper()
	pool := validate.NewSessionPool(compileSchema(b, xsdText))
	session, err := pool.NewSession(validate.Options{})
	if err != nil {
		b.Fatal(err)
	}
	if err := session.Validate(strings.NewReader(doc)); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := session.Validate(strings.NewReader(doc)); err != nil {
			b.Fatal(err)
		}
	}
}

const benchmarkDocRows = 100

func benchmarkDoc() string {
	var b strings.Builder
	b.WriteString("<rows>")
	for range benchmarkDocRows {
		b.WriteString(`<row code="AB1234"><id>`)
		b.WriteString("7")
		b.WriteString(`</id><name>alpha</name><amount>42.50</amount></row>`)
	}
	b.WriteString("</rows>")
	return b.String()
}
