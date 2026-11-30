package schema_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// nestedNamespaceScope opens depth nested anonymous union members, the two
// start tags of each declaring perLevel namespaces apiece, and puts innermost
// at the bottom.
func nestedNamespaceScope(depth, perLevel int, innermost string) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:p" targetNamespace="urn:p">`)
	b.WriteString(`<xs:simpleType name="t"><xs:restriction base="xs:string"/></xs:simpleType><xs:simpleType name="u">`)
	for level := range depth {
		for _, tag := range []string{"union", "simpleType"} {
			b.WriteString("<xs:" + tag)
			for i := range perLevel {
				fmt.Fprintf(&b, ` xmlns:%c%d_%d="u"`, tag[0], level, i)
			}
			b.WriteString(">")
		}
	}
	b.WriteString(innermost)
	for range depth {
		b.WriteString("</xs:simpleType></xs:union>")
	}
	b.WriteString("</xs:simpleType></xs:schema>")
	return b.String()
}

func TestCompileTimeDoesNotGrowWithNamespaceDeclarationsInScope(t *testing.T) {
	t.Parallel()
	const (
		depth, perLevel = 120, 250
		names           = 200_000
		// Looking each QName up by walking the 60,000 declarations in scope
		// takes about twenty seconds; without the walk the compile takes a
		// fraction of a second, a few seconds under the race detector.
		bound = 12 * time.Second
	)
	tests := []struct {
		name      string
		innermost string
	}{
		{"memberTypes", `<xs:union memberTypes="` + strings.Repeat("p:t ", names) + `"/>`},
		{"QName enumerations", `<xs:restriction base="xs:QName">` + strings.Repeat(`<xs:enumeration value="p:a"/>`, names) + `</xs:restriction>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			document := nestedNamespaceScope(depth, perLevel, test.innermost)
			start := time.Now()
			if _, err := compileSources(xsdSchema.Options{}, []source.Source{source.Bytes("s.xsd", []byte(document))}); err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if elapsed := time.Since(start); elapsed > bound {
				t.Fatalf("Compile took %v with %d declarations in scope, want under %v", elapsed, 2*depth*perLevel, bound)
			}
		})
	}
}
