package value_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

func admitEnumerations(t *testing.T, builder *value.Builder, base value.TypeID, lexicals ...string) []value.EnumerationLiteral {
	t.Helper()
	literals := make([]value.EnumerationLiteral, 0, len(lexicals))
	for _, lexical := range lexicals {
		literal, err := builder.AdmitEnumeration(base, lexical, value.Resolver{})
		if err != nil {
			t.Fatalf("AdmitEnumeration(%q) = %v", lexical, err)
		}
		literals = append(literals, literal)
	}
	return literals
}

func admitBound(t *testing.T, builder *value.Builder, base value.TypeID, facet value.FacetMask, lexical string) value.BoundLiteral {
	t.Helper()
	literal, err := builder.AdmitBound(base, facet, lexical)
	if err != nil {
		t.Fatalf("AdmitBound(%q) = %v", lexical, err)
	}
	return literal
}

func sealed(t *testing.T, builder *value.Builder) *value.Program {
	t.Helper()
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	return program
}

func TestABoundLiteralCompletesEveryRestrictionOfItsBase(t *testing.T) {
	t.Parallel()
	builder := literalBuilder()
	decimal := value.BuiltinType(value.PrimitiveDecimal)
	atLeastFive := admitBound(t, builder, decimal, value.FacetMinInclusive, "5")
	atMostNine := admitBound(t, builder, decimal, value.FacetMaxInclusive, "9")

	open := completeNew(t, builder, restriction(decimal, value.FacetSpec{MinInclusive: atLeastFive}))
	closed := completeNew(t, builder, restriction(decimal, value.FacetSpec{MinInclusive: atLeastFive, MaxInclusive: atMostNine}))
	narrowed := completeNew(t, builder, restriction(open, value.FacetSpec{
		MinInclusive: admitBound(t, builder, open, value.FacetMinInclusive, "7"),
	}))

	program := sealed(t, builder)
	assertOrderedFacetValues(t, program, open, []string{"5", "6", "100"}, []string{"4"})
	assertOrderedFacetValues(t, program, closed, []string{"5", "9"}, []string{"4", "10"})
	assertOrderedFacetValues(t, program, narrowed, []string{"7", "100"}, []string{"5", "6"})
}

func TestAnEnumerationLiteralCompletesEveryRestrictionOfItsBase(t *testing.T) {
	t.Parallel()
	builder := literalBuilder()
	text := value.BuiltinType(value.PrimitiveString)
	colours := admitEnumerations(t, builder, text, "red", "green")

	every := completeNew(t, builder, restriction(text, value.FacetSpec{Enumeration: colours}))
	short := completeNew(t, builder, restriction(text, value.FacetSpec{
		Enumeration: colours,
		MaxLength:   value.CardinalityFacet{Value: 3, Present: true},
	}))
	one := completeNew(t, builder, restriction(text, value.FacetSpec{Enumeration: colours[1:]}))

	program := sealed(t, builder)
	assertOrderedFacetValues(t, program, every, []string{"red", "green"}, []string{"blue"})
	assertOrderedFacetValues(t, program, short, []string{"red"}, []string{"green", "blue"})
	assertOrderedFacetValues(t, program, one, []string{"green"}, []string{"red", "blue"})
}

func TestLiteralsAdmittedForTwoTypesCompleteInEitherOrder(t *testing.T) {
	t.Parallel()
	for _, numbersFirst := range []bool{true, false} {
		t.Run("numbers first="+strconv.FormatBool(numbersFirst), func(t *testing.T) {
			t.Parallel()
			builder := literalBuilder()
			decimal := value.BuiltinType(value.PrimitiveDecimal)
			text := value.BuiltinType(value.PrimitiveString)

			one := admitEnumerations(t, builder, decimal, "1")
			x := admitEnumerations(t, builder, text, "x")
			atLeastZero := admitBound(t, builder, decimal, value.FacetMinInclusive, "0")
			two := admitEnumerations(t, builder, decimal, "2")
			y := admitEnumerations(t, builder, text, "y")

			numbers, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			letters, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			completions := []func() error{
				func() error {
					return builder.Complete(numbers, restriction(decimal, value.FacetSpec{
						Enumeration: append(one, two...), MinInclusive: atLeastZero,
					}))
				},
				func() error {
					return builder.Complete(letters, restriction(text, value.FacetSpec{Enumeration: append(x, y...)}))
				},
			}
			if !numbersFirst {
				completions[0], completions[1] = completions[1], completions[0]
			}
			for _, complete := range completions {
				if err := complete(); err != nil {
					t.Fatal(err)
				}
			}

			program := sealed(t, builder)
			assertOrderedFacetValues(t, program, numbers, []string{"1", "2", "2.0"}, []string{"0", "3"})
			assertOrderedFacetValues(t, program, letters, []string{"x", "y"}, []string{"1", "2", "z"})
		})
	}
}

