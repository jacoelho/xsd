package value_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

func atomicFacetType(primitive value.TypeID, facets value.FacetText) value.TypeText {
	facets.Whitespace = value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}
	return value.TypeText{Base: primitive, ListItem: value.NoType, Facets: facets}
}

func boundFacet(lexical string) value.FacetText {
	literal := value.BoundText{
		Lexical: lexical, Present: true,
	}
	return value.FacetText{MinInclusive: literal}
}

func assertFacetDerivationRejected(t *testing.T, base, derived value.TypeText) {
	t.Helper()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	baseID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = value.CompleteText(builder, baseID, base)
	if err != nil {
		t.Fatalf("add base type: %v", err)
	}
	derived.Base = baseID
	reservedID, reserveErr := builder.Reserve()
	if reserveErr != nil {
		t.Fatalf("Reserve() error = %v", reserveErr)
	}
	if err := value.CompleteText(builder, reservedID, derived); err == nil {
		t.Fatal("facet derivation was accepted")
	}
}

func TestFacetContractRejectsFixedFacetChanges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		base    value.TypeText
		derived value.TypeText
	}{
		{
			name: "length",
			base: atomicFacetType(value.BuiltinString, value.FacetText{
				Length: value.CardinalityFacet{Value: 3, Present: true},
				Fixed:  value.FacetLength,
			}),
			derived: atomicFacetType(value.BuiltinString, value.FacetText{
				Length: value.CardinalityFacet{Value: 2, Present: true},
			}),
		},
		{
			name: "ordered bound",
			base: atomicFacetType(value.BuiltinDecimal, func() value.FacetText {
				facets := boundFacet("1")
				facets.Fixed = value.FacetMinInclusive
				return facets
			}()),
			derived: atomicFacetType(value.BuiltinDecimal, boundFacet("2")),
		},
		{
			name: "whiteSpace",
			base: value.TypeText{
				Base:     value.BuiltinString,
				ListItem: value.NoType,
				Facets: value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true},
					Fixed: value.FacetWhiteSpace,
				},
			},
			derived: value.TypeText{
				Facets:   value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceReplace, Present: true}},
				Base:     value.BuiltinString,
				ListItem: value.NoType,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assertFacetDerivationRejected(t, test.base, test.derived)
		})
	}
}

func TestFacetContractRejectsWideningRestrictions(t *testing.T) {
	t.Parallel()

	cardinality := func(flag value.FacetMask, baseValue, derivedValue uint32) (value.TypeText, value.TypeText) {
		baseFacets := value.FacetText{}
		derivedFacets := value.FacetText{}
		set := func(f *value.FacetText, n uint32) {
			v := value.CardinalityFacet{Value: n, Present: true}
			// The fixture selects a single cardinality facet, not an arbitrary mask.
			//exhaustive:ignore
			switch flag {
			case value.FacetLength:
				f.Length = v
			case value.FacetMinLength:
				f.MinLength = v
			case value.FacetMaxLength:
				f.MaxLength = v
			case value.FacetTotalDigits:
				f.TotalDigits = v
			case value.FacetFractionDigits:
				f.FractionDigits = v
			}
		}
		set(&baseFacets, baseValue)
		set(&derivedFacets, derivedValue)
		primitive := value.BuiltinString
		if flag == value.FacetTotalDigits || flag == value.FacetFractionDigits {
			primitive = value.BuiltinDecimal
		}
		return atomicFacetType(primitive, baseFacets), atomicFacetType(primitive, derivedFacets)
	}

	tests := []struct {
		name    string
		base    value.TypeText
		derived value.TypeText
	}{
		{name: "minInclusive", base: atomicFacetType(value.BuiltinDecimal, boundFacet("1")), derived: atomicFacetType(value.BuiltinDecimal, boundFacet("0"))},
		{name: "maxInclusive", base: atomicFacetType(value.BuiltinDecimal, value.FacetText{MaxInclusive: value.BoundText{Lexical: "10", Present: true}}), derived: atomicFacetType(value.BuiltinDecimal, value.FacetText{MaxInclusive: value.BoundText{Lexical: "11", Present: true}})},
	}
	for _, flag := range []struct {
		name       string
		facet      value.FacetMask
		base, next uint32
	}{
		{name: "length", facet: value.FacetLength, base: 3, next: 4},
		{name: "minLength", facet: value.FacetMinLength, base: 2, next: 1},
		{name: "maxLength", facet: value.FacetMaxLength, base: 4, next: 5},
		{name: "totalDigits", facet: value.FacetTotalDigits, base: 3, next: 4},
		{name: "fractionDigits", facet: value.FacetFractionDigits, base: 2, next: 3},
	} {
		base, derived := cardinality(flag.facet, flag.base, flag.next)
		tests = append(tests, struct {
			name    string
			base    value.TypeText
			derived value.TypeText
		}{name: flag.name, base: base, derived: derived})
	}
	tests = append(tests, struct {
		name    string
		base    value.TypeText
		derived value.TypeText
	}{
		name: "whiteSpace",
		base: value.TypeText{
			Facets: value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceReplace, Present: true}},
			Base:   value.BuiltinString, ListItem: value.NoType,
		},
		derived: value.TypeText{
			Facets: value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespacePreserve, Present: true}},
			Base:   value.BuiltinString, ListItem: value.NoType,
		},
	})

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assertFacetDerivationRejected(t, test.base, test.derived)
		})
	}
}

