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

type valueDiagnosticError struct {
	cause   error
	message string
}

func (e *valueDiagnosticError) Error() string { return e.message }

func (e *valueDiagnosticError) Unwrap() error { return e.cause }

func enumerationDiagnostic[T byteText](lexical T, group *enumerationGroup) string {
	var message strings.Builder
	message.WriteString("value ")
	message.WriteString(diagnostictext.Quote(lexical))
	message.WriteString(" is not one of ")
	writeEnumerationLiterals(&message, group)
	return message.String()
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
	if t.variety == Union && (parsed == nil || parsed.typeID != id) {
		message = unionDiagnostic(program, t, lexical)
	} else {
		var err error
		if message, err = selectedTypeFailureMessage(program, t, lexical, parsed, cause); err != nil {
			return err
		}
	}
	if message == "" {
		message = lexicalValueDiagnostic(program, id, lexical, cause)
	}
	return &valueDiagnosticError{message: message, cause: cause}
}

// selectedTypeFailureMessage describes the list item or facet of t that cause
// names, and returns "" for a failure that is neither.
func selectedTypeFailureMessage[T byteText](program *Program, t *typeDef, lexical T, parsed *parsedValue, cause error) (string, error) {
	switch {
	case failedListItem(t, parsed, cause):
		return fmt.Sprintf("value %s is not a valid list of %s: %s", diagnostictext.Quote(lexical), diagnosticTypeDescription(program, t.listItem, 0), cause.Error()), nil
	default:
		return facetDiagnostic(t, lexical, parsed, cause)
	}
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
	t := program.recordedTypeDef(id)
	if t.variety == Union {
		return "a union member type"
	}
	if t.variety == List {
		return "a list type"
	}
	// An atomic restriction names its nearest built-in ancestor (xs:int, not
	// the xs:integer lexical family); user QNames are not program vocabulary.
	// Complete commits a base before the types that restrict it and
	// SealKeeping keeps the base of every kept type, so the walk reaches a
	// builtin.
	for {
		if name, ok := BuiltinTypeName(t.base); ok {
			return "xs:" + name
		}
		t = program.recordedTypeDef(t.base)
	}
}

func unionDiagnostic[T byteText](program *Program, t *typeDef, lexical T) string {
	var message strings.Builder
	message.WriteString("value ")
	message.WriteString(diagnostictext.Quote(lexical))
	message.WriteString(" does not match any union member; expected one of ")
	diagnostictext.WriteList(&message, len(t.union), false, func(index int) string {
		return diagnosticTypeDescription(program, t.union[index], 0)
	})
	return message.String()
}

// facetDiagnostic describes the facet of t that cause names, and returns ""
// when cause names no facet. A value rejected from borrowed text has no parsed
// form: its facets were checked on normal, the form validateAtomicBytesFast
// derives, and lexical is only quoted. A facet failure of a facet t lacks is a
// corrupt program, ErrMetadata.
func facetDiagnostic[T byteText](t *typeDef, lexical T, parsed *parsedValue, cause error) (string, error) {
	named, held := heldFacetFailure(&t.facets, cause)
	if !named {
		return "", nil
	}
	if !held {
		return "", fmt.Errorf("%w: %s of a type without that facet", ErrMetadata, cause.Error())
	}
	var normal []byte
	if parsed == nil {
		normal = trimCollapsedBytes(t.whitespace, []byte(lexical))
	}
	switch {
	case errors.Is(cause, errEnumerationFacet):
		return enumerationDiagnostic(lexical, t.facets.enumeration), nil
	case errors.Is(cause, errLengthFacet):
		return lengthDiagnostic(t, lexical, normal, parsed), nil
	case errors.Is(cause, errDigitFacet):
		return digitDiagnostic(t, lexical, parsed)
	case errors.Is(cause, errPatternFacet):
		return "value " + diagnostictext.Quote(lexical) + " does not satisfy pattern groups " + diagnosticPatternGroups(t.facets.patterns), nil
	case errors.Is(cause, errLowerBoundFacet):
		bound := t.facets.lower.effective
		return boundDiagnostic(t, lexical, diagnosticBoundName(minBoundPrefix, bound), bound), nil
	default:
		bound := t.facets.upper.effective
		return boundDiagnostic(t, lexical, diagnosticBoundName(maxBoundPrefix, bound), bound), nil
	}
}

// heldFacetFailure reports whether cause names the failure of a facet, and
// whether f holds that facet.
func heldFacetFailure(f *facetProgram, cause error) (named, held bool) {
	switch {
	case errors.Is(cause, errEnumerationFacet):
		return true, f.enumeration != nil
	case errors.Is(cause, errLengthFacet):
		return true, f.length.Present || f.minLength.Present || f.maxLength.Present
	case errors.Is(cause, errDigitFacet):
		return true, f.totalDigits.Present || f.fractionDigits.Present
	case errors.Is(cause, errPatternFacet):
		return true, f.patterns != nil
	case errors.Is(cause, errLowerBoundFacet):
		return true, f.lower.effective != nil
	case errors.Is(cause, errUpperBoundFacet):
		return true, f.upper.effective != nil
	}
	return false, false
}

