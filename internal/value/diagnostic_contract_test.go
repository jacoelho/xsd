package value_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

func TestTerminalFacetDiagnostics(t *testing.T) {
	pattern, err := xsdregex.Compile(`[0-9]+`)
	if err != nil {
		t.Fatal(err)
	}
	bound := func(text string) value.BoundText {
		return value.BoundText{Lexical: text, Present: true}
	}
	for _, test := range []struct {
		name, input, want string
		primitive         value.PrimitiveKind
		facets            value.FacetText
		list              bool
		integer           bool
	}{
		{name: "unicode length", input: "é", want: `value "é" has length 1 character; expected exactly 2`, facets: value.FacetText{Length: value.CardinalityFacet{Value: 2, Present: true}}},
		{name: "minimum length", input: "a", want: `value "a" has length 1 character; expected at least 2`, facets: value.FacetText{MinLength: value.CardinalityFacet{Value: 2, Present: true}}},
		{name: "maximum length", input: "abc", want: `value "abc" has length 3 characters; expected at most 2`, facets: value.FacetText{MaxLength: value.CardinalityFacet{Value: 2, Present: true}}},
		{name: "decoded binary length", primitive: value.PrimitiveBase64Binary, input: "YWI=", want: `value "YWI=" has length 2 bytes; expected exactly 1`, facets: value.FacetText{Length: value.CardinalityFacet{Value: 1, Present: true}}},
		{name: "list length", list: true, input: "1 2 3", want: `value "1 2 3" has length 3 items; expected exactly 2`, facets: value.FacetText{Length: value.CardinalityFacet{Value: 2, Present: true}}},
		{name: "total digits", primitive: value.PrimitiveDecimal, input: "004.2500", want: `value "004.2500" has 3 total digits; totalDigits permits at most 2`, facets: value.FacetText{TotalDigits: value.CardinalityFacet{Value: 2, Present: true}}},
		{name: "fraction digits", primitive: value.PrimitiveDecimal, input: "004.2500", want: `value "004.2500" has 2 fractional digits; fractionDigits permits at most 1`, facets: value.FacetText{FractionDigits: value.CardinalityFacet{Value: 1, Present: true}}},
		{name: "pattern", input: "other", want: `value "other" does not satisfy pattern groups ["[0-9]+"]`, facets: value.FacetText{Patterns: []*value.Pattern{pattern}}},
		{name: "inclusive minimum", primitive: value.PrimitiveDecimal, input: "1", want: `value "1" does not satisfy minInclusive "2.0"`, facets: value.FacetText{MinInclusive: bound("2")}},
		{name: "exclusive minimum", primitive: value.PrimitiveDecimal, input: "2", want: `value "2" does not satisfy minExclusive "2.0"`, facets: value.FacetText{MinExclusive: bound("2")}},
		{name: "inclusive maximum", primitive: value.PrimitiveDecimal, input: "3", want: `value "3" does not satisfy maxInclusive "2.0"`, facets: value.FacetText{MaxInclusive: bound("2")}},
		{name: "exclusive maximum", primitive: value.PrimitiveDecimal, input: "2", want: `value "2" does not satisfy maxExclusive "2.0"`, facets: value.FacetText{MaxExclusive: bound("2")}},
		{name: "raw integer minimum", integer: true, primitive: value.PrimitiveDecimal, input: "9", want: `value "9" does not satisfy minInclusive "10"`, facets: value.FacetText{MinInclusive: bound("10")}},
		{name: "raw integer maximum", integer: true, primitive: value.PrimitiveDecimal, input: "11", want: `value "11" does not satisfy maxInclusive "10"`, facets: value.FacetText{MaxInclusive: bound("10")}},
		{name: "incomparable dateTime", primitive: value.PrimitiveDateTime, input: "2000-01-01T12:00:00", want: `value "2000-01-01T12:00:00" does not satisfy minInclusive "2000-01-01T12:00:00Z"`, facets: value.FacetText{MinInclusive: bound("2000-01-01T12:00:00Z")}},
		{name: "incomparable duration", primitive: value.PrimitiveDuration, input: "P1Y", want: `value "P1Y" does not satisfy minInclusive "P365D"`, facets: value.FacetText{MinInclusive: bound("P365D")}},
		{name: "duration components", primitive: value.PrimitiveDuration, input: "PT0S", want: `value "PT0S" does not satisfy minInclusive "P1Y2M3DT4H5M6.7S"`, facets: value.FacetText{MinInclusive: bound("P1Y2M3DT4H5M6.7S")}},
		{name: "negative duration", primitive: value.PrimitiveDuration, input: "PT0S", want: `value "PT0S" does not satisfy maxInclusive "-P1Y2M3DT4H5M6.7S"`, facets: value.FacetText{MaxInclusive: bound("-P1Y2M3DT4H5M6.7S")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			spec := atomicFacetType(test.primitive, test.facets)
			switch {
			case test.list:
				spec = value.TypeText{Base: value.NoType, ListItem: value.BuiltinType(value.PrimitiveString), Facets: test.facets}
			case test.integer:
				integer, ok := value.BuiltinTypeByName("integer")
				if !ok {
					t.Fatal("no builtin integer")
				}
				spec.Base = integer
			case test.primitive == value.PrimitiveString:
				spec.Facets.Whitespace = value.WhitespaceFacet{}
			}
			program, id := enumerationDiagnosticProgram(t, spec)
			for _, api := range []string{"string", "bytes"} {
				for _, needs := range []value.Needs{0, value.NeedCanonical | value.NeedIdentity} {
					_, validationErr := diagnosticValidate(program, id, test.input, api, needs)
					if !errors.Is(validationErr, value.ErrFacet) {
						t.Fatalf("%s needs=%d: error = %v, want facet failure", api, needs, validationErr)
					}
					if got := validationErr.Error(); got != test.want {
						t.Fatalf("%s needs=%d: diagnostic = %q, want %q", api, needs, got, test.want)
					}
				}
			}
		})
	}
}

