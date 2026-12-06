package schema

import (
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestAttributeUseRead(t *testing.T) {
	t.Parallel()

	names, err := newNameTable(8, []string{EmptyNamespaceURI}, nil)
	if err != nil {
		t.Fatalf("NewNameTable() error = %v", err)
	}
	name, err := newNameInterner(&names).InternQName("", "a")
	if err != nil {
		t.Fatal(err)
	}
	fixedValue := testQNameValue(t, "urn:fixed")
	defaultValue := testQNameValue(t, "urn:default")
	fixed := &valueConstraint{
		Lexical: "p:item", Value: fixedValue,
		Fixed: true,
	}
	def := &valueConstraint{
		Lexical: "p:item", Value: defaultValue,
	}
	constraints := publishedValueConstraints{}
	use := newAttributeUseRead(&names, attributeUse{
		Name: name, Type: 7, ValueConstraint: fixed, Required: true,
	}, constraints)
	defaulted := newAttributeUseRead(&names, attributeUse{Name: name, Type: 7, ValueConstraint: def}, constraints)
	if use.Name() != name {
		t.Fatalf("Name() = %v, want %v", use.Name(), name)
	}
	empty := newAttributeUseRead(&names, attributeUse{ValueConstraint: &valueConstraint{Fixed: true}}, constraints)
	set := AttributeUseSetRead{uses: []AttributeUseRead{use, defaulted, empty}}
	for range 2 {
		fixedUse, fixedRead := set.AbsentValueAt(0)
		if fixedUse.Name() != name || fixedRead.ApplicationText() != "p:item" || fixedRead.DiagnosticText() != "{urn:fixed}item" || fixedRead.Value().DiagnosticText() != "{urn:fixed}item" || !fixedRead.Value().Equal(fixedValue) {
			t.Fatalf("AbsentValueAt(fixed) = %+v; want p:item, {urn:fixed}item, typed QName", fixedRead)
		}
		_, defaultRead := set.AbsentValueAt(1)
		if defaultRead.ApplicationText() != "p:item" || defaultRead.DiagnosticText() != "{urn:default}item" || defaultRead.Value().DiagnosticText() != "{urn:default}item" || !defaultRead.Value().Equal(defaultValue) {
			t.Fatalf("AbsentValueAt(defaulted) = %+v; want p:item, {urn:default}item, typed QName", defaultRead)
		}
	}
	if _, got := set.AbsentValueAt(2); got != (ValueConstraintRead{}) {
		t.Fatalf("present-empty AbsentValueAt() = %+v; want zero", got)
	}
}

func TestAttributeUseReadHasTheSizeTheStepBoundAssumes(t *testing.T) {
	t.Parallel()

	if size := unsafe.Sizeof(AttributeUseRead{}); size > 24 {
		t.Fatalf("AttributeUseRead occupies %d bytes; docs/RESOURCE_LIMITS.md derives the bytes an inherited attribute use retains from 24", size)
	}
}

func TestAttributeDeclRead(t *testing.T) {
	t.Parallel()

	names, err := newNameTable(8, []string{EmptyNamespaceURI}, nil)
	if err != nil {
		t.Fatalf("NewNameTable() error = %v", err)
	}
	name, err := newNameInterner(&names).InternQName("", "a")
	if err != nil {
		t.Fatal(err)
	}
	v := testQNameValue(t, "urn:fixed")
	fixed := &valueConstraint{
		Lexical: "p:item", Value: v,
		Fixed: true,
	}
	def := *fixed
	def.Fixed = false
	decl := newAttributeDeclRead(attributeDecl{Name: name, Type: 7, ValueConstraint: fixed})
	defaultOnly := newAttributeDeclRead(attributeDecl{Name: name, Type: 7, ValueConstraint: &def})
	if decl.TypeID() != 7 {
		t.Fatalf("TypeID() = %d, want 7", decl.TypeID())
	}
	for range 2 {
		got, present := decl.FixedValue()
		if !present || got.ApplicationText() != "p:item" || got.DiagnosticText() != "{urn:fixed}item" || got.Value().DiagnosticText() != "{urn:fixed}item" || !got.Value().Equal(v) {
			t.Fatalf("FixedValue() = %+v, %v; want p:item, {urn:fixed}item, typed QName, true", got, present)
		}
	}
	if got, ok := defaultOnly.FixedValue(); ok || got != (ValueConstraintRead{}) {
		t.Fatalf("default declaration FixedValue() = %+v, %v; want zero, false", got, ok)
	}
	empty := newAttributeDeclRead(attributeDecl{ValueConstraint: &valueConstraint{Fixed: true}})
	if got, ok := empty.FixedValue(); !ok || got != (ValueConstraintRead{}) {
		t.Fatalf("present-empty declaration FixedValue() = %+v, %v; want zero, true", got, ok)
	}

	var zero AttributeDeclRead
	if got, ok := zero.FixedValue(); ok || got != (ValueConstraintRead{}) {
		t.Fatalf("zero FixedValue() = %+v, %v; want zero, false", got, ok)
	}
}

func testAttributeUseSetReads(t *testing.T, names *nameTable, sets []attributeUseSet) []AttributeUseSetRead {
	t.Helper()
	reads, err := newAttributeUseSetReads(names, sets, value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}), make([]bool, value.BuiltinTypeCount), &IdentityDispatchRead{})
	if err != nil {
		t.Fatal(err)
	}
	return reads
}

