package value

import (
	"testing"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

func enumerationQNameResolver() Resolver {
	return Resolver{QName: func(lexical string) (ExpandedName, bool) {
		if lexical == "p:item" {
			return ExpandedName{Namespace: "urn:test", Local: "item"}, true
		}
		return ExpandedName{}, false
	}}
}

func enumerationPattern(t *testing.T, source string) *Pattern {
	t.Helper()
	pattern, err := xsdregex.Compile(source)
	if err != nil {
		t.Fatal(err)
	}
	return pattern
}

func TestProgramUnionEnumerationEnforcesQNameMemberFacets(t *testing.T) {
	pattern := enumerationPattern(t, "nope")
	resolver := enumerationQNameResolver()
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	qname, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, qname, TypeText{
		Base: BuiltinType(PrimitiveQName), ListItem: NoType,
		Facets: FacetText{Patterns: [][]*Pattern{{pattern}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	members := []TypeID{qname, builtinString}
	union, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, union, TypeText{
		Union: members,
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	restricted, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, restricted, TypeText{
		Base: union, ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{{
			Lexical: "p:item", Resolver: resolver,
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Validate(restricted, "p:item", resolver, NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil {
		t.Fatalf("QName member facet forced wrong enum value: %v", err)
	}
	if want := PrimitiveIdentityKey(PrimitiveString, "p:item"); v.IdentityKey() != want {
		t.Fatalf("identity = %q, want the string member's %q", v.IdentityKey(), want)
	}
}

func TestProgramUnionEnumerationEnforcesListItemFacets(t *testing.T) {
	pattern := enumerationPattern(t, "nope")
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	item, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, item, TypeText{
		Base: BuiltinType(PrimitiveString), ListItem: NoType,
		Facets: FacetText{Patterns: [][]*Pattern{{pattern}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, list, TypeText{
		Base: NoType, ListItem: item,
	})
	if err != nil {
		t.Fatal(err)
	}
	members := []TypeID{list, builtinString}
	union, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, union, TypeText{
		Union: members,
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	restricted, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, restricted, TypeText{
		Base: union, ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{{Lexical: "x"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Validate(restricted, "x", Resolver{}, NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil {
		t.Fatalf("list item facet forced wrong enum value: %v", err)
	}
	if want := PrimitiveIdentityKey(PrimitiveString, "x"); v.IdentityKey() != want {
		t.Fatalf("identity = %q, want the string member's %q", v.IdentityKey(), want)
	}
}

func TestProgramNestedUnionEnumerationEnforcesNestedMemberFacets(t *testing.T) {
	pattern := enumerationPattern(t, "nope")
	resolver := enumerationQNameResolver()
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	qname, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, qname, TypeText{
		Base: BuiltinType(PrimitiveQName), ListItem: NoType,
		Facets: FacetText{Patterns: [][]*Pattern{{pattern}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	inner, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, inner, TypeText{
		Union: []TypeID{qname, builtinString},
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	outer, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, outer, TypeText{
		Union: []TypeID{inner},
		Base:  NoType, ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	restricted, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, restricted, TypeText{
		Base: outer, ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{{
			Lexical: "p:item", Resolver: resolver,
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate(restricted, "p:item", resolver, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); err != nil {
		t.Fatalf("nested member facet forced wrong enum value: %v", err)
	}
}

func TestProgramUnionEnumerationRetainsListMemberItems(t *testing.T) {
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
	})
	if err != nil {
		t.Fatal(err)
	}
	union, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, union, TypeText{
		Union:    []TypeID{list, builtinInt},
		Base:     NoType,
		ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{{
			Lexical: "1.0 2.0",
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		bytes  bool
		needs  Needs
		input  string
		accept bool
	}{
		{name: "string value demand", input: "1 2", accept: true},
		{name: "equivalent decimal spelling", input: "1.00 2.0", accept: true},
		{name: "byte fallback", bytes: true, input: "1 2", accept: true},
		{name: "string projections", input: "1 2", needs: NeedCanonical | NeedIdentity, accept: true},
		{name: "unequal string value", input: "1 3"},
		{name: "unequal byte value", bytes: true, input: "1 3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			var v Value
			if tc.bytes {
				v, err = p.ValidateBytes(union, []byte(tc.input), Resolver{}, tc.needs, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
			} else {
				v, err = p.Validate(union, tc.input, Resolver{}, tc.needs, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
			}
			if (err == nil) != tc.accept {
				t.Fatalf("validation error = %v, want accepted=%t", err, tc.accept)
			}
			if tc.accept && v.Type() != union {
				t.Fatalf("value type = %d, want %d", v.Type(), union)
			}
		})
	}
}

func TestProgramInheritedUnionEnumerationRetainsNestedListItems(t *testing.T) {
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
	})
	if err != nil {
		t.Fatal(err)
	}
	nested, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, nested, TypeText{
		Union:    []TypeID{list, builtinInt},
		Base:     NoType,
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	baseUnion, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, baseUnion, TypeText{
		Union:    []TypeID{nested, builtinString},
		Base:     NoType,
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	restricted, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, restricted, TypeText{
		Base:     baseUnion,
		ListItem: NoType,
		Facets: FacetText{Enumeration: []LiteralText{{
			Lexical: "1.0 2.0",
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	derived, err := b.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(b, derived, TypeText{
		Base:     restricted,
		ListItem: NoType,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		input string
		valid bool
	}{
		{input: "1 2", valid: true},
		{input: "1.00 2.0", valid: true},
		{input: "1 3", valid: false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			_, err := p.Validate(derived, tc.input, Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
			if (err == nil) != tc.valid {
				t.Fatalf("Validate(%q) error = %v, want valid=%t", tc.input, err, tc.valid)
			}
		})
	}
}
