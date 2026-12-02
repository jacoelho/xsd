package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
)

func TestValueConstraintsOfNamesShareTheirNamespaceName(t *testing.T) {
	// docs/RESOURCE_LIMITS.md, Compilation: a default or fixed value of QName
	// or NOTATION items holds no copy of a namespace name.
	const allocatedAConstraint = 8 << 10
	namespace := "urn:" + strings.Repeat("n", 60_000)
	for _, shape := range []struct {
		name        string
		declaration func(i int) string
	}{
		{"fixed attributes", func(i int) string {
			return fmt.Sprintf(`<xs:attribute name="a%d" type="xs:QName" fixed="p:v%d"/>`, i, i)
		}},
		{"default attributes", func(i int) string {
			return fmt.Sprintf(`<xs:attribute name="a%d" type="xs:QName" default="p:v%d"/>`, i, i)
		}},
		{"fixed elements", func(i int) string {
			return fmt.Sprintf(`<xs:element name="e%d" type="xs:QName" fixed="p:v%d"/>`, i, i)
		}},
		{"fixed lists", func(i int) string {
			return fmt.Sprintf(`<xs:attribute name="a%d" type="names" fixed="p:v%d q:w%d p:x%d q:y%d"/>`, i, i, i, i, i)
		}},
	} {
		t.Run(shape.name, func(t *testing.T) {
			compile := func(constraints int) uint64 {
				var text strings.Builder
				text.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="` + namespace + `" xmlns:q="` + namespace + `q">`)
				text.WriteString(`<xs:simpleType name="names"><xs:list itemType="xs:QName"/></xs:simpleType>`)
				for i := range constraints {
					text.WriteString(shape.declaration(i))
				}
				text.WriteString(`</xs:schema>`)
				sources := []source.Source{source.Bytes("schema.xsd", []byte(text.String()))}
				var err error
				allocated := allocatedBytes(func() { _, err = Compile(Options{}, sources) })
				if err != nil {
					t.Fatal(err)
				}
				return allocated
			}
			const more = 100
			one := compile(1)
			each := (compile(1+more) - one) / more
			if each > allocatedAConstraint {
				t.Errorf("each constraint allocated %d bytes, want at most %d", each, allocatedAConstraint)
			}
		})
	}
}
