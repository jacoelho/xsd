package validate_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkSessionValidateNamespaceAdmissionChurn(b *testing.B) {
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="e">
    <xs:complexType>
      <xs:sequence><xs:element ref="e" minOccurs="0"/></xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("namespace-admission.xsd", []byte(xsdText))))
	for _, depth := range []int{16, 64, 256} {
		for _, mode := range []namespaceAdmissionBenchmarkMode{namespaceAdmissionStable, namespaceAdmissionChurn} {
			name := fmt.Sprintf("depth_%d/%s", depth, mode)
			b.Run(name, func(b *testing.B) {
				doc := namespaceAdmissionBenchmarkDocument(depth, mode)
				session, err := pool.NewSession(validate.Options{MaxInstanceDepth: depth})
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
			})
		}
	}
}

type namespaceAdmissionBenchmarkMode uint8

const (
	namespaceAdmissionStable namespaceAdmissionBenchmarkMode = iota
	namespaceAdmissionChurn
)

func (m namespaceAdmissionBenchmarkMode) String() string {
	if m == namespaceAdmissionChurn {
		return "churn_true"
	}
	return "churn_false"
}

func namespaceAdmissionBenchmarkDocument(depth int, mode namespaceAdmissionBenchmarkMode) string {
	var doc strings.Builder
	for i := range depth {
		doc.WriteString("<e")
		if mode == namespaceAdmissionChurn {
			doc.WriteString(` xmlns:p`)
			doc.WriteString(strconv.Itoa(i))
			doc.WriteString(`="urn:`)
			doc.WriteString(strconv.Itoa(i))
			doc.WriteByte('"')
		}
		doc.WriteByte('>')
	}
	for range depth {
		doc.WriteString("</e>")
	}
	return doc.String()
}
