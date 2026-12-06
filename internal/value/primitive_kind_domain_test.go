package value

import (
	"errors"
	"math"
	"slices"
	"testing"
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
		{name: "compareAtomic", domain: orderedKinds, call: func(kind primitiveKind, _ string) error {
			value := atomicValue{kind: kind}
			_, err := compareAtomic(&value, &value)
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

func TestCompareAtomicAcrossPrimitiveKindsIsMetadata(t *testing.T) {
	decimal, float := atomicValue{kind: primitiveDecimal}, atomicValue{kind: primitiveFloat}
	if _, err := compareAtomic(&decimal, &float); !errors.Is(err, ErrMetadata) {
		t.Fatalf("compareAtomic(decimal, float) error = %v, want ErrMetadata", err)
	}
}