func TestAnAdmissionThatIsNeverCompletedChargesNoStorage(t *testing.T) {
	t.Parallel()
	if strconv.IntSize != 64 {
		t.Skip("docs/RESOURCE_LIMITS.md states the bound record size for 64-bit platforms")
	}
	// docs/RESOURCE_LIMITS.md: a type slot is 512 bytes, and a bound is its
	// 464-byte record plus twice its text.
	const oneBoundedType = uint64(512 + 464 + 2*len("7"))
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: oneBoundedType})
	decimal := value.BuiltinType(value.PrimitiveDecimal)
	for range 1_000 {
		if _, err := builder.AdmitBound(decimal, value.FacetMinInclusive, "not a number"); err == nil {
			t.Fatal("AdmitBound accepted a literal that is not a decimal")
		}
		if _, err := builder.AdmitEnumeration(decimal, "not a number", value.Resolver{}); err == nil {
			t.Fatal("AdmitEnumeration accepted a literal that is not a decimal")
		}
		admitBound(t, builder, decimal, value.FacetMinInclusive, "3")
		admitEnumerations(t, builder, decimal, "3")
	}
	atLeastSeven := completeNew(t, builder, restriction(decimal, value.FacetSpec{
		MinInclusive: admitBound(t, builder, decimal, value.FacetMinInclusive, "7"),
	}))
	assertOrderedFacetValues(t, sealed(t, builder), atLeastSeven, []string{"7", "8"}, []string{"3", "6"})
}

func TestEnumerationMembershipIsValueEqualityForLiteralsOfEveryLength(t *testing.T) {
	t.Parallel()
	sevens := func(digits int) string { return strings.Repeat("7", digits) }
	groups := map[string][]int{
		"scanned": {19, 20, 21},
		"indexed": {1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25},
	}
	for name, lengths := range groups {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			builder := literalBuilder()
			decimal := value.BuiltinType(value.PrimitiveDecimal)
			lexicals := make([]string, len(lengths))
			for i, digits := range lengths {
				lexicals[i] = sevens(digits)
			}
			id := completeNew(t, builder, restriction(decimal, value.FacetSpec{
				Enumeration: admitEnumerations(t, builder, decimal, lexicals...),
			}))

			var accepted, rejected []string
			for _, digits := range lengths {
				literal := sevens(digits)
				accepted = append(accepted, literal, "+"+literal, "000"+literal, literal+".00")
				rejected = append(rejected, literal[:digits-1]+"8", "-"+literal, literal+".7")
			}
			rejected = append(rejected, sevens(26), "0")
			assertOrderedFacetValues(t, sealed(t, builder), id, accepted, rejected)
		})
	}
}

