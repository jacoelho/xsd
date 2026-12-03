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
	root, ok := rt.GlobalElement(rt.ResolveName("", "root"))
	if !ok {
		t.Fatal("root is not declared")
	}
	var start schema.TypeStart
	if _, ok := rt.ElementStart(root, &start); !ok {
		t.Fatal("root has no start")
	}
	set, present, valid := rt.AttributeUseSetForType(start.Type)
	if !present || !valid {
		t.Fatalf("attribute uses of root = present %v, valid %v", present, valid)
	}
	unavailable, fixed := 0, 0
	for slot := range set.UseCount() {
		stored, ok := set.UseAt(slot)
		if !ok {
			t.Fatalf("UseAt(%d) is absent", slot)
		}
		expanded, ok := rt.DiagnosticAttributeName(stored.Name())
		if !ok {
			t.Fatalf("DiagnosticAttributeName(slot %d) is absent", slot)
		}
		name := expanded.Local
		use, found, ok := set.DeclaredUse(stored.Name())
		if !ok || found != slot {
			t.Fatalf("DeclaredUse(%s) = slot %d, %v; want slot %d", name, found, ok, slot)
		}
		wantInput, ok := rt.ValueProgram().InputRequirements(use.TypeID())
		if !ok || use.InputRequirements() != wantInput {
			t.Errorf("%s: InputRequirements() = %+v; the value program reports %+v, %v", name, use.InputRequirements(), wantInput, ok)
		}
		wantUnavailable, ok := rt.SimpleTypeUnavailable(use.TypeID())
		if !ok || use.TypeUnavailable() != wantUnavailable {
			t.Errorf("%s: TypeUnavailable() = %v; the schema reports %v, %v", name, use.TypeUnavailable(), wantUnavailable, ok)
		}
		if use.TypeUnavailable() {
			unavailable++
		}
		constraint, hasFixed := set.FixedValue(slot)
		if hasFixed != use.HasFixedValue() {
			t.Errorf("%s: HasFixedValue() = %v, FixedValue(%d) present = %v", name, use.HasFixedValue(), slot, hasFixed)
		}
		if hasFixed {
			fixed++
			if constraint.CanonicalText() != "1" || name != "fixed" {
				t.Errorf("%s: FixedValue(%d) = %q; only \"fixed\" fixes a value, 1", name, slot, constraint.CanonicalText())
			}
		}
	}
	if set.UseCount() != 9 || unavailable != 1 || fixed != 1 {
		t.Errorf("uses = %d with %d unavailable types and %d fixed values; want 9, 1 and 1", set.UseCount(), unavailable, fixed)
	}
}
