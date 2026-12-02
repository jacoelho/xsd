package schema

import (
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
)

// namespaceNameTest returns the name test prefix:* for the namespace ns.
func namespaceNameTest(ns namespaceID) identityStep {
	return identityStep{Name: QName{namespace: ns, local: localNameID(invalidID)}, Wildcard: true, NamespaceSet: true}
}

func TestIdentityFieldDispatchHoldsEachPathUnderItsFinalNameTest(t *testing.T) {
	t.Parallel()

	elem := QName{namespace: 1, local: 1}
	attr := QName{namespace: 1, local: 2}
	otherAttr := QName{namespace: 2, local: 3}
	fields := []identityField{
		{Paths: []identityFieldPath{
			{Steps: []identityStep{{Name: elem}}, Attribute: noIdentityStep()},
			{Attribute: noIdentityStep()},
			{Attr: true, Attribute: identityStep{Name: attr}},
			{Attr: true, Attribute: identityStep{Name: attr}, Steps: []identityStep{{Name: elem}}},
			{Attr: true, Attribute: identityStep{Name: noQName(), Wildcard: true}},
			{Attr: true, Attribute: namespaceNameTest(emptyNamespaceID)},
		}},
		{Paths: []identityFieldPath{
			{Attr: true, Attribute: identityStep{Name: otherAttr}},
			{Attr: true, Attribute: identityStep{Name: attr}, Descendant: true, Steps: []identityStep{{Name: elem}}},
		}},
	}
	identity := newIdentityConstraint(IdentityKey, elem, noIdentityConstraint, nil, fields)
	xpaths := newIdentityXPathFixture(t, nil)
	dispatch := newIdentityDispatchRead([]identityConstraintSpec{identity}, newNameReadView(&xpaths.names))

	type branch struct {
		steps                 int
		field                 int
		attribute, descendant bool
	}
	branches := func(reads IdentityFieldDispatchReads) []branch {
		out := make([]branch, reads.Len())
		for index := range out {
			read, _ := reads.At(index)
			path := read.Path()
			out[index] = branch{steps: len(path.steps), field: read.Field(), attribute: path.attributePath, descendant: path.descendant}
		}
		return out
	}
	for _, test := range []struct {
		name string
		got  IdentityFieldDispatchReads
		want []branch
	}{
		{name: "self element", got: dispatch.ElementSelf(), want: []branch{{}}},
		{name: "named element", got: dispatch.ElementExact(elem), want: []branch{{steps: 1}}},
		{name: "attribute", got: dispatch.AttributeExact(attr), want: []branch{{attribute: true}, {attribute: true, steps: 1}, {attribute: true, steps: 1, field: 1, descendant: true}}},
		{name: "other attribute", got: dispatch.AttributeExact(otherAttr), want: []branch{{attribute: true, field: 1}}},
		{name: "attribute wildcard", got: dispatch.AttributeAny(), want: []branch{{attribute: true}}},
		{name: "attribute namespace wildcard", got: dispatch.AttributeUninternedNamespace(EmptyNamespaceURI), want: []branch{{attribute: true}}},
		{name: "element wildcard", got: dispatch.ElementAny()},
		{name: "attribute of an element name", got: dispatch.AttributeExact(elem)},
		{name: "element of an attribute name", got: dispatch.ElementExact(attr)},
	} {
		if got := branches(test.got); !slices.Equal(got, test.want) {
			t.Errorf("%s fields = %+v, want %+v", test.name, got, test.want)
		}
	}
}

func TestIdentityFieldDispatchDoesNotAliasConstructionSteps(t *testing.T) {
	t.Parallel()

	elem := QName{namespace: 1, local: 1}
	attr := QName{namespace: 1, local: 2}
	replacement := QName{namespace: 3, local: 4}
	identity := newIdentityConstraint(IdentityKey, elem, noIdentityConstraint, nil, []identityField{{
		Paths: []identityFieldPath{
			{Steps: []identityStep{{Name: elem}}, Attribute: noIdentityStep()},
			{Attr: true, Attribute: identityStep{Name: attr}, Steps: []identityStep{{Name: elem}}},
			{Attr: true, Attribute: namespaceNameTest(emptyNamespaceID), Steps: []identityStep{{Name: elem}}},
		},
	}})
	xpaths := newIdentityXPathFixture(t, nil)
	dispatch := newIdentityDispatchRead([]identityConstraintSpec{identity}, newNameReadView(&xpaths.names))
	for index := range identity.Fields[0].Paths {
		identity.Fields[0].Paths[index].Steps[0].Name = replacement
	}
	for _, fields := range []IdentityFieldDispatchReads{
		dispatch.ElementExact(elem), dispatch.AttributeExact(attr), dispatch.AttributeUninternedNamespace(EmptyNamespaceURI),
	} {
		field, ok := fields.At(0)
		if !ok {
			t.Fatal("published field is missing")
		}
		if path := field.Path(); len(path.steps) == 0 || path.steps[0].Name != elem {
			t.Fatalf("published field steps = %v, want original element first", path.steps)
		}
	}
}

