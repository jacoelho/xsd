package value

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/xsdregex"
)

var (
	scalarKinds   = []primitiveKind{primitiveString, primitiveAnyURI, primitiveBoolean, primitiveDecimal, primitiveFloat, primitiveDouble, primitiveDuration}
	gKinds        = []primitiveKind{primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth}
	temporalKinds = append([]primitiveKind{primitiveDate, primitiveDateTime, primitiveTime}, gKinds...)
	binaryKinds   = []primitiveKind{primitiveHexBinary, primitiveBase64Binary}
	nameKinds     = []primitiveKind{primitiveQName, primitiveNotation}
	floatKinds    = []primitiveKind{primitiveFloat, primitiveDouble}
	orderedKinds  = slices.Concat([]primitiveKind{primitiveDecimal, primitiveDuration}, floatKinds, temporalKinds)
	scannedKinds  = slices.Concat([]primitiveKind{primitiveBoolean, primitiveDuration}, floatKinds, temporalKinds, binaryKinds)
)

// TestPrimitiveKindOutsideDomainIsMetadata calls every function that takes a
// primitiveKind and returns an error with every value of the type: a kind its
// callers never route to it is a corrupt program, ErrMetadata, and a kind in
// its domain is decided by the input.
func TestPrimitiveKindOutsideDomainIsMetadata(t *testing.T) {
	for _, test := range []struct {
		name   string
		domain []primitiveKind
		input  string
		call   func(kind primitiveKind, input string) error
	}{
		{name: "parseScalarAtomic", domain: scalarKinds, input: "1", call: func(kind primitiveKind, input string) error {
			return parseScalarAtomic(new(parsedValue), kind, input, primitiveNeedCanonical)
		}},
		{name: "parseTemporalAtomic", domain: temporalKinds, input: "2000-01-01", call: func(kind primitiveKind, input string) error {
			return parseTemporalAtomic(new(parsedValue), kind, input, primitiveNeedCanonical)
		}},
		{name: "parseBinaryAtomic", domain: binaryKinds, input: "0A0B", call: func(kind primitiveKind, input string) error {
			return parseBinaryAtomic(new(atomicValue), kind, input, primitiveNeedCanonical)
		}},
		{name: "parseNameAtomic", domain: nameKinds, input: "x", call: func(kind primitiveKind, input string) error {
			var namespaceID uint32
			return parseNameAtomic(new(atomName), &namespaceID, kind, input, Resolver{Notation: func(ExpandedName) bool { return true }})
		}},
		{name: "parseBinaryValue", domain: binaryKinds, input: "0A0B", call: func(kind primitiveKind, input string) error {
			_, err := parseBinaryValue(kind, input, primitiveNeedCanonical)
			return err
		}},
		{name: "parseFloatValue", domain: floatKinds, input: "1", call: func(kind primitiveKind, input string) error {
			_, err := parseFloatValue(kind, input, primitiveNeedCanonical)
			return err
		}},
		{name: "parseGValue", domain: gKinds, input: "2000", call: func(kind primitiveKind, input string) error {
			_, err := parseGValue(kind, input)
			return err
		}},
		{name: "validateTemporalLexical", domain: temporalKinds, input: "2000-01-01", call: validateTemporalLexical[string]},
		{name: "validatePrimitiveLexicalBytes", domain: scannedKinds, input: "1", call: func(kind primitiveKind, input string) error {
			return validatePrimitiveLexicalBytes(kind, []byte(input))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for k := range math.MaxUint8 + 1 {
				kind := primitiveKind(k)
				err := test.call(kind, test.input)
				inDomain := slices.Contains(test.domain, kind)
				if got := errors.Is(err, ErrMetadata); got == inDomain {
					t.Errorf("%s(primitiveKind(%d), %q) = %v; in domain %v", test.name, kind, test.input, err, inDomain)
				}
			}
		})
	}
}

func TestAtomicRelationOutsideOnePrimitiveIsMetadata(t *testing.T) {
	primitiveKinds := slices.Concat(scalarKinds, temporalKinds, binaryKinds, nameKinds)
	for _, test := range []struct {
		name   string
		domain []primitiveKind
		call   func(a, b *atomicValue) error
	}{
		{name: "compareAtomic", domain: orderedKinds, call: func(a, b *atomicValue) error {
			_, err := compareAtomic(a, b)
			return err
		}},
		{name: "equalAtomic", domain: primitiveKinds, call: func(a, b *atomicValue) error {
			_, err := equalAtomic(a, b)
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for left := range math.MaxUint8 + 1 {
				for right := range math.MaxUint8 + 1 {
					a, b := atomicValue{kind: primitiveKind(left)}, atomicValue{kind: primitiveKind(right)}
					err := test.call(&a, &b)
					inDomain := left == right && slices.Contains(test.domain, a.kind)
					if got := errors.Is(err, ErrMetadata); got == inDomain {
						t.Errorf("%s(primitiveKind(%d), primitiveKind(%d)) = %v; in domain %v", test.name, left, right, err, inDomain)
					}
				}
			}
		})
	}
}

func TestFacetFailureOfAFacetTheTypeLacksIsMetadata(t *testing.T) {
	pattern, err := xsdregex.Compile("1")
	if err != nil {
		t.Fatal(err)
	}
	bound := &boundValue{value: atomicValue{kind: primitiveDecimal}}
	facets := []struct {
		cause error
		hold  func(*facetProgram)
	}{
		{errEnumerationFacet, func(f *facetProgram) {
			f.enumeration = newEnumerationGroup([]EnumerationLiteral{{canonical: "1", text: true, textKind: primitiveString}}, nil)
		}},
		{errPatternFacet, func(f *facetProgram) { f.patterns = (*patternGroup)(nil).restrictedBy([]*Pattern{pattern}) }},
		{errLowerBoundFacet, func(f *facetProgram) { f.lower = sideBounds{effective: bound} }},
		{errUpperBoundFacet, func(f *facetProgram) { f.upper = sideBounds{effective: bound} }},
		{errLengthFacet, func(f *facetProgram) { f.length = CardinalityFacet{Present: true, Value: 1} }},
		{errLengthFacet, func(f *facetProgram) { f.minLength = CardinalityFacet{Present: true, Value: 9} }},
		{errLengthFacet, func(f *facetProgram) { f.maxLength = CardinalityFacet{Present: true, Value: 1} }},
		{errDigitFacet, func(f *facetProgram) { f.totalDigits = CardinalityFacet{Present: true, Value: 1} }},
		{errDigitFacet, func(f *facetProgram) { f.fractionDigits = CardinalityFacet{Present: true, Value: 0} }},
		{nil, func(*facetProgram) {}},
	}
	for _, failure := range facets[:len(facets)-1] {
		for held, holding := range facets {
			typ := typeDef{variety: Atomic, primitive: primitiveDecimal}
			holding.hold(&typ.facets)
			parsed := parsedValue{atom: atomicValue{kind: primitiveDecimal}}
			for _, borrowed := range []*parsedValue{&parsed, nil} {
				message, err := facetDiagnostic(&typ, "12.5", borrowed, failure.cause)
				inDomain := errors.Is(failure.cause, holding.cause)
				if got := errors.Is(err, ErrMetadata); got == inDomain || inDomain && message == "" {
					t.Errorf("facetDiagnostic(%v) of a type holding facet row %d, parsed=%t = %q, %v; in domain %v", failure.cause, held, borrowed != nil, message, err, inDomain)
				}
			}
		}
	}
}
