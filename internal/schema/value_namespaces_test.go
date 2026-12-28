package schema

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/pkg/xmlstream"
)

func resolveValueName(n *schemaNode, lexical string) (xml.Name, bool) {
	prefix, local, prefixed := strings.Cut(lexical, ":")
	if !prefixed {
		prefix, local = "", lexical
	}
	binding, ok := n.lookupValuePrefix(prefix)
	if !ok {
		return xml.Name{}, false
	}
	return xml.Name{Space: binding.uri, Local: local}, true
}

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
	limits, err := normalizeOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseSchemaDocument("schema.xsd", "schema.xsd", strings.NewReader(document), limits, new(xmlstream.Reader), testSchemaPatterns(limits))
	if err != nil {
		t.Fatalf("parseSchemaDocument() error = %v", err)
	}
	element := doc.root.children[0]
	for i := range prefixes {
		got, ok := resolveValueName(element, fmt.Sprintf("p%d:n", i))
		if want := fmt.Sprintf("urn:%d", i); !ok || got.Space != want {
			t.Fatalf("resolveValueName(p%d:n) = %+v, %t; want namespace %s", i, got, ok, want)
		}
	}
	for _, prefix := range []string{"unbound", "unused"} {
		if got, ok := resolveValueName(element, prefix+":n"); ok {
			t.Errorf("resolveValueName(%s:n) = %+v, want an unbound prefix", prefix, got)
		}
	}
}
