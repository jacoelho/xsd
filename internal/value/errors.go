package value

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/xsderrors"
)

// ErrMetadata reports a malformed or incomplete sealed value program.
var ErrMetadata = errors.New("value program metadata is invalid")

// ErrLimit reports a bounded value-program construction or evaluation limit.
var ErrLimit = errors.New("value program limit exceeded")

// ErrPatternLimit reports that one value exhausted its pattern-matching work
// budget (EvaluationLimits.PatternWork). It wraps ErrLimit, so generic limit
// handling still classifies it.
var ErrPatternLimit = fmt.Errorf("pattern match work limit exceeded: %w", ErrLimit)

// ErrStorageLimit reports that the retained storage of completed types
// exceeded BuilderOptions.MaxStorageBytes. It wraps ErrLimit.
var ErrStorageLimit = fmt.Errorf("value program storage limit exceeded: %w", ErrLimit)

// ErrDepthLimit reports that the dependency depth of a type reached
// BuilderOptions.MaxDepth. It wraps ErrLimit.
var ErrDepthLimit = fmt.Errorf("value type dependency depth limit exceeded: %w", ErrLimit)

// ErrPatternTotalLimit reports that the caller-owned PatternAccount shared
// across evaluations was exhausted. It wraps ErrLimit and is distinct from
// ErrPatternLimit.
var ErrPatternTotalLimit = fmt.Errorf("aggregate pattern match work limit exceeded: %w", ErrLimit)

// ErrFacet classifies a value that fails an effective facet. The concrete
// error text remains available for diagnostics.
var ErrFacet = errors.New("value facet failed")

type facetError string

func (e facetError) Error() string { return string(e) }

func (facetError) Unwrap() error { return ErrFacet }

// Raw numeric rejection can be speculative inside a successful union. Keep its
// marker unwrapped; ErrFacet classification is added at the terminal boundary.
type rawBoundError string

func (e rawBoundError) Error() string { return string(e) }

// lexicalError rejects a value outside the lexical space of its type or
// beyond a checked representation limit. It wraps no sentinel, so errors.Is
// matches none of ErrFacet, ErrLimit and ErrMetadata.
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

const msgTypeMetadata = "type %d: %w"

// Effective facets and restrictions retain ErrFacet classification.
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

func enumerationDiagnostic[T byteText](lexical T, literals []enumerationLiteral) string {
	var message strings.Builder
	message.WriteString("value ")
	message.WriteString(diagnostictext.Quote(lexical))
	message.WriteString(" is not one of ")
	writeEnumerationLiterals(&message, literals)
	return message.String()
}

type valueDiagnosticError struct {
	cause   error
	message string
}

func (e *valueDiagnosticError) Error() string { return e.message }
func (e *valueDiagnosticError) Unwrap() error { return e.cause }

func (e *valueDiagnosticError) Is(target error) bool {
	_, rawBound := e.cause.(rawBoundError)
	return target == ErrFacet && rawBound
}

// describeValueFailure runs only after a complete value has failed. A rejected
// union member can still lead to successful validation, so a speculative check
// returns a constant or package-level error: it formats no diagnostic context
// and allocates nothing.
// It receives no resolver or work budget, so enrichment cannot replay
// QName/NOTATION resolution or reset evaluation work. A union's own facet
// failure is described only when a member was selected; a failed list item is
// described through the list and its item type, never through a discarded
// partial item. Enumeration failures list the literals of the type's
// enumeration, and pattern failures describe every group rather than
// rematching to guess which one failed.
func describeValueFailure[T byteText](program *Program, id TypeID, lexical T, parsed *parsedValue, cause error) error {
	t, ok := program.typeDef(id)
	if !ok {
		return cause
	}
	return describeTypeValueFailure(program, id, t, lexical, parsed, cause)
}

