package schema

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
)

// namespaceNameTest returns the name test prefix:* for the namespace ns.
func namespaceNameTest(ns namespaceID) IdentityStep {
	return IdentityStep{Name: QName{Namespace: ns, Local: localNameID(invalidID)}, Wildcard: true, NamespaceSet: true}
}

func TestIdentityFieldProgramPartitions(t *testing.T) {
	t.Parallel()

	elem := QName{Namespace: 1, Local: 1}
	attr := QName{Namespace: 1, Local: 2}
	otherAttr := QName{Namespace: 2, Local: 3}
	fields := []identityField{
		{Paths: []identityFieldPath{
			{Steps: []IdentityStep{{Name: elem}}, Attribute: noIdentityStep()},
			{Attr: true, Attribute: IdentityStep{Name: attr}},
			{Attr: true, Attribute: IdentityStep{Name: attr}, Steps: []IdentityStep{{Name: elem}}},
			{Attr: true, Attribute: IdentityStep{Name: noQName(), Wildcard: true}},
			{Attr: true, Attribute: namespaceNameTest(otherAttr.Namespace)},
		}},
		{Paths: []identityFieldPath{
			{Attr: true, Attribute: IdentityStep{Name: otherAttr}},
			{Attr: true, Attribute: IdentityStep{Name: attr}, Descendant: true, Steps: []IdentityStep{{Name: elem}}},
		}},
	}
	identity := newIdentityConstraint(IdentityKey, elem, NoIdentityConstraint, nil, fields)
	program := newIdentityConstraintProgramRead(identity)
	wantElements := []IdentityCompiledFieldProgramRead{{
		field: 0,
		paths: []IdentityPathProgramRead{{steps: []IdentityStep{{Name: elem}}, attribute: noIdentityStep()}},
	}}
	wantAttributes := map[QName][]IdentityCompiledFieldProgramRead{
		attr: {
			{field: 0, paths: []IdentityPathProgramRead{
				{attributePath: true, attribute: IdentityStep{Name: attr}},
				{attributePath: true, attribute: IdentityStep{Name: attr}, steps: []IdentityStep{{Name: elem}}},
			}},
			{field: 1, paths: []IdentityPathProgramRead{
				{attributePath: true, attribute: IdentityStep{Name: attr}, descendant: true, steps: []IdentityStep{{Name: elem}}},
			}},
		},
		otherAttr: {{field: 1, paths: []IdentityPathProgramRead{{attributePath: true, attribute: IdentityStep{Name: otherAttr}}}}},
	}
	wantWildcards := []IdentityCompiledFieldProgramRead{{
		field: 0,
		paths: []IdentityPathProgramRead{
			{attributePath: true, attribute: IdentityStep{Name: noQName(), Wildcard: true}},
			{attributePath: true, attribute: namespaceNameTest(otherAttr.Namespace)},
		},
	}}
	if got := program.elementFields; !reflect.DeepEqual(got, wantElements) {
		t.Fatalf("element fields = %#v, want %#v", got, wantElements)
	}
	if got := program.attributeFields; !reflect.DeepEqual(got, wantAttributes) {
		t.Fatalf("attribute fields = %#v, want %#v", got, wantAttributes)
	}
	if got := program.AttributeWildcardFields().values; !reflect.DeepEqual(got, wantWildcards) {
		t.Fatalf("wildcard fields = %#v, want %#v", got, wantWildcards)
	}
}

func TestIdentityFieldProgramDoesNotAliasConstructionSteps(t *testing.T) {
	t.Parallel()

	elem := QName{Namespace: 1, Local: 1}
	attr := QName{Namespace: 1, Local: 2}
	otherNamespace := namespaceID(2)
	replacement := QName{Namespace: 3, Local: 4}
	identity := newIdentityConstraint(IdentityKey, elem, NoIdentityConstraint, nil, []identityField{{
		Paths: []identityFieldPath{
			{Steps: []IdentityStep{{Name: elem}}, Attribute: noIdentityStep()},
			{Attr: true, Attribute: IdentityStep{Name: attr}, Steps: []IdentityStep{{Name: elem}}},
			{Attr: true, Attribute: namespaceNameTest(otherNamespace), Steps: []IdentityStep{{Name: elem}}},
		},
	}})
	program := newIdentityConstraintProgramRead(identity)
	for index := range identity.Fields[0].Paths {
		identity.Fields[0].Paths[index].Steps[0].Name = replacement
	}
	for _, fields := range []IdentityCompiledFieldProgramReads{
		{values: program.elementFields}, program.AttributeFields(attr), program.AttributeWildcardFields(),
	} {
		field, ok := fields.At(0)
		if !ok {
			t.Fatal("published field is missing")
		}
		path, ok := field.Path(0)
		if !ok {
			t.Fatal("published field path is missing")
		}
		if step, ok := path.Step(0); !ok || step.Name != elem {
			t.Fatalf("published field step = %v/%t, want original element", step, ok)
		}
	}
}

