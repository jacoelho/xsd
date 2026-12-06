package validate

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// TestAttributeFieldsAreAwaitedOnlyWhereAnAttributeFieldPathCanReach asks,
// at each element of root/group/item/leaf while the selection of group
// awaits its fields, whether a pending selection can take an attribute of
// the element: only where an attribute field path of the schema can match
// an attribute of the element from that selection. The elements have a type
// with fifty defaulted attributes. A field of the schema selects every
// attribute (@*) and is in error at the second, so an element start reads
// two of them where the answer is yes.
func TestAttributeFieldsAreAwaitedOnlyWhereAnAttributeFieldPathCanReach(t *testing.T) {
	t.Parallel()
	const (
		declared = 50
		defaults = 2
	)
	tests := []struct {
		name string
		// groupField is the field of the constraint that selects group.
		groupField string
		// otherField is the field of a constraint whose selector selects no
		// element of the document.
		otherField string
		// want holds the answers at group, item and leaf.
		want [3]bool
	}{
		{name: "element field beside an attribute field of another selector", groupField: "item", otherField: "@*", want: [3]bool{true, false, false}},
		{name: "attribute of the selected element", groupField: "@*", otherField: "name", want: [3]bool{true, false, false}},
		{name: "attribute of a child", groupField: "item/@*", otherField: "name", want: [3]bool{false, true, false}},
		{name: "attributes of the selected element and of a grandchild", groupField: "@d0 | item/leaf/@*", otherField: "name", want: [3]bool{true, true, true}},
		{name: "attribute of any descendant", groupField: ".//item/@*", otherField: "name", want: [3]bool{false, true, true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var attributes strings.Builder
			for i := range declared {
				fmt.Fprintf(&attributes, `<xs:attribute name="d%d" type="xs:string" default="x"/>`, i)
			}
			xsdText := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="wide">
    <xs:sequence><xs:any processContents="lax" minOccurs="0" maxOccurs="unbounded"/></xs:sequence>` + attributes.String() + `
  </xs:complexType>
  <xs:element name="group" type="wide"/>
  <xs:element name="item" type="wide"/>
  <xs:element name="leaf" type="wide"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:element ref="group" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
    <xs:unique name="groups"><xs:selector xpath="group"/><xs:field xpath="` + test.groupField + `"/></xs:unique>
    <xs:unique name="others"><xs:selector xpath="other"/><xs:field xpath="` + test.otherField + `"/></xs:unique>
  </xs:element>
</xs:schema>`
			rt, err := compileSources([]source.Source{source.Bytes("reach.xsd", []byte(xsdText))})
			if err != nil {
				t.Fatal(err)
			}
			wide, ok := rt.LookupGlobalType(mustQNameForTest(t, rt, "wide"))
			if !ok {
				t.Fatal("GlobalType(wide) failed")
			}
			set, isComplex := rt.AttributeUses(wide)
			if !isComplex {
				t.Fatal("AttributeUses(wide) reports a simple type")
			}
			if got := set.AbsentValueSlots(true).Len(); got != defaults {
				t.Fatalf("a field can select %d defaults of the type, want %d", got, defaults)
			}
			evaluation := newIdentityEvaluationForTest(rt)
			for depth, local := range []string{"root", "group", "item", "leaf"} {
				name := resolveKnownNameForTest(t, rt, "", local)
				element, ok := rt.LookupGlobalElement(name)
				if !ok {
					t.Fatalf("GlobalElement(%s) failed", local)
				}
				if err := evaluation.startElement(identityElementStart{context: identityTestContext("/root", 1, 1), name: name, element: element, mode: elementAssessed}); err != nil {
					t.Fatalf("startElement(%s) error = %v", local, err)
				}
				if depth == 0 {
					continue
				}
				if len(evaluation.selections) != 1 {
					t.Fatalf("at %s %d selections are pending, want that of group", local, len(evaluation.selections))
				}
				if got, want := evaluation.awaitsAttributeFields(), test.want[depth-1]; got != want {
					t.Errorf("at %s awaitsAttributeFields() = %t, want %t", local, got, want)
				}
			}
		})
	}
}

func mustQNameForTest(t *testing.T, rt *schema.Schema, local string) schema.QName {
	t.Helper()
	name, ok := rt.ResolveName("", local).LookupQName()
	if !ok {
		t.Fatalf("the schema does not know the name %s", local)
	}
	return name
}