func TestPatternGroupsDiagnosticShowsAtMostEightPatternsAcrossGroups(t *testing.T) {
	patterns := func(first, count int) []*value.Pattern {
		group := make([]*value.Pattern, count)
		for i := range group {
			pattern, err := xsdregex.Compile("p" + strconv.Itoa(first+i))
			if err != nil {
				t.Fatal(err)
			}
			group[i] = pattern
		}
		return group
	}
	for _, test := range []struct {
		name  string
		steps [][]*value.Pattern
		want  string
	}{
		{
			name:  "eight patterns in two groups",
			steps: [][]*value.Pattern{patterns(1, 3), patterns(4, 5)},
			want:  `["p1" or "p2" or "p3"] and ["p4" or "p5" or "p6" or "p7" or "p8"]`,
		},
		{
			name:  "a group cut at the eighth pattern",
			steps: [][]*value.Pattern{patterns(1, 3), patterns(4, 6)},
			want:  `["p1" or "p2" or "p3"] and ["p4" or "p5" or "p6" or "p7" or "p8", ...]`,
		},
		{
			name:  "one group of nine patterns",
			steps: [][]*value.Pattern{patterns(1, 9)},
			want:  `["p1" or "p2" or "p3" or "p4" or "p5" or "p6" or "p7" or "p8", ...]`,
		},
		{
			name:  "a group after the eighth pattern",
			steps: [][]*value.Pattern{patterns(1, 8), patterns(9, 1), patterns(10, 1)},
			want:  `["p1" or "p2" or "p3" or "p4" or "p5" or "p6" or "p7" or "p8"] and ...`,
		},
		{
			name:  "a cut group and a group after it",
			steps: [][]*value.Pattern{patterns(1, 9), patterns(10, 1)},
			want:  `["p1" or "p2" or "p3" or "p4" or "p5" or "p6" or "p7" or "p8", ...] and ...`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			id := value.BuiltinType(value.PrimitiveString)
			for _, group := range test.steps {
				step, err := builder.Reserve()
				if err != nil {
					t.Fatal(err)
				}
				if err := value.CompleteText(builder, step, value.TypeText{Base: id, ListItem: value.NoType, Facets: value.FacetText{Patterns: group}}); err != nil {
					t.Fatal(err)
				}
				id = step
			}
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			_, err = diagnosticValidate(program, id, "other", "string", 0)
			want := `value "other" does not satisfy pattern groups ` + test.want
			if !errors.Is(err, value.ErrFacet) || err.Error() != want {
				t.Fatalf("Validate() = %v, want ErrFacet %q", err, want)
			}
		})
	}
}