func TestIdentityFieldProgramPreservesGroupAndPathOrder(t *testing.T) {
	t.Parallel()

	table, _, names := identityValidationFixture(t)
	wantNames := []QName{names["item"], names["child"], names["key"], names["kr1"], names["kr2"]}
	wantDescendant := []bool{false, true, false, true, false}
	fields := make([]identityField, 5)
	for fieldIndex := range fields {
		for index, name := range wantNames {
			descendant := index == 1 || index == 3
			fields[fieldIndex].Paths = append(fields[fieldIndex].Paths,
				identityFieldPath{Steps: []IdentityStep{{Name: name}}, Attribute: noIdentityStep(), Descendant: descendant},
				identityFieldPath{Steps: []IdentityStep{{Name: name}}, Attr: true, Attribute: IdentityStep{Name: names["id"]}, Descendant: descendant},
				identityFieldPath{Steps: []IdentityStep{{Name: name}}, Attr: true, Attribute: namespaceNameTest(emptyNamespaceID), Descendant: descendant},
			)
		}
	}
	identity := newIdentityConstraint(IdentityKey, names["key"], NoIdentityConstraint,
		[]identityPath{{Steps: []IdentityStep{{Name: names["item"]}}}}, fields,
	)
	if err := validateIdentityConstraints(&table, []identityConstraintSpec{identity}); err != nil {
		t.Fatalf("canonical field fixture is invalid: %v", err)
	}
	program := newIdentityConstraintProgramRead(identity)
	partitions := []struct {
		name      string
		fields    IdentityCompiledFieldProgramReads
		attribute bool
		wildcard  bool
	}{
		{name: "element", fields: IdentityCompiledFieldProgramReads{values: program.elementFields}},
		{name: "exact attribute", fields: program.AttributeFields(names["id"]), attribute: true},
		{name: "wildcard attribute", fields: program.AttributeWildcardFields(), attribute: true, wildcard: true},
	}
	for _, partition := range partitions {
		if partition.fields.Len() != 5 {
			t.Fatalf("%s groups length = %d, want 5", partition.name, partition.fields.Len())
		}
		for _, wantField := range []int{0, 1, 2, 3, 4} {
			field, ok := partition.fields.At(wantField)
			if !ok || field.Field() != wantField || field.PathCount() != 5 {
				t.Fatalf("%s group %d = field %d, paths %d, found %t; want same field and 5 paths", partition.name, wantField, field.Field(), field.PathCount(), ok)
			}
			for _, index := range []int{0, 1, 2, 3, 4} {
				path, ok := field.Path(index)
				if !ok {
					t.Fatalf("%s field %d path %d is missing", partition.name, wantField, index)
				}
				step, ok := path.Step(0)
				if !ok || path.StepCount() != 1 || step.Name != wantNames[index] || path.Descendant() != wantDescendant[index] || path.Self() {
					t.Fatalf("%s field %d path %d lost its ordered name or path flags", partition.name, wantField, index)
				}
				wantAttribute := noIdentityStep()
				switch {
				case partition.wildcard:
					wantAttribute = namespaceNameTest(emptyNamespaceID)
				case partition.attribute:
					wantAttribute = IdentityStep{Name: names["id"]}
				}
				if path.attributePath != partition.attribute || path.attribute != wantAttribute {
					t.Fatalf("%s field %d path %d lost its attribute test", partition.name, wantField, index)
				}
			}
		}
	}
}