func TestBuilderMatchesAPatternThatNeedsMatcherStorage(t *testing.T) {
	t.Parallel()
	compile := func(source string) *value.Pattern {
		t.Helper()
		pattern, err := xsdregex.Compile(source)
		if err != nil {
			t.Fatal(err)
		}
		return pattern
	}
	// internal/xsdregex compiles this shape to no table (dfa_test.go), so
	// matching it reads the matcher storage.
	builder := literalBuilder()
	letters := completeNew(t, builder, restriction(value.BuiltinType(value.PrimitiveString), value.FacetSpec{
		Patterns: [][]*value.Pattern{{compile("(a|b)*a(a|b){12}")}},
	}))
	list := completeNew(t, builder, value.TypeSpec{Base: value.NoType, ListItem: letters})
	union := completeNew(t, builder, value.TypeSpec{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{letters}})
	digits := completeNew(t, builder, restriction(value.BuiltinType(value.PrimitiveDecimal), value.FacetSpec{
		Patterns: [][]*value.Pattern{{compile("(1|2)*1(1|2){12}")}},
	}))

	matching, other := "a"+strings.Repeat("b", 12), strings.Repeat("b", 13)
	for name, base := range map[string]value.TypeID{"restriction": letters, "union": union} {
		if _, err := builder.AdmitEnumeration(base, matching, value.Resolver{}); err != nil {
			t.Errorf("AdmitEnumeration(%s, %q) = %v", name, matching, err)
		}
		if _, err := builder.AdmitEnumeration(base, other, value.Resolver{}); !errors.Is(err, value.ErrFacet) {
			t.Errorf("AdmitEnumeration(%s, %q) = %v, want ErrFacet", name, other, err)
		}
	}
	if _, err := builder.AdmitEnumeration(list, matching+" "+matching, value.Resolver{}); err != nil {
		t.Errorf("AdmitEnumeration(list, two matching items) = %v", err)
	}
	if _, err := builder.AdmitEnumeration(list, matching+" "+other, value.Resolver{}); !errors.Is(err, value.ErrFacet) {
		t.Errorf("AdmitEnumeration(list, one item that does not match) = %v, want ErrFacet", err)
	}
	if _, err := builder.Validate(letters, matching, value.Resolver{}, 0); err != nil {
		t.Errorf("Validate(%q) = %v", matching, err)
	}
	if _, err := builder.Validate(letters, other, value.Resolver{}, 0); !errors.Is(err, value.ErrFacet) {
		t.Errorf("Validate(%q) = %v, want ErrFacet", other, err)
	}
	matchingNumber, otherNumber := "1"+strings.Repeat("2", 12), strings.Repeat("2", 13)
	if _, err := builder.AdmitBound(digits, value.FacetMinInclusive, matchingNumber); err != nil {
		t.Errorf("AdmitBound(%q) = %v", matchingNumber, err)
	}
	if _, err := builder.AdmitBound(digits, value.FacetMinInclusive, otherNumber); !errors.Is(err, value.ErrFacet) {
		t.Errorf("AdmitBound(%q) = %v, want ErrFacet", otherNumber, err)
	}
}

// completionAllocations counts the allocations of building one restriction
// of base in a builder of its own: admitting its literals and completing it.
func completionAllocations(t *testing.T, base value.TypeID, bound string, enumeration []string) float64 {
	t.Helper()
	return testing.AllocsPerRun(50, func() {
		builder := literalBuilder()
		id, err := builder.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		var facets value.FacetSpec
		if bound != "" {
			if facets.MinInclusive, err = builder.AdmitBound(base, value.FacetMinInclusive, bound); err != nil {
				t.Fatal(err)
			}
		}
		if len(enumeration) != 0 {
			facets.Enumeration = make([]value.EnumerationLiteral, len(enumeration))
		}
		for i, lexical := range enumeration {
			if facets.Enumeration[i], err = builder.AdmitEnumeration(base, lexical, value.Resolver{}); err != nil {
				t.Fatal(err)
			}
		}
		if err = builder.Complete(id, restriction(base, facets)); err != nil {
			t.Fatal(err)
		}
	})
}

func TestABoundCostsOneAllocationOnABaseWithoutBounds(t *testing.T) {
	decimal := value.BuiltinType(value.PrimitiveDecimal)
	unbounded := completionAllocations(t, decimal, "", nil)
	bounded := completionAllocations(t, decimal, "42", nil)
	if bounded != unbounded+1 {
		t.Fatalf("a restriction with one bound allocates %v times and one without %v times; want one more", bounded, unbounded)
	}
}

func TestAnEnumerationTooSmallToIndexAllocatesItsLiteralsWithItsGroup(t *testing.T) {
	for _, test := range []struct {
		name     string
		base     value.TypeID
		literals []string
		// allocations is how many times a restriction by one to seven of the
		// literals allocates beyond a restriction without facets.
		allocations float64
		reason      string
	}{
		{
			name: "text keys", base: value.BuiltinType(value.PrimitiveString),
			literals:    []string{"a1", "b2", "c3", "d4", "e5", "f6", "g7"},
			allocations: 2, reason: "the admitted literals and the group with its literals",
		},
		{
			// Each literal is its own canonical text, so admitting it copies none.
			name: "value keys", base: value.BuiltinType(value.PrimitiveDecimal),
			literals:    []string{"11.5", "12.5", "13.5", "14.5", "15.5", "16.5", "17.5"},
			allocations: 3, reason: "the admitted literals, the group with its literals and one string of keys",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			plain := completionAllocations(t, test.base, "", nil)
			for count := 1; count <= len(test.literals); count++ {
				if got := completionAllocations(t, test.base, "", test.literals[:count]); got != plain+test.allocations {
					t.Errorf("a restriction by %d literals allocates %v times and one without facets %v times; want %v more: %s", count, got, plain, test.allocations, test.reason)
				}
			}
		})
	}
}