func TestFacetContractRejectsLengthAncestryWithoutInheritedBound(t *testing.T) {
	t.Parallel()

	assertFacetDerivationRejected(t,
		atomicFacetType(value.BuiltinString, value.FacetText{}),
		atomicFacetType(value.BuiltinString, value.FacetText{
			Length:    value.CardinalityFacet{Value: 2, Present: true},
			MinLength: value.CardinalityFacet{Value: 1, Present: true},
		}),
	)
	assertFacetDerivationRejected(t,
		atomicFacetType(value.BuiltinString, value.FacetText{
			Length: value.CardinalityFacet{Value: 3, Present: true},
		}),
		atomicFacetType(value.BuiltinString, value.FacetText{
			MinLength: value.CardinalityFacet{Value: 1, Present: true},
		}),
	)
}

func TestFacetContractSupportsListAndUnionFacets(t *testing.T) {
	t.Parallel()

	pattern, err := xsdregex.Compile("a b")
	if err != nil {
		t.Fatal(err)
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	listID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = value.CompleteText(builder, listID, value.TypeText{
		Base:     value.NoType,
		ListItem: value.BuiltinString,
		Facets: value.FacetText{
			Length:   value.CardinalityFacet{Value: 2, Present: true},
			Patterns: []*value.Pattern{pattern},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	unionID, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = value.CompleteText(builder, unionID, value.TypeText{
		Base:     value.NoType,
		ListItem: value.NoType,
		Union:    []value.TypeID{value.BuiltinDecimal, value.BuiltinString},
		Facets: value.FacetText{Enumeration: []value.LiteralText{
			{Lexical: "1"},
			{Lexical: "yes"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		id      value.TypeID
		lexical string
		valid   bool
	}{
		{id: listID, lexical: "a b", valid: true},
		{id: listID, lexical: "a c", valid: false},
		{id: listID, lexical: "a", valid: false},
		{id: unionID, lexical: "1", valid: true},
		{id: unionID, lexical: "yes", valid: true},
		{id: unionID, lexical: "2", valid: false},
	} {
		_, err := program.Validate(test.id, test.lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
		if (err == nil) != test.valid {
			t.Errorf("Validate(%d, %q) error = %v, valid = %v", test.id, test.lexical, err, test.valid)
		}
	}
}

func TestFacetContractRejectsForbiddenFacetFamilies(t *testing.T) {
	t.Parallel()

	pattern, err := xsdregex.Compile("x")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		wantErr string
		spec    value.TypeText
	}{
		{name: "decimal length", wantErr: "length facets require a length-capable type", spec: atomicFacetType(value.BuiltinDecimal, value.FacetText{Length: value.CardinalityFacet{Value: 1, Present: true}})},
		{name: "string bound", wantErr: "ordered facets require an ordered atomic type", spec: atomicFacetType(value.BuiltinString, value.FacetText{MinInclusive: value.BoundText{Lexical: "x", Present: true}})},
		{name: "string digits", wantErr: "digit facets require atomic decimal type", spec: atomicFacetType(value.BuiltinString, value.FacetText{TotalDigits: value.CardinalityFacet{Value: 1, Present: true}})},
		{name: "list bound", wantErr: "ordered facets require an ordered atomic type", spec: value.TypeText{Base: value.NoType, ListItem: value.BuiltinString, Facets: value.FacetText{MinInclusive: value.BoundText{Lexical: "1", Present: true}}}},
		{name: "list digits", wantErr: "digit facets require atomic decimal type", spec: value.TypeText{Base: value.NoType, ListItem: value.BuiltinString, Facets: value.FacetText{TotalDigits: value.CardinalityFacet{Value: 1, Present: true}}}},
		{name: "union length", wantErr: "length facets are not valid on union types", spec: value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinString}, Facets: value.FacetText{Length: value.CardinalityFacet{Value: 1, Present: true}}}},
		{name: "union whitespace", wantErr: "facet is not allowed for simple type", spec: value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinString}, Facets: value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}}}},
		{name: "union digits", wantErr: "digit facets require atomic decimal type", spec: value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinString}, Facets: value.FacetText{Patterns: []*value.Pattern{pattern}, TotalDigits: value.CardinalityFacet{Value: 1, Present: true}}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			reservedID, reserveErr := builder.Reserve()
			if reserveErr != nil {
				t.Fatalf("Reserve() error = %v", reserveErr)
			}
			completeErr := value.CompleteText(builder, reservedID, test.spec)
			if completeErr == nil {
				t.Error("forbidden facet family was accepted")
				return
			}
			if !errors.Is(completeErr, value.ErrFacet) || completeErr.Error() != test.wantErr {
				t.Fatalf("Complete() = %v; want ErrFacet with %q", completeErr, test.wantErr)
			}
		})
	}
}