// describeTypeValueFailure describes a failure of lexical as a value of id
// whose facets were those of t. A type SealKeeping did not keep fails with
// ErrMetadata whatever evaluation reached before its type lookup, such as the
// work charge.
func describeTypeValueFailure[T byteText](program *Program, id TypeID, t *typeDef, lexical T, parsed *parsedValue, cause error) error {
	if t.variety == varietyDiscarded {
		return ErrMetadata
	}
	if errors.Is(cause, ErrLimit) || errors.Is(cause, ErrMetadata) || xsderrors.IsUnsupported(cause) {
		return cause
	}
	var message string
	switch {
	case t.variety == Union && (parsed == nil || parsed.typeID != id):
		message = unionDiagnostic(program, t, lexical)
	case failedListItem(t, parsed, cause):
		message = fmt.Sprintf("value %s is not a valid list of %s: %s", diagnostictext.Quote(lexical), diagnosticTypeDescription(program, t.listItem, 0), cause.Error())
	default:
		message = facetDiagnostic(t, lexical, parsed, cause)
	}
	if message == "" {
		message = lexicalValueDiagnostic(program, id, lexical, cause)
	}
	return &valueDiagnosticError{message: message, cause: cause}
}

func failedListItem(t *typeDef, parsed *parsedValue, cause error) bool {
	if t.variety != List || parsed != nil && parsed.isList {
		return false
	}
	return parsed != nil || t.facets.raw != rawPlanNMTokens || !errors.Is(cause, errLengthFacet)
}

func lexicalValueDiagnostic[T byteText](program *Program, id TypeID, lexical T, cause error) string {
	return fmt.Sprintf("value %s is not valid for %s: %s", diagnostictext.Quote(lexical), diagnosticTypeName(program, id), cause.Error())
}

func diagnosticTypeName(program *Program, id TypeID) string {
	if name, ok := BuiltinTypeName(id); ok {
		return "xs:" + name
	}
	t, ok := program.typeDef(id)
	if !ok {
		return "the declared type"
	}
	if t.variety == Union {
		return "a union member type"
	}
	if t.variety == List {
		return "a list type"
	}
	// An atomic restriction names its nearest built-in ancestor (xs:int, not
	// the xs:integer lexical family); user QNames are not program vocabulary.
	// Admission completes bases first, so the walk ends within len(types).
	for range len(program.types) + 1 {
		if name, ok := BuiltinTypeName(t.base); ok {
			return "xs:" + name
		}
		next, ok := program.typeDef(t.base)
		if !ok {
			break
		}
		t = next
	}
	// A base-less atomic type names its lexical family.
	builtin := BuiltinType(t.primitive)
	switch t.builtin {
	case builtinIntegerLexical:
		builtin = builtinInteger
	case builtinNameLexical:
		builtin = builtinName
	case builtinNCNameLexical:
		builtin = builtinNCName
	case builtinNMTOKENLexical:
		builtin = builtinNMTOKEN
	case builtinLanguageLexical:
		builtin = builtinLanguage
	case builtinEntity:
		builtin = builtinENTITY
	case builtinNoLexical:
	}
	name, _ := BuiltinTypeName(builtin)
	return "xs:" + name
}

func unionDiagnostic[T byteText](program *Program, t *typeDef, lexical T) string {
	var message strings.Builder
	message.WriteString("value ")
	message.WriteString(diagnostictext.Quote(lexical))
	message.WriteString(" does not match any union member; expected one of ")
	diagnostictext.WriteList(&message, len(t.union), func(index int) string {
		return diagnosticTypeDescription(program, t.union[index], 0)
	})
	return message.String()
}

// facetDiagnostic describes the facet of t that cause names. A value rejected
// from borrowed text has no parsed form: its facets were checked on normal,
// the form validateAtomicBytesFast derives, and lexical is only quoted.
func facetDiagnostic[T byteText](t *typeDef, lexical T, parsed *parsedValue, cause error) string {
	var normal []byte
	if parsed == nil {
		normal = trimCollapsedBytes(t.whitespace, []byte(lexical))
	}
	switch {
	case errors.Is(cause, errEnumerationFacet):
		if group := t.facets.enumeration; group != nil {
			return enumerationDiagnostic(lexical, group.literals)
		}
	case errors.Is(cause, errLengthFacet):
		return lengthDiagnostic(t, lexical, normal, parsed)
	case errors.Is(cause, errDigitFacet):
		return digitDiagnostic(&t.facets, lexical, normal, parsed)
	case errors.Is(cause, errPatternFacet):
		return "value " + diagnostictext.Quote(lexical) + " does not satisfy pattern groups " + diagnosticPatternGroups(t.facets.patterns)
	case errors.Is(cause, errMinInclusiveFacet):
		if bound := effectiveDecimalBound(t.facets.lower); bound != nil {
			return boundDiagnostic(t, lexical, "minInclusive", bound)
		}
	case errors.Is(cause, errMaxInclusiveFacet):
		if bound := effectiveDecimalBound(t.facets.upper); bound != nil {
			return boundDiagnostic(t, lexical, "maxInclusive", bound)
		}
	case errors.Is(cause, errLowerBoundFacet), errors.Is(cause, errUpperBoundFacet):
		if parsed != nil {
			return failedOrderedBoundDiagnostic(t, lexical, parsed)
		}
	}
	return ""
}

