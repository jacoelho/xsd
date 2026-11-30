package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkSessionValidateEmptyAttributes(b *testing.B) {
	document := "<root>" + strings.Repeat("<row/>", 128) + "</root>"
	for _, width := range []int{64, 65, 4096, 4097} {
		b.Run(fmt.Sprintf("width_%d", width), func(b *testing.B) {
			pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("attributes.xsd", []byte(emptyAttributeSchema(width)))))
			session, err := pool.NewSession(validate.Options{})
			if err != nil {
				b.Fatal(err)
			}
			reader := strings.NewReader(document)
			if err := session.Validate(reader); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(document)))
			b.ReportAllocs()
			for b.Loop() {
				reader.Reset(document)
				if err := session.Validate(reader); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func emptyAttributeSchema(width int) string {
	var xsdText strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="row" minOccurs="0" maxOccurs="unbounded"><xs:complexType>`)
	for i := range width {
		fmt.Fprintf(&xsdText, `<xs:attribute name="a%d" type="xs:string"/>`, i)
	}
	xsdText.WriteString(`<xs:anyAttribute processContents="skip"/>
    </xs:complexType></xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`)
	return xsdText.String()
}
