package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

func BenchmarkCompileEmptyDerivations(b *testing.B) {
	for _, count := range []int{8, 64} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			var xsdText strings.Builder
			xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="T0"/>`)
			for i := 1; i <= count; i++ {
				derivation := "extension"
				if i%2 == 0 {
					derivation = "restriction"
				}
				fmt.Fprintf(&xsdText, `<xs:complexType name="T%d"><xs:complexContent><xs:%s base="T%d"/></xs:complexContent></xs:complexType>`, i, derivation, i-1)
			}
			fmt.Fprintf(&xsdText, `<xs:element name="root" type="T%d"/></xs:schema>`, count)
			src := source.Bytes("empty.xsd", []byte(xsdText.String()))
			if _, err := schema.Compile(schema.Options{}, []source.Source{src}); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := schema.Compile(schema.Options{}, []source.Source{src}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
