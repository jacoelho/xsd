package value

import (
	"errors"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

func TestListEnumerationAcceptsExactlyTheListsEqualToALiteral(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	listID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, listID, TypeText{
		Base:     NoType,
		ListItem: BuiltinInt,
		Facets:   FacetText{Enumeration: []LiteralText{{Lexical: ""}, {Lexical: "1 2"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		lexical string
		want    error
	}{
		{name: "the literal", lexical: "1 2"},
		{name: "other lexical forms of its items", lexical: " 01\t+2 "},
		{name: "the empty literal", lexical: ""},
		{name: "fewer items", lexical: "1", want: errFacet},
		{name: "more items than any literal", lexical: "1 2 3", want: errFacet},
		{name: "its items in another order", lexical: "2 1", want: errFacet},
		{name: "another item", lexical: "1 3", want: errFacet},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := program.Validate(listID, test.lexical, Resolver{}, 0, EvaluationLimits{Work: 1 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
			if !errors.Is(err, test.want) {
				t.Fatalf("Validate(%q) error = %v, want %v", test.lexical, err, test.want)
			}
		})
	}
}

func TestListEnumerationValueAllocatesInProportionToItsText(t *testing.T) {
	// docs/RESOURCE_LIMITS.md, Validation and Compilation: the bytes a list
	// value under an enumeration, and a list literal being admitted, may
	// allocate for each byte of text.
	const (
		valueBytesPerTextByte   = 6
		literalBytesPerTextByte = 40
		items                   = 100_000
	)
	for _, test := range []struct {
		name string
		item TypeID
		text func(i int) string
	}{
		{name: "integers", item: BuiltinInt, text: strconv.Itoa},
		{name: "the longest key for its text", item: BuiltinFloat, text: func(int) string { return "1" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			var text strings.Builder
			for i := range items {
				if i != 0 {
					text.WriteByte(' ')
				}
				text.WriteString(test.text(i))
			}
			lexical := text.String()

			builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			listID, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if err = builder.Complete(listID, TypeSpec{Base: NoType, ListItem: test.item}); err != nil {
				t.Fatal(err)
			}
			var literal EnumerationLiteral
			admitted := allocatedBytes(func() {
				literal, err = builder.AdmitEnumeration(listID, lexical, Resolver{})
			})
			if err != nil {
				t.Fatal(err)
			}
			if limit := uint64(literalBytesPerTextByte * len(lexical)); admitted > limit {
				t.Errorf("admitting a %d-byte list literal allocated %d bytes, want at most %d", len(lexical), admitted, limit)
			}

			enumerated, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			err = builder.Complete(enumerated, TypeSpec{Base: listID, ListItem: NoType, Facets: FacetSpec{Enumeration: []EnumerationLiteral{literal}}})
			if err != nil {
				t.Fatal(err)
			}
			program, err := SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			limits := EvaluationLimits{Work: 1 << 30, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}
			scratch := new(Scratch)
			validated := allocatedBytes(func() {
				_, err = program.Validate(enumerated, lexical, Resolver{}, 0, limits, scratch)
			})
			if err != nil {
				t.Fatal(err)
			}
			if limit := uint64(valueBytesPerTextByte * len(lexical)); validated > limit {
				t.Errorf("validating a %d-byte list value allocated %d bytes, want at most %d", len(lexical), validated, limit)
			}
		})
	}
}

func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestListLongerThanEveryEnumerationLiteralStillValidatesItsItems(t *testing.T) {
	pattern, err := xsdregex.Compile("a")
	if err != nil {
		t.Fatal(err)
	}
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	itemID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, itemID, TypeText{
		Base:     BuiltinString,
		ListItem: NoType,
		Facets:   FacetText{Patterns: []*Pattern{pattern}},
	})
	if err != nil {
		t.Fatal(err)
	}
	listID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, listID, TypeText{
		Base:     NoType,
		ListItem: itemID,
		Facets:   FacetText{Enumeration: []LiteralText{{Lexical: "a"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	_, err = program.Validate(listID, "a b", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err == nil || !strings.Contains(err.Error(), "pattern facet failed") {
		t.Fatalf("Validate oversized list error = %v, want item pattern failure", err)
	}
}

func TestUnionListMemberFirstSuccessCannotFallThroughAfterOuterEnumeration(t *testing.T) {
	builder, listID := listWithPatternAndEnumeration(t, "0[0-9]", "01")
	unionID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, unionID, TypeText{
		Base:     NoType,
		ListItem: NoType,
		Union:    []TypeID{listID, BuiltinInt},
		Facets:   FacetText{Enumeration: []LiteralText{{Lexical: "1"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := program.Validate(unionID, "01", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); err == nil {
		t.Fatal("Validate(\"01\") succeeded; list selection must fail the outer enumeration")
	}
}

func TestUnionOuterScalarEnumerationDoesNotFallThroughListFirstSuccess(t *testing.T) {
	builder, listID := listWithPattern(t, "0[0-9]")
	unionID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, unionID, TypeText{
		Base:     NoType,
		ListItem: NoType,
		Union:    []TypeID{listID, BuiltinInt},
		Facets:   FacetText{Enumeration: []LiteralText{{Lexical: "1"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := program.Validate(unionID, "01", Resolver{}, 0, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch)); err == nil {
		t.Fatal("Validate(\"01\") succeeded; outer enumeration must see the selected list value")
	}
}

func TestUnionFallsBackAfterListEnumerationFailure(t *testing.T) {
	builder, listID := listWithPatternAndEnumeration(t, "0[0-9]", "01")
	unionID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, unionID, TypeText{
		Base:     NoType,
		ListItem: NoType,
		Union:    []TypeID{listID, BuiltinInt},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	value, err := program.Validate(unionID, "02", Resolver{}, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil {
		t.Fatalf("Validate(\"02\"): %v", err)
	}
	if value.CanonicalText() != "2" || value.IdentityKey() != PrimitiveIdentityKey(primitiveDecimal, "2.0") {
		t.Fatalf("Validate(\"02\") = canonical %q, identity %q; want the int member's 2", value.CanonicalText(), value.IdentityKey())
	}
}

func TestUnionScalarEnumerationAcceptsFallbackAfterListEnumerationFailure(t *testing.T) {
	builder, listID := listWithPatternAndEnumeration(t, "0[0-9]", "01")
	unionID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, unionID, TypeText{
		Base:     NoType,
		ListItem: NoType,
		Union:    []TypeID{listID, BuiltinInt},
		Facets:   FacetText{Enumeration: []LiteralText{{Lexical: "2"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	value, err := program.Validate(unionID, "02", Resolver{}, NeedCanonical|NeedIdentity, EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()}, new(Scratch))
	if err != nil {
		t.Fatalf("Validate(\"02\"): %v", err)
	}
	if value.CanonicalText() != "2" || value.IdentityKey() != PrimitiveIdentityKey(primitiveDecimal, "2.0") {
		t.Fatalf("Validate(\"02\") = canonical %q, identity %q; want the int member's 2", value.CanonicalText(), value.IdentityKey())
	}
}

func listWithPatternAndEnumeration(t *testing.T, patternSource, enumeration string) (*Builder, TypeID) {
	t.Helper()
	literal := &LiteralText{Lexical: enumeration}
	return listWithPatternSpec(t, patternSource, literal)
}

func listWithPattern(t *testing.T, patternSource string) (*Builder, TypeID) {
	t.Helper()
	return listWithPatternSpec(t, patternSource, nil)
}

func listWithPatternSpec(t *testing.T, patternSource string, literal *LiteralText) (*Builder, TypeID) {
	t.Helper()
	pattern, err := xsdregex.Compile(patternSource)
	if err != nil {
		t.Fatal(err)
	}
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	itemID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, itemID, TypeText{
		Base:     BuiltinString,
		ListItem: NoType,
		Facets:   FacetText{Patterns: []*Pattern{pattern}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var facets FacetText
	if literal != nil {
		facets.Enumeration = []LiteralText{*literal}
	}
	listID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, listID, TypeText{
		Base:     NoType,
		ListItem: itemID,
		Facets:   facets,
	})
	if err != nil {
		t.Fatal(err)
	}
	return builder, listID
}

func TestPlainStringListChargesEveryItem(t *testing.T) {
	b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := b.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err = CompleteText(b, id, TypeText{Base: NoType, ListItem: BuiltinString}); err != nil {
		t.Fatal(err)
	}
	p, err := SealAll(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		text string
		work uint64
	}{
		{"  ", 3},
		{"a", 4},
		{" a\t  é ", 14},
	} {
		for _, needs := range []Needs{0, NeedCanonical, NeedIdentity} {
			for _, work := range []uint64{test.work - 1, test.work} {
				limits := EvaluationLimits{Work: work, PatternWork: 1024, PatternTotal: PatternTotalForTest()}
				_, err := p.Validate(id, test.text, Resolver{}, needs, limits, new(Scratch))
				var want error
				if work < test.work {
					want = ErrLimit
				}
				if !errors.Is(err, want) {
					t.Errorf("Validate(%q, needs %v, work %d) = %v, want %v", test.text, needs, work, err, want)
				}
			}
		}
	}
}
