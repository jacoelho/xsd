package value

import (
	"cmp"
	"errors"
)

// rawEvaluationKind names the scanner that admits a type's values from
// borrowed text. rawPlanNone leaves the type to the typed evaluator.
type rawEvaluationKind uint8

const (
	rawPlanNone rawEvaluationKind = iota
	rawPlanString
	// rawPlanName scans a string type by its built-in name rule
	// (validateNameLexicalBytes).
	rawPlanName
	rawPlanAnyURI
	rawPlanPrimitive
	rawPlanDecimal
	rawPlanInteger
	rawPlanNMTokens
)

type rawEvaluationPlan struct {
	kind rawEvaluationKind
}

const (
	lowerBoundFacets = FacetMinInclusive | FacetMinExclusive
	upperBoundFacets = FacetMaxInclusive | FacetMaxExclusive
)

// rawBoundFacets returns the bound facets of f that compare against borrowed
// text, one side at a time: the side's effective bound is an inclusive
// decimal, integer-valued for the integer scanner and non-negative for the
// decimal one.
func rawBoundFacets(f *facetProgram, kind rawEvaluationKind) FacetMask {
	var supported FacetMask
	if rawNumericBoundAllowed(effectiveDecimalBound(f.lower), kind) {
		supported |= lowerBoundFacets
	}
	if rawNumericBoundAllowed(effectiveDecimalBound(f.upper), kind) {
		supported |= upperBoundFacets
	}
	return supported
}

// effectiveDecimalBound returns the bound that decides a side of a decimal
// type, or nil for an unbounded side. A side lists the bounds of its
// ancestors before its own, and validateDeclaredOrderedRestriction admits a
// bound only when it restricts every inherited one, so under the total order
// of decimals a value within the last bound is within them all.
func effectiveDecimalBound(bounds []boundValue) *boundValue {
	if len(bounds) == 0 {
		return nil
	}
	return &bounds[len(bounds)-1]
}

func rawNumericBoundAllowed(bound *boundValue, kind rawEvaluationKind) bool {
	if bound == nil || bound.exclusive || bound.value.kind != PrimitiveDecimal {
		return false
	}
	decimal := &bound.value.decimal
	if kind == rawPlanInteger {
		return decimal.IntegerLexical && decimal.fracStart == decimal.fracTrimEnd
	}
	return !decimal.negative
}

// admittedRawNumericBound returns the bound rawBoundFacets admitted on a
// side, or nil for an unbounded side.
func admittedRawNumericBound(bounds []boundValue) *decimalValue {
	bound := effectiveDecimalBound(bounds)
	if bound == nil {
		return nil
	}
	return &bound.value.decimal
}

type integerSign bool

// validateIntegerText checks raw against the integer lexical space and the
// digit and bound facets of f, in the order applyFacets applies them. An
// integer has no fraction digits, so only totalDigits can reject it.
func validateIntegerText(f *facetProgram, raw []byte) error {
	scan, err := scanIntegerText(raw)
	if err != nil {
		return err
	}
	digitsStart := skipLeadingZeros(raw, scan.start, scan.intEnd)
	if f.totalDigits.Present {
		total, fraction, err := decimalDigits{intTrimStart: digitsStart, fracTrimEnd: scan.fracStart}.counts(scan)
		if err != nil {
			return err
		}
		if digitFacetViolation(f, total, fraction) {
			return errDigitFacet
		}
	}
	negative := integerSign(scan.negative && digitsStart != scan.intEnd)
	if err := validateIntegerLowerBound(raw, digitsStart, scan.intEnd, negative, admittedRawNumericBound(f.lower)); err != nil {
		return err
	}
	return validateIntegerUpperBound(raw, digitsStart, scan.intEnd, negative, admittedRawNumericBound(f.upper))
}

func validateIntegerLowerBound(raw []byte, digitsStart, digitsEnd int, negative integerSign, bound *decimalValue) error {
	if bound == nil || compareIntegerBytesToBound(raw, digitsStart, digitsEnd, negative, bound) >= 0 {
		return nil
	}
	return errMinInclusiveFacet
}

func validateIntegerUpperBound(raw []byte, digitsStart, digitsEnd int, negative integerSign, bound *decimalValue) error {
	if bound == nil || compareIntegerBytesToBound(raw, digitsStart, digitsEnd, negative, bound) <= 0 {
		return nil
	}
	return errMaxInclusiveFacet
}

func compareIntegerBytesToBound(raw []byte, digitsStart, digitsEnd int, negative integerSign, bound *decimalValue) int {
	if bool(negative) != bound.negative {
		if negative {
			return -1
		}
		return 1
	}
	comparison := compareIntegerMagnitudeText(raw[digitsStart:digitsEnd], bound.text[bound.intTrimStart:bound.intEnd])
	if negative {
		return -comparison
	}
	return comparison
}

// validateIntegerLexical validates raw as an xs:integer lexical value.
func validateIntegerLexical[T byteText](raw T) error {
	_, err := scanIntegerText(raw)
	return err
}