func TestBooleanEnumerationRejectionAndCompletionRetry(t *testing.T) {
	t.Parallel()
	pattern, err := xsdregex.Compile("true|1")
	if err != nil {
		t.Fatal(err)
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	spec := atomicFacetType(value.BuiltinBoolean, value.FacetText{
		Enumeration: []value.LiteralText{{Lexical: "true"}},
	})
	spec.Base = value.BuiltinBoolean
	err = value.CompleteText(builder, id, spec)
	if !errors.Is(err, value.ErrFacet) {
		t.Fatalf("Complete(boolean enumeration) = %v; want applicability rejection", err)
	}
	if _, available := builder.InputRequirements(id); available {
		t.Fatal("failed completion exposed Boolean type metadata")
	}
	spec.Facets = value.FacetText{Patterns: []*value.Pattern{pattern}}
	if err = value.CompleteText(builder, id, spec); err != nil {
		t.Fatalf("Complete(boolean pattern) retry = %v", err)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, lexical := range []string{"true", "1", " true "} {
		if _, err := program.Validate(id, lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); err != nil {
			t.Errorf("Validate(%q) = %v; want admitted Boolean pattern", lexical, err)
		}
	}
	for _, lexical := range []string{"false", "0"} {
		if _, validationErr := program.Validate(id, lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); !errors.Is(validationErr, value.ErrFacet) {
			t.Errorf("Validate(%q) = %v; want Boolean pattern rejection", lexical, validationErr)
		}
	}
}

func TestBooleanListAndUnionEnumeration(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		variety value.Variety
		literal string
		valid   []string
		invalid []string
	}{
		{name: "list", variety: value.List, literal: "true false", valid: []string{"true false", "1 0"}, invalid: []string{"false true", "true"}},
		{name: "union", variety: value.Union, literal: "true", valid: []string{"true", "1"}, invalid: []string{"false", "0"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			spec := value.TypeText{
				Base: value.NoType, ListItem: value.NoType,
				Facets: value.FacetText{Enumeration: []value.LiteralText{{Lexical: test.literal}}},
			}
			if test.variety == value.List {
				spec.ListItem = value.BuiltinBoolean
			} else {
				spec.Union = []value.TypeID{value.BuiltinBoolean}
			}
			if err = value.CompleteText(builder, id, spec); err != nil {
				t.Fatalf("Complete(%s Boolean enumeration) = %v", test.name, err)
			}
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			for _, lexical := range test.valid {
				if _, err := program.Validate(id, lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); err != nil {
					t.Errorf("Validate(%q) = %v; want value-equivalent enumerand", lexical, err)
				}
			}
			for _, lexical := range test.invalid {
				if _, validationErr := program.Validate(id, lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); !errors.Is(validationErr, value.ErrFacet) {
					t.Errorf("Validate(%q) = %v; want enumeration rejection", lexical, validationErr)
				}
			}
		})
	}
}

func TestFacetContractUsesORWithinStepAndANDAcrossAncestors(t *testing.T) {
	t.Parallel()

	basePattern, err := xsdregex.Compile("[A-Z]+")
	if err != nil {
		t.Fatal(err)
	}
	derivedA, err := xsdregex.Compile("AX")
	if err != nil {
		t.Fatal(err)
	}
	derivedB, err := xsdregex.Compile("BX")
	if err != nil {
		t.Fatal(err)
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = value.CompleteText(builder, base, atomicFacetType(value.BuiltinString, value.FacetText{
		Patterns: []*value.Pattern{basePattern},
	}))
	if err != nil {
		t.Fatal(err)
	}
	derived, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = value.CompleteText(builder, derived, value.TypeText{
		Base:     base,
		ListItem: value.NoType,
		Facets:   value.FacetText{Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true}, Patterns: []*value.Pattern{derivedA, derivedB}},
	})
	if err != nil {
		t.Fatal(err)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		lexical string
		valid   bool
	}{
		{lexical: "AX", valid: true},
		{lexical: "BX", valid: true},
		{lexical: "AB", valid: false},
		{lexical: "ax", valid: false},
	} {
		_, err := program.Validate(derived, test.lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
		if (err == nil) != test.valid {
			t.Errorf("Validate(%q) error = %v, valid = %v", test.lexical, err, test.valid)
		}
	}
}

func TestFacetContractRejectsEnumerationOutsideBaseValueSpace(t *testing.T) {
	t.Parallel()

	assertFacetDerivationRejected(t,
		atomicFacetType(value.BuiltinString, value.FacetText{
			Enumeration: []value.LiteralText{{Lexical: "a"}},
		}),
		atomicFacetType(value.BuiltinString, value.FacetText{
			Enumeration: []value.LiteralText{{Lexical: "b"}},
		}),
	)
}

func TestFacetContractUsesValueSpaceForFixedAndPartialOrderedBounds(t *testing.T) {
	t.Parallel()

	baseSpec := atomicFacetType(value.BuiltinDecimal, func() value.FacetText {
		facets := boundFacet("1.0")
		facets.Fixed = value.FacetMinInclusive
		return facets
	}())
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = value.CompleteText(builder, base, baseSpec)
	if err != nil {
		t.Fatal(err)
	}
	derived, err := builder.Reserve()
	if err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	err = value.CompleteText(builder, derived, value.TypeText{
		Base:     base,
		ListItem: value.NoType,
		Facets:   boundFacet("1.00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := value.SealAll(builder); err != nil {
		t.Fatalf("value-equivalent fixed bound rejected: %v", err)
	}

	for _, test := range []struct {
		name, lexical string
		wantErr       bool
	}{
		{name: "duration narrowing", lexical: "P2D", wantErr: false},
		{name: "duration widening", lexical: "P0D", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			b := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			baseID, err := b.Reserve()
			if err != nil {
				t.Fatalf("Reserve() error = %v", err)
			}
			err = value.CompleteText(b, baseID, atomicFacetType(value.BuiltinDuration, boundFacet("P1D")))
			if err != nil {
				t.Fatal(err)
			}
			reservedID, reserveErr := b.Reserve()
			if reserveErr != nil {
				t.Fatalf("Reserve() error = %v", reserveErr)
			}
			err = value.CompleteText(b, reservedID, value.TypeText{
				Base:     baseID,
				ListItem: value.NoType,
				Facets:   boundFacet(test.lexical),
			})
			if (err != nil) != test.wantErr {
				t.Fatalf("Complete() error = %v, wantErr=%v", err, test.wantErr)
			}
			if err == nil {
				if _, sealErr := value.SealAll(b); sealErr != nil {
					t.Fatalf("SealKeeping() after successful completion = %v", sealErr)
				}
			}
		})
	}
	_ = derived
}

func TestFacetContractRejectsIncomparableOrderedBounds(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		primitive value.TypeID
		lower     string
		upper     string
	}{
		{name: "duration", primitive: value.BuiltinDuration, lower: "P1M", upper: "P30D"},
		{name: "dateTime", primitive: value.BuiltinDateTime, lower: "2020-01-01T00:00:00", upper: "2020-01-01T00:00:00Z"},
		{name: "float NaN lower", primitive: value.BuiltinFloat, lower: "NaN", upper: "0"},
		{name: "float NaN upper", primitive: value.BuiltinFloat, lower: "0", upper: "NaN"},
		{name: "double NaN lower", primitive: value.BuiltinDouble, lower: "NaN", upper: "0"},
		{name: "double NaN upper", primitive: value.BuiltinDouble, lower: "0", upper: "NaN"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			lower := value.BoundText{Lexical: test.lower, Present: true}
			upper := value.BoundText{Lexical: test.upper, Present: true}
			for _, bounds := range []struct {
				name   string
				facets value.FacetText
			}{
				{"both inclusive", value.FacetText{MinInclusive: lower, MaxInclusive: upper}},
				{"inclusive exclusive", value.FacetText{MinInclusive: lower, MaxExclusive: upper}},
				{"exclusive inclusive", value.FacetText{MinExclusive: lower, MaxInclusive: upper}},
				{"both exclusive", value.FacetText{MinExclusive: lower, MaxExclusive: upper}},
			} {
				t.Run(bounds.name, func(t *testing.T) {
					builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
					id, err := builder.Reserve()
					if err != nil {
						t.Fatal(err)
					}
					if err := value.CompleteText(builder, id, atomicFacetType(test.primitive, bounds.facets)); !errors.Is(err, value.ErrFacet) {
						t.Fatalf("Complete() = %v; want ErrFacet", err)
					}
				})
			}
		})
	}
}

func TestFacetContractEqualOrderedBounds(t *testing.T) {
	t.Parallel()

	lower := value.BoundText{Lexical: "10", Present: true}
	upper := value.BoundText{Lexical: "10.0", Present: true}
	for _, test := range []struct {
		name     string
		facets   value.FacetText
		wantErr  bool
		accepted []string
		rejected []string
	}{
		{
			name: "both inclusive", facets: value.FacetText{MinInclusive: lower, MaxInclusive: upper},
			accepted: []string{"10", "10.0"}, rejected: []string{"9", "11"},
		},
		{
			name: "both exclusive", facets: value.FacetText{MinExclusive: lower, MaxExclusive: upper},
			rejected: []string{"9", "10", "10.0", "11"},
		},
		{name: "inclusive exclusive", facets: value.FacetText{MinInclusive: lower, MaxExclusive: upper}, wantErr: true},
		{name: "exclusive inclusive", facets: value.FacetText{MinExclusive: lower, MaxInclusive: upper}, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			err = value.CompleteText(builder, id, atomicFacetType(value.BuiltinDecimal, test.facets))
			if test.wantErr {
				if !errors.Is(err, value.ErrFacet) {
					t.Fatalf("Complete() = %v; want ErrFacet", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Complete() rejected consistent equal bounds: %v", err)
			}
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			assertOrderedFacetValues(t, program, id, test.accepted, test.rejected)
		})
	}
}

func TestFacetContractEqualNaNBounds(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		primitive value.TypeID
	}{
		{"float", value.BuiltinFloat},
		{"double", value.BuiltinDouble},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			bound := value.BoundText{Lexical: "NaN", Present: true}
			if completeErr := value.CompleteText(builder, id, atomicFacetType(test.primitive, value.FacetText{
				MinInclusive: bound, MaxInclusive: bound,
			})); completeErr != nil {
				t.Fatal(completeErr)
			}
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			assertOrderedFacetValues(t, program, id, []string{"NaN"}, []string{"0"})
		})
	}
}

