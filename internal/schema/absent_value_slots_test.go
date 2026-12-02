package schema

import (
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
)

func TestAbsentValueSlotsAreTheOnesValidationObserves(t *testing.T) {
	t.Parallel()

	const keyed = `<xs:element name="row" type="row"/>
<xs:element name="root"><xs:complexType><xs:sequence><xs:element ref="row" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
<xs:unique name="u"><xs:selector xpath="row"/><xs:field xpath="FIELD"/></xs:unique></xs:element>`
	for _, test := range []struct {
		name         string
		schema       string
		field        string
		always       []string
		whileFields  []string
		wantComplete bool
	}{
		{
			name: "defaults nothing observes",
			schema: `<xs:element name="row"><xs:complexType>
<xs:attribute name="a" default="x"/><xs:attribute name="b" default="y"/><xs:attribute name="c" fixed="z"/>
</xs:complexType></xs:element>`,
			wantComplete: true,
		},
		{
			name: "IDREF default",
			schema: `<xs:element name="row"><xs:complexType>
<xs:attribute name="a" default="x"/><xs:attribute name="ref" type="xs:IDREF" default="target"/><xs:attribute name="refs" type="xs:IDREFS" fixed="one two"/>
</xs:complexType></xs:element>`,
			always:      []string{"ref", "refs"},
			whileFields: []string{"ref", "refs"},
		},
		{
			name: "field names one attribute",
			schema: keyed + `<xs:complexType name="row">
<xs:attribute name="a" default="x"/><xs:attribute name="b" default="y"/><xs:attribute name="c" fixed="z"/>
</xs:complexType>`,
			field:       "@b",
			whileFields: []string{"b"},
		},
		{
			name: "field path ends in a named attribute of a descendant",
			schema: keyed + `<xs:complexType name="row">
<xs:attribute name="a" default="x"/><xs:attribute name="b" default="y"/>
</xs:complexType>`,
			field:       "cell/@a",
			whileFields: []string{"a"},
		},
		{
			name: "field selects every attribute",
			schema: keyed + `<xs:complexType name="row">
<xs:attribute name="a" default="x"/><xs:attribute name="plain"/><xs:attribute name="c" fixed="z"/>
<xs:attribute name="must" use="required" fixed="m"/>
</xs:complexType>`,
			field:       "@*",
			whileFields: []string{"a", "c"},
		},
		{
			name: "field alternatives",
			schema: keyed + `<xs:complexType name="row">
<xs:attribute name="a" default="x"/><xs:attribute name="b" default="y"/><xs:attribute name="c" fixed="z"/>
</xs:complexType>`,
			field:       "@a | cell/@c",
			whileFields: []string{"a", "c"},
		},
		{
			name: "element field",
			schema: keyed + `<xs:complexType name="row"><xs:sequence><xs:element name="a" minOccurs="0"/></xs:sequence>
<xs:attribute name="a" default="x"/>
</xs:complexType>`,
			field:        "a",
			wantComplete: true,
		},
		{
			name: "required fixed use",
			schema: keyed + `<xs:complexType name="row">
<xs:attribute name="must" use="required" fixed="m"/><xs:attribute name="ref" type="xs:IDREF" use="required" fixed="target"/>
</xs:complexType>`,
			field: "@must",
		},
		{
			name: "slot order holds across both observers",
			schema: keyed + `<xs:complexType name="row">
<xs:attribute name="a" default="x"/><xs:attribute name="ref" type="xs:IDREF" default="target"/><xs:attribute name="c" fixed="z"/>
</xs:complexType>`,
			field:       "@*",
			always:      []string{"ref"},
			whileFields: []string{"a", "ref", "c"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			rt := compileStartSchema(t, strings.ReplaceAll(test.schema, "FIELD", test.field))
			start := globalTypeStart(t, rt, "row")
			set, present, valid := rt.AttributeUseSetForType(start.Type)
			if !present || !valid {
				t.Fatalf("AttributeUseSetForType(row) = present %v, valid %v", present, valid)
			}
			if got := absentValueSlotNames(t, rt, &set, set.AbsentValueSlots(false)); !slices.Equal(got, test.always) {
				t.Errorf("slots observed outside a selection = %v, want %v", got, test.always)
			}
			if got, want := set.FieldsObserveAbsentValues(), !slices.Equal(test.always, test.whileFields); got != want {
				t.Fatalf("FieldsObserveAbsentValues() = %t, want %t", got, want)
			}
			if got := absentValueSlotNames(t, rt, &set, set.AbsentValueSlots(true)); !slices.Equal(got, test.whileFields) {
				t.Errorf("slots observed while a selection awaits fields = %v, want %v", got, test.whileFields)
			}
			if start.EmptyAttributesComplete != test.wantComplete {
				t.Errorf("EmptyAttributesComplete = %v, want %v", start.EmptyAttributesComplete, test.wantComplete)
			}
		})
	}
}

func TestAbsentValueSlotsFollowANamespaceWildcardField(t *testing.T) {
	t.Parallel()

	rt, err := Compile(Options{}, []source.Source{source.Bytes("ns.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t">
<xs:attribute name="global" default="g"/>
<xs:complexType name="row"><xs:attribute name="local" default="l"/><xs:attribute ref="t:global"/></xs:complexType>
<xs:element name="row" type="t:row"/>
<xs:element name="root"><xs:complexType><xs:sequence><xs:element ref="t:row" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
<xs:unique name="u"><xs:selector xpath="t:row"/><xs:field xpath="@t:*"/></xs:unique></xs:element>
</xs:schema>`))})
	if err != nil {
		t.Fatal(err)
	}
	id, ok := rt.GlobalElement(rt.ResolveName("urn:t", "row"))
	if !ok {
		t.Fatal("GlobalElement(row) is missing")
	}
	var start TypeStart
	if _, ok := rt.ElementStart(id, &start); !ok {
		t.Fatal("ElementStart(row) is missing")
	}
	set, present, valid := rt.AttributeUseSetForType(start.Type)
	if !present || !valid {
		t.Fatalf("AttributeUseSetForType(row) = present %v, valid %v", present, valid)
	}
	if got, want := absentValueSlotNames(t, rt, &set, set.AbsentValueSlots(true)), []string{"global"}; !slices.Equal(got, want) {
		t.Errorf("slots observed while a selection awaits fields = %v, want %v", got, want)
	}
}

func absentValueSlotNames(t *testing.T, rt *Schema, set *AttributeUseSetRead, slots AttributeUseSlots) []string {
	t.Helper()
	var names []string
	for i := range slots.Len() {
		slot, ok := slots.At(i)
		if !ok {
			t.Fatalf("slot %d of %d is missing", i, slots.Len())
		}
		use, ok := set.UseAt(int(slot))
		if !ok {
			t.Fatalf("UseAt(%d) is missing", slot)
		}
		name, ok := rt.DiagnosticAttributeName(use.Name())
		if !ok {
			t.Fatalf("attribute name of slot %d is missing", slot)
		}
		names = append(names, name.Local)
	}
	return names
}
