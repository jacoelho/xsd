package value

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

func TestProgramReservesBuiltinsAndEvaluatesDecimalFacets(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base:     BuiltinType(PrimitiveDecimal),
		ListItem: NoType,
		Facets: FacetText{
			MinInclusive: BoundText{Lexical: "1.5", Present: true},
			MaxExclusive: BoundText{Lexical: "4", Present: true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != BuiltinTypeCount {
		t.Fatalf("first user type = %d, want %d", id, BuiltinTypeCount)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Validate(id, " 2.00 ", Resolver{}, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.CanonicalText() != "2.0" || v.IdentityKey() == "" {
		t.Fatalf("unexpected projections: canonical=%q identity=%q", v.CanonicalText(), v.IdentityKey())
	}
	if _, err := p.Validate(id, "4", Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("exclusive upper facet should reject boundary")
	}
}

func TestProgramListUnionAndPatternGroups(t *testing.T) {
	pattern, err := xsdregex.Compile(".*2.*")
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	item, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, item, TypeText{
		Base:     BuiltinType(PrimitiveDecimal),
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, list, TypeText{
		ListItem: item,
		Base:     NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	union, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, union, TypeText{
		Union:    []TypeID{item, BuiltinType(PrimitiveString)},
		Base:     NoType,
		ListItem: NoType,
		Facets:   FacetText{Patterns: [][]*Pattern{{pattern}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Validate(list, " 1.0\t2.0 ", Resolver{}, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.CanonicalText() != "1.0 2.0" {
		t.Fatalf("unexpected list canonical=%q", v.CanonicalText())
	}
	v, err = p.Validate(union, "2", Resolver{}, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil || v.CanonicalText() != "2.0" || v.IdentityKey() != PrimitiveIdentityKey(PrimitiveDecimal, "2.0") {
		t.Fatalf("union value = canonical %q, identity %q, err=%v; want the decimal member's 2.0", v.CanonicalText(), v.IdentityKey(), err)
	}
	if _, err := p.Validate(union, "no-two", Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("pattern group should reject a nonmatching union value")
	}
}

func TestProgramListEnumerationRetainsOnlyFacetComparisonState(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	item, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, item, TypeText{
		Base:     BuiltinType(PrimitiveDecimal),
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, list, TypeText{
		Base:     NoType,
		ListItem: item,
		Facets: FacetText{Enumeration: []LiteralText{{
			Lexical: "1.0 2.0",
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate(list, "1 2", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err != nil {
		t.Fatalf("list enumeration rejected equal value-space spelling: %v", err)
	}
	if _, err := p.Validate(list, "1 3", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("list enumeration accepted a different value")
	}
}

func TestProgramListDoesNotTreatUnicodeBytesAsWhitespace(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	item, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, item, TypeText{
		Facets:   FacetText{Whitespace: WhitespaceFacet{Mode: WhitespaceCollapse, Present: true}},
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, list, TypeText{
		Base:     NoType,
		ListItem: item,
		Facets:   FacetText{Length: CardinalityFacet{Value: 1, Present: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate(list, "a\u0120b", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err != nil {
		t.Fatalf("Unicode list item was split as whitespace: %v", err)
	}
}

func TestProgramDoesNotMaterializeUnrequestedProjections(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base:     BuiltinType(PrimitiveDecimal),
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Validate(id, "2.00", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.CanonicalText() != "" || v.IdentityKey() != "" || v.IDs() != "" || v.IDRefs() != "" {
		t.Fatalf("unrequested projections were retained: %+v", v)
	}
}

func TestProgramRejectsInvalidUTF8AndXMLCharacters(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate(id, string([]byte{0xff}), Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("invalid UTF-8 was accepted")
	}
	if _, err := p.Validate(id, "a\x00b", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("invalid XML character was accepted")
	}
}

func TestProgramEqualRequiresExplicitIdentityProjection(t *testing.T) {
	stringBuilder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	stringID, err := stringBuilder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(stringBuilder, stringID, TypeText{
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	decimalID, err := stringBuilder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(stringBuilder, decimalID, TypeText{
		Base:     BuiltinType(PrimitiveDecimal),
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(stringBuilder)
	if err != nil {
		t.Fatal(err)
	}
	stringValue, err := p.Validate(stringID, "1", Resolver{}, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	decimalValue, err := p.Validate(decimalID, "1", Resolver{}, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stringValue.Equal(decimalValue) {
		t.Fatal("string and decimal values with equal canonical text compared equal")
	}
	empty, err := p.Validate(stringID, "", Resolver{}, NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	otherEmpty, err := p.Validate(stringID, "", Resolver{}, NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !empty.Equal(otherEmpty) {
		t.Fatal("empty string did not compare equal with identity projection")
	}
}

// TestListIdentityKeysAgreeWithEquality pins I-017: a list never equals an
// atomic value, and lists are equal when their items are, so empty lists of
// any item type are equal.
func TestListIdentityKeysAgreeWithEquality(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	complete := func(spec TypeText) TypeID {
		t.Helper()
		id, err := b.Reserve()
		if err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		if spec.Base != NoType {
			spec.Facets.Whitespace = WhitespaceFacet{Mode: WhitespaceCollapse, Present: true}
		}
		if err := CompleteText(b, id, spec); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stringType := complete(TypeText{Base: BuiltinType(PrimitiveString), ListItem: NoType})
	stringList := complete(TypeText{Base: NoType, ListItem: stringType})
	decimalList := complete(TypeText{Base: NoType, ListItem: BuiltinType(PrimitiveDecimal)})
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	validate := func(id TypeID, lexical string) Value {
		t.Helper()
		v, err := p.Validate(id, lexical, Resolver{}, NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
		if err != nil {
			t.Fatalf("Validate(%q) error = %v", lexical, err)
		}
		return v
	}
	values := map[string]Value{
		"empty string":       validate(stringType, ""),
		"empty string list":  validate(stringList, ""),
		"empty decimal list": validate(decimalList, ""),
		"string a":           validate(stringType, "a"),
		"string list a":      validate(stringList, "a"),
		"string 1":           validate(stringType, "1"),
		"decimal list 1":     validate(decimalList, "1"),
		"decimal list 1.0":   validate(decimalList, "1.0"),
	}
	equal := map[[2]string]bool{
		{"empty string list", "empty decimal list"}: true,
		{"decimal list 1", "decimal list 1.0"}:      true,
	}
	for leftName, left := range values {
		for rightName, right := range values {
			want := leftName == rightName || equal[[2]string{leftName, rightName}] || equal[[2]string{rightName, leftName}]
			if got := left.Equal(right); got != want {
				t.Errorf("%s.Equal(%s) = %t, want %t", leftName, rightName, got, want)
			}
			if got := left.IdentityKey() == right.IdentityKey(); got != want {
				t.Errorf("identity keys of %s and %s equal = %t, want %t", leftName, rightName, got, want)
			}
		}
	}
}

func TestProgramCompilesForwardBaseFacetsBeforeDerived(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	derivedID, reserveErr := b.Reserve()
	if reserveErr != nil {
		t.Fatal(reserveErr)
	}
	baseID, reserveErr := b.Reserve()
	if reserveErr != nil {
		t.Fatal(reserveErr)
	}
	if derivedID != BuiltinTypeCount || baseID != BuiltinTypeCount+1 {
		t.Fatalf("reserved IDs = %d, %d", derivedID, baseID)
	}
	if err := CompleteText(b, baseID, TypeText{
		Base: BuiltinType(PrimitiveDecimal), ListItem: NoType,
		Facets: FacetText{MinInclusive: BoundText{Lexical: "10", Present: true}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := CompleteText(b, derivedID, TypeText{
		Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespaceCollapse, Present: true}},
		Base:   baseID, ListItem: NoType,
	}); err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Validate(derivedID, "9", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("derived type accepted value below forward base bound")
	}
}

func TestBuilderMaxDepthBoundsDependencyDepthAtComplete(t *testing.T) {
	limits := EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}
	unionOf := func(t *testing.T, b *Builder, member TypeID) (TypeID, error) {
		t.Helper()
		id, err := b.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		return id, CompleteText(b, id, TypeText{Base: NoType, ListItem: NoType, Union: []TypeID{member}})
	}
	for _, test := range []struct {
		name     string
		maxDepth uint16
		outer    error
	}{
		{name: "a union of a user union reaches depth one", maxDepth: 1, outer: ErrLimit},
		{name: "a union of a user union is below depth two", maxDepth: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxDepth: test.maxDepth})
			inner, err := unionOf(t, b, BuiltinType(PrimitiveString))
			if err != nil {
				t.Fatalf("Complete() of a union of xs:string = %v, want nil", err)
			}
			outer, err := unionOf(t, b, inner)
			if !errors.Is(err, test.outer) {
				t.Fatalf("Complete() of a union of that union = %v, want %v", err, test.outer)
			}
			valid := []TypeID{inner}
			if test.outer == nil {
				valid = append(valid, outer)
			} else if err = CompleteText(b, outer, TypeText{Base: BuiltinType(PrimitiveString), ListItem: NoType}); err != nil {
				t.Fatal(err)
			}
			p, err := sealAll(b)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range valid {
				if _, err := p.Validate(id, "x", Resolver{}, 0, limits, nil); err != nil {
					t.Fatalf("Validate(%d, %q) = %v, want nil", id, "x", err)
				}
				if _, err := p.ValidateBytes(id, []byte("x"), Resolver{}, 0, limits, nil); err != nil {
					t.Fatalf("ValidateBytes(%d, %q) = %v, want nil", id, "x", err)
				}
			}
		})
	}
}

func TestProgramEvaluationWorkLimitCountsUnionAttempts(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Union:    []TypeID{BuiltinType(PrimitiveDecimal), BuiltinType(PrimitiveString)},
		Base:     NoType,
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate(id, "x", Resolver{}, 0, EvaluationLimits{Work: 4, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); !errors.Is(err, ErrLimit) {
		t.Fatalf("Validate over union work budget = %v, want ErrLimit", err)
	}
}

func TestProgramBoundsTypeCountAndLiteralStorage(t *testing.T) {
	if _, err := sealAll(NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxTypes: uint32(BuiltinTypeCount) - 1})); !errors.Is(err, ErrLimit) {
		t.Fatalf("SealKeeping below builtin type budget = %v, want ErrLimit", err)
	}

	emptyLiterals := make([]LiteralText, 64)
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 512 + 32*uint64(len(emptyLiterals)) - 1})
	fixtureType25, reserveErr25 := b.Reserve()
	if reserveErr25 != nil {
		t.Fatalf("Reserve() error = %v", reserveErr25)
	}
	if err := CompleteText(b, fixtureType25, TypeText{
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
		Facets:   FacetText{Enumeration: emptyLiterals},
	}); !errors.Is(err, ErrLimit) {
		t.Fatalf("Complete oversized empty enumeration = %v, want ErrLimit", err)
	}
}

func TestProgramRejectsMissingUnionMember(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	reservedID, reserveErr := b.Reserve()
	if reserveErr != nil {
		t.Fatalf("Reserve() error = %v", reserveErr)
	}
	if err := CompleteText(b, reservedID, TypeText{
		Union:    []TypeID{NoType},
		Base:     NoType,
		ListItem: NoType,
	}); !errors.Is(err, ErrMetadata) {
		t.Fatalf("SealKeeping missing union member = %v, want ErrMetadata", err)
	}
}

func TestProgramQNameLengthFacetIsAlwaysSatisfied(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base:     BuiltinType(PrimitiveQName),
		ListItem: NoType,
		Facets:   FacetText{Length: CardinalityFacet{Value: 1, Present: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	resolve := Resolver{QName: func(string) (ExpandedName, bool) {
		return ExpandedName{Namespace: "urn:test", Local: "long-local"}, true
	}}
	if _, err := p.Validate(id, "p:long-local", resolve, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err != nil {
		t.Fatalf("QName length facet rejected valid QName: %v", err)
	}

	b = NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	reservedID, reserveErr := b.Reserve()
	if reserveErr != nil {
		t.Fatalf("Reserve() error = %v", reserveErr)
	}
	if err := CompleteText(b, reservedID, TypeText{
		Base:     BuiltinType(PrimitiveDecimal),
		ListItem: NoType,
		Facets:   FacetText{Length: CardinalityFacet{Value: 1, Present: true}},
	}); err == nil {
		t.Fatal("decimal length facet was accepted")
	}
}

func TestProgramAcceptsCompiledXSDRegexPattern(t *testing.T) {
	pattern, err := xsdregex.Compile("a+")
	if err != nil {
		t.Fatal(err)
	}
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
		Facets: FacetText{
			Patterns: [][]*Pattern{{pattern}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate(id, "aaa", Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate(id, "b", Resolver{}, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("compiled XSD pattern should reject b")
	}
}

func TestProgramQNameAndNotationResolver(t *testing.T) {
	resolve := Resolver{
		QName: func(s string) (ExpandedName, bool) {
			if s == "p:item" {
				return ExpandedName{Namespace: "urn:test", Local: "item"}, true
			}
			return ExpandedName{}, false
		},
		Notation: func(ns, local string) bool { return ns == "urn:test" && local == "item" },
	}
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	qname, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, qname, TypeText{Base: BuiltinType(PrimitiveQName), ListItem: NoType})
	if err != nil {
		t.Fatal(err)
	}
	notation, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, notation, TypeText{Base: BuiltinType(PrimitiveNotation), ListItem: NoType})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	q, err := p.Validate(qname, "p:item", resolve, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil || q.CanonicalText() != "{urn:test}item" {
		t.Fatalf("QName = %q, err=%v", q.CanonicalText(), err)
	}
	n, err := p.Validate(notation, "p:item", resolve, NeedCanonical, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil || n.CanonicalText() != "{urn:test}item" {
		t.Fatalf("NOTATION = %q, err=%v", n.CanonicalText(), err)
	}
}

func TestProgramNotationOnlyResolverValidatesAndStoresExpandedName(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	notation, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, notation, TypeText{
		Base: BuiltinType(PrimitiveNotation), ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}

	var resolved []string
	resolve := Resolver{
		Notation: func(namespace, local string) bool {
			resolved = append(resolved, namespace+"/"+local)
			return namespace == "" && (local == "item" || local == "other")
		},
	}
	item, err := p.Validate(notation, "item", resolve, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatalf("declared unqualified NOTATION = %v", err)
	}
	if item.CanonicalText() != "item" || item.IdentityKey() == "" {
		t.Fatalf("declared NOTATION projections = canonical %q, identity %q", item.CanonicalText(), item.IdentityKey())
	}
	if len(resolved) != 1 || resolved[0] != "/item" {
		t.Fatalf("NOTATION resolver calls = %q, want [/item]", resolved)
	}

	same, err := p.Validate(notation, "item", resolve, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatalf("same unqualified NOTATION = %v", err)
	}
	other, err := p.Validate(notation, "other", resolve, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil)
	if err != nil {
		t.Fatalf("different declared unqualified NOTATION = %v", err)
	}
	if !item.Equal(same) || item.IdentityKey() != same.IdentityKey() {
		t.Fatalf("same NOTATION values differ: %q vs %q", item.IdentityKey(), same.IdentityKey())
	}
	if item.Equal(other) || item.IdentityKey() == other.IdentityKey() {
		t.Fatalf("different NOTATION values share identity: %q", item.IdentityKey())
	}

	undeclared := Resolver{Notation: func(string, string) bool { return false }}
	if _, err := p.Validate(notation, "item", undeclared, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("undeclared unqualified NOTATION was accepted")
	}
	if _, err := p.Validate(notation, "p:item", resolve, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err == nil {
		t.Fatal("prefixed NOTATION was accepted without a QName resolver")
	}
}

func TestIncrementalBuilderValidatesCompletedTypesBeforeSeal(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	derived, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = CompleteText(b, derived, TypeText{
		Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespaceCollapse, Present: true}},
		Base:   base, ListItem: NoType,
	}); !errors.Is(err, ErrMetadata) {
		t.Fatalf("Complete before base = %v, want ErrMetadata", err)
	}
	if err = CompleteText(b, base, TypeText{
		Base: BuiltinType(PrimitiveDecimal), ListItem: NoType,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Validate(base, "2", Resolver{}, NeedCanonical); err != nil {
		t.Fatalf("Validate completed base = %v", err)
	}
	if err = CompleteText(b, derived, TypeText{
		Facets: FacetText{Whitespace: WhitespaceFacet{Mode: WhitespaceCollapse, Present: true}},
		Base:   base, ListItem: NoType,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Validate(derived, "2", Resolver{}, 0); err != nil {
		t.Fatalf("Validate completed derived = %v", err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Validate(derived, "2", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); err != nil {
		t.Fatalf("Validate sealed derived = %v", err)
	}
}

func TestUnionPreservesEarlierUnsupportedMemberError(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	entity, ok := builtinTypeID("ENTITY")
	if !ok {
		t.Fatal("missing ENTITY builtin")
	}
	id, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, id, TypeText{
		Union: []TypeID{entity, BuiltinType(PrimitiveDecimal)},
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := sealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate(id, "name", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, nil); !isUnsupported(err) {
		t.Fatalf("union error = %v, want unsupported member error", err)
	}
}