func assertOrderedFacetValues(t *testing.T, program *value.Program, id value.TypeID, accepted, rejected []string) {
	t.Helper()
	for _, form := range []string{"typed", "bytes"} {
		validate := func(input string) error {
			if form == "bytes" {
				_, err := program.ValidateBytes(id, []byte(input), value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
				return err
			}
			_, err := program.Validate(id, input, value.Resolver{}, value.NeedCanonical, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
			return err
		}
		for _, input := range accepted {
			if err := validate(input); err != nil {
				t.Errorf("%s input=%q: %v; want acceptance", form, input, err)
			}
		}
		for _, input := range rejected {
			if err := validate(input); !errors.Is(err, value.ErrFacet) {
				t.Errorf("%s input=%q: %v; want ErrFacet", form, input, err)
			}
		}
	}
}

func TestCollectionFacetsCannotBeFixedAndCompletionCanRetry(t *testing.T) {
	t.Parallel()
	pattern, err := xsdregex.Compile("x")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		facets  value.FacetText
		message string
	}{
		{
			name:    "pattern",
			facets:  value.FacetText{Patterns: []*value.Pattern{pattern}, Fixed: value.FacetPattern},
			message: `value "y" does not satisfy pattern groups ["x"]`,
		},
		{
			name:    "enumeration",
			facets:  value.FacetText{Enumeration: []value.LiteralText{{Lexical: "x"}}, Fixed: value.FacetEnumeration},
			message: `value "y" is not one of ["x"]`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			spec := atomicFacetType(value.BuiltinString, test.facets)
			err = value.CompleteText(builder, id, spec)
			if !errors.Is(err, value.ErrFacet) || err.Error() != "pattern and enumeration facets cannot be fixed" {
				t.Fatalf("Complete() = %v; want fixed collection facet rejection", err)
			}
			if _, available := builder.InputRequirements(id); available {
				t.Fatal("failed completion exposed type metadata")
			}
			spec.Facets.Fixed = 0
			if completionErr := value.CompleteText(builder, id, spec); completionErr != nil {
				t.Fatalf("Complete() retry = %v", completionErr)
			}
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			if _, validationErr := program.Validate(id, "x", value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); validationErr != nil {
				t.Fatalf("Validate(x) = %v", validationErr)
			}
			_, err = program.Validate(id, "y", value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
			if !errors.Is(err, value.ErrFacet) || err.Error() != test.message {
				t.Fatalf("Validate(y) = %v; want %q", err, test.message)
			}
		})
	}
}

func TestFixedWhitespaceRejectsStrengtheningAndCompletionCanRetry(t *testing.T) {
	t.Parallel()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	baseID, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	base := atomicFacetType(value.BuiltinString, value.FacetText{Fixed: value.FacetWhiteSpace})
	base.Facets.Whitespace = value.WhitespaceFacet{Mode: value.WhitespacePreserve, Present: true}
	if completionErr := value.CompleteText(builder, baseID, base); completionErr != nil {
		t.Fatal(completionErr)
	}
	derivedID, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	derived := atomicFacetType(value.BuiltinString, value.FacetText{})
	derived.Base = baseID
	err = value.CompleteText(builder, derivedID, derived)
	if !errors.Is(err, value.ErrFacet) || err.Error() != "fixed whiteSpace facet cannot change" {
		t.Fatalf("Complete() = %v; want fixed whiteSpace rejection", err)
	}
	if _, available := builder.InputRequirements(derivedID); available {
		t.Fatal("failed completion exposed type metadata")
	}
	derived.Facets.Whitespace = value.WhitespaceFacet{Mode: value.WhitespacePreserve, Present: true}
	if completionErr := value.CompleteText(builder, derivedID, derived); completionErr != nil {
		t.Fatalf("Complete() retry = %v", completionErr)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	const lexical = " \ta\n "
	result, err := program.Validate(derivedID, lexical, value.Resolver{}, value.NeedCanonical, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
	if err != nil {
		t.Fatal(err)
	}
	if result.CanonicalText() != lexical || result.Type() != derivedID {
		t.Fatalf("Validate() = canonical %q, type %d; want %q, %d", result.CanonicalText(), result.Type(), lexical, derivedID)
	}
}

func TestDeclaredCardinalityConflictNamesTheRelationship(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		primitive value.TypeID
		own       value.FacetText
		wantError string
	}{
		{
			name:      "length below minLength",
			primitive: value.BuiltinString,
			own:       value.FacetText{Length: value.CardinalityFacet{Value: 3, Present: true}, MinLength: value.CardinalityFacet{Value: 4, Present: true}},
			wantError: "length cannot be less than minLength",
		},
		{
			name:      "length above maxLength",
			primitive: value.BuiltinString,
			own:       value.FacetText{Length: value.CardinalityFacet{Value: 3, Present: true}, MaxLength: value.CardinalityFacet{Value: 2, Present: true}},
			wantError: "length cannot exceed maxLength",
		},
		{
			name:      "minLength above maxLength",
			primitive: value.BuiltinString,
			own:       value.FacetText{MinLength: value.CardinalityFacet{Value: 3, Present: true}, MaxLength: value.CardinalityFacet{Value: 2, Present: true}},
			wantError: "minLength cannot exceed maxLength",
		},
		{
			name:      "fractionDigits above totalDigits",
			primitive: value.BuiltinDecimal,
			own:       value.FacetText{TotalDigits: value.CardinalityFacet{Value: 3, Present: true}, FractionDigits: value.CardinalityFacet{Value: 4, Present: true}},
			wantError: "fractionDigits cannot exceed totalDigits",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			err = value.CompleteText(builder, id, atomicFacetType(test.primitive, test.own))
			if !errors.Is(err, value.ErrFacet) || err.Error() != test.wantError {
				t.Fatalf("Complete() = %v; want ErrFacet with %q", err, test.wantError)
			}
		})
	}
}

func TestInheritedCardinalityConflictsAndRetry(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		primitive value.TypeID
		base      value.FacetText
		own       value.FacetText
		wantError string
		retry     bool
	}{
		{
			name:      "inherited length below local minimum",
			primitive: value.BuiltinString,
			base:      value.FacetText{Length: value.CardinalityFacet{Value: 3, Present: true}},
			own:       value.FacetText{MinLength: value.CardinalityFacet{Value: 4, Present: true}},
			wantError: "length cannot be less than minLength",
		},
		{
			name:      "local length above inherited maximum",
			primitive: value.BuiltinString,
			base:      value.FacetText{MaxLength: value.CardinalityFacet{Value: 2, Present: true}},
			own:       value.FacetText{Length: value.CardinalityFacet{Value: 3, Present: true}},
			wantError: "length cannot exceed maxLength",
		},
		{
			name:      "inherited minimum above local maximum",
			primitive: value.BuiltinString,
			base:      value.FacetText{MinLength: value.CardinalityFacet{Value: 3, Present: true}},
			own:       value.FacetText{MaxLength: value.CardinalityFacet{Value: 2, Present: true}},
			wantError: "minLength cannot exceed maxLength",
			retry:     true,
		},
		{
			name:      "local fraction digits above inherited total",
			primitive: value.BuiltinDecimal,
			base:      value.FacetText{TotalDigits: value.CardinalityFacet{Value: 3, Present: true}},
			own:       value.FacetText{FractionDigits: value.CardinalityFacet{Value: 4, Present: true}},
			wantError: "fractionDigits cannot exceed totalDigits",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			baseID, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if completionErr := value.CompleteText(builder, baseID, atomicFacetType(test.primitive, test.base)); completionErr != nil {
				t.Fatal(completionErr)
			}
			id, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			spec := atomicFacetType(test.primitive, test.own)
			spec.Base = baseID
			err = value.CompleteText(builder, id, spec)
			if !errors.Is(err, value.ErrFacet) || err.Error() != test.wantError {
				t.Fatalf("Complete() = %v; want ErrFacet with %q", err, test.wantError)
			}
			if _, available := builder.InputRequirements(id); available {
				t.Fatal("failed type is available")
			}
			if !test.retry {
				return
			}

			spec.Facets = value.FacetText{
				MinLength: value.CardinalityFacet{Value: 999, Present: false},
				MaxLength: value.CardinalityFacet{Value: 5, Present: true},
			}
			if retryErr := value.CompleteText(builder, id, spec); retryErr != nil {
				t.Fatalf("Complete() retry = %v", retryErr)
			}
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			for _, lexical := range []string{"abc", "abcde"} {
				if _, err := program.Validate(id, lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); err != nil {
					t.Fatalf("Validate(%q) = %v", lexical, err)
				}
			}
			for _, lexical := range []string{"ab", "abcdef"} {
				if _, err := program.Validate(id, lexical, value.Resolver{}, 0, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch)); !errors.Is(err, value.ErrFacet) {
					t.Fatalf("Validate(%q) = %v; want ErrFacet", lexical, err)
				}
			}
		})
	}
}

