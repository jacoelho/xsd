package value

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

func TestListEnumerationRetainsCompleteValueOrNoItems(t *testing.T) {
	builder := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	listID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = CompleteText(builder, listID, TypeText{
		Base:     NoType,
		ListItem: builtinString,
		Facets: FacetText{Enumeration: []LiteralText{{
			Lexical: "a",
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	typeDef, ok := program.typeDef(listID)
	if !ok {
		t.Fatal("list type metadata unavailable")
	}
	if typeDef.facets.enumItemLimit != 1 {
		t.Fatalf("enum item limit = %d, want 1", typeDef.facets.enumItemLimit)
	}

	for _, test := range []struct {
		name       string
		lexical    string
		wantCount  uint32
		wantLength int
		wantCap    int
	}{
		{name: "within demand", lexical: "a", wantCount: 1, wantLength: 1, wantCap: 1},
		{name: "above demand", lexical: "a a", wantCount: 2, wantLength: 0, wantCap: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			budget, err := newEvaluationBudget(EvaluationLimits{Work: 1 << 20, PatternWork: 1 << 30, PatternTotal: PatternTotalForTest()})
			if err != nil {
				t.Fatal(err)
			}
			var got parsedValue
			if _, err := program.eval(listID, test.lexical, evalOptions{work: &budget}, &got); err != nil {
				t.Fatalf("eval(%q): %v", test.lexical, err)
			}
			if got.count != test.wantCount || len(got.items) != test.wantLength || cap(got.items) != test.wantCap {
				t.Fatalf("list state = count %d, len %d, cap %d; want count %d, len %d, cap %d", got.count, len(got.items), cap(got.items), test.wantCount, test.wantLength, test.wantCap)
			}
		})
	}
}

func TestListEnumerationStillValidatesItemsPastRetentionBound(t *testing.T) {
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
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
		Facets:   FacetText{Patterns: [][]*Pattern{{pattern}}},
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
		Union:    []TypeID{listID, builtinInt},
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
		Union:    []TypeID{listID, builtinInt},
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
		Union:    []TypeID{listID, builtinInt},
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
	if value.CanonicalText() != "2" || value.IdentityKey() != PrimitiveIdentityKey(PrimitiveDecimal, "2.0") {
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
		Union:    []TypeID{listID, builtinInt},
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
	if value.CanonicalText() != "2" || value.IdentityKey() != PrimitiveIdentityKey(PrimitiveDecimal, "2.0") {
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
		Base:     BuiltinType(PrimitiveString),
		ListItem: NoType,
		Facets:   FacetText{Patterns: [][]*Pattern{{pattern}}},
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
