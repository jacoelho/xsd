package schema_test

import (
	"fmt"
	"strings"
	"testing"
)

// inheritedDefaultSchema returns a base type whose one xs:NMTOKENS attribute
// has a default of the given number of distinct tokens, and the given number
// of extensions of it. Each extension declares an attribute of its own, so it
// holds an attribute-use set of its own with the inherited use in it.
func inheritedDefaultSchema(extensions, tokens int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">`)
	b.WriteString(`<xs:complexType name="B"><xs:attribute name="a" type="xs:NMTOKENS" default="`)
	for i := range tokens {
		fmt.Fprintf(&b, "t%d ", i)
	}
	b.WriteString(`"/></xs:complexType>`)
	for i := range extensions {
		fmt.Fprintf(&b, `<xs:complexType name="T%d"><xs:complexContent><xs:extension base="t:B"><xs:attribute name="x" type="xs:string"/></xs:extension></xs:complexContent></xs:complexType>`, i)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func TestInheritingTypeAllocatesIndependentlyOfTheInheritedDefault(t *testing.T) {
	const (
		tokens     = 4096
		extensions = 64
		// An extension allocates about 4 KiB. A pass that holds one string
		// header for each token of the default once per extension allocates
		// 64 KiB more.
		perExtension = 16 << 10
	)
	base := compileAllocatedBytes(t, inheritedDefaultSchema(0, tokens))
	extended := compileAllocatedBytes(t, inheritedDefaultSchema(extensions, tokens))
	if extended > base+extensions*perExtension {
		t.Fatalf("%d extensions of a type with a default of %d tokens allocated %d bytes each, want at most %d", extensions, tokens, (extended-base)/extensions, perExtension)
	}
}
