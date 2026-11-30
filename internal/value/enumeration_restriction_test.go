package value

import (
	"errors"
	"fmt"
	"testing"
)

// enumerationRestrictions completes kind's type restricted by each set of
// steps in turn, every step restricting the one before it, and returns the
// builder with the IDs of the steps.
func enumerationRestrictions(t *testing.T, kind valueSpaceKind, steps ...[]string) (*Builder, []TypeID) {
	t.Helper()
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base := NoType
	for _, spec := range kind.specs(t) {
		if base != NoType {
			spec = TypeText{Base: base, ListItem: NoType, Facets: spec.Facets}
		}
		id, err := completeNext(t, builder, spec)
		if err != nil {
			t.Fatalf("complete the unrestricted %s: %v", kind.name, err)
		}
		base = id
	}
	ids := make([]TypeID, len(steps))
	for i, literals := range steps {
		id, err := completeNext(t, builder, TypeText{Base: base, ListItem: NoType, Facets: FacetText{Enumeration: valueSpaceLiterals(literals)}})
		if err != nil {
			t.Fatalf("complete the restriction by %q: %v", literals, err)
		}
		ids[i], base = id, id
	}
	return builder, ids
}

func valueSpaceLiterals(literals []string) []LiteralText {
	texts := make([]LiteralText, len(literals))
	for i, literal := range literals {
		texts[i] = LiteralText{Lexical: literal, Resolver: valueSpaceResolver}
	}
	return texts
}

func requireValueSpaceMembership(t *testing.T, program *Program, id TypeID, label string, members map[string]bool) {
	t.Helper()
	for input, want := range members {
		for _, needs := range []Needs{0, NeedCanonical | NeedIdentity} {
			for _, validator := range valueSpaceValidators {
				err := validator.validate(program, id, input, needs)
				switch {
				case want && err != nil:
					t.Errorf("%s: %s(%q) needs=%d error = %v, want a member", label, validator.name, input, needs, err)
				case !want && !errors.Is(err, ErrFacet):
					t.Errorf("%s: %s(%q) needs=%d error = %v, want ErrFacet", label, validator.name, input, needs, err)
				}
			}
		}
	}
}

// TestARestrictionOfAnEnumerationHoldsExactlyTheValuesOfItsOwnLiterals takes
// its expectations from the XSD 1.0 equality facts of valueSpaceKinds: a
// restriction by enumeration holds the values equal to one of its literals,
// each of which is a value of its base, whatever spelling either step uses.
func TestARestrictionOfAnEnumerationHoldsExactlyTheValuesOfItsOwnLiterals(t *testing.T) {
	t.Parallel()
	for _, kind := range valueSpaceKinds(t) {
		for _, size := range []int{enumerationIndexMinLiterals - 1, enumerationIndexMinLiterals + 1} {
			t.Run(fmt.Sprintf("%s/base of %d", kind.name, size), func(t *testing.T) {
				t.Parallel()
				fillers := make([]string, size-1)
				for i := range fillers {
					fillers[i] = kind.filler(i)
				}
				outside := kind.filler(size - 1)
				for _, pair := range kind.pairs {
					base := append([]string{pair.literal}, fillers...)
					if !pair.equal {
						builder, ids := enumerationRestrictions(t, kind, base)
						if _, err := builder.AdmitEnumeration(ids[0], pair.input, valueSpaceResolver); !errors.Is(err, ErrFacet) {
							t.Errorf("base %q: AdmitEnumeration(%q) error = %v, want ErrFacet for a literal outside the base", base, pair.input, err)
						}
						continue
					}
					builder, ids := enumerationRestrictions(t, kind, base, []string{pair.input, fillers[1]}, []string{pair.literal})
					narrowed, err := completeNext(t, builder, TypeText{Base: ids[0], ListItem: NoType, Facets: FacetText{Enumeration: valueSpaceLiterals(fillers[:1])}})
					if err != nil {
						t.Fatalf("base %q: complete the restriction by %q: %v", base, fillers[:1], err)
					}
					program, err := SealAll(builder)
					if err != nil {
						t.Fatal(err)
					}
					requireValueSpaceMembership(t, program, ids[0], "base", map[string]bool{
						pair.literal: true, pair.input: true, fillers[0]: true, fillers[1]: true, outside: false,
					})
					requireValueSpaceMembership(t, program, ids[1], "respelled restriction", map[string]bool{
						pair.literal: true, pair.input: true, fillers[0]: false, fillers[1]: true, outside: false,
					})
					requireValueSpaceMembership(t, program, ids[2], "restriction of the restriction", map[string]bool{
						pair.literal: true, pair.input: true, fillers[0]: false, fillers[1]: false, outside: false,
					})
					requireValueSpaceMembership(t, program, narrowed, "restriction to another literal", map[string]bool{
						pair.literal: false, pair.input: false, fillers[0]: true, fillers[1]: false, outside: false,
					})
				}
			})
		}
	}
}

