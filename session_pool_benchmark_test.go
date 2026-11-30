package xsd_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
)

const sessionPoolSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="child" minOccurs="0"/>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`

func BenchmarkEngineValidateReusableReader(b *testing.B) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(sessionPoolSchema)))
	if err != nil {
		b.Fatal(err)
	}
	const document = `<root/>`
	reader := strings.NewReader(document)
	b.SetBytes(int64(len(document)))
	b.ReportAllocs()
	for b.Loop() {
		reader.Reset(document)
		if err := engine.Validate(reader); err != nil {
			b.Fatal(err)
		}
	}
}