func TestValidateIdentityConstraints(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mutate  func([]identityConstraintSpec, map[string]QName)
		wantErr string
		exact   bool
	}{
		{
			name: "valid key and keyrefs",
		},
		{
			name: "invalid name",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[0].Name = QName{Namespace: namespaceID(99), Local: names["key"].Local}
			},
			wantErr: "identity constraint references invalid name",
		},
		{
			name: "invalid kind",
			mutate: func(identities []identityConstraintSpec, _ map[string]QName) {
				identities[0].Kind = IdentityKind(99)
			},
			wantErr: "identity constraint has invalid kind",
			exact:   true,
		},
		{
			name: "non-keyref stores refer",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[0].Refer = 1
			},
			wantErr: "non-keyref identity constraint stores refer",
		},
		{
			name: "keyref missing refer",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[1].Refer = NoIdentityConstraint
			},
			wantErr: "keyref identity constraint references invalid key",
		},
		{
			name: "keyref out-of-range refer",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[1].Refer = 99
			},
			wantErr: "keyref identity constraint references invalid key",
		},
		{
			name: "keyref references keyref",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[1].Refer = 2
			},
			wantErr: "keyref identity constraint references keyref",
		},
		{
			name: "keyref field count mismatch",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[1].Fields = append(identities[1].Fields, identityAttrField(names["id"]))
			},
			wantErr: "keyref identity constraint field count differs from refer",
		},
		{
			name: "missing selector",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[0].Selector = nil
			},
			wantErr: "identity constraint has no selector",
		},
		{
			name: "missing fields",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[0].Fields = nil
			},
			wantErr: "identity constraint has no fields",
		},
		{
			name: "field without paths",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[0].Fields[0].Paths = nil
			},
			wantErr: "identity field has no paths",
		},
		{
			name: "field path stores inactive attribute",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[0].Fields[0].Paths[0] = identityFieldPath{
					Attribute: IdentityStep{Name: names["id"]},
				}
			},
			wantErr: "identity field path has invalid shape",
		},
		{
			name: "attribute wildcard uses invalid namespace",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[0].Fields = []identityField{{
					Paths: []identityFieldPath{{
						Attr:      true,
						Attribute: namespaceNameTest(namespaceID(99)),
					}},
				}}
			},
			wantErr: "identity field path has invalid shape",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			table, identities, names := identityValidationFixture(t)
			if tt.mutate != nil {
				tt.mutate(identities, names)
			}
			err := validateIdentityConstraints(&table, identities)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateIdentityConstraints() error = %v", err)
				}
				return
			}
			if err == nil || (tt.exact && err.Error() != tt.wantErr) || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateIdentityConstraints() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateIdentityConstraintsRejectsNilNameTable(t *testing.T) {
	t.Parallel()

	table, identities, names := identityValidationFixture(t)
	_ = table
	_ = names
	err := validateIdentityConstraints(nil, identities)
	if err == nil || !strings.Contains(err.Error(), "identity constraints require name table") {
		t.Fatalf("ValidateIdentityConstraints(nil, identities) error = %v", err)
	}
}

func TestIdentityReadAccessors(t *testing.T) {
	t.Parallel()

	table, identities, names := identityValidationFixture(t)
	identities[0].Selector = append(identities[0].Selector, identityPath{})
	identities[0].Fields[0].Paths = append(identities[0].Fields[0].Paths,
		identityFieldPath{Steps: []IdentityStep{{Name: names["child"]}}},
		identityFieldPath{Attr: true, Attribute: IdentityStep{Name: noQName(), Wildcard: true}},
	)
	identities[0] = newIdentityConstraint(identities[0].Kind, identities[0].Name, identities[0].Refer, identities[0].Selector, identities[0].Fields)
	dispatch := newIdentityDispatchRead(identities, newNameReadView(&table))
	invalid := IdentityConstraintID(99)
	read, readOK := dispatch.Program(0)
	if !readOK {
		t.Fatal("IdentityDispatchRead.Program() rejected valid constraint")
	}
	if _, ok := dispatch.Program(invalid); ok {
		t.Fatal("IdentityDispatchRead.Program() accepted invalid constraint")
	}

	if len(read.selectors) != 2 {
		t.Fatalf("selector count = %d, want %d", len(read.selectors), 2)
	}
	if !read.selectors[1].Self() {
		t.Fatal("zero-step selector does not report Self()")
	}
	if identitySelectorPathProgramRead(identityPath{Descendant: true}).Self() {
		t.Fatal("descendant zero-step selector reports Self()")
	}
	if identityFieldPathProgramRead(identityFieldPath{Attr: true, Attribute: IdentityStep{Name: names["id"]}}).Self() {
		t.Fatal("zero-step attribute field reports Self()")
	}

	if count := read.FieldCount(); count != 1 {
		t.Fatalf("IdentityConstraintProgramRead.FieldCount() = %d, want 1", count)
	}

	if len(read.elementFields) != 1 {
		t.Fatalf("element field count = %d, want %d", len(read.elementFields), 1)
	}
	attributeFields := read.AttributeFields(names["id"])
	if attributeFields.Len() != 1 {
		t.Fatalf("IdentityConstraintProgramRead.AttributeFields() count = %d, want %d", attributeFields.Len(), 1)
	}
	wildcardFields := read.AttributeWildcardFields()
	if wildcardFields.Len() != 1 {
		t.Fatalf("IdentityConstraintProgramRead.AttributeWildcardFields() count = %d, want %d", wildcardFields.Len(), 1)
	}
	if read.Kind() != IdentityKey || read.Refer() != NoIdentityConstraint {
		t.Fatalf("IdentityConstraintProgramRead identity info = %v, %v; want key, no reference", read.Kind(), read.Refer())
	}
}