// TestATextEnumerationOfAUnionRejectsTheSameCharactersOfAnotherPrimitive
// restricts a union whose enumeration mixes xs:string and xs:anyURI literals
// to its xs:string literal. " x" selects the xs:anyURI member, whose value has
// the characters of the literal and another primitive, so it is no member
// (XSD 1.0 Part 2 section 2.5.2: the value spaces of primitive datatypes are
// disjoint).
func TestATextEnumerationOfAUnionRejectsTheSameCharactersOfAnotherPrimitive(t *testing.T) {
	t.Parallel()
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	complete := func(spec TypeText) TypeID {
		t.Helper()
		id, err := completeNext(t, builder, spec)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	oneCharacter := complete(TypeText{Base: builtinString, ListItem: NoType, Facets: FacetText{Length: CardinalityFacet{Value: 1, Present: true}}})
	union := complete(TypeText{Union: []TypeID{oneCharacter, BuiltinType(PrimitiveAnyURI)}, Base: NoType, ListItem: NoType})
	mixed := complete(TypeText{Base: union, ListItem: NoType, Facets: FacetText{Enumeration: testStringLiteralTexts([]string{"x", "yy"})}})
	text := complete(TypeText{Base: mixed, ListItem: NoType, Facets: FacetText{Enumeration: testStringLiteralTexts([]string{"x"})}})
	uri := complete(TypeText{Base: mixed, ListItem: NoType, Facets: FacetText{Enumeration: testStringLiteralTexts([]string{" yy "})}})
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	requireEnumerationCases(t, program, mixed, []enumerationMembership{{"x", true}, {"yy", true}, {" yy", true}, {" x", false}, {"y", false}})
	requireEnumerationCases(t, program, text, []enumerationMembership{{"x", true}, {" x", false}, {"x ", false}, {"yy", false}})
	requireEnumerationCases(t, program, uri, []enumerationMembership{{"yy", true}, {"yy ", true}, {"x", false}, {" x", false}})
}

// TestARestrictionOfAListEnumerationRejectsTheLongerLiteralsOfItsBase: two
// lists are equal when they have the same length and equal items in order
// (XSD 1.0 Part 2 section 2.5.1.2), so a restriction to a one-item literal
// holds no longer list its base holds.
func TestARestrictionOfAListEnumerationRejectsTheLongerLiteralsOfItsBase(t *testing.T) {
	t.Parallel()
	decimal, _ := BuiltinTypeByName("decimal")
	enumeration := func(literals ...string) TypeText {
		return TypeText{Facets: FacetText{Enumeration: testStringLiteralTexts(literals)}}
	}
	program, ids := testEnumerationChain(t,
		TypeText{ListItem: decimal, Base: NoType},
		enumeration("1 2 3", "4 5", "6"),
		enumeration("6.0"),
	)
	requireEnumerationCases(t, program, ids[1], []enumerationMembership{{"1 2 3", true}, {" 4  5.0 ", true}, {"6", true}, {"6 6", false}, {"1 2", false}})
	requireEnumerationCases(t, program, ids[2], []enumerationMembership{{"6", true}, {" 6.00 ", true}, {"4 5", false}, {"1 2 3", false}, {"6 6", false}})
}
