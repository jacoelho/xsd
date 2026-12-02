package schema_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// publishedAttributeUseBytesPerStep is the bound docs/RESOURCE_LIMITS.md
// derives for the bytes a compiled schema retains for one attribute use that
// a derived type inherits, which costs one MaxSchemaDependencySteps step.
const publishedAttributeUseBytesPerStep = 70

// inheritedAttributeUseSchema returns a base type with the given number of
// attributes, each carrying attrs, and the given number of restrictions that
// each redeclare the first attribute, so every restriction holds an
// attribute-use set of its own.
func inheritedAttributeUseSchema(restrictions, attributes int, attrs string) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">`)
	b.WriteString(`<xs:complexType name="B">`)
	for i := range attributes {
		fmt.Fprintf(&b, `<xs:attribute name="a%d" type="xs:string"%s/>`, i, attrs)
	}
	b.WriteString(`</xs:complexType>`)
	for i := range restrictions {
		fmt.Fprintf(&b, `<xs:complexType name="T%d"><xs:complexContent><xs:restriction base="t:B"><xs:attribute name="a0" type="xs:string"%s/></xs:restriction></xs:complexContent></xs:complexType>`, i, attrs)
	}
	b.WriteString(`<xs:element name="root" type="t:B"/></xs:schema>`)
	return b.String()
}

// retainedSchemaBytes returns the live heap the compiled schema of xsdText
// holds once compilation has ended.
func retainedSchemaBytes(t *testing.T, xsdText string) int64 {
	t.Helper()
	sources := []source.Source{source.Bytes("schema.xsd", []byte(xsdText))}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&before)
	compiled, err := schema.Compile(schema.Options{}, sources)
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(compiled)
	runtime.KeepAlive(sources)
	return int64(after.HeapAlloc) - int64(before.HeapAlloc) //nolint:gosec // heap sizes fit int64.
}

func TestInheritedAttributeUseRetention(t *testing.T) {
	const (
		// One use more than fills an index of 512 slots, so each set holds an
		// index that has just grown, the most bytes for each entry.
		attributes   = 449
		restrictions = 1000
	)
	for _, tt := range []struct{ name, attrs string }{
		{name: "optional", attrs: ""},
		{name: "defaulted", attrs: ` default="d"`},
		{name: "required and fixed", attrs: ` use="required" fixed="f"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			one := retainedSchemaBytes(t, inheritedAttributeUseSchema(1, attributes, tt.attrs))
			many := retainedSchemaBytes(t, inheritedAttributeUseSchema(restrictions, attributes, tt.attrs))
			steps := int64(attributes * (restrictions - 1))
			if perStep := (many - one) / steps; perStep > publishedAttributeUseBytesPerStep {
				t.Fatalf("%d restrictions of a base with %d attributes retain %d bytes for each inherited use, want at most %d", restrictions, attributes, perStep, publishedAttributeUseBytesPerStep)
			}
		})
	}
}