func TestPublishedIdentityReadBounds(t *testing.T) {
	t.Parallel()
	const text = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:element name="rows"><xs:complexType><xs:sequence>
<xs:element name="row" maxOccurs="unbounded"><xs:complexType><xs:sequence>
<xs:element name="id" type="xs:string"/>
</xs:sequence></xs:complexType></xs:element>
</xs:sequence></xs:complexType><xs:key name="key">
<xs:selector xpath="row"/><xs:field xpath="id"/>
</xs:key></xs:element></xs:schema>`
	rt, err := compileSources(Options{}, []source.Source{source.Bytes("bounds.xsd", []byte(text))})
	if err != nil {
		t.Fatal(err)
	}
	rootName, rootKnown := rt.LookupQName("", "rows")
	if !rootKnown {
		t.Fatal("missing root name")
	}
	root, ok := rt.GlobalElement(RuntimeName{name: rootName, known: true})
	if !ok {
		t.Fatal("missing root element")
	}
	constraints, ok := rt.ElementIdentityConstraints(root)
	if !ok || constraints.Len() != 1 {
		t.Fatal("expected one attached identity")
	}
	id, ok := constraints.At(0)
	if !ok || id != 0 {
		t.Fatalf("identity = %v, %v; want 0, true", id, ok)
	}
	rowName, rowOK := rt.LookupQName("", "row")
	idName, idOK := rt.LookupQName("", "id")
	if !rowOK || !idOK {
		t.Fatal("missing path names")
	}
	dispatch := rt.IdentityDispatch()
	selectors, fields := dispatch.SelectorExact(rowName), dispatch.ElementExact(idName)
	selector, selectorOK := selectors.At(0)
	field, fieldOK := fields.At(0)
	if selectors.Len() != 1 || fields.Len() != 1 || !selectorOK || !fieldOK || selector.Constraint() != id || field.Constraint() != id || field.Field() != 0 {
		t.Fatal("expected one selector branch and one field branch of the key")
	}
	path := field.Path()
	for _, index := range []int{-1, 1} {
		if _, ok := constraints.At(index); ok {
			t.Fatalf("constraint index %d accepted", index)
		}
		if _, ok := selectors.At(index); ok {
			t.Fatalf("selector index %d accepted", index)
		}
		if _, ok := fields.At(index); ok {
			t.Fatalf("field index %d accepted", index)
		}
		if _, ok := path.Step(index); ok {
			t.Fatalf("step index %d accepted", index)
		}
	}
	if got, ok := constraints.At(0); !ok || got != 0 {
		t.Fatal("constraint changed after rejected reads")
	}
	selector, selectorOK = selectors.At(0)
	field, fieldOK = fields.At(0)
	selectorStep, selectorStepOK := selector.Path().Step(0)
	fieldStep, fieldStepOK := field.Path().Step(0)
	if !selectorOK || !fieldOK || !selectorStepOK || !fieldStepOK || field.Field() != 0 || selectorStep.Name != rowName || fieldStep.Name != idName {
		t.Fatal("published paths changed after rejected reads")
	}
}

func TestIdentityPathProgramMatchesEmptyDirectPathDepthBounds(t *testing.T) {
	t.Parallel()

	program := identityFieldPathProgramRead(identityFieldPath{})
	namePath := make([]RuntimeName, 2)
	tests := []struct {
		name                    string
		baseDepth, currentDepth int
		want                    bool
	}{
		{name: "root", baseDepth: 0, currentDepth: 0, want: true},
		{name: "end", baseDepth: 2, currentDepth: 2, want: true},
		{name: "negative", baseDepth: -1, currentDepth: -1, want: false},
		{name: "past_end", baseDepth: 3, currentDepth: 3, want: false},
		{name: "different_depth", baseDepth: 1, currentDepth: 2, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := program.Matches(nil, namePath, test.baseDepth, test.currentDepth); got != test.want {
				t.Fatalf("Matches(%d, %d) = %t, want %t", test.baseDepth, test.currentDepth, got, test.want)
			}
		})
	}
}

func identityValidationFixture(t *testing.T) (nameTable, []identityConstraintSpec, map[string]QName) {
	t.Helper()

	namespaces := []string{EmptyNamespaceURI}
	requiredNames := []ExpandedName{
		{Local: "key"},
		{Local: "kr1"},
		{Local: "kr2"},
		{Local: "item"},
		{Local: "child"},
		{Local: "id"},
	}
	table, err := newNameTable(64, namespaces, requiredNames)
	if err != nil {
		t.Fatalf("NewNameTable() error = %v", err)
	}
	names := make(map[string]QName, len(requiredNames))
	for _, name := range requiredNames {
		q, ok := table.LookupQName(name.Namespace, name.Local)
		if !ok {
			t.Fatalf("LookupQName(%q, %q) failed", name.Namespace, name.Local)
		}
		names[name.Local] = q
	}

	key := identityConstraint(names["key"], IdentityKey, NoIdentityConstraint, names["item"], names["id"])
	kr1 := identityConstraint(names["kr1"], IdentityKeyRef, 0, names["item"], names["id"])
	kr2 := identityConstraint(names["kr2"], IdentityKeyRef, 0, names["item"], names["id"])
	return table, []identityConstraintSpec{key, kr1, kr2}, names
}

func identityConstraint(name QName, kind IdentityKind, refer IdentityConstraintID, selectorName, attr QName) identityConstraintSpec {
	return newIdentityConstraint(kind, name, refer,
		[]identityPath{{Steps: []IdentityStep{{Name: selectorName}}}},
		[]identityField{identityAttrField(attr)},
	)
}

func identityAttrField(attr QName) identityField {
	return identityField{Paths: []identityFieldPath{{Attr: true, Attribute: IdentityStep{Name: attr}}}}
}

func TestIdentityNameTestAdmitsTheSameNamesAsElementStepAndAttributeTest(t *testing.T) {
	t.Parallel()

	type expandedName struct{ namespace, local string }
	// The verdicts are the node tests of XPath 1.0 §2.3.
	forms := map[string]func(expandedName) bool{
		"p:a": func(n expandedName) bool { return n == expandedName{"urn:p", "a"} },
		"a":   func(n expandedName) bool { return n == expandedName{"", "a"} },
		"*":   func(expandedName) bool { return true },
		"p:*": func(n expandedName) bool { return n.namespace == "urn:p" },
	}
	interned := []expandedName{{"urn:p", "a"}, {"urn:p", "b"}, {"urn:q", "a"}, {"", "a"}}
	uninterned := []expandedName{{"urn:p", "zzz"}, {"urn:x", "zzz"}, {"", "zzz"}}

	xpaths := newIdentityXPathFixture(t, map[string]string{"p": "urn:p"})
	elements := make(map[string]IdentityPathProgramRead, len(forms))
	attributes := make(map[string]IdentityPathProgramRead, len(forms))
	for form := range forms {
		selector, err := xpaths.selector(form)
		if err != nil {
			t.Fatal(err)
		}
		field, err := xpaths.field("@" + form)
		if err != nil {
			t.Fatal(err)
		}
		elements[form] = identitySelectorPathProgramRead(selector[0])
		attributes[form] = identityFieldPathProgramRead(field[0])
	}
	var instances []RuntimeName
	for _, name := range interned {
		q, err := newNameInterner(&xpaths.names).InternQName(name.namespace, name.local)
		if err != nil {
			t.Fatal(err)
		}
		instances = append(instances, RuntimeName{ns: name.namespace, local: name.local, name: q, known: true})
	}
	for _, name := range uninterned {
		instances = append(instances, RuntimeName{ns: name.namespace, local: name.local})
	}
	rt := &Schema{program: schemaProgram{Names: newNameReadView(&xpaths.names)}}

	for form, want := range forms {
		for _, instance := range instances {
			element := elements[form]
			asElement := element.Matches(rt, []RuntimeName{instance}, 0, 1)
			asAttribute := attributes[form].UnknownAttributeMatches(rt, instance.ns)
			if instance.known {
				asAttribute = attributes[form].KnownAttributeMatches(instance.name)
			}
			if expected := want(expandedName{instance.ns, instance.local}); asElement != expected || asAttribute != expected {
				t.Errorf("name test %s on {%s}%s (interned %t): element step %t, attribute test %t, want %t", form, instance.ns, instance.local, instance.known, asElement, asAttribute, expected)
			}
		}
	}
}