func digitDiagnostic[T byteText](f *facetProgram, lexical T, normal []byte, parsed *parsedValue) string {
	total, fraction, ok := diagnosticDigits(normal, parsed)
	if !ok {
		return ""
	}
	if f.totalDigits.Present && total > f.totalDigits.Value {
		return fmt.Sprintf("value %s has %d total digits; totalDigits permits at most %d", diagnostictext.Quote(lexical), total, f.totalDigits.Value)
	}
	return fmt.Sprintf("value %s has %d fractional digits; fractionDigits permits at most %d", diagnostictext.Quote(lexical), fraction, f.fractionDigits.Value)
}

// diagnosticDigits returns the digit counts of a decimal: those of parsed, or
// of the normal form of a value rejected from borrowed text.
func diagnosticDigits(normal []byte, parsed *parsedValue) (total, fraction uint32, ok bool) {
	if parsed != nil {
		return parsed.atom.decimal.totalDigits, parsed.atom.decimal.fractionDigits, true
	}
	scan, err := scanDecimalText(normal)
	if err != nil {
		return 0, 0, false
	}
	total, fraction, err = significantDecimalDigits(normal, scan).counts(scan)
	return total, fraction, err == nil
}

func lengthDiagnostic[T byteText](t *typeDef, lexical T, normal []byte, parsed *parsedValue) string {
	count, unit := diagnosticLength(t, normal, parsed)
	if count == 1 {
		unit = strings.TrimSuffix(unit, "s")
	}
	f := &t.facets
	relation, expected := "exactly", f.length.Value
	if !f.length.Present {
		if f.minLength.Present && count < uint64(f.minLength.Value) {
			relation, expected = "at least", f.minLength.Value
		} else {
			relation, expected = "at most", f.maxLength.Value
		}
	}
	return fmt.Sprintf("value %s has length %d %s; expected %s %d", diagnostictext.Quote(lexical), count, unit, relation, expected)
}

const (
	diagnosticLengthItems      = "items"
	diagnosticLengthCharacters = "characters"
)

// diagnosticLength returns the length the facets of t measure: that of
// parsed, or of the normal form of a value rejected from borrowed text.
func diagnosticLength(t *typeDef, normal []byte, parsed *parsedValue) (uint64, string) {
	if t.variety == List {
		if parsed != nil {
			return uint64(parsed.count), diagnosticLengthItems
		}
		return uint64(lex.XMLFieldCount(string(normal))), diagnosticLengthItems //nolint:gosec // A field count is non-negative.
	}
	if parsed != nil {
		unit := diagnosticLengthCharacters
		if t.primitive == PrimitiveHexBinary || t.primitive == PrimitiveBase64Binary {
			unit = "bytes"
		}
		return uint64(parsed.atom.lexical.length), unit
	}
	var count uint64
	for range string(normal) {
		count++
	}
	return count, diagnosticLengthCharacters
}

func diagnosticPatternGroups(groups [][]*Pattern) string {
	var message strings.Builder
	remaining := diagnostictext.MaxAlternatives
	for i, group := range groups {
		if remaining == 0 {
			message.WriteString(" and ...")
			break
		}
		if i != 0 {
			message.WriteString(" and ")
		}
		remaining = appendDiagnosticPatternGroup(&message, group, remaining)
	}
	return message.String()
}

func appendDiagnosticPatternGroup(message *strings.Builder, group []*Pattern, remaining int) int {
	message.WriteByte('[')
	for i, pattern := range group {
		if remaining == 0 {
			message.WriteString(", ...")
			break
		}
		if i != 0 {
			message.WriteString(" or ")
		}
		message.WriteString(diagnostictext.Quote(pattern.Source()))
		remaining--
	}
	message.WriteByte(']')
	return remaining
}

