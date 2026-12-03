package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/timeratio"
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
	const (
		depth, perLevel = 120, 250
		names           = 20_000
	)
	tests := []struct {
		name      string
		innermost func(names int) string
	}{
		{"memberTypes", func(names int) string { return `<xs:union memberTypes="` + strings.Repeat("p:t ", names) + `"/>` }},
		{"QName enumerations", func(names int) string {
			return `<xs:restriction base="xs:QName">` + strings.Repeat(`<xs:enumeration value="p:a"/>`, names) + `</xs:restriction>`
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			compilingScope := func(depth, perLevel, names int) func() {
				return compiling(t, []source.Source{source.Bytes("s.xsd", []byte(nestedNamespaceScope(depth, perLevel, test.innermost(names))))})
			}
			// The controls compile one name below the 60,000 declarations
			// and the names below none. Looking each name up by walking the
			// declarations in scope takes over thirty times as long.
			timeratio.WithinControls(t,
				compilingScope(depth, perLevel, names),
				compilingScope(depth, perLevel, 1),
				compilingScope(0, 0, names))
		})
	}
}
