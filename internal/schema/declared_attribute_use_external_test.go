package schema_test

import (
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
)

func TestDeclaredAttributeUsePublishesTheFactsOfItsType(t *testing.T) {
	rt := mustCompile(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="Refs"><xs:list itemType="xs:IDREF"/></xs:simpleType>
  <xs:element name="root">
    <xs:complexType>
      <xs:attribute name="string" type="xs:string"/>
      <xs:attribute name="bounded"><xs:simpleType><xs:restriction base="xs:string"><xs:maxLength value="3"/></xs:restriction></xs:simpleType></xs:attribute>
      <xs:attribute name="qname" type="xs:QName"/>
      <xs:attribute name="id" type="xs:ID"/>
      <xs:attribute name="refs" type="Refs"/>
      <xs:attribute name="language" type="xs:language"/>
      <xs:attribute name="fixed" type="xs:int" fixed="1"/>
      <xs:attribute name="defaulted" type="xs:int" default="1"/>
      <xs:attribute name="missing" type="Missing"/>
    </xs:complexType>
  </xs:element>
</xs:schema>`)
	root, ok := rt.LookupGlobalElement(rt.ResolveName("", "root"))
	if !ok {
		t.Fatal("root is not declared")
	}
	var start schema.TypeStart
	rt.ElementStart(root, &start)
	set, isComplex := rt.AttributeUses(start.Type)
	if !isComplex {
		t.Fatal("root has a simple type")
	}
	unavailable, fixed := 0, 0
	for slot := range set.UseCount() {
		stored := set.UseAt(uint32(slot))
		expanded, err := rt.DiagnosticName(stored.Name())
		if err != nil {
			t.Fatalf("DiagnosticName(slot %d): %v", slot, err)
		}
		name := expanded.Local
		use, found, ok := set.LookupDeclaredUse(stored.Name())
		if !ok || found != slot {
			t.Fatalf("DeclaredUse(%s) = slot %d, %v; want slot %d", name, found, ok, slot)
		}
		wantInput, ok := rt.ValueProgram().InputRequirements(use.TypeID())
		if !ok || use.InputRequirements() != wantInput {
			t.Errorf("%s: InputRequirements() = %+v; the value program reports %+v, %v", name, use.InputRequirements(), wantInput, ok)
		}
		if wantUnavailable := rt.SimpleTypeUnavailable(use.TypeID()); use.TypeUnavailable() != wantUnavailable {
			t.Errorf("%s: TypeUnavailable() = %v; the schema reports %v", name, use.TypeUnavailable(), wantUnavailable)
		}
		if use.TypeUnavailable() {
			unavailable++
		}
		if constraint, hasFixed := use.FixedValue(); hasFixed {
			fixed++
			if constraint.CanonicalText() != "1" || name != "fixed" {
				t.Errorf("%s: FixedValue() = %q; only \"fixed\" fixes a value, 1", name, constraint.CanonicalText())
			}
		}
	}
	if set.UseCount() != 9 || unavailable != 1 || fixed != 1 {
		t.Errorf("uses = %d with %d unavailable types and %d fixed values; want 9, 1 and 1", set.UseCount(), unavailable, fixed)
	}
}