func diagnosticTypeDescription(program *Program, id TypeID, depth int) string {
	name := diagnosticTypeName(program, id)
	if id < BuiltinTypeCount {
		return name
	}
	if depth == 3 {
		return name + " (...)"
	}
	t, ok := program.typeDef(id)
	if !ok {
		return name
	}
	if t.variety == List {
		name = "list of " + diagnosticTypeDescription(program, t.listItem, depth+1)
	}
	rules := diagnosticFacetRules(t.builtin, &t.facets)
	if len(rules) != 0 {
		return name + " (" + strings.Join(rules, "; ") + ")"
	}
	return name
}

func diagnosticCardinalityRules(f *facetProgram) []string {
	var rules []string
	if f.length.Present {
		rules = append(rules, fmt.Sprintf("length exactly %d", f.length.Value))
	}
	if f.minLength.Present {
		rules = append(rules, fmt.Sprintf("length at least %d", f.minLength.Value))
	}
	if f.maxLength.Present {
		rules = append(rules, fmt.Sprintf("length at most %d", f.maxLength.Value))
	}
	if f.totalDigits.Present {
		rules = append(rules, fmt.Sprintf("totalDigits at most %d", f.totalDigits.Value))
	}
	if f.fractionDigits.Present {
		rules = append(rules, fmt.Sprintf("fractionDigits at most %d", f.fractionDigits.Value))
	}
	return rules
}

func diagnosticFacetRules(builtin builtinKind, f *facetProgram) []string {
	rules := diagnosticCardinalityRules(f)
	if f.enumeration != nil {
		rules = append(rules, "enumeration "+diagnosticEnumeration(f.enumeration.literals))
	}
	if len(f.patterns) != 0 {
		rules = append(rules, "pattern groups "+diagnosticPatternGroups(f.patterns))
	}
	for _, side := range []struct {
		prefix string
		bounds []boundValue
	}{{minBoundPrefix, f.lower}, {maxBoundPrefix, f.upper}} {
		var truncated bool
		rules, truncated = appendDiagnosticBounds(rules, builtin, side.prefix, side.bounds)
		if truncated {
			return append(rules, "...")
		}
	}
	return rules
}

// minBoundPrefix and maxBoundPrefix begin the names of the lower and upper
// bound facets.
const (
	minBoundPrefix = "min"
	maxBoundPrefix = "max"
)

func diagnosticBoundName(prefix string, bound *boundValue) string {
	if bound.exclusive {
		return prefix + "Exclusive"
	}
	return prefix + "Inclusive"
}

func appendDiagnosticBounds(rules []string, builtin builtinKind, prefix string, bounds []boundValue) ([]string, bool) {
	for i := range bounds {
		if len(rules) == diagnostictext.MaxAlternatives {
			return rules, true
		}
		bound := &bounds[i]
		rules = append(rules, diagnosticBoundName(prefix, bound)+" "+diagnosticBoundValue(builtin, &bound.value))
	}
	return rules, false
}

func diagnosticEnumeration(literals []enumerationLiteral) string {
	var text strings.Builder
	writeEnumerationLiterals(&text, literals)
	return text.String()
}

func writeEnumerationLiterals(text *strings.Builder, literals []enumerationLiteral) {
	diagnostictext.WriteList(text, len(literals), func(index int) string {
		return diagnostictext.Quote(literals[index].canonical)
	})
}

// failedLowerBoundDiagnostic and failedOrderedBoundDiagnostic name the failed
// bound declared nearest the type. Inherited bounds are retained oldest first,
// so they are searched from the end.
func failedLowerBoundDiagnostic[T byteText](t *typeDef, lexical T, parsed *parsedValue) string {
	for i := len(t.facets.lower) - 1; i >= 0; i-- {
		bound := &t.facets.lower[i]
		relation, ok := compareAtomic(&parsed.atom, &bound.value)
		if !ok || !orderedFacetLowerBoundAccepts(bound.exclusive, relation) {
			return boundDiagnostic(t, lexical, diagnosticBoundName(minBoundPrefix, bound), bound)
		}
	}
	return ""
}

