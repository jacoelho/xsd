package xsd_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
)

func TestIncludeBindsToAnExplicitSourceNamedByItsLocation(t *testing.T) {
	t.Parallel()
	const included = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:complexType name="T"/></xs:schema>`
	for _, name := range []string{
		"urn:doc:e",
		"urn:doc:é",
		"urn:doc:a{b}",
		"urn:doc:a b",
		"http://example.com/s.xsd?v={a}",
		"http://example.com/é.xsd",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">` +
				`<xs:include schemaLocation="` + name + `"/><xs:element name="r" type="t:T"/></xs:schema>`
			schema, err := xsd.Compile(xsd.Bytes("root.xsd", []byte(root)), xsd.Bytes(name, []byte(included)))
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if err := schema.Validate(strings.NewReader(`<t:r xmlns:t="urn:t"/>`)); err != nil {
				t.Fatalf("Validate: %v, want the included type bound to the element", err)
			}
		})
	}
}