func TestIdentityFieldDispatchKeepsConstraintFieldAndPathOrder(t *testing.T) {
	t.Parallel()

	table, _, names := identityValidationFixture(t)
	wantNames := []QName{names["item"], names["child"], names["key"], names["kr1"], names["kr2"]}
	wantDescendant := []bool{false, true, false, true, false}
	fields := make([]identityField, 5)
	for fieldIndex := range fields {
		for index, name := range wantNames {
			descendant := index == 1 || index == 3
			fields[fieldIndex].Paths = append(fields[fieldIndex].Paths,
				identityFieldPath{Steps: []identityStep{{Name: name}}, Attribute: noIdentityStep(), Descendant: descendant},
				identityFieldPath{Steps: []identityStep{{Name: name}}, Attr: true, Attribute: identityStep{Name: names["id"]}, Descendant: descendant},
				identityFieldPath{Steps: []identityStep{{Name: name}}, Attr: true, Attribute: namespaceNameTest(emptyNamespaceID), Descendant: descendant},
			)
		}
	}
	var identities []identityConstraintSpec
	for _, name := range []QName{names["key"], names["kr1"], names["kr2"]} {
		identities = append(identities, newIdentityConstraint(IdentityKey, name, noIdentityConstraint,
			[]identityPath{{Steps: []identityStep{{Name: names["item"]}}}}, fields,
		))
	}
	if err := validateIdentityConstraints(&table, identities); err != nil {
		t.Fatalf("canonical field fixture is invalid: %v", err)
	}
	dispatch := newIdentityDispatchRead(identities, newNameReadView(&table))
	for _, bucket := range []struct {
		name   string
		fields IdentityFieldDispatchReads
	}{
		{name: "exact attribute", fields: dispatch.AttributeExact(names["id"])},
		{name: "namespace attribute", fields: dispatch.AttributeUninternedNamespace(EmptyNamespaceURI)},
	} {
		if bucket.fields.Len() != 75 {
			t.Fatalf("%s candidates = %d, want 75", bucket.name, bucket.fields.Len())
		}
		for index := range 75 {
			field, _ := bucket.fields.At(index)
			constraint, fieldIndex, pathIndex := index/25, index%25/5, index%5
			path := field.Path()
			if field.Constraint() != IdentityConstraintID(constraint) || field.Field() != fieldIndex ||
				len(path.steps) != 1 || path.steps[0].Name != wantNames[pathIndex] || path.descendant != wantDescendant[pathIndex] || !path.attributePath {
				t.Fatalf("%s candidate %d = constraint %d, field %d, path %+v; want constraint %d, field %d, path %d", bucket.name, index, field.Constraint(), field.Field(), path, constraint, fieldIndex, pathIndex)
			}
		}
		for constraint := range 3 {
			own := bucket.fields.ForConstraint(IdentityConstraintID(constraint))
			first, _ := own.At(0)
			if own.Len() != 25 || first.Constraint() != IdentityConstraintID(constraint) || first.Field() != 0 {
				t.Fatalf("%s candidates of constraint %d = %d, first %+v; want its 25 in order", bucket.name, constraint, own.Len(), first)
			}
		}
		if bucket.fields.ForConstraint(3).Len() != 0 {
			t.Fatalf("%s candidates of an absent constraint are not empty", bucket.name)
		}
	}
	for pathIndex, name := range wantNames {
		elements := dispatch.ElementExact(name)
		if elements.Len() != 15 {
			t.Fatalf("element candidates of path %d = %d, want 15", pathIndex, elements.Len())
		}
		for index := range 15 {
			field, _ := elements.At(index)
			if path := field.Path(); field.Constraint() != IdentityConstraintID(index/5) || field.Field() != index%5 || path.descendant != wantDescendant[pathIndex] || path.attributePath {
				t.Fatalf("element candidate %d of path %d = constraint %d, field %d, path %+v", index, pathIndex, field.Constraint(), field.Field(), path)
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
				identities[0].Name = QName{namespace: namespaceID(99), local: names["key"].local}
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
				identities[1].Refer = noIdentityConstraint
			},
			wantErr: "keyref references missing identity constraint",
		},
		{
			name: "keyref out-of-range refer",
			mutate: func(identities []identityConstraintSpec, names map[string]QName) {
				identities[1].Refer = 99
			},
			wantErr: "keyref references missing identity constraint",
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
					Attribute: identityStep{Name: names["id"]},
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

func TestIdentityReadAccessors(t *testing.T) {
	t.Parallel()

	table, identities, names := identityValidationFixture(t)
	identities[0].Selector = append(identities[0].Selector, identityPath{})
	identities[0].Fields[0].Paths = append(identities[0].Fields[0].Paths,
		identityFieldPath{Steps: []identityStep{{Name: names["child"]}}},
		identityFieldPath{Attr: true, Attribute: identityStep{Name: noQName(), Wildcard: true}},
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
	if !read.selectors[1].selectsSelf() {
		t.Fatal("zero-step selector does not report Self()")
	}
	if identitySelectorPathProgramRead(identityPath{Descendant: true}).selectsSelf() {
		t.Fatal("descendant zero-step selector reports Self()")
	}
	if identityFieldPathProgramRead(identityFieldPath{Attr: true, Attribute: identityStep{Name: names["id"]}}).selectsSelf() {
		t.Fatal("zero-step attribute field reports Self()")
	}

	if count := read.FieldCount(); count != 1 {
		t.Fatalf("IdentityConstraintProgramRead.FieldCount() = %d, want 1", count)
	}

	if fields := dispatch.ElementExact(names["child"]); fields.Len() != 1 {
		t.Fatalf("IdentityDispatchRead.ElementExact() count = %d, want %d", fields.Len(), 1)
	}
	if fields := dispatch.AttributeExact(names["id"]); fields.Len() != 3 || fields.ForConstraint(0).Len() != 1 {
		t.Fatalf("IdentityDispatchRead.AttributeExact() count = %d, of the key %d; want 3 and 1", fields.Len(), fields.ForConstraint(0).Len())
	}
	if fields := dispatch.AttributeAny(); fields.Len() != 1 {
		t.Fatalf("IdentityDispatchRead.AttributeAny() count = %d, want %d", fields.Len(), 1)
	}
	if read.Kind() != IdentityKey || read.Refer() != noIdentityConstraint {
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
	rt, err := Compile(Options{}, []source.Source{source.Bytes("bounds.xsd", []byte(text))})
	if err != nil {
		t.Fatal(err)
	}
	rootName, rootKnown := rt.ResolveName("", "rows").QName()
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
	rowName, rowOK := rt.ResolveName("", "row").QName()
	idName, idOK := rt.ResolveName("", "id").QName()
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
	}
	if got, ok := constraints.At(0); !ok || got != 0 {
		t.Fatal("constraint changed after rejected reads")
	}
	selector, selectorOK = selectors.At(0)
	field, fieldOK = fields.At(0)
	if !selectorOK || !fieldOK || field.Field() != 0 || !slices.Equal(selector.Path().steps, []identityStep{{Name: rowName}}) || !slices.Equal(field.Path().steps, []identityStep{{Name: idName}}) {
		t.Fatal("published paths changed after rejected reads")
	}
}

func TestIdentityPathProgramBaseDepths(t *testing.T) {
	t.Parallel()

	a, b := QName{namespace: 1, local: 1}, QName{namespace: 1, local: 2}
	known := func(names ...QName) []RuntimeName {
		path := make([]RuntimeName, len(names))
		for i, name := range names {
			path[i] = RuntimeName{name: name, known: true}
		}
		return path
	}
	steps := func(names ...QName) []identityStep {
		out := make([]identityStep, len(names))
		for i, name := range names {
			out[i] = identityStep{Name: name}
		}
		return out
	}
	tests := []struct {
		name         string
		path         identityFieldPath
		namePath     []RuntimeName
		currentDepth int
		from, to     int
	}{
		{name: "self at the document node", path: identityFieldPath{}, namePath: known(a, b), currentDepth: 0, from: 0, to: 1},
		{name: "self at the deepest element", path: identityFieldPath{}, namePath: known(a, b), currentDepth: 2, from: 2, to: 3},
		{name: "self at a negative depth", path: identityFieldPath{}, namePath: known(a, b), currentDepth: -1},
		{name: "self past the element path", path: identityFieldPath{}, namePath: known(a, b), currentDepth: 3},
		{name: "child from its parent only", path: identityFieldPath{Steps: steps(b)}, namePath: known(a, a, b), currentDepth: 3, from: 2, to: 3},
		{name: "child with another name", path: identityFieldPath{Steps: steps(b)}, namePath: known(a, a, a), currentDepth: 3},
		{name: "grandchild from two above", path: identityFieldPath{Steps: steps(a, b)}, namePath: known(a, a, b), currentDepth: 3, from: 1, to: 2},
		{name: "more steps than ancestors", path: identityFieldPath{Steps: steps(a, a, b)}, namePath: known(a, b), currentDepth: 2},
		{name: "descendant from every ancestor", path: identityFieldPath{Descendant: true, Steps: steps(b)}, namePath: known(a, a, b), currentDepth: 3, from: 0, to: 3},
		{name: "descendant with another name", path: identityFieldPath{Descendant: true, Steps: steps(b)}, namePath: known(a, b, a), currentDepth: 3},
		{name: "descendant or self", path: identityFieldPath{Descendant: true}, namePath: known(a, b), currentDepth: 2, from: 0, to: 3},
		{name: "descendant above the deepest element", path: identityFieldPath{Descendant: true, Steps: steps(a)}, namePath: known(a, a, b), currentDepth: 2, from: 0, to: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			program := identityFieldPathProgramRead(test.path)
			if from, to := program.BaseDepths(nil, test.namePath, test.currentDepth); from != test.from || to != test.to {
				t.Fatalf("BaseDepths(%d) = [%d, %d), want [%d, %d)", test.currentDepth, from, to, test.from, test.to)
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

	key := identityConstraint(names["key"], IdentityKey, noIdentityConstraint, names["item"], names["id"])
	kr1 := identityConstraint(names["kr1"], IdentityKeyRef, 0, names["item"], names["id"])
	kr2 := identityConstraint(names["kr2"], IdentityKeyRef, 0, names["item"], names["id"])
	return table, []identityConstraintSpec{key, kr1, kr2}, names
}

func identityConstraint(name QName, kind IdentityKind, refer IdentityConstraintID, selectorName, attr QName) identityConstraintSpec {
	return newIdentityConstraint(kind, name, refer,
		[]identityPath{{Steps: []identityStep{{Name: selectorName}}}},
		[]identityField{identityAttrField(attr)},
	)
}

func identityAttrField(attr QName) identityField {
	return identityField{Paths: []identityFieldPath{{Attr: true, Attribute: identityStep{Name: attr}}}}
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
	attributes := make(map[string]IdentityDispatchRead, len(forms))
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
		var dispatch IdentityDispatchRead
		addIdentityFieldDispatchBranches(&dispatch, 0, []identityField{{Paths: field}}, newNameReadView(&xpaths.names))
		attributes[form] = dispatch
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
			from, to := element.BaseDepths(rt, []RuntimeName{instance}, 1)
			asElement := from == 0 && to == 1
			dispatch := attributes[form]
			candidates := dispatch.AttributeAny().Len()
			if instance.known {
				candidates += dispatch.AttributeExact(instance.name).Len() + dispatch.AttributeNamespace(rt, instance.name).Len()
			} else {
				candidates += dispatch.AttributeUninternedNamespace(instance.ns).Len()
			}
			asAttribute := candidates == 1
			if expected := want(expandedName{instance.ns, instance.local}); asElement != expected || asAttribute != expected {
				t.Errorf("name test %s on {%s}%s (interned %t): element step %t, attribute test %t, want %t", form, instance.ns, instance.local, instance.known, asElement, asAttribute, expected)
			}
		}
	}
}