func failedOrderedBoundDiagnostic[T byteText](t *typeDef, lexical T, parsed *parsedValue) string {
	if message := failedLowerBoundDiagnostic(t, lexical, parsed); message != "" {
		return message
	}
	for i := len(t.facets.upper) - 1; i >= 0; i-- {
		bound := &t.facets.upper[i]
		relation, ok := compareAtomic(&parsed.atom, &bound.value)
		if !ok || !orderedFacetUpperBoundAccepts(bound.exclusive, relation) {
			return boundDiagnostic(t, lexical, diagnosticBoundName(maxBoundPrefix, bound), bound)
		}
	}
	return ""
}

func boundDiagnostic[T byteText](t *typeDef, lexical T, name string, bound *boundValue) string {
	return fmt.Sprintf("value %s does not satisfy %s %s", diagnostictext.Quote(lexical), name, diagnosticBoundValue(t.builtin, &bound.value))
}

// diagnosticBoundValue renders a bound in the canonical form of the
// restricted type, so integer-family bounds carry no fractional part.
func diagnosticBoundValue(builtin builtinKind, atom *atomicValue) string {
	switch atom.kind {
	case PrimitiveFloat, PrimitiveDouble:
		bits, _ := floatBits(atom.kind)
		return diagnostictext.Quote(formatFloatCanonical(atom.float, bits))
	case primitiveDate:
		return diagnostictext.Quote((dateValue{point: atom.temporal.instant, hasTZ: atom.temporal.hasTZ}).canonicalText())
	case PrimitiveDateTime:
		return diagnostictext.Quote(dateTimeValue(atom.temporal).canonicalText())
	case PrimitiveDuration:
		return diagnosticDuration(atom.duration)
	case PrimitiveString, PrimitiveBoolean, PrimitiveDecimal, primitiveTime,
		primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay,
		primitiveGMonth, PrimitiveHexBinary, PrimitiveBase64Binary,
		PrimitiveAnyURI, PrimitiveQName, PrimitiveNotation:
		return diagnostictext.Quote(atomicCanonical(builtin, atom, ""))
	}
	return "the declared bound"
}

func diagnosticDuration(duration durationValue) string {
	months, seconds := duration.coordinates()
	negative := duration.negativeFrac
	if strings.HasPrefix(months.text(), "-") {
		months, negative = months.neg(), true
	}
	if strings.HasPrefix(seconds.text(), "-") {
		seconds, negative = seconds.neg(), true
	}
	parts := make([]string, 0, 24)
	if negative {
		parts = append(parts, "-")
	}
	parts = append(parts, "P")
	parts, remainingSeconds := appendDiagnosticDurationDate(parts, months, seconds)
	if remainingSeconds != 0 || duration.frac != "" || len(parts) == 1 || negative && len(parts) == 2 {
		parts = appendDiagnosticDurationTime(parts, remainingSeconds, duration.frac)
	}
	return diagnostictext.QuoteParts(parts...)
}

func appendDiagnosticDurationDate(parts []string, months, seconds durationInteger) ([]string, int64) {
	years, remainingMonths := months.divFloor(12)
	days, remainingSeconds := seconds.divFloor(86400)
	if years.small != 0 || years.digits != "" {
		parts = append(parts, years.text(), "Y")
	}
	if remainingMonths != 0 {
		parts = append(parts, strconv.FormatInt(remainingMonths, 10), "M")
	}
	if days.small != 0 || days.digits != "" {
		parts = append(parts, days.text(), "D")
	}
	return parts, remainingSeconds
}

func appendDiagnosticDurationTime(parts []string, remainingSeconds int64, fraction string) []string {
	parts = append(parts, "T")
	if hours := remainingSeconds / 3600; hours != 0 {
		parts = append(parts, strconv.FormatInt(hours, 10), "H")
	}
	if minutes := remainingSeconds % 3600 / 60; minutes != 0 {
		parts = append(parts, strconv.FormatInt(minutes, 10), "M")
	}
	seconds := remainingSeconds % 60
	if seconds != 0 || fraction != "" || parts[len(parts)-1] == "T" {
		parts = append(parts, strconv.FormatInt(seconds, 10))
		if fraction != "" {
			parts = append(parts, ".", fraction)
		}
		parts = append(parts, "S")
	}
	return parts
}