func TestAttributeUseSetReadRejectsUnavailableInputMetadata(t *testing.T) {
	t.Parallel()

	names, name, _ := attributeUseNameTable(t)
	values := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	reads, err := newAttributeUseSetReads(&names, []attributeUseSet{{
		Uses: []attributeUse{{Name: name, Type: value.BuiltinTypeCount}},
	}}, values, make([]bool, value.BuiltinTypeCount+1), &IdentityDispatchRead{})
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
	if reads != nil {
		t.Fatal("unavailable input metadata produced attribute-use reads")
	}
}

func TestAttributeUseSetRead(t *testing.T) {
	t.Parallel()

	names, firstName, secondName := attributeUseNameTable(t)
	firstUse := attributeUse{Name: firstName, Required: true}
	secondUse := attributeUse{Name: secondName, ValueConstraint: &valueConstraint{}}
	index := map[QName]uint32{
		firstName:  0,
		secondName: 1,
	}
	uses := []attributeUse{firstUse, secondUse}

	set := testAttributeUseSetReads(t, &names, []attributeUseSet{{
		Index:    index,
		Uses:     uses,
		Wildcard: 7,
	}})[0]

	uses[0] = attributeUse{}
	uses[1].ValueConstraint = nil

	if set.UseCount() != 2 {
		t.Fatalf("UseCount() = %d, want 2", set.UseCount())
	}
	if set.Wildcard() != 7 {
		t.Fatalf("Wildcard() = %d, want 7", set.Wildcard())
	}
	if first := set.UseAt(0); first.Name() != firstName {
		t.Fatalf("UseAt(0).Name() = %v, want %v", first.Name(), firstName)
	}
	if second := set.UseAt(1); second.Name() != secondName {
		t.Fatalf("UseAt(1).Name() = %v, want %v", second.Name(), secondName)
	}
	if got, slot, found := set.LookupDeclaredUse(firstName); !found || slot != 0 || hasFixedValue(got) {
		t.Fatalf("DeclaredUse(first) = %+v slot %d %v, want first slot 0", got, slot, found)
	}
	if got, slot, found := set.LookupDeclaredUse(secondName); !found || slot != 1 || hasFixedValue(got) {
		t.Fatalf("DeclaredUse(second) = %+v slot %d %v, want second slot 1 without a fixed value", got, slot, found)
	}
	if got, slot, ok := set.LookupDeclaredUse(QName{local: 99}); ok || slot != -1 || got != (DeclaredAttributeUse{}) {
		t.Fatalf("DeclaredUse(missing) = %+v slot %d %v, want zero -1 false", got, slot, ok)
	}

	requiredSlots := slices.Collect(set.RequiredSlots().All())
	if !slices.Equal(requiredSlots, []uint32{0}) {
		t.Fatalf("RequiredSlots() = %v, want [0]", requiredSlots)
	}
	if requiredUse := set.UseAt(requiredSlots[0]); requiredUse.Name() != firstName {
		t.Fatalf("UseAt(required) = %v, want first", requiredUse.Name())
	}

	valueConstraintUse, got := set.AbsentValueAt(1)
	if valueConstraintUse.Name() != secondName {
		t.Fatalf("AbsentValueAt(value constraint) = %v, want second", valueConstraintUse.Name())
	}
	if got != (ValueConstraintRead{}) {
		t.Fatalf("present-empty default = %+v, want zero", got)
	}
}

