package value

import (
	"errors"
	"fmt"
)

// ErrMetadata reports a malformed or incomplete sealed value program.
var ErrMetadata = errors.New("value program metadata is invalid")

// ErrLimit reports a bounded value-program construction or evaluation limit.
var ErrLimit = errors.New("value program limit exceeded")

// ErrPatternLimit reports that one value exhausted its pattern-matching work
// budget (EvaluationLimits.PatternWork). It wraps ErrLimit, so generic limit
// handling still classifies it.
var ErrPatternLimit = fmt.Errorf("pattern match work limit exceeded: %w", ErrLimit)

// ErrStorageLimit reports that what a Builder retains, which is its types and
// the namespace names of the enumeration literals it admitted, exceeded
// BuilderOptions.MaxStorageBytes. It wraps ErrLimit.
var ErrStorageLimit = fmt.Errorf("value program storage limit exceeded: %w", ErrLimit)

// ErrDepthLimit reports that the dependency depth of a type reached
// BuilderOptions.MaxDepth. It wraps ErrLimit.
var ErrDepthLimit = fmt.Errorf("value type dependency depth limit exceeded: %w", ErrLimit)

// ErrPatternTotalLimit reports that the caller-owned PatternAccount shared
// across evaluations was exhausted. It wraps ErrLimit and is distinct from
// ErrPatternLimit.
var ErrPatternTotalLimit = fmt.Errorf("aggregate pattern match work limit exceeded: %w", ErrLimit)

// errFacet classifies a value that fails an effective facet. The concrete
// error text remains available for diagnostics.
var errFacet = errors.New("value facet failed")

type facetError string

func (e facetError) Error() string { return string(e) }

func (facetError) Unwrap() error { return errFacet }

// Raw numeric rejection can be speculative inside a successful union. Keep its
// marker unwrapped; errFacet classification is added at the terminal boundary.
type rawBoundError string

func (e rawBoundError) Error() string { return string(e) }

// lexicalError rejects a value outside the lexical space of its type or
// beyond a checked representation limit. It wraps no sentinel, so errors.Is
// matches none of errFacet, ErrLimit and ErrMetadata.
type lexicalError string

func (e lexicalError) Error() string { return string(e) }

// Lexical admission and primitive parsing.
const (
	errInvalidName              lexicalError = "invalid Name"
	errInvalidNCName            lexicalError = "invalid NCName"
	errInvalidNMTOKEN           lexicalError = "invalid NMTOKEN"
	errInvalidLanguage          lexicalError = "invalid language"
	errInvalidBoolean           lexicalError = "invalid boolean"
	errInvalidDecimal           lexicalError = "invalid decimal"
	errInvalidInteger           lexicalError = "invalid integer"
	errInvalidGPrimitive        lexicalError = "invalid g value primitive"
	errInvalidGYearMonth        lexicalError = "invalid gYearMonth"
	errInvalidGYear             lexicalError = "invalid gYear"
	errInvalidGMonthDay         lexicalError = "invalid gMonthDay"
	errInvalidGDay              lexicalError = "invalid gDay"
	errInvalidGMonth            lexicalError = "invalid gMonth"
	errInvalidDuration          lexicalError = "invalid duration"
	errInvalidFloatPrimitive    lexicalError = "invalid float primitive"
	errInvalidFloat             lexicalError = "invalid float"
	errInvalidBinaryPrimitive   lexicalError = "invalid binary primitive"
	errInvalidHexBinary         lexicalError = "invalid hexBinary"
	errInvalidBase64Binary      lexicalError = "invalid base64Binary"
	errInvalidTemporalPrimitive lexicalError = "invalid temporal primitive"
	errInvalidDateTime          lexicalError = "invalid dateTime"
	errInvalidDate              lexicalError = "invalid date"
	errInvalidDatePart          lexicalError = "invalid date/time"
	errInvalidTimezone          lexicalError = "invalid timezone"
	errInvalidTime              lexicalError = "invalid time"
	errInvalidQName             lexicalError = "invalid QName syntax; expected a local name or prefix:local name"
	errUnresolvedQName          lexicalError = "unresolved QName"
	errUndeclaredNotation       lexicalError = "undeclared notation"
	errNoUnionMember            lexicalError = "value does not match any union member"
)