func TestProgramLexicalPayloadLengthFacets(t *testing.T) {
	for _, tc := range []struct {
		name      string
		primitive value.TypeID
		length    uint32
		accepted  string
		canonical string
		rejected  []string
	}{
		{"URI characters", value.BuiltinAnyURI, 2, "éx", "éx", []string{"é", "éxy"}},
		{"base64 octets", value.BuiltinBase64Binary, 1, " Y Q == ", "YQ==", []string{"", "YWI="}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id, reserveErr := builder.Reserve()
			if reserveErr != nil {
				t.Fatal(reserveErr)
			}
			if completeErr := value.CompleteText(builder, id, value.TypeText{
				Base:     tc.primitive,
				ListItem: value.NoType,
				Facets: value.FacetText{
					Whitespace: value.WhitespaceFacet{Mode: value.WhitespaceCollapse, Present: true},
					Length:     value.CardinalityFacet{Value: tc.length, Present: true},
				},
			}); completeErr != nil {
				t.Fatal(completeErr)
			}
			program, sealErr := value.SealAll(builder)
			if sealErr != nil {
				t.Fatal(sealErr)
			}
			for _, form := range []string{"string", "bytes"} {
				for _, needs := range []value.Needs{0, value.NeedCanonical} {
					validate := func(input string) (value.Value, error) {
						if form == "bytes" {
							return program.ValidateBytes(id, []byte(input), value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
						}
						return program.Validate(id, input, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
					}
					accepted, validationErr := validate(tc.accepted)
					if validationErr != nil {
						t.Fatalf("%s needs=%d accepted input: %v", form, needs, validationErr)
					}
					wantCanonical := ""
					if needs == value.NeedCanonical {
						wantCanonical = tc.canonical
					}
					if accepted.CanonicalText() != wantCanonical {
						t.Fatalf("%s needs=%d canonical = %q, want %q", form, needs, accepted.CanonicalText(), wantCanonical)
					}
					for _, input := range tc.rejected {
						if _, rejectedErr := validate(input); !errors.Is(rejectedErr, value.ErrFacet) {
							t.Fatalf("%s needs=%d input=%q error = %v, want ErrFacet", form, needs, input, rejectedErr)
						}
					}
				}
			}
		})
	}
}

func TestAdmitBoundRejectsNonBoundFacetMask(t *testing.T) {
	t.Parallel()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base := value.BuiltinDecimal
	for _, facet := range []value.FacetMask{0, value.FacetPattern, value.FacetTotalDigits, value.FacetMinExclusive | value.FacetMaxExclusive} {
		if _, err := builder.AdmitBound(base, facet, "1"); !errors.Is(err, value.ErrMetadata) {
			t.Fatalf("AdmitBound(facet %b) = %v, want ErrMetadata", facet, err)
		}
	}
	if _, err := builder.AdmitBound(base, value.FacetMaxExclusive, "1"); err != nil {
		t.Fatalf("AdmitBound(maxExclusive) = %v, want nil", err)
	}
}
