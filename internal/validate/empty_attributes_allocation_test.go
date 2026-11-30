package validate

import (
	"fmt"
	"strings"
	"testing"
)

func TestEmptyAttributesDoNotAllocateForDeclarations(t *testing.T) {
	document := "<root>" + strings.Repeat("<row/>", 128) + "</root>"
	var baseline float64
	for _, width := range []int{0, 65, 4097} {
		session, err := newSessionForTest(compileRuntimeForTest(t, emptyAttributeSchema(width)), Options{})
		if err != nil {
			t.Fatal(err)
		}
		reader := strings.NewReader(document)
		allocations := testing.AllocsPerRun(100, func() {
			reader.Reset(document)
			if err := session.Validate(reader); err != nil {
				t.Fatal(err)
			}
		})
		if width == 0 {
			baseline = allocations
		} else if allocations > baseline {
			t.Errorf("%d optional declarations: %g allocations, want at most attribute-free baseline %g", width, allocations, baseline)
		}
	}
}

func emptyAttributeSchema(width int) string {
	var schema strings.Builder
	schema.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="row" minOccurs="0" maxOccurs="unbounded"><xs:complexType>`)
	for i := range width {
		fmt.Fprintf(&schema, `<xs:attribute name="a%d" type="xs:string"/>`, i)
	}
	schema.WriteString(`<xs:anyAttribute processContents="skip"/>
    </xs:complexType></xs:element>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`)
	return schema.String()
}
