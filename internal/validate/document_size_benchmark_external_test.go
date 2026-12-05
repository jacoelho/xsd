package validate_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkValidateDeeplyNestedDocument(b *testing.B) {
	const depth = 128
	pool := validate.NewSessionPool(compileSources(b, schema.Options{MaxSchemaDepth: depth*3 + 16}, source.Bytes("schema.xsd", []byte(deepSchema(depth)))))
	doc := deepDoc(depth)
	b.SetBytes(int64(len(doc)))
	b.ReportAllocs()
	for b.Loop() {
		if err := pool.Validate(strings.NewReader(doc), validate.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

func deepSchema(depth int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for i := range depth {
		fmt.Fprintf(&b, `<xs:element name="n%d"><xs:complexType><xs:sequence>`, i)
	}
	b.WriteString(`<xs:element name="leaf" type="xs:string"/>`)
	for range depth {
		b.WriteString(`</xs:sequence></xs:complexType></xs:element>`)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func deepDoc(depth int) string {
	var b strings.Builder
	for i := range depth {
		fmt.Fprintf(&b, `<n%d>`, i)
	}
	b.WriteString(`<leaf>x</leaf>`)
	for i := depth - 1; i >= 0; i-- {
		fmt.Fprintf(&b, `</n%d>`, i)
	}
	return b.String()
}

func BenchmarkValidateGeneratedLargeXML(b *testing.B) {
	xsdText := os.Getenv("XSD_LARGE_SCHEMA")
	doc := os.Getenv("XSD_LARGE_XML")
	if xsdText == "" || doc == "" {
		b.Skip("set XSD_LARGE_SCHEMA and XSD_LARGE_XML")
	}
	pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.File(xsdText)))
	info, err := os.Stat(doc) //nolint:gosec // Benchmark intentionally measures caller-provided XML path.
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(info.Size())
	b.ReportAllocs()
	for b.Loop() {
		f, err := os.Open(doc) //nolint:gosec // Benchmark intentionally validates caller-provided XML path.
		if err != nil {
			b.Fatal(err)
		}
		validateErr := pool.Validate(f, validate.Options{MaxInstanceBytes: info.Size()})
		closeErr := f.Close()
		if validateErr != nil {
			b.Fatal(validateErr)
		}
		if closeErr != nil {
			b.Fatal(closeErr)
		}
	}
}
