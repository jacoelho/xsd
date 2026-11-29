package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xmlstream"
)

func TestDeferredValueResolvesEveryPrefixItSpells(t *testing.T) {
	t.Parallel()
	const prefixes = 150
	var declarations, value strings.Builder
	for i := range prefixes {
		fmt.Fprintf(&declarations, ` xmlns:p%d="urn:%d"`, i, i)
	}
	for round := range 3 {
		for i := range prefixes {
			fmt.Fprintf(&value, "p%d:n%d ", (i*7+round)%prefixes, round)
		}
	}
	document := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:unused="urn:unused"` + declarations.String() +
		`><xs:element name="root" default="` + value.String() + `unbound:n"/></xs:schema>`
	limits, err := NormalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(document), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		t.Fatalf("parseSchemaDocument() error = %v", err)
	}
	element := doc.node(doc.root.children[0])
	for i := range prefixes {
		got, err := element.resolveQName(fmt.Sprintf("p%d:n", i))
		if want := fmt.Sprintf("urn:%d", i); err != nil || got.Space != want {
			t.Fatalf("resolveQName(p%d:n) = %+v, %v; want namespace %s", i, got, err, want)
		}
	}
	for _, prefix := range []string{"unbound", "unused"} {
		if got, err := element.resolveQName(prefix + ":n"); err == nil {
			t.Errorf("resolveQName(%s:n) = %+v, want an unbound prefix error", prefix, got)
		}
	}
}
