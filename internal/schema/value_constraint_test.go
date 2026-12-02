package schema

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func testValue(t *testing.T, id value.TypeID, lexical string, resolver value.Resolver, needs value.Needs) value.Value {
	t.Helper()
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	p, err := sealAll(b)
	if err != nil {
		t.Fatalf("SealKeeping() error = %v", err)
	}
	v, err := p.Validate(id, lexical, resolver, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	if err != nil {
		t.Fatalf("Validate(%d, %q) error = %v", id, lexical, err)
	}
	return v
}

func testBuiltinValue(t *testing.T, kind value.PrimitiveKind, lexical string) value.Value {
	t.Helper()
	return testValue(t, value.BuiltinType(kind), lexical, value.Resolver{}, value.NeedCanonical|value.NeedIdentity)
}

func valueIdentityKey(kind value.PrimitiveKind, lexical string) string {
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	p, err := sealAll(b)
	if err != nil {
		panic(err)
	}
	v, err := p.Validate(value.BuiltinType(kind), lexical, value.Resolver{}, value.NeedIdentity, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	if err != nil {
		panic(err)
	}
	return v.IdentityKey()
}

func testQNameValue(t *testing.T, namespace string) value.Value {
	t.Helper()
	const lexical = "p:item"
	return testValue(t, value.BuiltinType(value.PrimitiveQName), lexical, value.Resolver{
		QName: func(got string) (value.ExpandedName, bool) {
			if got != lexical {
				return value.ExpandedName{}, false
			}
			return value.ExpandedName{Namespace: namespace, Local: "item"}, true
		},
	}, value.NeedCanonical|value.NeedIdentity)
}

func fixedValueConstraint(lexical, canonical string, typ SimpleTypeID, identity string) *valueConstraint {
	return &valueConstraint{
		Canonical: canonical,
		Value:     testConstraintValue(lexical, canonical, typ, identity),
		Fixed:     true,
	}
}

func testConstraintValue(lexical, canonical string, typ SimpleTypeID, identity string) value.Value {
	if typ == value.NoType {
		return value.NewUntypedValue(canonical)
	}
	needs := value.NeedCanonical | value.NeedIdentity
	kind := value.PrimitiveString
	if identity != "" && identity[0] != 0xff {
		kind = value.PrimitiveKind(identity[0])
	}
	var resolver value.Resolver
	if kind == value.PrimitiveQName || kind == value.PrimitiveNotation {
		resolver = value.Resolver{QName: func(string) (value.ExpandedName, bool) {
			return value.ExpandedName{Namespace: "urn:test", Local: "item"}, true
		}}
	}
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	p, err := sealAll(b)
	if err != nil {
		panic(err)
	}
	v, err := p.Validate(value.BuiltinType(kind), lexical, resolver, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	if err != nil {
		panic(err)
	}
	return v
}

func TestValueConstraintRecordProjections(t *testing.T) {
	t.Parallel()

	v := testQNameValue(t, "urn:test")
	vc := &valueConstraint{
		Lexical:   "p:item",
		Canonical: "p:item",
		Value:     v,
	}

	read, ok := newValueConstraintReadFromConstraint(vc)
	if !ok || read.ApplicationText() != "p:item" || read.CanonicalText() != "p:item" || !read.Value().Equal(v) {
		t.Fatalf("NewValueConstraintReadFromConstraint() = %+v, %v; want projected value", read, ok)
	}
	if read, ok := newValueConstraintReadFromConstraint(nil); ok || read != (ValueConstraintRead{}) {
		t.Fatalf("NewValueConstraintReadFromConstraint(nil) = %+v, %v; want zero, false", read, ok)
	}

	validation := newValueConstraintValidation(vc)
	if validation.Lexical != "p:item" || validation.Canonical != "p:item" || !validation.Value.Equal(v) {
		t.Fatalf("NewValueConstraintValidation() = %+v; want projected value", validation)
	}
}

func TestValueConstraintRead(t *testing.T) {
	t.Parallel()

	v := testBuiltinValue(t, value.PrimitiveDecimal, "1")
	vc, ok := newValueConstraintReadFromConstraint(&valueConstraint{Lexical: "01", Canonical: "1", Value: v})
	if !ok || vc.ApplicationText() != "1" {
		t.Fatalf("ApplicationText() = %q, present %v; want 1, true", vc.ApplicationText(), ok)
	}
	if vc.CanonicalText() != "1" {
		t.Fatalf("CanonicalText() = %q, want 1", vc.CanonicalText())
	}
	if got := vc.Value(); !got.Equal(v) {
		t.Fatalf("Value() = %+v, want %+v", got, v)
	}
}

func TestFixedValueConstraintEqual(t *testing.T) {
	t.Parallel()

	decimalFive := valueIdentityKey(value.PrimitiveDecimal, "5")
	stringTrue := valueIdentityKey(value.PrimitiveString, "true")
	booleanTrue := valueIdentityKey(value.PrimitiveBoolean, "true")
	shared := fixedValueConstraint("5", "5", 1, decimalFive)
	tests := []struct {
		name    string
		base    *valueConstraint
		derived *valueConstraint
		want    bool
	}{
		{
			name: "both absent",
			want: true,
		},
		{
			name: "derived missing",
			base: fixedValueConstraint("5", "5", 1, decimalFive),
		},
		{
			name:    "base missing",
			derived: fixedValueConstraint("5", "5", 1, decimalFive),
		},
		{
			name:    "one constraint compared with itself",
			base:    shared,
			derived: shared,
			want:    true,
		},
		{
			name:    "typed identity match ignores lexical form",
			base:    fixedValueConstraint("5.0", "5.0", 1, decimalFive),
			derived: fixedValueConstraint("5", "5", 2, decimalFive),
			want:    true,
		},
		{
			name:    "same canonical text different identity",
			base:    fixedValueConstraint("true", "true", 1, stringTrue),
			derived: fixedValueConstraint("true", "true", 2, booleanTrue),
		},
		{
			name:    "untyped compares canonical text",
			base:    &valueConstraint{Canonical: "a b", Value: value.NewUntypedValue("a b"), Fixed: true},
			derived: &valueConstraint{Canonical: "a b", Value: value.NewUntypedValue("a b"), Fixed: true},
			want:    true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := fixedValueConstraintEqual(tt.base, tt.derived, func(int) error { return nil })
			if err != nil || got != tt.want {
				t.Fatalf("FixedValueConstraintEqual() = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestFixedValueConstraintEqualChargesTheShorterValue(t *testing.T) {
	t.Parallel()

	constraint := func(bytes int) *valueConstraint {
		text := strings.Repeat("v", bytes)
		return &valueConstraint{Canonical: text, Value: value.NewUntypedValue(text), Fixed: true}
	}
	long := constraint(3*fixedValueComparisonBytesPerStep + 1)
	tests := []struct {
		name          string
		base, derived *valueConstraint
		want          []int
	}{
		{name: "equal lengths", base: long, derived: constraint(3*fixedValueComparisonBytesPerStep + 1), want: []int{3}},
		{name: "shorter derived", base: long, derived: constraint(fixedValueComparisonBytesPerStep), want: []int{1}},
		{name: "shorter base", base: constraint(fixedValueComparisonBytesPerStep - 1), derived: long, want: []int{0}},
		{name: "one constraint", base: long, derived: long},
		{name: "derived absent", base: long},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var charged []int
			if _, err := fixedValueConstraintEqual(tt.base, tt.derived, func(steps int) error {
				charged = append(charged, steps)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(charged, tt.want) {
				t.Fatalf("charged %v steps, want %v", charged, tt.want)
			}
		})
	}
	limit := errors.New("limit")
	if equal, err := fixedValueConstraintEqual(long, constraint(len(long.Canonical)), func(int) error { return limit }); equal || !errors.Is(err, limit) {
		t.Fatalf("FixedValueConstraintEqual() with a spent budget = %v, %v; want false and the budget's error", equal, err)
	}
}

func completeConstraintFixtureType(t *testing.T, b *value.Builder, spec value.TypeSpec) SimpleTypeID {
	t.Helper()
	id, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Complete(id, spec); err != nil {
		t.Fatalf("Complete constraint fixture: %v", err)
	}
	return id
}

type notationConstraintTypes struct {
	build      *schemaBuild
	enumerated SimpleTypeID
}

func notationConstraintFixture(t *testing.T) notationConstraintTypes {
	t.Helper()
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	bare := value.BuiltinType(value.PrimitiveNotation)
	item, err := b.AdmitEnumeration(bare, "p:item", value.Resolver{
		QName: func(string) (value.ExpandedName, bool) {
			return value.ExpandedName{Namespace: "urn:test", Local: "item"}, true
		},
		Notation: func(string, string) bool { return true },
	})
	if err != nil {
		t.Fatalf("AdmitEnumeration: %v", err)
	}
	enumerated := completeConstraintFixtureType(t, b, value.TypeSpec{
		Base: bare, ListItem: value.NoType, Facets: value.FacetSpec{Enumeration: []value.EnumerationLiteral{item}},
	})
	return notationConstraintTypes{build: &schemaBuild{valueBuilder: b, SimpleTypes: make([]simpleType, int(enumerated)+1)}, enumerated: enumerated}
}

func TestValidateValueConstraintShape(t *testing.T) {
	t.Parallel()
	b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	stringID := value.BuiltinType(value.PrimitiveString)
	unionID := completeConstraintFixtureType(t, b, value.TypeSpec{Base: value.NoType, ListItem: value.NoType,
		Union: []value.TypeID{stringID}})
	shared := completeConstraintFixtureType(t, b, value.TypeSpec{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{unionID, unionID}})
	rt := &schemaBuild{valueBuilder: b}
	needs := value.NeedCanonical | value.NeedIdentity
	valid := valueConstraintValidation{Lexical: "value", Canonical: "value", Value: testBuiltinValue(t, value.PrimitiveString, "value")}
	unionValue, err := b.Validate(unionID, "value", value.Resolver{}, needs)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		rt       *schemaBuild
		vc       valueConstraintValidation
		expected SimpleTypeID
		wantErr  string
	}{
		{"valid atomic owner", rt, valid, stringID, ""},
		{"canonical mismatch", rt, valueConstraintValidation{Lexical: "value", Canonical: "value", Value: testBuiltinValue(t, value.PrimitiveString, "other")}, stringID, "canonical value mismatch"},
		{"valid mixed lexical", nil, valueConstraintValidation{Lexical: "text", Canonical: "text", Value: value.NewUntypedValue("text")}, NoSimpleType, ""},
		{"mixed rejects typed value", nil, valueConstraintValidation{Lexical: "text", Canonical: "text", Value: testBuiltinValue(t, value.PrimitiveString, "text")}, NoSimpleType, "mixed value constraint is not untyped lexical text"},
		{"invalid actual type", rt, valueConstraintValidation{Lexical: "value", Canonical: "value", Value: testBuiltinValue(t, value.PrimitiveBoolean, "true")}, stringID, "value type does not match owner type"},
		{"invalid expected type", rt, valid, 999, "value type does not match owner type"},
		{"union owner rejects member actual type", rt, valid, unionID, "value type does not match owner type"},
		{"shared union rejects member actual type", rt, valid, shared, "value type does not match owner type"},
		{"union owner stores owner type", rt, valueConstraintValidation{Lexical: "value", Canonical: "value", Value: unionValue}, unionID, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateValueConstraintShape(tt.rt, tt.vc, tt.expected)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateValueConstraintShape() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateValueConstraintShape() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestElementValueConstraintType(t *testing.T) {
	t.Parallel()

	const (
		emptyID contentModelID = 0
		seqID   contentModelID = 1
	)
	one := occurrence{Min: 1, Max: 1}
	rt := &schemaBuild{
		Models: []contentModelNode{
			{Kind: modelEmpty},
			{Kind: modelSequence, Occurs: one, Particles: []contentParticle{elementParticle(0, one)}},
		},
		ComplexTypes: []complexTypeMetadata{
			{Content: emptyID, TextType: 1, ContentKind: contentSimple},
			{Content: emptyID, TextType: NoSimpleType, ContentKind: contentMixed},
			{Content: seqID, TextType: NoSimpleType, ContentKind: contentMixed},
			{Content: emptyID, TextType: NoSimpleType, ContentKind: contentElementOnly},
		},
	}
	tests := []struct {
		name    string
		wantErr string
		typ     TypeID
		want    SimpleTypeID
	}{
		{
			name: "simple owner",
			typ:  simpleRef(1),
			want: 1,
		},
		{
			name: "complex simple-content owner",
			typ:  complexRef(0),
			want: 1,
		},
		{
			name: "mixed emptiable owner is lexical text",
			typ:  complexRef(1),
			want: NoSimpleType,
		},
		{
			name:    "mixed non-emptiable owner rejected",
			typ:     complexRef(2),
			want:    NoSimpleType,
			wantErr: "element value constraint requires simple content",
		},
		{
			name:    "element-only owner rejected",
			typ:     complexRef(3),
			want:    NoSimpleType,
			wantErr: "element value constraint requires simple content",
		},
		{
			name:    "invalid complex owner",
			typ:     complexRef(99),
			want:    NoSimpleType,
			wantErr: "element value constraint references invalid type",
		},
		{
			name:    "invalid type",
			typ:     TypeID{},
			want:    NoSimpleType,
			wantErr: "element value constraint references invalid type",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			analysis := unlimitedContentModelAnalysis(rt)
			got, err := elementValueConstraintType(rt, analysis, tt.typ)
			if got != tt.want {
				t.Fatalf("ElementValueConstraintType() type = %d, want %d", got, tt.want)
			}
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ElementValueConstraintType() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ElementValueConstraintType() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValueConstraintNestedSharedUnionKeepsExactOwner(t *testing.T) {
	t.Parallel()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	stringID := value.BuiltinType(value.PrimitiveString)
	makeUnion := func(members ...value.TypeID) value.TypeID {
		return completeConstraintFixtureType(t, builder, value.TypeSpec{Base: value.NoType, ListItem: value.NoType, Union: members})
	}
	shared := makeUnion(stringID)
	left := makeUnion(shared)
	right := makeUnion(shared)
	outer := makeUnion(left, right)
	cached, err := builder.Validate(outer, "owner-value", value.Resolver{}, value.NeedCanonical|value.NeedIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if cached.Type() != outer || cached.CanonicalText() != "owner-value" {
		t.Fatalf("cached owner/canonical = %d/%q; want %d/owner-value", cached.Type(), cached.CanonicalText(), outer)
	}
	rt := &schemaBuild{valueBuilder: builder}
	if shapeErr := validateValueConstraintShape(rt, valueConstraintValidation{Lexical: "owner-value", Canonical: "owner-value", Value: cached}, outer); shapeErr != nil {
		t.Fatalf("exact outer-owner cache rejected: %v", shapeErr)
	}
}
