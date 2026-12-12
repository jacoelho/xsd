package schema_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

func TestNamespaceAttributeSourceResolution(t *testing.T) {
	for _, ns := range []struct {
		name, uri, prefix, attribute, valid, invalid string
	}{
		{"XML", "http://www.w3.org/XML/1998/namespace", "xml", "lang", "en", "fr"},
		{"XLink", "http://www.w3.org/1999/xlink", "xl", "actuate", "onLoad", "bogus"},
	} {
		t.Run(ns.name, func(t *testing.T) {
			const location = "https://schemas.example.test/attributes.xsd"
			declarations := fmt.Sprintf(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="%s">
  <xs:attribute name="%s"><xs:simpleType><xs:restriction base="xs:token">
    <xs:enumeration value="%s"/>
  </xs:restriction></xs:simpleType></xs:attribute>
</xs:schema>`, ns.uri, ns.attribute, ns.valid)
			principal := fmt.Sprintf(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:%s="%s">
  <xs:import namespace="%s" schemaLocation="%s"/>
  <xs:element name="root"><xs:complexType><xs:attribute ref="%s:%s"/></xs:complexType></xs:element>
</xs:schema>`, ns.prefix, ns.uri, ns.uri, location, ns.prefix, ns.attribute)
			dependency := source.Bytes("attributes.xsd", []byte(declarations))
			calls := 0
			root := source.Bytes("schema.xsd", []byte(principal)).WithResolver(source.Resolver(func(base, reference string) (source.Source, error) {
				calls++
				if base != "schema.xsd" || reference != location {
					t.Fatalf("resolver arguments = (%q, %q), want schema.xsd and %s", base, reference, location)
				}
				return dependency, nil
			}))
			rt, err := schema.Compile(schema.Options{}, []source.Source{root})
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("resolver calls = %d, want 1", calls)
			}
			for _, instance := range []struct {
				value string
				valid bool
			}{
				{ns.valid, true},
				{ns.invalid, false},
				{" " + ns.valid + " ", true},
			} {
				doc := fmt.Sprintf(`<root xmlns:%s="%s" %s:%s="%s"/>`, ns.prefix, ns.uri, ns.prefix, ns.attribute, instance.value)
				if err := validateWithRuntime(rt, doc); (err == nil) != instance.valid {
					t.Errorf("Validate(%s) = %v, want valid=%v", doc, err, instance.valid)
				}
			}
		})
	}
}

func TestNamespaceAttributeResolverFailure(t *testing.T) {
	for _, namespace := range []string{"http://www.w3.org/XML/1998/namespace", "http://www.w3.org/1999/xlink"} {
		t.Run(namespace, func(t *testing.T) {
			failure := errors.New("catalog unavailable")
			principal := fmt.Sprintf(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:import namespace="%s" schemaLocation="attributes.xsd"/>
</xs:schema>`, namespace)
			root := source.Bytes("schema.xsd", []byte(principal)).WithResolver(source.Resolver(func(_, _ string) (source.Source, error) {
				return source.Source{}, failure
			}))
			if _, err := schema.Compile(schema.Options{}, []source.Source{root}); !errors.Is(err, failure) {
				t.Fatalf("Compile() = %v, want resolver failure", err)
			}
		})
	}
}