// scanIntegerText owns the integer-family syntax reason: every lexical
// failure, including a decimal point, is "invalid integer".
func scanIntegerText[T byteText](raw T) (decimalTextScan, error) {
	scan, err := scanDecimalText(raw)
	if err != nil || scan.dot {
		return decimalTextScan{}, errors.New(msgInvalidInteger)
	}
	return scan, nil
}

// validateDecimalText checks raw against the decimal lexical space and the
// digit and bound facets of f, in the order applyFacets applies them.
func validateDecimalText(f *facetProgram, raw []byte) error {
	scan, err := scanDecimalText(raw)
	if err != nil || f.present&(FacetTotalDigits|FacetFractionDigits|lowerBoundFacets|upperBoundFacets) == 0 {
		return err
	}
	digits := significantDecimalDigits(raw, scan)
	if f.present&(FacetTotalDigits|FacetFractionDigits) != 0 {
		total, fraction, err := digits.counts(scan)
		if err != nil {
			return err
		}
		if digitFacetViolation(f, total, fraction) {
			return errDigitFacet
		}
	}
	return validateDecimalTextNonNegativeBounds(raw, scan, digits, admittedRawNumericBound(f.lower), admittedRawNumericBound(f.upper))
}

type decimalTextScan struct {
	start     int
	intEnd    int
	fracStart int
	negative  bool
	dot       bool
}

func scanDecimalText[T byteText](raw T) (decimalTextScan, error) {
	start, negative, err := scanDecimalSign(raw)
	if err != nil {
		return decimalTextScan{}, err
	}
	dot, digits, err := scanDecimalBody(raw, start)
	if err != nil {
		return decimalTextScan{}, err
	}
	if digits == 0 {
		return decimalTextScan{}, errors.New(msgInvalidDecimal)
	}

	intEnd := len(raw)
	fracStart := len(raw)
	if dot >= 0 {
		intEnd = dot
		fracStart = dot + 1
	}
	return decimalTextScan{
		start:     start,
		intEnd:    intEnd,
		fracStart: fracStart,
		negative:  negative,
		dot:       dot >= 0,
	}, nil
}

func scanDecimalSign[T byteText](raw T) (int, bool, error) {
	if len(raw) == 0 {
		return 0, false, errors.New(msgInvalidDecimal)
	}
	if raw[0] != '+' && raw[0] != '-' {
		return 0, false, nil
	}
	if len(raw) == 1 {
		return 0, false, errors.New(msgInvalidDecimal)
	}
	return 1, raw[0] == '-', nil
}

func scanDecimalBody[T byteText](raw T, start int) (dot, digits int, err error) {
	dot = -1
	for i := start; i < len(raw); i++ {
		switch c := raw[i]; {
		case c == '.' && dot < 0:
			dot = i
		case c >= '0' && c <= '9':
			digits++
		default:
			return 0, 0, errors.New(msgInvalidDecimal)
		}
	}
	return dot, digits, nil
}

func validateDecimalTextNonNegativeBounds(raw []byte, scan decimalTextScan, digits decimalDigits, minBound, maxBound *decimalValue) error {
	if scan.negative && digits.nonZero(scan) {
		if minBound != nil {
			return errMinInclusiveFacet
		}
		return nil
	}
	if minBound != nil && comparePositiveDecimalTextToBound(raw, digits.intTrimStart, scan.intEnd, scan.fracStart, digits.fracTrimEnd, minBound) < 0 {
		return errMinInclusiveFacet
	}
	if maxBound != nil && comparePositiveDecimalTextToBound(raw, digits.intTrimStart, scan.intEnd, scan.fracStart, digits.fracTrimEnd, maxBound) > 0 {
		return errMaxInclusiveFacet
	}
	return nil
}

func comparePositiveDecimalTextToBound[T byteText](raw T, intTrimStart, intEnd, fracStart, fracTrimEnd int, bound *decimalValue) int {
	if order := compareIntegerMagnitudeText(raw[intTrimStart:intEnd], bound.text[bound.intTrimStart:bound.intEnd]); order != 0 {
		return order
	}
	return compareDecimalFractionText(raw, fracStart, fracTrimEnd, bound.text[bound.fracStart:bound.fracTrimEnd])
}

// Integer magnitudes have no leading zeros; an empty span denotes zero.
func compareIntegerMagnitudeText[T byteText](raw T, bound string) int {
	if comparison := cmp.Compare(len(raw), len(bound)); comparison != 0 {
		return comparison
	}
	for i := range len(raw) {
		if comparison := cmp.Compare(raw[i], bound[i]); comparison != 0 {
			return comparison
		}
	}
	return 0
}

func compareDecimalFractionText[T byteText](raw T, start, end int, bound string) int {
	fracDigits := end - start
	common := min(fracDigits, len(bound))
	for i := range common {
		if raw[start+i] < bound[i] {
			return -1
		}
		if raw[start+i] > bound[i] {
			return 1
		}
	}
	if fracDigits < len(bound) {
		return -1
	}
	if fracDigits > len(bound) {
		return 1
	}
	return 0
}

func trimTrailingZeros[T byteText](raw T, start, end int) int {
	for end > start && raw[end-1] == '0' {
		end--
	}
	return end
}