func TestUnionRejectedMemberDiagnosticsAreTerminal(t *testing.T) {
	pattern, err := xsdregex.Compile(`[0-9]+`)
	if err != nil {
		t.Fatal(err)
	}
	integer, ok := value.BuiltinTypeByName("integer")
	if !ok {
		t.Fatal("missing integer builtin")
	}
	boundedInteger := atomicFacetType(value.PrimitiveDecimal, value.FacetText{MinInclusive: value.BoundText{Lexical: "10", Present: true}})
	boundedInteger.Base = integer
	for _, test := range []struct {
		name, input, firstAccepted string
		first                      value.TypeText
	}{
		{name: "enumeration", input: "waiting", firstAccepted: "ready", first: atomicFacetType(value.PrimitiveString, value.FacetText{Enumeration: []value.LiteralText{{Lexical: "ready"}}})},
		{name: "pattern", input: "other", firstAccepted: "123", first: atomicFacetType(value.PrimitiveString, value.FacetText{Patterns: []*value.Pattern{pattern}})},
		{name: "bound", input: "9", firstAccepted: "10", first: boundedInteger},
		{name: "list item", input: "1 other", firstAccepted: "1 2", first: value.TypeText{Base: value.NoType, ListItem: integer}},
		{name: "list length", input: "1 2 3", firstAccepted: "1 2", first: value.TypeText{Base: value.NoType, ListItem: integer, Facets: value.FacetText{Length: value.CardinalityFacet{Value: 2, Present: true}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			first := completeCanonicalProjectionType(t, builder, test.first)
			fallback := value.BuiltinType(value.PrimitiveString)
			union := completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{first, fallback}})
			program, sealErr := value.SealAll(builder)
			if sealErr != nil {
				t.Fatal(sealErr)
			}
			for _, api := range []string{"string", "bytes"} {
				for _, needs := range []value.Needs{0, value.NeedCanonical | value.NeedIdentity} {
					got, validationErr := diagnosticValidate(program, union, test.input, api, needs)
					canonical := ""
					if needs != 0 {
						canonical = test.input
					}
					if validationErr != nil || got.Type() != union || got.CanonicalText() != canonical || got.HasIdentity() != (needs != 0) {
						t.Fatalf("%s needs=%d fallback result = %#v, %v", api, needs, got, validationErr)
					}
				}
				if _, validationErr := diagnosticValidate(program, first, test.firstAccepted, api, 0); validationErr != nil {
					t.Fatalf("%s first member rejected %q: %v", api, test.firstAccepted, validationErr)
				}
			}
		})
	}
}

func TestTerminalLexicalAndUnionDiagnostics(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	integer, _ := value.BuiltinTypeByName("integer")
	union := completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinType(value.PrimitiveBoolean), integer}})
	list := completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: integer})
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		id          value.TypeID
		input, want string
	}{
		{integer, "1.1", `value "1.1" is not valid for xs:integer: invalid integer`},
		{union, "other", `value "other" does not match any union member; expected one of [xs:boolean, xs:integer]`},
		{list, "1 other", `value "1 other" is not a valid list of xs:integer: invalid integer`},
	} {
		for _, api := range []string{"string", "bytes"} {
			_, validationErr := diagnosticValidate(program, test.id, test.input, api, 0)
			if validationErr == nil || validationErr.Error() != test.want {
				t.Fatalf("%s input=%q: error = %v, want %q", api, test.input, validationErr, test.want)
			}
		}
	}
	_, limitErr := program.Validate(union, strings.Repeat("x", 50), value.Resolver{}, 0, value.EvaluationLimits{Work: 1, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
	if !errors.Is(limitErr, value.ErrLimit) {
		t.Fatalf("work error = %v, want terminal limit", limitErr)
	}
}

func TestConstrainedUnionDiagnostic(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	member := func(literal string) value.TypeID {
		return completeCanonicalProjectionType(t, builder, atomicFacetType(value.PrimitiveString, value.FacetText{Enumeration: []value.LiteralText{{Lexical: literal}}}))
	}
	ready, waiting := member("ready"), member("waiting")
	union := completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{ready, waiting}})
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, api := range []string{"string", "bytes"} {
		for _, needs := range []value.Needs{0, value.NeedCanonical | value.NeedIdentity} {
			_, validationErr := diagnosticValidate(program, union, "bogus", api, needs)
			if !errors.Is(validationErr, value.ErrFacet) {
				t.Fatalf("%s needs=%d: error = %v, want facet failure", api, needs, validationErr)
			}
			for _, fact := range []string{`value "bogus"`, `does not match any union member`, `enumeration ["ready"]`, `enumeration ["waiting"]`} {
				if !strings.Contains(validationErr.Error(), fact) {
					t.Errorf("%s needs=%d: diagnostic %q lacks %q", api, needs, validationErr, fact)
				}
			}
			for _, input := range []string{"ready", "waiting"} {
				got, controlErr := diagnosticValidate(program, union, input, api, needs)
				if controlErr != nil || got.Type() != union {
					t.Fatalf("%s needs=%d input=%q: result=%#v error=%v", api, needs, input, got, controlErr)
				}
			}
		}
	}
}

