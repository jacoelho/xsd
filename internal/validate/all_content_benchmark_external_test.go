package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
)

// BenchmarkSessionValidateAllContentEnds validates 1,000 empty elements of one
// xs:all type, so its rows differ only in the terms of the group that each
// element starts and ends.
func BenchmarkSessionValidateAllContentEnds(b *testing.B) {
	const elements = 1_000
	for _, width := range []int{8, 512, 4096} {
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			var xsd strings.Builder
			xsd.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="a" maxOccurs="unbounded"><xs:complexType><xs:all>`)
			for i := range width {
				fmt.Fprintf(&xsd, `<xs:element name="e%d" type="xs:string" minOccurs="0"/>`, i)
			}
			xsd.WriteString(`</xs:all></xs:complexType></xs:element></xs:sequence></xs:complexType></xs:element></xs:schema>`)
			benchmarkSessionDocument(b, xsd.String(), `<root>`+strings.Repeat(`<a/>`, elements)+`</root>`)
		})
	}
}

func BenchmarkSessionValidateAllContent(b *testing.B) {
	for _, width := range []int{4, 16, 64, 256, 1024} {
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("all.xsd", []byte(allContentSchema(width, "", "")))))
			session, err := pool.NewSession(validate.Options{})
			if err != nil {
				b.Fatal(err)
			}
			doc := allContentDocument(width, "")
			var reader strings.Reader
			reader.Reset(doc)
			if err := session.Validate(&reader); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(doc)))
			for b.Loop() {
				reader.Reset(doc)
				if err := session.Validate(&reader); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