func TestAttributeUseSetReadDerivesOrderedSlots(t *testing.T) {
	t.Parallel()
	names, first, second := attributeUseNameTable(t)
	interner := newNameInterner(&names)
	third, err := interner.InternQName("", "third")
	if err != nil {
		t.Fatal(err)
	}
	fourth, err := interner.InternQName("", "fourth")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		uses     []attributeUse
		required []uint32
	}{
		{name: "absent"},
		{name: "optional", uses: []attributeUse{{Name: first}}},
		{name: "required only", uses: []attributeUse{{Name: first, Required: true}}, required: []uint32{0}},
		{name: "empty default only", uses: []attributeUse{{Name: first, ValueConstraint: &valueConstraint{}}}},
		{name: "mixed", uses: []attributeUse{
			{Name: first},
			{Name: second, Required: true},
			{Name: third, ValueConstraint: &valueConstraint{}},
			{Name: fourth, Required: true, ValueConstraint: &valueConstraint{Fixed: true}},
		}, required: []uint32{1, 3}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			read := testAttributeUseSetReads(t, &names, []attributeUseSet{{Uses: test.uses}})[0]
			for _, slots := range []struct {
				name string
				got  AttributeUseSlots
				want []uint32
			}{
				{"required", read.RequiredSlots(), test.required},
				{"absent values outside a selection", read.AbsentValueSlots(false), nil},
				{"absent values while fields are pending", read.AbsentValueSlots(true), nil},
			} {
				if got := slices.Collect(slots.got.All()); slots.got.Len() != len(slots.want) || !slices.Equal(got, slots.want) {
					t.Fatalf("%s slots = %v (length %d), want %v", slots.name, got, slots.got.Len(), slots.want)
				}
			}
		})
	}
}

func TestAttributeUseSetReadReturnsUsesByValue(t *testing.T) {
	t.Parallel()

	names, name, _ := attributeUseNameTable(t)
	set := testAttributeUseSetReads(t, &names, []attributeUseSet{{
		Index: map[QName]uint32{name: 0},
		Uses:  []attributeUse{{Name: name}},
	}})[0]

	stored := set.UseAt(0)
	if stored.Name() != name {
		t.Fatalf("UseAt(0) = %v, want %v", stored.Name(), name)
	}
	stored.name = noQName()
	if stored.Name() != noQName() {
		t.Fatalf("mutated stored use name = %v; want no name", stored.Name())
	}

	if again := set.UseAt(0); again.Name() != name {
		t.Fatalf("UseAt(0) after mutating the returned use = %v, want %v", again.Name(), name)
	}
}