func digitDiagnostic[T byteText](t *typeDef, lexical T, parsed *parsedValue) (string, error) {
	total, fraction, err := diagnosticDigits(t, lexical, parsed)
	if err != nil {
		return "", err
	}
	f := &t.facets
	if f.totalDigits.Present && total > f.totalDigits.Value {
		return fmt.Sprintf("value %s has %d total digits; totalDigits permits at most %d", diagnostictext.Quote(lexical), total, f.totalDigits.Value), nil
	}
	return fmt.Sprintf("value %s has %d fractional digits; fractionDigits permits at most %d", diagnostictext.Quote(lexical), fraction, f.fractionDigits.Value), nil
}

// diagnosticDigits returns the digit counts of a decimal: those of parsed, or
// of the normal form of a value rejected from borrowed text. The borrowed
// check counted the digits of that form before it rejected the value, so a
// form that does not count again is a corrupt program, ErrMetadata.
func diagnosticDigits[T byteText](t *typeDef, lexical T, parsed *parsedValue) (total, fraction uint32, err error) {
	if parsed != nil {
		return parsed.atom.decimal.totalDigits, parsed.atom.decimal.fractionDigits, nil
	}
	normal := trimCollapsedBytes(t.whitespace, []byte(lexical))
	scan, err := scanDecimalText(normal)
	if err == nil {
		total, fraction, err = significantDecimalDigits(normal, scan).counts(scan)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("%w: digits of a decimal the borrowed check counted: %w", ErrMetadata, err)
	}
	return total, fraction, nil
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
		if t.primitive == primitiveHexBinary || t.primitive == primitiveBase64Binary {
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

// diagnosticPatternGroups lists the groups ending at last, each a disjunction
// of its patterns, showing at most diagnostictext.MaxAlternatives patterns
// over all of them.
func diagnosticPatternGroups(last *patternGroup) string {
	var message strings.Builder
	remaining := diagnostictext.MaxAlternatives
	for group := range last.baseFirst() {
		if message.Len() != 0 {
			message.WriteString(" and ")
		}
		if remaining == 0 {
			message.WriteString(diagnostictext.Omitted)
			break
		}
		remaining -= diagnostictext.WriteDisjunction(&message, len(group), remaining, func(index int) string {
			return diagnostictext.Quote(group[index].Source())
		})
	}
	return message.String()
}

func diagnosticTypeDescription(program *Program, id TypeID, depth int) string {
	name := diagnosticTypeName(program, id)
	if id < BuiltinTypeCount {
		return name
	}
	if depth == 3 {
		return name + " (" + diagnostictext.Omitted + ")"
	}
	t := program.recordedTypeDef(id)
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

// diagnosticFacetRules lists every facet of f. A type holds at most nine
// facet rules, each bounded by its own writer, so the list needs no cap.
func diagnosticFacetRules(builtin builtinKind, f *facetProgram) []string {
	rules := diagnosticCardinalityRules(f)
	if f.enumeration != nil {
		rules = append(rules, "enumeration "+diagnosticEnumeration(f.enumeration))
	}
	if f.patterns != nil {
		rules = append(rules, "pattern groups "+diagnosticPatternGroups(f.patterns))
	}
	for _, side := range []struct {
		bound  *boundValue
		prefix string
	}{{f.lower.effective, minBoundPrefix}, {f.upper.effective, maxBoundPrefix}} {
		if side.bound == nil {
			continue
		}
		rules = append(rules, diagnosticBoundName(side.prefix, side.bound)+" "+diagnosticBoundValue(builtin, &side.bound.value))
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

func diagnosticEnumeration(group *enumerationGroup) string {
	var text strings.Builder
	writeEnumerationLiterals(&text, group)
	return text.String()
}

func writeEnumerationLiterals(text *strings.Builder, group *enumerationGroup) {
	diagnostictext.WriteList(text, len(group.literals), false, func(index int) string {
		return group.namespaces.quoteLiteral(group.literals[index].canonical)
	})
}

func boundDiagnostic[T byteText](t *typeDef, lexical T, name string, bound *boundValue) string {
	return fmt.Sprintf("value %s does not satisfy %s %s", diagnostictext.Quote(lexical), name, diagnosticBoundValue(t.builtin, &bound.value))
}

// diagnosticBoundValue renders a bound in the canonical form of the
// restricted type, so integer-family bounds carry no fractional part.
func diagnosticBoundValue(builtin builtinKind, atom *atomicValue) string {
	switch atom.kind {
	case primitiveFloat:
		return diagnostictext.Quote(formatFloatCanonical(atom.float, 32))
	case primitiveDouble:
		return diagnostictext.Quote(formatFloatCanonical(atom.float, 64))
	case primitiveDate:
		return diagnostictext.Quote((dateValue{point: atom.temporal.instant, hasTZ: atom.temporal.hasTZ}).canonicalText())
	case primitiveDateTime:
		return diagnostictext.Quote(dateTimeValue(atom.temporal).canonicalText())
	case primitiveDuration:
		return diagnosticDuration(atom.duration)
	case primitiveString, primitiveBoolean, primitiveDecimal, primitiveTime,
		primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay,
		primitiveGMonth, primitiveHexBinary, primitiveBase64Binary,
		primitiveAnyURI, primitiveQName, primitiveNotation:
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