func TestListItemFacetDiagnostic(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	item := completeCanonicalProjectionType(t, builder, atomicFacetType(value.PrimitiveString, value.FacetText{Length: value.CardinalityFacet{Value: 1, Present: true}}))
	list := completeCanonicalProjectionType(t, builder, value.TypeText{Base: value.NoType, ListItem: item, Facets: value.FacetText{Length: value.CardinalityFacet{Value: 2, Present: true}}})
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, api := range []string{"string", "bytes"} {
		for _, needs := range []value.Needs{0, value.NeedCanonical | value.NeedIdentity} {
			_, validationErr := diagnosticValidate(program, list, "a bb", api, needs)
			if !errors.Is(validationErr, value.ErrFacet) {
				t.Fatalf("%s needs=%d: error=%v, want facet failure", api, needs, validationErr)
			}
			message := validationErr.Error()
			for _, fact := range []string{`value "a bb"`, `not a valid list of`, `length exactly 1`} {
				if !strings.Contains(message, fact) {
					t.Errorf("%s needs=%d: diagnostic %q lacks %q", api, needs, message, fact)
				}
			}
			if strings.Contains(message, "has length") || strings.Contains(message, "expected exactly 2") {
				t.Errorf("%s needs=%d: diagnostic attributes item failure to list length: %q", api, needs, message)
			}
			if _, controlErr := diagnosticValidate(program, list, "a b", api, needs); controlErr != nil {
				t.Fatalf("%s needs=%d: valid list: %v", api, needs, controlErr)
			}
		}
	}
}

func diagnosticValidate(program *value.Program, id value.TypeID, input, api string, needs value.Needs) (value.Value, error) {
	switch api {
	case "bytes":
		return program.ValidateBytes(id, []byte(input), value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
	default:
		return program.Validate(id, input, value.Resolver{}, needs, value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, new(value.Scratch))
	}
}

func TestBoundLiteralMeetsBaseNonBoundFacetsBeforeBaseBounds(t *testing.T) {
	pattern, err := xsdregex.Compile(`[0-5]`)
	if err != nil {
		t.Fatal(err)
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	base := completeCanonicalProjectionType(t, builder, atomicFacetType(value.PrimitiveDecimal, value.FacetText{
		Patterns:     []*value.Pattern{pattern},
		MaxInclusive: value.BoundText{Lexical: "5", Present: true},
	}))
	const want = `value "9" does not satisfy pattern groups ["[0-5]"]`
	_, err = builder.AdmitBound(base, value.FacetMaxInclusive, "9")
	if !errors.Is(err, value.ErrFacet) || err.Error() != want {
		t.Fatalf("AdmitBound(%q) = %v, want ErrFacet %q", "9", err, want)
	}
}

func TestOrderedBoundDiagnosticNamesNearestFailedBound(t *testing.T) {
	bound := func(text string) value.BoundText {
		return value.BoundText{Lexical: text, Present: true}
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	outer := completeCanonicalProjectionType(t, builder, atomicFacetType(value.PrimitiveDecimal, value.FacetText{
		MinExclusive: bound("0"), MaxExclusive: bound("20"),
	}))
	innerSpec := atomicFacetType(value.PrimitiveDecimal, value.FacetText{
		MinExclusive: bound("5"), MaxExclusive: bound("10"),
	})
	innerSpec.Base = outer
	inner := completeCanonicalProjectionType(t, builder, innerSpec)
	for _, test := range []struct {
		name, lexical, want string
		facet               value.FacetMask
	}{
		{name: "upper literal outside both bounds", lexical: "20", facet: value.FacetMaxExclusive, want: `value "20" does not satisfy maxExclusive "10.0"`},
		{name: "lower literal outside both bounds", lexical: "-1", facet: value.FacetMinExclusive, want: `value "-1" does not satisfy minExclusive "5.0"`},
	} {
		t.Run("bound literal "+test.name, func(t *testing.T) {
			_, err := builder.AdmitBound(inner, test.facet, test.lexical)
			if !errors.Is(err, value.ErrFacet) || err.Error() != test.want {
				t.Fatalf("AdmitBound(%q) = %v, want ErrFacet %q", test.lexical, err, test.want)
			}
		})
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, input, want string }{
		{name: "above both upper bounds", input: "25", want: `value "25" does not satisfy maxExclusive "10.0"`},
		{name: "above the nearer upper bound only", input: "15", want: `value "15" does not satisfy maxExclusive "10.0"`},
		{name: "below both lower bounds", input: "-3", want: `value "-3" does not satisfy minExclusive "5.0"`},
	} {
		t.Run("instance "+test.name, func(t *testing.T) {
			for _, api := range []string{"string", "bytes"} {
				_, validationErr := diagnosticValidate(program, inner, test.input, api, 0)
				if !errors.Is(validationErr, value.ErrFacet) || validationErr.Error() != test.want {
					t.Fatalf("%s: diagnostic = %v, want %q", api, validationErr, test.want)
				}
			}
		})
	}
}
