package schema

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

const (
	// maxUint32Text is the decimal text form of math.MaxUint32.
	maxUint32Text              = "4294967295"
	occurrenceUnboundedLexical = "unbounded"
)

// occurrenceScope is what the parent of a particle adds to the occurrence
// range of that particle's start tag (cos-all-limited).
type occurrenceScope uint8

const (
	occurrenceScopeParticle occurrenceScope = iota
	// occurrenceScopeAllGroup is an xs:all model group.
	occurrenceScopeAllGroup
	// occurrenceScopeAllMember is a particle of an xs:all model group.
	occurrenceScopeAllMember
	// occurrenceScopeModelGroupReference is an xs:group start tag, whose
	// range is the referenced group's: completeReference decides it once
	// that group resolves.
	occurrenceScopeModelGroupReference
)

const (
	allGroupOccurrenceMessage  = "xs:all occurrence must be zero or one"
	allMemberOccurrenceMessage = "xs:all particles cannot repeat"
)

// occurrenceAdmission is the only owner of the minOccurs and maxOccurs of one
// particle start tag. admitAttribute decides what one attribute decides alone,
// where it is written: its lexical form and the xs:all range of its scope.
// complete decides the rest once every attribute is admitted: the defaults,
// minOccurs not above maxOccurs, and then the uint32 and MaxFiniteOccurs caps.
// A cap is decided last because it refuses a count the schema may still be
// valid with, so it never stands in for a rule that rejects the count whatever
// its magnitude. The zero value admits a particle outside xs:all under the
// uint32 cap alone. A model group reference defers the whole of that order
// to completeReference, since its xs:all range depends on the group it names.
type occurrenceAdmission struct {
	min    occurrenceCount
	max    maxOccursValue
	limit  uint64
	scope  occurrenceScope
	hasMin bool
	hasMax bool
}

// newOccurrenceAdmission returns the admission of the start tag of element,
// a child of parent, whose finite maxOccurs is capped by limit; a zero limit
// caps it at uint32 alone.
func newOccurrenceAdmission(element, parent xml.Name, limit uint64) occurrenceAdmission {
	scope := occurrenceScopeParticle
	switch {
	case isXSDName(element, vocab.XSDElemAll):
		scope = occurrenceScopeAllGroup
	case isXSDName(element, vocab.XSDElemGroup):
		scope = occurrenceScopeModelGroupReference
	case isXSDName(parent, vocab.XSDElemAll):
		scope = occurrenceScopeAllMember
	}
	return occurrenceAdmission{limit: limit, scope: scope}
}

// admitAttribute admits value, the value of attr, minOccurs or maxOccurs.
func (a *occurrenceAdmission) admitAttribute(attr, value string) error {
	switch attr {
	case vocab.XSDAttrMinOccurs:
		return a.admitMin(value)
	case vocab.XSDAttrMaxOccurs:
		return a.admitMax(value)
	}
	return xsderrors.InternalInvariant("occurrence admission of attribute "+diagnostictext.Quote(attr), nil)
}

func (a *occurrenceAdmission) admitMin(value string) error {
	minimum, err := parseMinOccursLexical(value)
	if err != nil {
		return err
	}
	a.min, a.hasMin = minimum, true
	if !a.scope.admitsMin(minimum.value) {
		return a.scope.rangeError()
	}
	return nil
}

func (a *occurrenceAdmission) admitMax(value string) error {
	lexical, err := parseMaxOccursLexical(value)
	if err != nil {
		return err
	}
	a.max, a.hasMax = lexical, true
	if !a.scope.admitsMax(lexical) {
		return a.scope.rangeError()
	}
	return nil
}

func (s occurrenceScope) admitsMin(minimum uint64) bool {
	if s == occurrenceScopeAllGroup {
		return allGroupMinAdmitted(minimum)
	}
	return s != occurrenceScopeAllMember || minimum <= 1
}

func (s occurrenceScope) admitsMax(maximum maxOccursValue) bool {
	if s == occurrenceScopeAllGroup {
		return allGroupMaxAdmitted(maximum)
	}
	return s != occurrenceScopeAllMember || !maximum.repeats()
}

// rangeError is the error of a count outside the xs:all range of s. Range
// checks run on every particle start tag; building the error here keeps the
// checks within the inlining budget.
func (s occurrenceScope) rangeError() error {
	if s == occurrenceScopeAllGroup {
		return xsderrors.New(xsderrors.CodeSchemaOccurrence, allGroupOccurrenceMessage, nil)
	}
	return xsderrors.New(xsderrors.CodeSchemaOccurrence, allMemberOccurrenceMessage, nil)
}

// deferred reports whether the start tag leaves its occurrence to
// completeReference.
func (a *occurrenceAdmission) deferred() bool {
	return a.scope == occurrenceScopeModelGroupReference
}

// referencesNothing reports whether a model group reference has maxOccurs 0,
// or the error that refuses its occurrence. Such a reference is no particle
// and names no term (§3.9.2), so its occurrence is decided without resolving
// the group.
func (a *occurrenceAdmission) referencesNothing() (bool, error) {
	if !a.hasMax || a.max.unbounded || a.max.count.value != 0 {
		return false, nil
	}
	_, err := a.complete()
	return err == nil, err
}

