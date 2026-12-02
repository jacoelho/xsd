package schema

import (
	"fmt"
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
			field:       "@a | @ref | @c",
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

func TestAbsentValueSlotsHoldTwoValuesForEachWildcardFieldTest(t *testing.T) {
	t.Parallel()

	const header = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" xmlns:o="urn:o" targetNamespace="urn:t">
<xs:import namespace="urn:o"/>
<xs:element name="row" type="t:row"/>
<xs:element name="root"><xs:complexType><xs:sequence><xs:element ref="t:row" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
<xs:unique name="u"><xs:selector xpath="t:row"/>FIELDS</xs:unique></xs:element>
<xs:complexType name="row">`
	defaults := func(form string, names ...string) string {
		var uses strings.Builder
		for _, name := range names {
			uses.WriteString(`<xs:attribute name="` + name + `" form="` + form + `" default="x"/>`)
		}
		return uses.String()
	}
	many := make([]string, 50)
	for i := range many {
		many[i] = fmt.Sprintf("d%d", i)
	}
	for _, test := range []struct {
		name   string
		fields []string
		uses   string
		want   []string
	}{
		{
			name:   "any name",
			fields: []string{"@*"},
			uses:   defaults("unqualified", many...),
			want:   []string{"d0", "d1"},
		},
		{
			name:   "any name on a child",
			fields: []string{"cell/@*"},
			uses:   defaults("unqualified", many...),
			want:   []string{"d0", "d1"},
		},
		{
			name:   "names beside any name",
			fields: []string{"@*", "@d7 | cell/@d9"},
			uses:   defaults("unqualified", many[:12]...),
			want:   []string{"d0", "d1", "d7", "d9"},
		},
		{
			name:   "a named use counts for any name",
			fields: []string{"@*", "@d0"},
			uses:   defaults("unqualified", many[:4]...),
			want:   []string{"d0", "d1"},
		},
		{
			name:   "a value with document identity counts",
			fields: []string{"@*"},
			uses:   defaults("unqualified", "a") + `<xs:attribute name="ref" type="xs:IDREF" default="target"/>` + defaults("unqualified", "c", "d"),
			want:   []string{"a", "ref"},
		},
		{
			name:   "uses without a value on every element do not count",
			fields: []string{"@*"},
			uses:   `<xs:attribute name="must" use="required" fixed="m"/><xs:attribute name="plain"/>` + defaults("unqualified", "a", "b", "c"),
			want:   []string{"a", "b"},
		},
		{
			name:   "namespace",
			fields: []string{"@t:*"},
			uses:   defaults("unqualified", "u0", "u1", "u2") + defaults("qualified", "q0", "q1", "q2"),
			want:   []string{"q0", "q1"},
		},
		{
			name:   "namespace beside any name, namespace first",
			fields: []string{"@t:*", "@*"},
			uses:   defaults("qualified", "q0", "q1", "q2") + defaults("unqualified", "u0", "u1", "u2"),
			want:   []string{"q0", "q1"},
		},
		{
			name:   "namespace beside any name, namespace last",
			fields: []string{"@t:*", "@*"},
			uses:   defaults("unqualified", "u0", "u1", "u2") + defaults("qualified", "q0", "q1", "q2"),
			want:   []string{"u0", "u1", "q0", "q1"},
		},
		{
			name:   "two namespaces",
			fields: []string{"@t:*", "@o:*"},
			uses:   defaults("qualified", "q0", "q1", "q2") + defaults("unqualified", "u0"),
			want:   []string{"q0", "q1"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var fields strings.Builder
			for _, field := range test.fields {
				fields.WriteString(`<xs:field xpath="` + field + `"/>`)
			}
			rt, err := Compile(Options{}, []source.Source{source.Bytes("wildcard.xsd", []byte(strings.ReplaceAll(header, "FIELDS", fields.String())+test.uses+"</xs:complexType></xs:schema>"))})
			if err != nil {
				t.Fatal(err)
			}
			name, ok := rt.ResolveName("urn:t", "row").QName()
			if !ok {
				t.Fatal("the schema does not know the name row")
			}
			typ, ok := rt.GlobalType(name)
			if !ok {
				t.Fatal("GlobalType(row) is missing")
			}
			set, present, valid := rt.AttributeUseSetForType(typ)
			if !present || !valid {
				t.Fatalf("AttributeUseSetForType(row) = present %v, valid %v", present, valid)
			}
			if got := absentValueSlotNames(t, rt, &set, set.AbsentValueSlots(true)); !slices.Equal(got, test.want) {
				t.Errorf("slots observed while a selection awaits fields = %v, want %v", got, test.want)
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