// Checked representation limits.
const (
	errStringLengthLimit       lexicalError = "string length exceeds uint32 limit"
	errAnyURILengthLimit       lexicalError = "anyURI length exceeds uint32 limit"
	errHexBinaryLengthLimit    lexicalError = "hexBinary length exceeds uint32 limit"
	errBase64BinaryLengthLimit lexicalError = "base64Binary length exceeds uint32 limit"
	errTotalDigitsLimit        lexicalError = "decimal totalDigits exceeds uint32 limit"
	errFractionDigitsLimit     lexicalError = "decimal fractionDigits exceeds uint32 limit"
)

func checkedUint32(n int, exceeded error) (uint32, error) {
	if n < 0 || uint64(n) > uint64(^uint32(0)) {
		return 0, exceeded
	}
	return uint32(n), nil
}

const msgTypeMetadata = "type %d: %w"

// Effective facets and restrictions retain errFacet classification.
const (
	errLengthFacet                    facetError    = "length facet failed"
	errPatternFacet                   facetError    = "pattern facet failed"
	errDigitFacet                     facetError    = "digit facet failed"
	errLowerBoundFacet                facetError    = "lower bound facet failed"
	errUpperBoundFacet                facetError    = "upper bound facet failed"
	errMinInclusiveFacet              rawBoundError = "minInclusive facet failed"
	errMaxInclusiveFacet              rawBoundError = "maxInclusive facet failed"
	errEnumerationFacet               facetError    = "enumeration facet failed"
	errFacetNotAllowed                facetError    = "facet is not allowed for simple type"
	errFixedPatternEnumeration        facetError    = "pattern and enumeration facets cannot be fixed"
	errWhitespaceLoosensBase          facetError    = "whiteSpace cannot loosen base restriction"
	errLengthBelowMinLength           facetError    = "length cannot be less than minLength"
	errLengthAboveMaxLength           facetError    = "length cannot exceed maxLength"
	errMinLengthAboveMaxLength        facetError    = "minLength cannot exceed maxLength"
	errFractionDigitsAboveTotalDigits facetError    = "fractionDigits cannot exceed totalDigits"
	errLengthChangesBase              facetError    = "length must equal base length"
	errMinLengthLoosensBase           facetError    = "minLength cannot be less than base minLength"
	errMaxLengthLoosensBase           facetError    = "maxLength cannot exceed base maxLength"
	errTotalDigitsLoosensBase         facetError    = "totalDigits cannot exceed base totalDigits"
	errFractionDigitsLoosensBase      facetError    = "fractionDigits cannot exceed base fractionDigits"
	errLengthRequiresBaseMinLength    facetError    = "length requires an inherited minLength with the same value"
	errLengthRequiresBaseMaxLength    facetError    = "length requires an inherited maxLength with the same value"
	errLowerBoundLoosensBase          facetError    = "lower ordered facet cannot loosen base restriction"
	errUpperBoundLoosensBase          facetError    = "upper ordered facet cannot loosen base restriction"
	errFixedWhitespaceChanges         facetError    = "fixed whiteSpace facet cannot change"
	errFixedCardinalityChanges        facetError    = "fixed cardinality facet cannot change"
	errFixedOrderedChanges            facetError    = "fixed ordered facet cannot change"
	errBoundKindsConflict             facetError    = "inclusive and exclusive bounds cannot both be present"
	errTotalDigitsPositive            facetError    = "totalDigits must be positive"
	errFacetCardinality               facetError    = "facet cardinality relationship is invalid"
	errOrderedAtomicRequired          facetError    = "ordered facets require an ordered atomic type"
	errAtomicDecimalRequired          facetError    = "digit facets require atomic decimal type"
	errLengthCapableRequired          facetError    = "length facets require a length-capable type"
	errUnionLengthForbidden           facetError    = "length facets are not valid on union types"
	errInvalidOrderedBounds           facetError    = "ordered facet bounds are invalid"
)