// completeReference returns the occurrence of a model group reference to a
// group of kind, in the order of a start tag that names its compositor: the
// xs:all range of minOccurs and of maxOccurs, and then complete.
func (a *occurrenceAdmission) completeReference(kind modelKind) (occurrence, error) {
	if kind == modelAll {
		all := occurrenceScopeAllGroup
		if a.hasMin && !all.admitsMin(a.min.value) || a.hasMax && !all.admitsMax(a.max) {
			return occurrence{}, all.rangeError()
		}
	}
	return a.complete()
}

// complete returns the admitted occurrence, with minOccurs and maxOccurs
// defaulting to one.
func (a *occurrenceAdmission) complete() (occurrence, error) {
	minimum := occurrenceCount{value: 1}
	if a.hasMin {
		minimum = a.min
	}
	maximum := maxOccursValue{count: occurrenceCount{value: 1}}
	if a.hasMax {
		maximum = a.max
	}
	if !maximum.unbounded && maximum.count.less(minimum) {
		return occurrence{}, xsderrors.New(xsderrors.CodeSchemaOccurrence, "maxOccurs is less than minOccurs", nil)
	}
	if minimum.value > maxUint32Value {
		return occurrence{}, xsderrors.New(xsderrors.CodeSchemaLimit, "minOccurs exceeds uint32 limit", nil)
	}
	if maximum.unbounded {
		return occurrence{Min: uint32(minimum.value), Unbounded: true}, nil // #nosec G115 -- checked against the uint32 cap above.
	}
	if maxOccursLimitExceeded(maximum.count.value, a.limit) {
		return occurrence{}, xsderrors.New(xsderrors.CodeSchemaLimit, maxOccursLimitMessage(a.limit), nil)
	}
	return occurrence{Min: uint32(minimum.value), Max: uint32(maximum.count.value)}, nil // #nosec G115 -- checked against the uint32 caps above.
}

// parseMinOccursLexical parses the lexical form of minOccurs.
func parseMinOccursLexical(value string) (occurrenceCount, error) {
	count, err := parseOccurrenceCount(lex.TrimXMLWhitespaceString(value))
	if err != nil {
		return occurrenceCount{}, xsderrors.New(xsderrors.CodeSchemaOccurrence, "invalid minOccurs "+diagnostictext.Quote(value), nil)
	}
	return count, nil
}

// occurrenceCount is a finite occurrence count as written. value is exact
// through uint32; above it value only signals the overflow
// (parseSchemaNonNegativeInteger) and less compares the decimal digits of
// text, the count's trimmed lexical form, so counts of any magnitude compare
// exactly.
type occurrenceCount struct {
	text  string
	value uint64
}

func parseOccurrenceCount(trimmed string) (occurrenceCount, error) {
	value, err := parseSchemaNonNegativeInteger(trimmed)
	return occurrenceCount{text: trimmed, value: value}, err
}

// less reports whether c is a smaller count than d.
func (c occurrenceCount) less(d occurrenceCount) bool {
	if c.value <= maxUint32Value || d.value <= maxUint32Value {
		return c.value < d.value
	}
	return c.digitsLess(d)
}

// digitsLess compares the decimal digits of c and d, without sign or leading
// zeros. It is apart from less so that counts within uint32 compare without a
// call.
func (c occurrenceCount) digitsLess(d occurrenceCount) bool {
	cd := strings.TrimLeft(strings.TrimPrefix(c.text, "+"), "0")
	dd := strings.TrimLeft(strings.TrimPrefix(d.text, "+"), "0")
	if len(cd) != len(dd) {
		return len(cd) < len(dd)
	}
	return cd < dd
}

// maxOccursValue is a maximum occurrence: unbounded, or a count.
type maxOccursValue struct {
	count     occurrenceCount
	unbounded bool
}

// parseMaxOccursLexical parses the lexical form of maxOccurs.
func parseMaxOccursLexical(value string) (maxOccursValue, error) {
	trimmed := lex.TrimXMLWhitespaceString(value)
	if trimmed == occurrenceUnboundedLexical {
		return maxOccursValue{unbounded: true}, nil
	}
	count, err := parseOccurrenceCount(trimmed)
	if err != nil {
		return maxOccursValue{}, xsderrors.New(xsderrors.CodeSchemaOccurrence, "invalid maxOccurs "+diagnostictext.Quote(value), nil)
	}
	return maxOccursValue{count: count}, nil
}

func (m maxOccursValue) repeats() bool {
	return m.unbounded || m.count.value > 1
}

func allGroupMinAdmitted(minimum uint64) bool {
	return minimum <= 1
}

func allGroupMaxAdmitted(maximum maxOccursValue) bool {
	return !maximum.unbounded && maximum.count.value == 1
}

func maxOccursLimitExceeded(number, limit uint64) bool {
	limitCap := maxUint32Value
	if limit != 0 && limit < limitCap {
		limitCap = limit
	}
	return number > limitCap
}

func maxOccursLimitMessage(limit uint64) string {
	if limit != 0 && limit < maxUint32Value {
		return "maxOccurs exceeds " + optionMaxFiniteOccurs + "=" + strconv.FormatUint(limit, 10)
	}
	return "maxOccurs exceeds uint32 limit"
}
