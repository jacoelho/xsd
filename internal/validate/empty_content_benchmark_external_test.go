package validate_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkSessionValidateEmptyContent(b *testing.B) {
	pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("empty.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence minOccurs="0" maxOccurs="0">
    <xs:element name="child"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`))))
	for _, tc := range []struct {
		name, xml string
		invalid   bool
	}{
		{name: "empty", xml: `<root/>`},
		{name: "unexpected-child", xml: `<root><child/></root>`, invalid: true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			session, err := pool.NewSession(validate.Options{})
			if err != nil {
				b.Fatal(err)
			}
			var reader strings.Reader
			reader.Reset(tc.xml)
			if err := session.Validate(&reader); (err != nil) != tc.invalid {
				b.Fatalf("warm validation error = %v, invalid = %v", err, tc.invalid)
			}
			b.ReportAllocs()
			for b.Loop() {
				reader.Reset(tc.xml)
				if err := session.Validate(&reader); (err != nil) != tc.invalid {
					b.Fatalf("validation error = %v, invalid = %v", err, tc.invalid)
				}
			}
		})
	}
}
