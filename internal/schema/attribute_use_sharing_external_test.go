package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// attributelessDerivationSchema returns a base type with the given number of
// attributes and the given number of types derived from it by method, none of
// which declares an attribute, an attribute group or an attribute wildcard.
func attributelessDerivationSchema(method string, derivations, attributes int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">`)
	b.WriteString(`<xs:complexType name="B">`)
	for i := range attributes {
		fmt.Fprintf(&b, `<xs:attribute name="a%d" type="xs:string"/>`, i)
	}
	b.WriteString(`</xs:complexType>`)
	for i := range derivations {
		fmt.Fprintf(&b, `<xs:complexType name="T%d"><xs:complexContent><xs:%s base="t:B"/></xs:complexContent></xs:complexType>`, i, method)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func TestDerivationThatDeclaresNoAttributeIsNotChargedForInheritedUses(t *testing.T) {
	t.Parallel()

	// One step for each inherited use would be 1.2 million, over the default
	// MaxSchemaDependencySteps of 1,000,000.
	const derivations, attributes = 4000, 300
	for _, method := range []string{"extension", "restriction"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			xsdText := attributelessDerivationSchema(method, derivations, attributes)
			if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))}); err != nil {
				t.Fatalf("Compile() error = %v", err)
			}
		})
	}
}

func TestRestrictionThatDeclaresNoAttributeDropsTheBaseWildcard(t *testing.T) {
	t.Parallel()

	rt := mustCompile(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="B">
    <xs:attribute name="a" type="xs:string"/>
    <xs:anyAttribute namespace="##other" processContents="lax"/>
  </xs:complexType>
  <xs:complexType name="E"><xs:complexContent><xs:extension base="B"/></xs:complexContent></xs:complexType>
  <xs:complexType name="R"><xs:complexContent><xs:restriction base="B"/></xs:complexContent></xs:complexType>
  <xs:element name="b" type="B"/>
  <xs:element name="e" type="E"/>
  <xs:element name="r" type="R"/>
</xs:schema>`)
	wildcard := func(element string) schema.WildcardID {
		t.Helper()
		id, ok := rt.GlobalElement(rt.ResolveName("", element))
		if !ok {
			t.Fatalf("%s is not declared", element)
		}
		var start schema.TypeStart
		if _, ok := rt.ElementStart(id, &start); !ok {
			t.Fatalf("%s has no start", element)
		}
		set, present, valid := rt.AttributeUseSetForType(start.Type)
		if !present || !valid || set.UseCount() != 1 {
			t.Fatalf("attribute uses of %s = present %v, valid %v, %d uses; want one use", element, present, valid, set.UseCount())
		}
		return set.Wildcard()
	}
	base := wildcard("b")
	if base == schema.NoWildcard {
		t.Fatal("the base type has no attribute wildcard")
	}
	if got := wildcard("e"); got != base {
		t.Errorf("extension attribute wildcard = %d, want the base wildcard %d", got, base)
	}
	if got := wildcard("r"); got != schema.NoWildcard {
		t.Errorf("restriction attribute wildcard = %d, want none", got)
	}
}