func TestValidateAttributeUseSetRecord(t *testing.T) {
	t.Parallel()

	names, first, second := attributeUseNameTable(t)
	const simpleTypeCount = 2
	tests := []struct {
		name    string
		mutate  func(*attributeUseSet)
		wantErr string
	}{
		{
			name: "valid",
		},
		{
			name: "index size drift",
			mutate: func(set *attributeUseSet) {
				set.Index[QName{namespace: emptyNamespaceID, local: 99}] = 2
			},
			wantErr: "attribute use set index size does not match uses",
		},
		{
			name: "invalid name",
			mutate: func(set *attributeUseSet) {
				set.Uses[0].Name = QName{namespace: 99, local: 99}
			},
			wantErr: "attribute use references invalid name or type",
		},
		{
			name: "invalid type",
			mutate: func(set *attributeUseSet) {
				set.Uses[0].Type = simpleTypeCount
			},
			wantErr: "attribute use references invalid name or type",
		},
		{
			name: "index slot drift",
			mutate: func(set *attributeUseSet) {
				set.Index[first] = 1
			},
			wantErr: "attribute use index does not match use slice",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			set := validAttributeUseSet(first, second)
			if tt.mutate != nil {
				tt.mutate(&set)
			}
			err := validateAttributeUseSetRecord(&names, simpleTypeCount, set)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateAttributeUseSetRecord() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateAttributeUseSetRecord() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestAttributeUseSetAdmitsOneIDTypedUseWithoutValueConstraint(t *testing.T) {
	t.Parallel()

	_, first, second := attributeUseNameTable(t)
	rt, idTypes := attributeUseSetIDFixture(t)
	type attributeUseSetCase struct {
		name    string
		mutate  func(*attributeUseSet)
		wantErr string
	}
	tests := []attributeUseSetCase{
		{
			name: "no ID-typed use",
		},
		{
			name: "type outside the type table",
			mutate: func(set *attributeUseSet) {
				set.Uses[0].Type = 999
			},
			wantErr: "attribute use references invalid type",
		},
	}
	for _, carrier := range idTypes {
		tests = append(tests, attributeUseSetCase{
			name: "one " + carrier.name + " attribute",
			mutate: func(set *attributeUseSet) {
				set.Uses[0].Type = carrier.id
				set.Uses[0].ValueConstraint = nil
			},
		}, attributeUseSetCase{
			name: "multiple " + carrier.name + " attributes",
			mutate: func(set *attributeUseSet) {
				set.Uses[0].Type = idTypes[0].id
				set.Uses[1].Type = carrier.id
				set.Uses[1].ValueConstraint = nil
			},
			wantErr: "attribute use set stores multiple ID attributes",
		})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			set := validAttributeUseSet(first, second)
			if tt.mutate != nil {
				tt.mutate(&set)
			}
			err := checkAttributeUseSetIdentity(rt, set)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("checkAttributeUseSetIdentity() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("checkAttributeUseSetIdentity() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateAttributeUseRestriction(t *testing.T) {
	t.Parallel()

	rt := derivationFixture{
		simple:  restrictionFixtureTypes(),
		complex: []complexTypeDerivation{{Kind: derivationKindNone}},
	}
	base := attributeUse{Type: fixtureRoot}
	derived := attributeUse{Type: fixtureRestriction}
	tests := []struct {
		name    string
		wantErr string
		base    attributeUse
		derived attributeUse
	}{
		{
			name:    "derived type restricts base type",
			base:    base,
			derived: derived,
		},
		{
			name: "required base cannot become optional",
			base: attributeUse{
				Type:     fixtureRoot,
				Required: true,
			},
			derived: derived,
			wantErr: "required attribute cannot become optional by restriction",
		},
		{
			name: "derived type must derive from base type",
			base: base,
			derived: attributeUse{
				Type: fixtureUnrelated,
			},
			wantErr: "restricted attribute type is not derived from base",
		},
		{
			name: "fixed value preserved",
			base: attributeUse{
				Type:            fixtureRoot,
				ValueConstraint: fixedAttributeUseConstraintForTest(t, "decimal", "5.0"),
			},
			derived: attributeUse{
				Type:            fixtureRestriction,
				ValueConstraint: fixedAttributeUseConstraintForTest(t, "decimal", "5"),
			},
		},
		{
			name: "fixed missing",
			base: attributeUse{
				Type:            fixtureRoot,
				ValueConstraint: fixedAttributeUseConstraintForTest(t, "string", "fixed"),
			},
			derived: derived,
			wantErr: "fixed attribute constraint must be preserved by restriction",
		},
		{
			name: "fixed value mismatch",
			base: attributeUse{
				Type:            fixtureRoot,
				ValueConstraint: fixedAttributeUseConstraintForTest(t, "string", "true"),
			},
			derived: attributeUse{
				Type:            fixtureRestriction,
				ValueConstraint: fixedAttributeUseConstraintForTest(t, "boolean", "true"),
			},
			wantErr: "fixed attribute constraint must be preserved by restriction",
		},
		{
			name: "fixed replaced by equal default",
			base: attributeUse{
				Type:            fixtureRoot,
				ValueConstraint: fixedAttributeUseConstraintForTest(t, "decimal", "5"),
			},
			derived: attributeUse{
				Type:            fixtureRestriction,
				ValueConstraint: attributeUseConstraintForTest(t, "decimal", "5"),
			},
			wantErr: "fixed attribute constraint must be preserved by restriction",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateAttributeUseRestriction(rt.build(), tt.base, tt.derived)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateAttributeUseRestriction() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateAttributeUseRestriction() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func attributeUseConstraintForTest(tb testing.TB, typeName, lexical string) *valueConstraint {
	tb.Helper()
	validated := builtinValueForTest(tb, typeName, lexical)
	return &valueConstraint{Lexical: lexical, Value: validated}
}

func fixedAttributeUseConstraintForTest(tb testing.TB, typeName, lexical string) *valueConstraint {
	tb.Helper()
	vc := attributeUseConstraintForTest(tb, typeName, lexical)
	vc.Fixed = true
	return vc
}

type namedSimpleType struct {
	name string
	id   SimpleTypeID
}

// attributeUseSetIDFixture returns a value-backed build whose ID carriers
// cover I-016: xs:ID, a list of xs:ID, and a union with an xs:ID member.
func attributeUseSetIDFixture(t *testing.T) (*schemaBuild, []namedSimpleType) {
	t.Helper()
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, found := builtinTypeID("ID")
	if !found {
		t.Fatal("missing builtin ID")
	}
	list := completeConstraintFixtureType(t, b, value.TypeSpec{
		Base: value.NoType, ListItem: id,
	})
	union := completeConstraintFixtureType(t, b, value.TypeSpec{
		Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinDecimal, id},
	})
	build := &schemaBuild{valueBuilder: b, SimpleTypes: make([]simpleType, int(max(list, union))+1)}
	return build, []namedSimpleType{{name: "ID", id: id}, {name: "list of ID", id: list}, {name: "union with ID", id: union}}
}

func attributeUseNameTable(t *testing.T) (names nameTable, first, second QName) {
	t.Helper()

	names, err := newNameTable(8, []string{EmptyNamespaceURI}, []ExpandedName{{Local: "first"}, {Local: "second"}})
	if err != nil {
		t.Fatalf("NewNameTable() error = %v", err)
	}
	first, ok := names.LookupQName("", "first")
	if !ok {
		t.Fatal("missing first QName")
	}
	second, ok = names.LookupQName("", "second")
	if !ok {
		t.Fatal("missing second QName")
	}
	return names, first, second
}

func validAttributeUseSet(first, second QName) attributeUseSet {
	return attributeUseSet{
		Index: map[QName]uint32{
			first:  0,
			second: 1,
		},
		Uses: []attributeUse{
			{Name: first, Type: 0, Required: true},
			{Name: second, Type: 0, ValueConstraint: &valueConstraint{}},
		},
		Wildcard: NoWildcard,
	}
}

func hasFixedValue(use DeclaredAttributeUse) bool {
	_, fixed := use.FixedValue()
	return fixed
}
