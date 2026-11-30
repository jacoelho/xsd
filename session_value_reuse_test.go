package xsd_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
)

func TestSessionReusesValuesFirstSeenAfterManyDistinctValues(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType>
      <xs:sequence>
        <xs:element name="item" minOccurs="0" maxOccurs="unbounded">
          <xs:complexType>
            <xs:attribute name="id" type="xs:ID"/>
          </xs:complexType>
        </xs:element>
      </xs:sequence>
    </xs:complexType>
  </xs:element>
</xs:schema>`)))
	if err != nil {
		t.Fatal(err)
	}
	var distinct strings.Builder
	distinct.WriteString("<root>")
	for i := range 600 {
		fmt.Fprintf(&distinct, `<item id="i%d"/>`, i)
	}
	distinct.WriteString("</root>")
	repeated := "<root>" + strings.Repeat(`<item xmlns:other="urn:other"/>`, 1000) + "</root>"

	allocations := func(prime ...string) float64 {
		session, err := engine.NewSession(xsd.ValidateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		for _, document := range append(prime, repeated) {
			if err := session.Validate(strings.NewReader(document)); err != nil {
				t.Fatal(err)
			}
		}
		reader := strings.NewReader(repeated)
		return testing.AllocsPerRun(10, func() {
			reader.Reset(repeated)
			if err := session.Validate(reader); err != nil {
				t.Fatal(err)
			}
		})
	}

	fresh := allocations()
	if after := allocations(distinct.String()); after != fresh {
		t.Fatalf("allocations after 600 distinct values = %.0f, want %.0f as on a fresh session", after, fresh)
	}
}
