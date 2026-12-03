package value

import (
	"errors"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

// Value is one validated value-space result. Its typed payload remains
// private so callers cannot construct a value that bypasses parsing or facets.
type Value struct {
	// namespaces holds the namespace names of the QName and NOTATION items
	// of a list when canonical or identity was requested; canonical and
	// identity then write each such item by reference (writeNameReference).
	// A QName or NOTATION atom with a namespace (valueNamespacedAtom) holds
	// its local name in identity and its namespace name in canonical. Either
	// way the value holds the names its resolver returned and copies none.
	namespaces *valueNamespace
	canonical  string
	// The immutable identity payload excludes framing until IdentityKey is used.
	identity string
	// projection holds the xs:ID projection followed by the xs:IDREF
	// projection; idsLength splits them. A list or union value can carry both.
	projection string
	facts      valueFacts
	typeID     TypeID
	idsLength  uint32
}

// NewUntypedValue constructs the lexical value used by mixed-content default
// and fixed constraints. It is deliberately outside validation: mixed text is
// not an XSD simple type, but it still needs the same immutable value carrier
// at the schema/validation boundary.
func NewUntypedValue(lexical string) Value {
	return Value{typeID: NoType, canonical: lexical}
}

type valueFlags uint8

const (
	valueList valueFlags = 1 << iota
	valueIDTyped
	valueQualifiedNames
	valueHasIdentity
	// valueNamespacedAtom marks a QName or NOTATION atom with a namespace
	// whose canonical or identity was requested, and valueAtomCanonical that
	// canonical was. valueListNamespaces marks a list with namespaces.
	valueNamespacedAtom
	valueAtomCanonical
	valueListNamespaces
)

// valueFacts holds three facts of a Value in one word: its valueFlags in the
// low byte, the primitive kind of its identity in the next, and above them
// the byte length IdentityTextBytes returns. Every validation call returns a
// Value by value, and one word here keeps a Value at 72 bytes on a 64-bit
// platform and its results in ten registers: with the namespaces pointer and
// these three as fields of their own, 80 bytes in twelve registers, those
// calls measured about a tenth slower (BenchmarkUnprojectedProbeOpposing).
// A length of maxIdentityTextBytes or more is held as maxIdentityTextBytes;
// the heap of a Go program is smaller.
type valueFacts uint64

const (
	valueFactsKindShift  = 8
	valueFactsTextShift  = 16
	maxIdentityTextBytes = 1<<48 - 1
	// valueIdentityShape is what two equal values agree on beside their
	// texts: being a list, being a QName or NOTATION atom with a namespace,
	// and the identity kind.
	valueIdentityShape = valueFacts(valueList|valueNamespacedAtom) | 0xff<<valueFactsKindShift
)

func (f valueFacts) has(flags valueFlags) bool { return f&valueFacts(flags) != 0 }

func (f valueFacts) with(flags valueFlags) valueFacts { return f | valueFacts(flags) }

func (f valueFacts) identityKind() primitiveKind {
	//nolint:gosec // the conversion keeps the byte that holds the kind.
	return primitiveKind(f >> valueFactsKindShift)
}

func (f valueFacts) identityTextBytes() int {
	// withIdentity holds at most maxIdentityTextBytes, which an int holds on
	// a 64-bit platform, and on a 32-bit one a length an int held.
	return int(f >> valueFactsTextShift)
}

// withIdentity returns f with an identity of kind whose canonical text is
// textBytes long.
func (f valueFacts) withIdentity(kind primitiveKind, textBytes int) valueFacts {
	//nolint:gosec // textBytes is a length, which is not negative.
	length := min(uint64(textBytes), maxIdentityTextBytes)
	return f | valueFacts(valueHasIdentity) | valueFacts(kind)<<valueFactsKindShift | valueFacts(length)<<valueFactsTextShift
}

// parsedValue is transient validation state. It is deliberately separate from
// Value: primitive payloads are needed while parsing and checking facets, but
// retaining the complete tagged payload in every published result made scalar
// and list values unnecessarily large.
//
// typeID keeps the requested type through list and union evaluation.
// Rejected: publishing the requested type ID only at the result entrypoint,
// because matched measurements regressed base64 enumeration construction while
// retained value sizes stayed unchanged. This does not reject other ways to
// remove redundant type transport.
//
// listKey is a list's enumeration key (enumerationKey), nil when no
// enumeration can accept the list, and namespaces the namespace names of the
// list's QName and NOTATION items (listNamespaces). The list builder owns
// both.
//
// The blank word is padding. evalAtomic clears a parsedValue for every atom,
// each item of a list included, and on arm64 the clear of a size that is a
// multiple of 16 bytes measured 6 to 9% slower for each list item than one 8
// bytes over a multiple (BenchmarkProgramListRetention, at 568 to 616
// bytes), so the size is held 8 bytes over one.
type parsedValue struct {
	canonical          string
	identity           string
	ids                string
	idrefs             string
	listKey            []byte
	namespaces         *valueNamespace
	atom               atomicValue
	_                  uint64
	canonicalTextBytes int
	typeID             TypeID
	count              uint32
	isList             bool
	listQualifiedNames bool
	identityReady      bool
}

// atomicValue is one primitive value; kind selects the field that holds it.
//
// The file that declares a primitive's value type owns that primitive's
// order, equality and enumeration key. compareAtomic, equalAtomic and
// appendAtomicEnumerationKey only dispatch on kind. Two values of an ordered
// primitive are equal exactly when its order ranks them equal, except
// durations (durationValue); floatValue states how NaN relates. String,
// boolean, hexBinary, base64Binary, anyURI, QName and NOTATION values have no
// order.
//
// A value type holds a value and representations of it, never a fact that
// only one schema relation reads. Such a fact belongs to the owner of that
// relation, as the day offset of an xs:time bound belongs to boundValue.
type atomicValue struct {
	expandedName atomName
	lexical      lexicalValue
	time         timeValue
	duration     durationValue
	temporal     temporalValue
	decimal      decimalValue
	g            gValue
	float        float64
	// namespaceID is the ExpandedName.NamespaceID the resolver gave the
	// namespace of expandedName.
	namespaceID uint32
	kind        primitiveKind
	boolean     bool
}

// atomName is the name of a QName or NOTATION atom.
type atomName struct {
	Namespace string
	Local     string
}

type lexicalValue struct {
	canonical string
	length    uint32
	// canonicalReady distinguishes compact base64 text from admitted lexical text.
	canonicalReady bool
}

// Type returns the type program ID that accepted the value.
func (v Value) Type() TypeID { return v.typeID }

// CanonicalText returns the canonical lexical projection when requested. It
// is empty for a value that holds a namespace name, which is a QName or
// NOTATION in a namespace or a list with one: no text free of a namespace
// context stands for such a value. DiagnosticText shows it, and Equal and
// IdentityKey compare it.
func (v Value) CanonicalText() string {
	if v.hasNamespaces() {
		return ""
	}
	return v.canonical
}

// hasNamespaces reports whether v holds a namespace name apart from its
// text.
func (v Value) hasNamespaces() bool {
	return v.facts.has(valueNamespacedAtom | valueListNamespaces)
}

// DiagnosticText returns the text of the value for diagnostictext.Quote: the
// canonical text, or, when the value has namespace names, a start longer than
// Quote reads of the text that writes every QName and NOTATION
// "{namespace}local", so that building it costs no more than a diagnostic
// shows.
func (v Value) DiagnosticText() string {
	if !v.hasNamespaces() {
		return v.canonical
	}
	return v.namedText()
}

// HasQualifiedNames reports whether the accepted value contains QName or NOTATION values.
func (v Value) HasQualifiedNames() bool { return v.facts.has(valueQualifiedNames) }

// HasIdentity reports whether the value-space identity projection was requested.
func (v Value) HasIdentity() bool { return v.facts.has(valueHasIdentity) }

// IdentityTextBytes returns the byte length of v's text when HasIdentity is
// true, and 0 otherwise: of its canonical text, or, for a value that holds a
// namespace name, of the text that writes a QName or NOTATION
// "{namespace}local". It counts each distinct namespace name of a list of
// QName or NOTATION items once, as IdentityKey holds it: an item whose
// namespace an earlier item has counts its local name alone.
func (v Value) IdentityTextBytes() int { return v.facts.identityTextBytes() }

// IdentityKey serializes the value-space identity projection when requested.
// The key holds each distinct namespace name of the value once.
func (v Value) IdentityKey() string {
	if !v.HasIdentity() {
		return ""
	}
	if v.hasNamespaces() {
		return v.namedIdentityKey()
	}
	if v.facts.has(valueList) {
		return framedListIdentityKey(v.identity)
	}
	return primitiveIdentityKey(v.facts.identityKind(), v.identity)
}

// IDs returns the space-separated xs:ID document-identity projection.
func (v Value) IDs() string { return v.projection[:v.idsLength] }

// IDRefs returns the space-separated xs:IDREF document-identity projection.
func (v Value) IDRefs() string { return v.projection[v.idsLength:] }

// CarriesDocumentIdentity reports whether v has an ID or IDREF projection or
// an ID-carrying type, the facts document identity records.
func (v Value) CarriesDocumentIdentity() bool {
	return v.projection != "" || v.facts.has(valueIDTyped)
}

// IDTyped reports whether the validating type carries xs:ID (I-016),
// independently of whether this value selected an ID member or item.
func (v Value) IDTyped() bool { return v.facts.has(valueIDTyped) }

// Equal compares values in their typed value space. It does not compare source
// lexical or canonical spellings.
func (v Value) Equal(other Value) bool {
	// A list has no identity kind and frames each item with the item's, so
	// empty lists of any item type are equal (I-017).
	if v.facts&other.facts&valueFacts(valueHasIdentity) == 0 || (v.facts^other.facts)&valueIdentityShape != 0 {
		return false
	}
	return v.identity == other.identity &&
		(v.facts&valueFacts(valueNamespacedAtom) == 0 || v.canonical == other.canonical) &&
		v.namespaces.equal(other.namespaces)
}

// Validate validates lexical against an immutable type program. lexical is
// UTF-8 XML 1.0 character data from a reader (internal/xmlstream); no entry of
// this package checks XML characters. limits bound this value evaluation;
// every field must be positive. Returned canonical or identity projections may
// retain lexical.
func (p *Program) Validate(id TypeID, lexical string, resolver Resolver, needs Needs, limits EvaluationLimits, scratch *Scratch) (Value, error) {
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return Value{}, err
	}
	return p.validateValueWithBudget(id, lexical, &evaluationRequest{
		resolver: resolver, needs: needs, scratch: scratch, budget: &budget,
	})
}

// ValidateBytes is Validate for borrowed text. The input is borrowed for the
// call and is never retained by the result or program.
func (p *Program) ValidateBytes(id TypeID, lexical []byte, resolver Resolver, needs Needs, limits EvaluationLimits, scratch *Scratch) (Value, error) {
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return Value{}, err
	}
	return p.validateBorrowedBytes(id, lexical, resolver, needs, scratch, &budget)
}

// Validate parses one value against the completed portion of an incremental
// builder. It is intended for compiler constraints before SealKeeping;
// published callers use Program.Validate. Every call charges the builder's
// aggregate pattern account (BuilderOptions.MaxTotalPatternWork); the builder
// has no uncharged evaluation.
func (b *Builder) Validate(id TypeID, lexical string, resolver Resolver, needs Needs) (Value, error) {
	budget, err := b.literalBudget()
	if err != nil {
		return Value{}, err
	}
	return b.program.validateValueWithBudget(id, lexical, &evaluationRequest{
		resolver: resolver, needs: needs, scratch: b.scratch, budget: &budget,
	})
}

// AdmitEnumeration returns lexical as an enumeration literal of a restriction
// of base. It must be a value of base, every facet of base included, as an
// instance value is; resolver supplies its QName and NOTATION context. Each
// call is one top-level evaluation and charges the builder's aggregate pattern
// account, as Validate does. It also charges the storage of each namespace
// name of a QName or NOTATION in the literal that no literal admitted before
// had, which the builder keeps whether or not a restriction is completed with
// the literal, and fails with ErrStorageLimit when that storage is exceeded.
// resolver must identify every namespace it returns
// (ExpandedName.NamespaceID); a literal with a namespace it does not fails
// with ErrMetadata.
func (b *Builder) AdmitEnumeration(base TypeID, lexical string, resolver Resolver) (EnumerationLiteral, error) {
	budget, err := b.literalBudget()
	if err != nil {
		return EnumerationLiteral{}, err
	}
	namespaces := b.admissionNamespaces(base)
	var v parsedValue
	_, err = b.program.eval(base, lexical, evalOptions{
		resolver:      resolver,
		needs:         NeedCanonical,
		keyEveryList:  true,
		enforceFacets: true,
		admitting:     true,
		scratch:       b.scratch,
		work:          &budget,
	}, &v)
	text := v.canonical
	if err == nil && !v.isList && v.hasQualifiedNames() {
		text = nameReferenceText(namespaces.intern(v.atom.expandedName.Namespace, v.atom.namespaceID), v.atom.expandedName.Local)
	}
	refused := b.chargeNamespaces(namespaces)
	if err != nil {
		return EnumerationLiteral{}, describeValueFailure(b.program, base, lexical, &v, err)
	}
	if refused != nil {
		return EnumerationLiteral{}, refused
	}
	literal := EnumerationLiteral{
		canonical:      text,
		admission:      b.admission(base),
		lexicalBytes:   len(lexical),
		containsBase64: !v.isList && v.atom.kind == primitiveBase64Binary,
	}
	if v.isList {
		literal.listItems = v.count
	} else if textEnumerationKind(v.atom.kind) {
		literal.text, literal.textKind = true, v.atom.kind
		return literal, nil
	}
	var buf [enumerationKeyBuffer]byte
	key := enumerationKey(buf[:0], &v, namespaces)
	if key == nil {
		return EnumerationLiteral{}, ErrMetadata
	}
	if len(key) > len(literal.shortKey) {
		literal.longKey = string(key)
		return literal, nil
	}
	literal.shortKeyBytes = uint8(copy(literal.shortKey[:], key)) //nolint:gosec // copy returns at most enumerationInlineKeyBytes.
	return literal, nil
}

// admissionNamespaces starts an admission against base and returns the table
// it interns namespace names into, which it creates when base can hold a
// QName or NOTATION and the program has none. It returns nil when the program
// still has none.
func (b *Builder) admissionNamespaces(base TypeID) *namespaceTable {
	p := b.program
	if t, ok := p.typeDef(base); ok && t.needsQName && p.namespaces == nil {
		p.namespaces = new(namespaceTable)
	}
	if p.namespaces != nil {
		p.namespaces.begin(b.maxStorage - b.storageUsed)
	}
	return p.namespaces
}

// chargeNamespaces charges the names an admission interned into t. It
// returns ErrStorageLimit when the storage left refused a name, and
// ErrMetadata when the resolver gave a name no ID.
func (b *Builder) chargeNamespaces(t *namespaceTable) error {
	if t == nil {
		return nil
	}
	b.storageUsed += t.spent
	switch {
	case t.exceeded:
		return ErrStorageLimit
	case t.unidentified:
		return ErrMetadata
	}
	return nil
}

// AdmitBound returns lexical as the {value} of the ordered-bound facet named
// by facet in a restriction of base. It must be in the value space of base,
// or a minExclusive or maxExclusive may instead equal the effective same
// facet of base (Datatypes §4.3.8.1, §4.3.9.1). The base's length, digit,
// pattern and enumeration facets are checked first. The literal is then
// ordered against the bounds of base as an instance value is. Restatement
// equality is value equality, so a duration equal to the base facet only in
// order is an ordinary literal. A restatement is checked only against the
// patterns of base and its bounds other than the exclusive bounds of the
// restated side. The valid-restriction clauses, which order xs:time bounds of
// one side by their unwrapped time (compareDerivationBounds), and the
// fixed-facet checks belong to Complete. facet must be one of
// FacetMinInclusive, FacetMaxInclusive, FacetMinExclusive or
// FacetMaxExclusive; any other mask returns ErrMetadata, and a base without
// ordered facets fails with ErrFacet. Each call is one top-level evaluation
// and charges the builder's aggregate pattern account, as Validate does.
func (b *Builder) AdmitBound(base TypeID, facet FacetMask, lexical string) (BoundLiteral, error) {
	if facet != FacetMinInclusive && facet != FacetMinExclusive && facet != FacetMaxInclusive && facet != FacetMaxExclusive {
		return BoundLiteral{}, ErrMetadata
	}
	budget, err := b.literalBudget()
	if err != nil {
		return BoundLiteral{}, err
	}
	p := b.program
	t, ok := p.typeDef(base)
	if !ok {
		return BoundLiteral{}, ErrMetadata
	}
	if facet&allowedFacetMask(t.variety, t.primitive) == 0 {
		return BoundLiteral{}, errOrderedAtomicRequired
	}
	var v parsedValue
	normalized, err := p.eval(base, lexical, evalOptions{scratch: b.scratch, work: &budget}, &v)
	if err != nil {
		return BoundLiteral{}, describeValueFailure(p, base, lexical, &v, err)
	}
	admission := newBoundAdmission(&t.facets, facet, &v.atom)
	if err = admission.applyNonBound(&v, normalized, b.scratch, &budget); err != nil {
		checked := typeWithFacets(t, admission.nonBoundFacets())
		return BoundLiteral{}, describeTypeValueFailure(p, base, &checked, lexical, &v, err)
	}
	if err = admission.applyBounds(&v); err != nil {
		checked := typeWithFacets(t, admission.boundFacets())
		return BoundLiteral{}, describeTypeValueFailure(p, base, &checked, lexical, &v, err)
	}
	bound, err := newBoundValue(v.atom, normalized)
	if err != nil {
		return BoundLiteral{}, err
	}
	bound.exclusive = facet&(FacetMinExclusive|FacetMaxExclusive) != 0
	return BoundLiteral{bound: &bound, admission: b.admission(base), lexicalBytes: len(lexical), facet: facet}, nil
}

// boundSide names the lower or upper bounds of a type.
type boundSide uint8

const (
	noBoundSide boundSide = iota
	lowerBoundSide
	upperBoundSide
)

// boundAdmission selects the facets of a base that a literal offered as the
// {value} of one of its ordered-bound facets is checked against: every facet,
// or, for a literal that restates the effective exclusive bound of the facet's
// side, only the patterns of the base and its bounds other than the exclusive
// bounds of that side.
type boundAdmission struct {
	base *facetProgram
	// restated is the side whose effective exclusive bound the literal
	// restates.
	restated boundSide
}

func newBoundAdmission(base *facetProgram, facet FacetMask, literal *atomicValue) boundAdmission {
	admission := boundAdmission{base: base}
	switch {
	case facet == FacetMinExclusive && restatesExclusiveBound(base.lower, literal):
		admission.restated = lowerBoundSide
	case facet == FacetMaxExclusive && restatesExclusiveBound(base.upper, literal):
		admission.restated = upperBoundSide
	}
	return admission
}

func (a boundAdmission) applyNonBound(v *parsedValue, normalized string, scratch *Scratch, budget *evaluationBudget) error {
	if a.restated != noBoundSide {
		return applyPatternFacets(a.base.patterns, normalized, scratch, budget)
	}
	return applyNonBoundFacets(a.base, v, normalized, scratch, budget)
}

func (a boundAdmission) applyBounds(v *parsedValue) error {
	lower, upper := a.checkedBounds()
	return applyBounds(lower.effective, upper.effective, v)
}

// checkedBounds returns the sides of the base that the literal is ordered
// against: the restated side holds only its inclusive bound.
func (a boundAdmission) checkedBounds() (lower, upper sideBounds) {
	lower, upper = a.base.lower, a.base.upper
	switch a.restated {
	case lowerBoundSide:
		lower = sideBounds{effective: lower.ofKind(false)}
	case upperBoundSide:
		upper = sideBounds{effective: upper.ofKind(false)}
	case noBoundSide:
	}
	return lower, upper
}

func (a boundAdmission) nonBoundFacets() facetProgram {
	if a.restated != noBoundSide {
		return facetProgram{patterns: a.base.patterns}
	}
	nonBound := *a.base
	nonBound.lower, nonBound.upper = sideBounds{}, sideBounds{}
	return nonBound
}

func (a boundAdmission) boundFacets() facetProgram {
	lower, upper := a.checkedBounds()
	return facetProgram{lower: lower, upper: upper}
}

// typeWithFacets returns t restricted to checked, the facets a rejected
// literal was checked against, for describing the failure.
func typeWithFacets(t *typeDef, checked facetProgram) typeDef {
	described := *t
	described.facets = checked
	return described
}

// restatesExclusiveBound reports whether literal equals the exclusive bound
// of side, the bounds of base on the restated facet's side.
func restatesExclusiveBound(side sideBounds, literal *atomicValue) bool {
	exclusive := side.ofKind(true)
	return exclusive != nil && equalAtomic(literal, &exclusive.value)
}

// validateBorrowedBytes admits raw bytes and retains the accumulated work when
// an unsupported raw shape falls through to normalized evaluation.
func (p *Program) validateBorrowedBytes(id TypeID, lexical []byte, resolver Resolver, needs Needs, scratch *Scratch, budget *evaluationBudget) (Value, error) {
	if needs == 0 && (id == AnySimpleTypeID || id == BuiltinString) {
		if err := budget.charge(lexicalLength(len(lexical))); err != nil {
			return Value{}, err
		}
		return Value{typeID: id}, nil
	}
	if id == NoType || needs != 0 {
		return p.validateValueWithBudget(id, string(lexical), &evaluationRequest{
			resolver: resolver, needs: needs, scratch: scratch, budget: budget,
		})
	}
	handled, err := p.evalBytes(id, lexical, scratch, budget)
	if err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	if handled {
		return Value{typeID: id}, nil
	}
	return p.validateValueWithBudget(id, string(lexical), &evaluationRequest{
		resolver: resolver, needs: needs, scratch: scratch, budget: budget,
	})
}

func (p *Program) evalBytes(id TypeID, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	if err := budget.charge(lexicalLength(len(lexical))); err != nil {
		return true, err
	}
	t, ok := p.typeDef(id)
	if !ok {
		return true, ErrMetadata
	}
	switch t.variety { //nolint:exhaustive // default rejects varietyDiscarded.
	case Atomic:
		return validateAtomicBytesFast(t, lexical, scratch, budget)
	case Union:
		return p.evalUnionBytes(t, lexical, scratch, budget)
	case List:
		return evalListBytes(t, lexical, budget)
	default:
		return true, ErrMetadata
	}
}

func evalListBytes(t *typeDef, lexical []byte, budget *evaluationBudget) (bool, error) {
	if t.facets.raw != rawPlanNMTokens {
		return false, nil
	}
	return true, scanNMTokensListBytes(t, lexical, budget)
}

func (p *Program) evalUnionBytes(t *typeDef, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	if !probesBorrowedText(t) || hasXMLWhitespaceBytes(lexical) {
		return false, nil
	}
	var last, unsupported error
	for _, member := range t.union {
		handled, err := p.evalBytes(member, lexical, scratch, budget)
		if !handled {
			return false, nil
		}
		if err == nil {
			return true, nil
		}
		if unionTerminalError(err) {
			return true, err
		}
		last, unsupported = rememberUnionError(err, last, unsupported)
	}
	return true, unionFailure(last, unsupported)
}

// evaluationBudget is private to one top-level value evaluation. Its limits are
// selected by the caller, while every nested visit shares the same usage.
// Each visit charges its lexical byte length plus one against the traversal
// limit. Raw-byte attempts, list items, union member attempts and the typed
// fallback after an unhandled raw attempt all draw on the same budget;
// falling back never replenishes it.
//
// Pattern work is charged against two accounts at once. The per-value account
// (patternLimit, patternUsed) is private to this evaluation and bounds one
// value's regex cost across all pattern groups, list items and union
// attempts. The total account is owned by the caller (validate session per
// document, Builder per compilation) and bounds the sum over many values; it
// is reached through a pointer and never copied. Each match runs with
// MaxWork = min(per-value remainder, total remainder), so neither account can
// be overdrawn. A limit failure charges the granted work to both accounts. It
// reports ErrPatternTotalLimit only when the total remainder was strictly
// smaller; ties are attributed to the per-value limit.
// Enumeration membership is not charged: enumerationIndexMinLiterals bounds
// its per-group work instead. Nor are the bounds, of which a visit compares
// its value with at most one a side (sideBounds).
type evaluationBudget struct {
	total        *PatternAccount
	limit        uint64
	used         uint64
	patternLimit uint64
	patternUsed  uint64
}

func newEvaluationBudget(limits EvaluationLimits) (evaluationBudget, error) {
	if limits.Work == 0 || limits.PatternWork == 0 || limits.PatternTotal == nil || limits.PatternTotal.limit == 0 {
		return evaluationBudget{}, ErrMetadata
	}
	return evaluationBudget{limit: limits.Work, patternLimit: limits.PatternWork, total: limits.PatternTotal}, nil
}

// patternRemainders returns the unspent work of the per-value and total
// accounts. Both are positive on a nil error, so the next match may spend
// min(perRem, totRem). newEvaluationBudget admits only positive limits and an
// account.
func (b *evaluationBudget) patternRemainders() (perRem, totRem uint64, err error) {
	perRem = satSub(b.patternLimit, b.patternUsed)
	totRem = satSub(b.total.limit, b.total.used)
	if perRem == 0 {
		return 0, 0, ErrPatternLimit
	}
	if totRem == 0 {
		return 0, 0, ErrPatternTotalLimit
	}
	return perRem, totRem, nil
}

// matchString matches one pattern against both pattern accounts.
func (b *evaluationBudget) matchString(p *xsdregex.Pattern, lexical string, s *xsdregex.Scratch) (bool, error) {
	perRem, totRem, err := b.patternRemainders()
	if err != nil {
		return false, err
	}
	grant := min(perRem, totRem)
	matched, work, err := p.MatchStringWithScratch(lexical, xsdregex.MatchOptions{MaxWork: grant}, s)
	return b.settle(matched, work, err, perRem, totRem, grant)
}

func (b *evaluationBudget) matchBytes(p *xsdregex.Pattern, lexical []byte, s *xsdregex.Scratch) (bool, error) {
	perRem, totRem, err := b.patternRemainders()
	if err != nil {
		return false, err
	}
	grant := min(perRem, totRem)
	matched, work, err := p.MatchBytesWithScratch(lexical, xsdregex.MatchOptions{MaxWork: grant}, s)
	return b.settle(matched, work, err, perRem, totRem, grant)
}

func (b *evaluationBudget) settle(matched bool, work uint64, err error, perRem, totRem, grant uint64) (bool, error) {
	if err != nil {
		if xsdregex.IsLimit(err) {
			b.chargePattern(grant)
			if totRem < perRem {
				return false, ErrPatternTotalLimit
			}
			return false, ErrPatternLimit
		}
		return false, errors.Join(ErrMetadata, err)
	}
	b.chargePattern(work)
	return matched, nil
}

func (b *evaluationBudget) chargePattern(work uint64) {
	b.patternUsed = satAdd(b.patternUsed, work)
	b.total.used = satAdd(b.total.used, work)
}

func satSub(a, b uint64) uint64 {
	if b >= a {
		return 0
	}
	return a - b
}

func satAdd(a, b uint64) uint64 {
	if sum := a + b; sum >= a {
		return sum
	}
	return math.MaxUint64
}

func (b *evaluationBudget) charge(length uint64) error {
	// Checking the remaining capacity before adding prevents usage arithmetic
	// from wrapping, including a synthetic MaxUint64 lexical length.
	if length == ^uint64(0) {
		return ErrLimit
	}
	units := length + 1
	if b.used > b.limit || units > b.limit-b.used {
		return ErrLimit
	}
	b.used += units
	return nil
}

func lexicalLength(length int) uint64 {
	//nolint:gosec // all callers pass len(...), which is non-negative.
	return uint64(length)
}

// validateAtomicBytesFast validates lexical against an atomic type from the
// borrowed bytes: the scanner of the type's raw plan admits the normal form,
// then facets apply in applyFacets order. It reports false when the type has
// no raw plan or the value's normal form is not a subslice of lexical; the
// typed evaluator then decides.
//
// Raw validation is entered after internal/xmlstream has admitted the
// document's UTF-8 and XML 1.0 character set. Rechecking every byte here
// would turn the borrowed fast path into a second XML scanner, especially
// for long string attributes.
func validateAtomicBytesFast(t *typeDef, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	f := &t.facets
	text := trimCollapsedBytes(t.whitespace, lexical)
	if f.raw.scansWhitespaceFreeText() && hasXMLWhitespaceBytes(text) {
		return false, nil
	}
	var err error
	switch f.raw {
	case rawPlanString:
		if t.whitespace != WhitespacePreserve && hasXMLWhitespaceBytes(text) {
			return false, nil
		}
		if f.present&(FacetLength|FacetMinLength|FacetMaxLength) != 0 {
			err = validateTextLengthBytes(f, text)
		}
	case rawPlanName, rawPlanAnyURI:
		err = validateNameOrAnyURIText(t, text)
	case rawPlanPrimitive:
		err = validatePrimitiveLexicalBytes(t.primitive, text)
	case rawPlanDecimal:
		err = validateDecimalText(f, text)
	case rawPlanInteger:
		err = validateIntegerText(f, text)
	case rawPlanNone, rawPlanNMTokens:
		return false, nil
	}
	if err != nil {
		return true, err
	}
	return true, applyTextFacetsBytes(f, text, scratch, budget)
}

// trimCollapsedBytes returns the collapsed form of lexical when trimming its
// ends yields it. Whitespace left inside is the caller's to judge: the numeric
// scanners reject it with the reason the typed evaluator gives for the
// collapsed text, and every other value then has no normal form within
// lexical.
func trimCollapsedBytes(mode WhitespaceMode, lexical []byte) []byte {
	if mode != WhitespaceCollapse {
		return lexical
	}
	return lex.TrimXMLWhitespaceBytes(lexical)
}

func applyTextFacetsBytes(f *facetProgram, text []byte, scratch *Scratch, budget *evaluationBudget) error {
	if f.patterns == nil && f.enumeration == nil {
		return nil
	}
	return applyPatternAndEnumerationBytes(f, text, scratch, budget)
}

func applyPatternAndEnumerationBytes(f *facetProgram, text []byte, scratch *Scratch, budget *evaluationBudget) error {
	if f.patterns != nil {
		if err := applyPatternFacetsBytes(f.patterns, text, scratch, budget); err != nil {
			return err
		}
	}
	if f.enumeration != nil && !f.enumeration.containsBytes(text) {
		return errEnumerationFacet
	}
	return nil
}

func validateTextLengthBytes(f *facetProgram, lexical []byte) error {
	if f.present&(FacetLength|FacetMinLength|FacetMaxLength) == 0 {
		return nil
	}
	// The stream has admitted UTF-8, so each non-continuation byte starts
	// exactly one character. Counting directly avoids a lexical copy.
	count := 0
	for _, b := range lexical {
		if utf8.RuneStart(b) {
			count++
		}
	}
	length, err := checkedUint32(count, errStringLengthLimit)
	if err != nil {
		return err
	}
	if lengthFacetViolation(f, length) {
		return errLengthFacet
	}
	return nil
}

// applyPatternFacetsBytes is applyPatternFacets for borrowed text.
func applyPatternFacetsBytes(last *patternGroup, lexical []byte, scratch *Scratch, budget *evaluationBudget) error {
	if last == nil {
		return nil
	}
	if last.inherited != nil {
		if err := applyPatternFacetsBytes(last.inherited, lexical, scratch, budget); err != nil {
			return err
		}
	}
	matched, err := matchPatternGroupBytes(last.alternatives, lexical, scratch, budget)
	if err != nil {
		return err
	}
	if !matched {
		return errPatternFacet
	}
	return nil
}

func matchPatternGroupBytes(group []*Pattern, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	for _, pattern := range group {
		matched, err := budget.matchBytes(pattern, lexical, scratch)
		if err != nil {
			return false, err
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}

// scansWhitespaceFreeText reports a plan whose scanner reads text with no
// whitespace inside, so text that has some is the typed evaluator's to
// decide. base64Binary admits whitespace between its characters and anyURI
// admits spaces, so the normal form of such a value need not lie within the
// borrowed bytes; a name with whitespace inside is invalid.
func (k rawEvaluationKind) scansWhitespaceFreeText() bool {
	return k == rawPlanName || k == rawPlanAnyURI || k == rawPlanPrimitive
}

// validateNameOrAnyURIText admits text, free of XML whitespace, to the lexical
// space of a type whose raw plan is rawPlanName or rawPlanAnyURI and applies
// its length facets.
func validateNameOrAnyURIText(t *typeDef, text []byte) error {
	if t.facets.raw == rawPlanAnyURI {
		return validateAnyURIText(&t.facets, text)
	}
	if err := validateNameLexicalBytes(t.builtin, text); err != nil {
		return err
	}
	return validateTextLengthBytes(&t.facets, text)
}

// validateNameLexicalBytes checks text against the built-in rule of a string
// type that rawLexicalKind gives rawPlanName, as validateBuiltinDerived does.
func validateNameLexicalBytes(builtin builtinKind, text []byte) error {
	switch builtin { //nolint:exhaustive // rawLexicalKind gives rawPlanName to these rules only.
	case builtinNameLexical:
		if !lex.IsXMLNameBytes(text) {
			return errInvalidName
		}
	case builtinNCNameLexical:
		if !lex.IsNCNameBytes(text) {
			return errInvalidNCName
		}
	case builtinNMTOKENLexical:
		if !lex.IsNMTOKENBytes(text) {
			return errInvalidNMTOKEN
		}
	default:
		return ErrMetadata
	}
	return nil
}

// validateAnyURIText checks text as parseAnyURITextValue does and applies the
// length facets to its character count.
func validateAnyURIText(f *facetProgram, text []byte) error {
	characters, err := uriref.Check(text)
	if err != nil {
		return err
	}
	if f.present&(FacetLength|FacetMinLength|FacetMaxLength) == 0 {
		return nil
	}
	length, err := checkedUint32(characters, errAnyURILengthLimit)
	if err != nil {
		return err
	}
	if lengthFacetViolation(f, length) {
		return errLengthFacet
	}
	return nil
}

// validatePrimitiveLexicalBytes checks text against the lexical space of a
// primitive that rawLexicalKind gives rawPlanPrimitive.
func validatePrimitiveLexicalBytes(primitive primitiveKind, text []byte) error {
	switch primitive {
	case primitiveBoolean:
		return validateBooleanLexical(text)
	case primitiveFloat, primitiveDouble:
		return validateFloatLexical(text)
	case primitiveDuration:
		return validateDurationLexical(text)
	case primitiveDateTime, primitiveTime, primitiveDate, primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return validateTemporalLexical(primitive, text)
	case primitiveHexBinary:
		return validateHexBinaryLexical(text)
	case primitiveBase64Binary:
		return validateBase64BinaryLexical(text)
	case primitiveString, primitiveDecimal, primitiveAnyURI, primitiveQName, primitiveNotation:
	}
	return ErrMetadata
}

func hasXMLWhitespaceBytes(raw []byte) bool {
	return slices.ContainsFunc(raw, lex.IsXMLWhitespaceByte)
}

func prepareRawValuePlans(p *Program, t *typeDef) {
	var item *typeDef
	if p != nil && t != nil && t.listItem != NoType {
		item, _ = p.typeDef(t.listItem)
	}
	prepareRawValuePlan(t, item)
}

func prepareRawBuiltinValuePlans(definitions *[BuiltinTypeCount]typeDef) {
	for id := range definitions {
		t := &definitions[id]
		var item *typeDef
		if t.listItem != NoType && t.listItem < BuiltinTypeCount {
			item = &definitions[t.listItem]
		}
		prepareRawValuePlan(t, item)
	}
}

// prepareRawValuePlan records how t's values validate from borrowed text. An
// atomic type qualifies when its lexical space has a scanner over text and
// every facet it carries has a check on that text; any other atomic type
// keeps rawPlanNone and the typed evaluator.
func prepareRawValuePlan(t, item *typeDef) {
	if t == nil {
		return
	}
	t.facets.raw = rawPlanNone
	switch t.variety { //nolint:exhaustive // unions select a member; they have no plan of their own.
	case List:
		if rawNMTokensPlan(t, item) {
			t.facets.raw = rawPlanNMTokens
		}
	case Atomic:
		if kind := rawLexicalKind(t); t.facets.present&^rawTextFacets(t, kind) == 0 {
			t.facets.raw = kind
		}
	}
}

// rawLexicalKind returns the scanner for t's lexical space, or rawPlanNone
// when the space depends on context (QName, NOTATION), on a built-in string
// rule without a scanner over bytes (language, ENTITY), or on values that
// carry document identity.
func rawLexicalKind(t *typeDef) rawEvaluationKind {
	if t.carriers != 0 {
		return rawPlanNone
	}
	switch t.primitive {
	case primitiveString:
		switch t.builtin { //nolint:exhaustive // every other built-in rule keeps the typed evaluator.
		case builtinNoLexical:
			return rawPlanString
		case builtinNameLexical, builtinNCNameLexical, builtinNMTOKENLexical:
			return rawPlanName
		}
	case primitiveAnyURI:
		return rawPlanAnyURI
	case primitiveDecimal:
		switch t.builtin { //nolint:exhaustive // every other built-in rule belongs to a string type.
		case builtinNoLexical:
			return rawPlanDecimal
		case builtinIntegerLexical:
			return rawPlanInteger
		}
	case primitiveBoolean, primitiveFloat, primitiveDouble, primitiveDuration,
		primitiveDate, primitiveDateTime, primitiveTime,
		primitiveGYearMonth, primitiveGYear, primitiveGMonthDay,
		primitiveGDay, primitiveGMonth, primitiveHexBinary, primitiveBase64Binary:
		return rawPlanPrimitive
	case primitiveQName, primitiveNotation:
	}
	return rawPlanNone
}

// rawTextFacets returns the facets a type of this kind checks on borrowed
// text. Pattern facets read the normal form of any lexical space; the others
// have a text-level check only where the value space is the text (string and
// anyURI lengths and enumerations) or decimal digits. An enumeration reads the
// normal form, which validateAtomicBytesFast has when it reaches the facets.
func rawTextFacets(t *typeDef, kind rawEvaluationKind) FacetMask {
	supported := FacetPattern
	switch kind {
	case rawPlanString, rawPlanName, rawPlanAnyURI:
		supported |= FacetLength | FacetMinLength | FacetMaxLength
		if textEnumerationBytesSupported(t.facets.enumeration, t.primitive) {
			supported |= FacetEnumeration
		}
	case rawPlanDecimal, rawPlanInteger:
		supported |= FacetTotalDigits | FacetFractionDigits | rawBoundFacets(&t.facets, kind)
	case rawPlanPrimitive:
	case rawPlanNone, rawPlanNMTokens:
		return 0
	}
	return supported
}

func rawNMTokensPlan(t, item *typeDef) bool {
	if t.variety != List || t.carriers != 0 || t.whitespace != WhitespaceCollapse ||
		t.facets.present&^FacetMinLength != 0 || item == nil {
		return false
	}
	if item.variety != Atomic || item.primitive != primitiveString || item.builtin != builtinNMTOKENLexical ||
		item.carriers != 0 || item.whitespace != WhitespaceCollapse || item.facets.present != 0 {
		return false
	}
	return true
}

// textEnumerationBytesSupported reports whether group, when a type has one,
// is text-keyed by kind, string or anyURI, so the normal form of a value is
// its key.
func textEnumerationBytesSupported(group *enumerationGroup, kind primitiveKind) bool {
	return group == nil || group.text && group.textKind == kind
}

func scanNMTokensListBytes(t *typeDef, lexical []byte, budget *evaluationBudget) error {
	var count uint32
	start := 0
	for start < len(lexical) {
		field, next, ok := lex.NextXMLField(lexical, start)
		if !ok {
			break
		}
		if count == ^uint32(0) {
			return ErrLimit
		}
		count++
		if err := budget.charge(lexicalLength(len(field))); err != nil {
			return err
		}
		if !lex.IsNMTOKENBytes(field) {
			return errInvalidNMTOKEN
		}
		start = next
	}
	if !nmtokensLengthAllowed(t, count) {
		return errLengthFacet
	}
	return nil
}

func nmtokensLengthAllowed(t *typeDef, count uint32) bool {
	return !t.facets.minLength.Present || count >= t.facets.minLength.Value
}

// Evaluation helpers borrow one request to avoid copying resolver and scratch fields.
type evaluationRequest struct {
	resolver Resolver
	scratch  *Scratch
	budget   *evaluationBudget
	needs    Needs
}

// validateValueWithBudget names its result so that projectValue builds it
// where it is returned from.
func (p *Program) validateValueWithBudget(id TypeID, lexical string, request *evaluationRequest) (out Value, _ error) {
	if id == NoType {
		return Value{}, ErrMetadata
	}
	t, ok := p.typeDef(id)
	if !ok {
		return Value{}, ErrMetadata
	}
	if t.inputs.UnconstrainedString {
		return validatePlainString(id, lexical, request)
	}
	if canValidateUnprojectedName(t, request.needs) {
		return p.validateUnprojectedName(id, t, lexical, request)
	}
	var v parsedValue
	_, err := p.eval(id, lexical, evalOptions{
		resolver:      request.resolver,
		needs:         request.needs,
		enforceFacets: true,
		scratch:       request.scratch,
		work:          request.budget,
	}, &v)
	if err != nil {
		return Value{}, describeValueFailure(p, id, lexical, &v, err)
	}
	projectValue(&out, &v, request.needs)
	// A carrier-free type has no document-identity projection; skipping it
	// keeps the common path cheap.
	if t.carriers == 0 {
		return out, nil
	}
	if err := projectDocumentIdentity(&out, &v, t); err != nil {
		return Value{}, err
	}
	return out, nil
}

func projectDocumentIdentity(out *Value, value *parsedValue, t *typeDef) error {
	if t.carriers&carriesID != 0 {
		out.facts = out.facts.with(valueIDTyped)
	}
	ids, idrefs := value.ids, value.idrefs
	idsLength, err := checkedUint32(len(ids), ErrLimit)
	if err != nil {
		return err
	}
	// Concatenation returns the non-empty operand without allocating.
	out.projection = ids + idrefs
	out.idsLength = idsLength
	return nil
}

// validatePlainString validates lexical against a type whose value space is
// every string (InputRequirements.UnconstrainedString).
func validatePlainString(id TypeID, lexical string, request *evaluationRequest) (Value, error) {
	if err := request.budget.charge(lexicalLength(len(lexical))); err != nil {
		return Value{}, err
	}
	out := Value{typeID: id}
	if request.needs.Has(NeedCanonical) {
		out.canonical = lexical
	}
	if request.needs.Has(NeedIdentity) {
		out.identity = lexical
		out.facts = out.facts.withIdentity(primitiveString, len(lexical))
	}
	return out, nil
}

func canValidateUnprojectedName(t *typeDef, needs Needs) bool {
	return needs == 0 && t.variety == Atomic && t.builtin == builtinNoLexical &&
		t.carriers == 0 && t.facets.present == 0 &&
		(t.primitive == primitiveQName || t.primitive == primitiveNotation)
}

func (p *Program) validateUnprojectedName(id TypeID, t *typeDef, lexical string, request *evaluationRequest) (Value, error) {
	if err := admitEvaluation(id, lexical, request.budget); err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	var (
		name        atomName
		namespaceID uint32
	)
	if err := parseNameAtomic(&name, &namespaceID, t.primitive, normalize(lexical, t.whitespace), request.resolver); err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	return Value{typeID: id, facts: valueFacts(valueQualifiedNames)}, nil
}

// projectValue fills out, which must be the zero Value, with what needs
// requests of v. It writes the caller's result in place because a Value is
// built in memory: returning one from here copies it again for every
// validation, and with that copy a short atomic value measured 10 to 25%
// slower on arm64 (BenchmarkPaddedValue, BenchmarkAuditBase64NonEnumeration).
func projectValue(out *Value, v *parsedValue, needs Needs) {
	out.typeID = v.typeID
	if needs.Has(NeedCanonical) {
		out.canonical = v.canonical
	}
	if needs.Has(NeedIdentity) {
		out.identity = v.identity
		// A list's atom is the zero value, so a list has no identity kind.
		out.facts = out.facts.withIdentity(v.atom.kind, v.textBytes())
	}
	if v.isList {
		out.facts = out.facts.with(valueList)
	}
	if v.hasQualifiedNames() {
		out.facts = out.facts.with(valueQualifiedNames)
		if needs&(NeedCanonical|NeedIdentity) != 0 {
			v.projectNamespaces(out, needs)
		}
	}
}

// projectNamespaces gives out, the projection of v with a requested text,
// the namespace names of v, which has QName or NOTATION values: those the
// list builder linked, or the one of an atom.
func (v *parsedValue) projectNamespaces(out *Value, needs Needs) {
	if v.isList {
		if v.namespaces != nil {
			out.namespaces = v.namespaces
			out.facts = out.facts.with(valueListNamespaces)
		}
		return
	}
	namespace := v.atom.expandedName.Namespace
	if namespace == "" {
		return
	}
	out.canonical, out.identity = namespace, v.canonical
	out.facts = out.facts.with(valueNamespacedAtom)
	if needs.Has(NeedCanonical) {
		out.facts = out.facts.with(valueAtomCanonical)
	}
}

// textBytes is the byte length Value.IdentityTextBytes returns: a QName or
// NOTATION in a namespace counts as "{namespace}local", and a list counts
// such an item so when no earlier item has its namespace, and as "local"
// otherwise. A list's canonical text is built only on request, so the
// list builder keeps its length.
func (v *parsedValue) textBytes() int {
	if v.isList {
		return v.canonicalTextBytes
	}
	if namespace := v.atom.expandedName.Namespace; namespace != "" {
		return len(namespace) + 2 + len(v.canonical)
	}
	return len(v.canonical)
}

func (v *parsedValue) hasQualifiedNames() bool {
	return v.listQualifiedNames || v.atom.kind == primitiveQName || v.atom.kind == primitiveNotation
}

type evalOptions struct {
	resolver      Resolver
	scratch       *Scratch
	work          *evaluationBudget
	listItemLimit uint32
	needs         Needs
	keyEveryList  bool
	enforceFacets bool
	// admitting marks the evaluation of an enumeration literal
	// (Builder.AdmitEnumeration), which interns the namespace names of its
	// QName and NOTATION values and writes their text by reference.
	admitting bool
}

func (p *Program) eval(id TypeID, lexical string, options evalOptions, out *parsedValue) (string, error) {
	if err := admitEvaluation(id, lexical, options.work); err != nil {
		return "", err
	}
	t, ok := p.typeDef(id)
	if !ok {
		return "", ErrMetadata
	}
	normalized := lexical
	if t.variety != Union {
		normalized = normalize(lexical, t.whitespace)
	}
	var err error
	switch t.variety { //nolint:exhaustive // default rejects varietyDiscarded.
	case Atomic:
		err = evalAtomic(id, t, normalized, options, out)
	case List:
		*out, err = p.evalList(id, t, normalized, options)
	case Union:
		// The union's own facets, including patterns, then apply to the
		// selected member's normalized spelling. A failure there rejects the
		// value; it does not resume member selection.
		normalized, err = p.evalUnion(id, t, normalized, options, out)
	default:
		return "", ErrMetadata
	}
	if err != nil {
		return "", err
	}
	if err := finishEvaluation(t, out, normalized, options); err != nil {
		return "", err
	}
	return normalized, nil
}

func admitEvaluation(id TypeID, lexical string, work *evaluationBudget) error {
	if id == NoType {
		return ErrMetadata
	}
	return work.charge(lexicalLength(len(lexical)))
}

func finishEvaluation(t *typeDef, value *parsedValue, normalized string, options evalOptions) error {
	if options.enforceFacets && t.facets.present != 0 {
		if err := applyFacets(t, value, normalized, options.scratch, options.work); err != nil {
			return err
		}
	}
	finalizeParsedValue(t, value, normalized, options.needs)
	return nil
}

func evalAtomic(id TypeID, t *typeDef, normalized string, options evalOptions, value *parsedValue) error {
	parseNeeds := primitiveNeeds(t, options.needs)
	// Reset the whole result: unions reuse one parsedValue across member
	// attempts, and a failed member must leave no payload behind.
	*value = parsedValue{typeID: id}
	if err := parseAtomic(value, t, normalized, options.resolver, parseNeeds); err != nil {
		return err
	}
	if parseNeeds.has(primitiveNeedCanonical) && (value.canonical == "" || t.builtin == builtinIntegerLexical) {
		value.canonical = atomicCanonical(t.builtin, &value.atom, normalized)
	}
	return nil
}

func (p *Program) evalList(id TypeID, t *typeDef, normalized string, options evalOptions) (parsedValue, error) {
	builder, err := p.newListValueBuilder(id, t, normalized, options)
	if err != nil {
		return parsedValue{}, err
	}
	// eval overwrites item whole, so one record serves every field.
	var item parsedValue
	for start := 0; ; {
		field, next, ok := lex.NextXMLField(normalized, start)
		if !ok {
			break
		}
		if err := p.evalListField(&builder.value, t, field, options, &item); err != nil {
			return parsedValue{}, err
		}
		builder.append(&item)
		start = next
	}
	return builder.finish(), nil
}

// listValueBuilder accumulates one list value. enumerated is the program's
// table of enumeration namespaces. keyNamespace is the namespace name of the
// last QName or NOTATION item the key holds and keyID the ID its resolver
// gave it, with its number in the table (keyNumber) unless no literal has it
// (keyUnknown).
type listValueBuilder struct {
	canonical      strings.Builder
	identity       strings.Builder
	ids            strings.Builder
	idrefs         strings.Builder
	namespaces     listNamespaces
	enumerated     *namespaceTable
	keyNamespace   string
	value          parsedValue
	keyNumber      uint32
	keyID          uint32
	identityLength [20]byte
	needs          Needs
	keyUnknown     bool
	admitting      bool
	// canonicalProjection is the carrier of an atomic item type: each item
	// projects its canonical text, so the canonical list is the projection.
	canonicalProjection identityCarriers
	// collectItemIDs concatenates the ID/IDREF projection of each item when
	// the projection depends on the union member that accepted it.
	collectItemIDs bool
}

// newListValueBuilder starts the list's enumeration key only when an
// enumeration can accept the list: for every list of a literal being admitted
// (keyEveryList), and otherwise for a list of at most K items, K being the
// largest item count of a list literal of any applicable enumeration. A longer
// list equals no literal and gets no key, so the key is the only storage a
// list holds for an enumeration. Every item is still evaluated and charged.
// A list of no items, whose normalized text is empty, has the key every such
// list shares.
func (p *Program) newListValueBuilder(id TypeID, t *typeDef, normalized string, options evalOptions) (listValueBuilder, error) {
	itemLimit := max(options.listItemLimit, t.facets.enumItemLimit)
	b := listValueBuilder{
		value:      parsedValue{typeID: id, isList: true},
		needs:      options.needs,
		enumerated: p.namespaces,
		admitting:  options.admitting,
	}
	if item, ok := p.typeDef(t.listItem); ok && item.variety == Atomic {
		b.canonicalProjection = item.carriers
	} else {
		b.collectItemIDs = t.carriers != 0
	}
	if normalized == "" {
		b.value.listKey = emptyListEnumerationKey[:]
		return b, nil
	}
	if !options.keyEveryList && itemLimit == 0 {
		return b, nil
	}
	count := uint64(lex.XMLFieldCount(normalized)) //nolint:gosec // A field count is non-negative.
	if count > uint64(^uint32(0)) {
		return listValueBuilder{}, ErrLimit
	}
	if !options.keyEveryList && count > uint64(itemLimit) {
		return b, nil
	}
	b.value.listKey = append(make([]byte, 0, listKeyCapacity(len(normalized), count)), enumerationListKeyTag)
	return b, nil
}

// listKeyCapacity returns the capacity a list key starts with, for a list of
// count items in textBytes of normalized text: the text and eight bytes an
// item. It holds a key whose items each encode to at most nine bytes more
// than their text, as a one-character float does. A key that needs more
// grows by appending.
func listKeyCapacity(textBytes int, count uint64) int {
	//nolint:gosec // textBytes is a string length and never negative; the sum is clamped to int.
	return int(min(uint64(textBytes)+8*count+2, math.MaxInt))
}

func (p *Program) evalListField(value *parsedValue, t *typeDef, field string, options evalOptions, item *parsedValue) error {
	if value.count == ^uint32(0) {
		return ErrLimit
	}
	value.count++
	// Literal construction may skip the containing list's own facets, but an
	// item is a value of its declared item type and must always satisfy that
	// type's facets.
	options.enforceFacets = true
	_, err := p.eval(t.listItem, field, options, item)
	return err
}

func (b *listValueBuilder) append(item *parsedValue) {
	if item.hasQualifiedNames() {
		b.value.listQualifiedNames = true
		b.appendName(&item.atom)
		return
	}
	if b.value.listKey != nil {
		// Items are atomic and their keys self-delimiting, so the tag and the
		// item sequence determine the list.
		b.value.listKey = appendAtomicEnumerationKey(b.value.listKey, &item.atom, b.enumerated)
	}
	if b.needs.Has(NeedCanonical) || b.canonicalProjection != 0 {
		b.appendCanonical(item.canonical)
	}
	if b.needs.Has(NeedIdentity) {
		b.appendIdentity(item)
	}
	if b.collectItemIDs {
		appendProjection(&b.ids, item.ids)
		appendProjection(&b.idrefs, item.idrefs)
	}
}

// appendName appends a QName or NOTATION item, which the list writes by the
// number of its namespace (listNamespaces).
func (b *listValueBuilder) appendName(atom *atomicValue) {
	kind, name := atom.kind, &atom.expandedName
	if b.admitting {
		b.appendAdmittedName(atom)
		return
	}
	if b.value.listKey != nil {
		b.appendNameKey(atom)
	}
	canonical, identity := b.needs.Has(NeedCanonical), b.needs.Has(NeedIdentity)
	if !canonical && !identity {
		return
	}
	var number uint32
	counted := len(name.Local)
	switch {
	case name.Namespace == "":
	case b.namespaces.isFirst(name.Namespace, atom.namespaceID):
		number = 1
	default:
		var nameBytes int
		number, nameBytes = b.namespaces.number(name.Namespace, atom.namespaceID)
		counted += nameBytes
	}
	if canonical {
		b.separateCanonical()
		writeNameReference(&b.canonical, number, name.Local)
	}
	if identity {
		if b.value.count > 1 {
			b.value.canonicalTextBytes++
		}
		b.value.canonicalTextBytes += counted
		appendPrimitiveIdentityItemFrame(&b.identity, kind, nameReferenceBytes(number, name.Local), &b.identityLength)
		writeNameReference(&b.identity, number, name.Local)
	}
}

// appendAdmittedName appends a QName or NOTATION item of a literal being
// admitted, which has a key and asks for canonical text alone
// (Builder.AdmitEnumeration). It interns the item's namespace and writes the
// item by reference.
func (b *listValueBuilder) appendAdmittedName(atom *atomicValue) {
	name := &atom.expandedName
	number := b.enumerated.intern(name.Namespace, atom.namespaceID)
	b.value.listKey = appendNameEnumerationKey(append(b.value.listKey, byte(atom.kind)), number, name.Local)
	b.separateCanonical()
	writeNameReference(&b.canonical, number, name.Local)
}

func (b *listValueBuilder) separateCanonical() {
	if b.canonical.Len() != 0 {
		b.canonical.WriteByte(' ')
	}
}

// appendNameKey appends the key of a QName or NOTATION item, or drops the
// list's key when no enumeration literal has the item's namespace: the list
// then equals no literal. An item in the namespace of the item before it
// costs no lookup, which would read the namespace name.
func (b *listValueBuilder) appendNameKey(atom *atomicValue) {
	kind, name := atom.kind, &atom.expandedName
	if !b.keyNamespaceOf(name.Namespace, atom.namespaceID) {
		number, known := b.enumerated.lookup(name.Namespace, atom.namespaceID)
		b.keyNamespace, b.keyID, b.keyNumber, b.keyUnknown = name.Namespace, atom.namespaceID, number, !known
	}
	if b.keyUnknown {
		b.value.listKey = nil
		return
	}
	b.value.listKey = appendNameEnumerationKey(append(b.value.listKey, byte(kind)), b.keyNumber, name.Local)
}

// keyNamespaceOf reports whether namespace, which the resolver gave id, is
// that of the item before: by ID when the resolver identifies both.
func (b *listValueBuilder) keyNamespaceOf(namespace string, id uint32) bool {
	if id != 0 && b.keyID != 0 {
		return id == b.keyID
	}
	return namespace == b.keyNamespace
}

func (b *listValueBuilder) appendCanonical(text string) {
	if b.canonical.Len() != 0 {
		b.canonical.WriteByte(' ')
	}
	b.canonical.WriteString(text)
}

func (b *listValueBuilder) appendIdentity(item *parsedValue) {
	if b.value.count > 1 {
		b.value.canonicalTextBytes++
	}
	b.value.canonicalTextBytes += item.textBytes()
	appendPrimitiveIdentityItem(&b.identity, item.atom.kind, item.identity, &b.identityLength)
}

func appendProjection(out *strings.Builder, text string) {
	if text == "" {
		return
	}
	if out.Len() != 0 {
		out.WriteByte(' ')
	}
	out.WriteString(text)
}

func (b *listValueBuilder) finish() parsedValue {
	b.value.canonical = b.canonical.String()
	b.value.namespaces = b.namespaces.first
	if b.needs.Has(NeedIdentity) {
		b.value.identity = b.identity.String()
		b.value.identityReady = true
	}
	switch {
	case b.collectItemIDs:
		b.value.ids = b.ids.String()
		b.value.idrefs = b.idrefs.String()
	case b.canonicalProjection&carriesID != 0:
		b.value.ids = b.value.canonical
	case b.canonicalProjection != 0:
		b.value.idrefs = b.value.canonical
	}
	return b.value
}

func (p *Program) evalUnion(id TypeID, t *typeDef, normalized string, options evalOptions, out *parsedValue) (string, error) {
	if t.facets.enumItemLimit > options.listItemLimit {
		// Union enumeration compares the selected member's typed value. Carry
		// only the largest list cardinality any effective literal can require;
		// nested unions inherit this demand through the copied options.
		options.listItemLimit = t.facets.enumItemLimit
	}
	var last error
	var unsupported error
	childOptions := options
	// Literal construction may skip the containing union's own facets, but
	// member selection always evaluates each member's complete value space.
	childOptions.enforceFacets = true
	for _, member := range t.union {
		memberNormalized, err := p.eval(member, normalized, childOptions, out)
		if err == nil {
			out.typeID = id
			return memberNormalized, nil
		}
		if unionTerminalError(err) {
			return "", err
		}
		last, unsupported = rememberUnionError(err, last, unsupported)
	}
	return "", unionFailure(last, unsupported)
}

func unionTerminalError(err error) bool {
	return errors.Is(err, ErrLimit) || errors.Is(err, ErrMetadata)
}

func rememberUnionError(err, last, unsupported error) (lastErr, unsupportedErr error) {
	if err == errUnsupportedEntity { //nolint:errorlint // Evaluation returns the diagnostic unwrapped (errUnsupportedEntity).
		unsupported = err
	}
	if last == nil {
		last = err
	}
	return last, unsupported
}

func unionFailure(last, unsupported error) error {
	if unsupported != nil {
		return unsupported
	}
	if last != nil {
		return last
	}
	return errNoUnionMember
}

func finalizeParsedValue(t *typeDef, value *parsedValue, normalized string, needs Needs) {
	if needs.Has(NeedIdentity) && !value.identityReady {
		value.identity = valueIdentityCanonical(value)
		value.identityReady = true
	}
	// Lists and unions project what their items and selected members carry.
	if t.variety != Atomic || t.carriers == 0 {
		return
	}
	if value.canonical == "" {
		value.canonical = atomicCanonical(t.builtin, &value.atom, normalized)
	}
	// An atomic type carries exactly one kind, inherited from xs:ID or
	// xs:IDREF through its base chain (enforced by Builder.Complete).
	if t.carriers&carriesID != 0 {
		value.ids = value.canonical
	} else {
		value.idrefs = value.canonical
	}
}

func primitiveNeeds(t *typeDef, needs Needs) primitiveValueNeed {
	var out primitiveValueNeed
	if needs.Has(NeedCanonical) || needs.Has(NeedIdentity) || t.carriers != 0 {
		out |= primitiveNeedCanonical
	}
	if needs.Has(NeedIdentity) {
		out |= primitiveNeedIdentity
	}
	if t.facets.length.Present || t.facets.minLength.Present || t.facets.maxLength.Present {
		out |= primitiveNeedLength
	}
	return out
}

func parseAtomic(out *parsedValue, t *typeDef, normalized string, resolver Resolver, needs primitiveValueNeed) error {
	if err := validateBuiltinDerived(t.builtin, normalized); err != nil {
		return err
	}
	out.atom.kind = t.primitive
	switch t.primitive {
	case primitiveString, primitiveAnyURI, primitiveBoolean, primitiveDecimal, primitiveFloat, primitiveDouble, primitiveDuration:
		return parseScalarAtomic(out, t.primitive, normalized, needs)
	case primitiveDate, primitiveDateTime, primitiveTime, primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return parseTemporalAtomic(out, t.primitive, normalized, needs)
	case primitiveHexBinary, primitiveBase64Binary:
		return parseBinaryAtomic(&out.atom, t.primitive, normalized, needs)
	case primitiveQName, primitiveNotation:
		return parseNameAtomic(&out.atom.expandedName, &out.atom.namespaceID, t.primitive, normalized, resolver)
	default:
		return ErrMetadata
	}
}

func parseScalarAtomic(out *parsedValue, kind primitiveKind, normalized string, needs primitiveValueNeed) error {
	//nolint:exhaustive // parseAtomic routes only scalar primitive kinds here.
	switch kind {
	case primitiveString, primitiveAnyURI:
		v, err := parseTextValue(kind, normalized, needs)
		out.atom.lexical = lexicalValue{canonical: v.canonical, length: v.length}
		return err
	case primitiveBoolean:
		v, err := ParseBooleanValue(normalized)
		out.atom.boolean = v
		return err
	case primitiveDecimal:
		v, err := parseDecimalValue(normalized)
		if needs.has(primitiveNeedCanonical) && err == nil {
			v.canonical = v.canonicalText()
			v.integerCanonical = v.integerCanonicalText()
		}
		out.atom.decimal = v
		return err
	case primitiveFloat, primitiveDouble:
		v, err := parseFloatValue(kind, normalized, needs)
		out.atom.float = v.value
		out.canonical = v.canonical
		return err
	case primitiveDuration:
		v, err := parseDurationValue(normalized)
		out.atom.duration = v
		return err
	default:
		return ErrMetadata
	}
}

func parseTemporalAtomic(out *parsedValue, kind primitiveKind, normalized string, needs primitiveValueNeed) error {
	//nolint:exhaustive // parseAtomic routes only temporal primitive kinds here.
	switch kind {
	case primitiveDate:
		v, err := parseDateValue(normalized)
		if err != nil {
			return err
		}
		out.atom.temporal = v.temporal()
		if needs.has(primitiveNeedCanonical) {
			out.canonical = v.canonicalText()
		}
		return nil
	case primitiveDateTime:
		v, err := parseDateTimeValue(normalized)
		if err != nil {
			return err
		}
		out.atom.temporal = v.temporal()
		if needs.has(primitiveNeedCanonical) {
			out.canonical = v.canonicalText()
		}
		return nil
	case primitiveTime:
		v, err := parseTimeValue(normalized)
		out.atom.time = v
		return err
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		v, err := parseGValue(kind, normalized)
		out.atom.g = v
		return err
	default:
		return ErrMetadata
	}
}

func parseBinaryAtomic(out *atomicValue, kind primitiveKind, normalized string, needs primitiveValueNeed) error {
	v, err := parseBinaryValue(kind, normalized, needs)
	out.lexical = lexicalValue(v)
	return err
}

// parseNameAtomic resolves one expanded name before the NOTATION declaration
// check. The resolver result is revalidated here. Without namespace context
// only an unprefixed NCName resolves, and a nil Notation callback declares no
// notation, so absent context cannot bypass the declaration check.
func parseNameAtomic(out *atomName, namespaceID *uint32, kind primitiveKind, normalized string, resolver Resolver) error {
	var name ExpandedName
	if resolver.QName == nil {
		if !lex.IsNCName(normalized) {
			return qnameFailure(normalized)
		}
		name = ExpandedName{Local: normalized}
	} else {
		resolved, ok := resolver.QName(normalized)
		if !ok || !lex.IsNCName(resolved.Local) {
			return qnameFailure(normalized)
		}
		name = resolved
	}
	if kind == primitiveNotation && (resolver.Notation == nil || !resolver.Notation(name)) {
		return errUndeclaredNotation
	}
	*out = atomName{Namespace: name.Namespace, Local: name.Local}
	*namespaceID = name.NamespaceID
	return nil
}

// qnameFailure separates a lexical QName syntax error from a well-formed name
// whose prefix has no binding. It runs only after admission has failed.
func qnameFailure(normalized string) error {
	if _, ok := lex.SplitQName(normalized); !ok {
		return errInvalidQName
	}
	return errUnresolvedQName
}

func atomicCanonical(builtin builtinKind, atom *atomicValue, source string) string {
	if builtin == builtinIntegerLexical {
		return atom.decimal.integerCanonicalText()
	}
	switch atom.kind {
	case primitiveString, primitiveAnyURI, primitiveHexBinary, primitiveBase64Binary:
		return atom.lexical.canonical
	case primitiveBoolean:
		if atom.boolean {
			return booleanCanonicalTrue
		}
		return booleanCanonicalFalse
	case primitiveDecimal:
		return atom.decimal.canonicalText()
	case primitiveDuration:
		// XSD 1.0 has no canonical duration lexical form. Keep the
		// whitespace-normalized source as the lexical projection while the
		// duration coordinates remain the value-space identity.
		return source
	case primitiveTime:
		return atom.time.canonicalText()
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return atom.g.canonicalText()
	case primitiveQName, primitiveNotation:
		return atom.expandedName.Local
	case primitiveDate, primitiveDateTime, primitiveFloat, primitiveDouble:
		// Float and date parsers write requested text directly to parsedValue.
	}
	return ""
}

func normalize(s string, mode WhitespaceMode) string {
	if mode == WhitespaceReplace {
		return lex.ReplaceXMLWhitespace(s)
	}
	if mode == WhitespaceCollapse {
		return lex.CollapseXMLWhitespace(s)
	}
	return s
}

func valueIdentityCanonical(v *parsedValue) string {
	if v.atom.kind == primitiveDuration {
		return durationIdentityCanonical(v.atom.duration)
	}
	if v.atom.kind == primitiveDecimal {
		// Integer-derived builtins share the decimal value space; their
		// integer presentation must not change equality with xs:decimal.
		return v.atom.decimal.canonicalText()
	}
	//nolint:exhaustive // Only g* values need a separate value-space identity projection.
	switch v.atom.kind {
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return v.atom.g.identityCanonical()
	}
	return v.canonical
}

func equalAtomic(a, b *atomicValue) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case primitiveString, primitiveAnyURI:
		return equalTextValues(&a.lexical, &b.lexical)
	case primitiveBoolean:
		return a.boolean == b.boolean
	case primitiveDecimal:
		return equalDecimalValues(a.decimal, b.decimal)
	case primitiveFloat, primitiveDouble:
		return equalFloatValues(a.float, b.float)
	case primitiveDuration:
		return equalDurationValues(a.duration, b.duration)
	case primitiveDate, primitiveDateTime:
		return equalTemporalValues(a.temporal, b.temporal)
	case primitiveTime:
		return equalTimeValues(a.time, b.time)
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return equalTemporalValues(a.g.temporal(), b.g.temporal())
	case primitiveHexBinary:
		return equalHexBinaryValues(&a.lexical, &b.lexical)
	case primitiveBase64Binary:
		return equalBase64BinaryValues(&a.lexical, &b.lexical)
	case primitiveQName, primitiveNotation:
		return equalExpandedNames(a.expandedName, b.expandedName)
	default:
		return false
	}
}

func compareAtomic(a, b *atomicValue) (orderedFacetRelation, bool) {
	if a.kind != b.kind {
		return orderedFacetIncomparable, false
	}
	switch a.kind {
	case primitiveDecimal:
		return orderedFacetRelationFromInt(compareDecimalValues(a.decimal, b.decimal)), true
	case primitiveFloat, primitiveDouble:
		return floatRelation(a.float, b.float), true
	case primitiveDuration:
		return compareDurationValues(a.duration, b.duration), true
	case primitiveDate, primitiveDateTime:
		return compareTemporalValues(a.temporal, b.temporal), true
	case primitiveTime:
		return compareTimePartial(a.time, b.time), true
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return compareTemporalValues(a.g.temporal(), b.g.temporal()), true
	case primitiveString, primitiveBoolean, primitiveHexBinary, primitiveBase64Binary, primitiveAnyURI, primitiveQName, primitiveNotation:
		return orderedFacetIncomparable, false
	}
	return orderedFacetIncomparable, false
}

// prepareBase64Canonical compacts one document-local value when an
// enumeration comparison needs its value-space spelling. Schema literals are
// parsed with primitiveNeedCanonical and are ready before publication.
func prepareBase64Canonical(binary *lexicalValue) {
	if binary.canonicalReady {
		return
	}
	binary.canonical = removeXMLWhitespace(binary.canonical)
	binary.canonicalReady = true
}

func applyFacets(t *typeDef, value *parsedValue, normalized string, scratch *Scratch, budget *evaluationBudget) error {
	f := &t.facets
	if err := applyLengthFacet(f, value); err != nil {
		return err
	}
	if err := applyDigitFacets(f, value); err != nil {
		return err
	}
	if err := applyBounds(f.lower.effective, f.upper.effective, value); err != nil {
		return err
	}
	if err := applyPatternFacets(f.patterns, normalized, scratch, budget); err != nil {
		return err
	}
	return applyEnumerationFacets(f, value)
}

// applyNonBoundFacets applies the facets of f other than its ordered bounds,
// in the order applyFacets applies them.
func applyNonBoundFacets(f *facetProgram, value *parsedValue, normalized string, scratch *Scratch, budget *evaluationBudget) error {
	if err := applyLengthFacet(f, value); err != nil {
		return err
	}
	if err := applyDigitFacets(f, value); err != nil {
		return err
	}
	if err := applyPatternFacets(f.patterns, normalized, scratch, budget); err != nil {
		return err
	}
	return applyEnumerationFacets(f, value)
}

func applyLengthFacet(f *facetProgram, value *parsedValue) error {
	if !f.length.Present && !f.minLength.Present && !f.maxLength.Present {
		return nil
	}
	// XSD 1.0 treats QName and NOTATION length facets as always satisfied;
	// their lexical namespace spelling is schema-owned.
	if !value.isList && (value.atom.kind == primitiveQName || value.atom.kind == primitiveNotation) {
		return nil
	}
	length := value.count
	if !value.isList {
		length = value.atom.lexical.length
	}
	if lengthFacetViolation(f, length) {
		return errLengthFacet
	}
	return nil
}

func lengthFacetViolation(f *facetProgram, length uint32) bool {
	return f.length.Present && length != f.length.Value ||
		f.minLength.Present && length < f.minLength.Value ||
		f.maxLength.Present && length > f.maxLength.Value
}

func applyDigitFacets(f *facetProgram, value *parsedValue) error {
	if !f.totalDigits.Present && !f.fractionDigits.Present {
		return nil
	}
	if value.atom.kind != primitiveDecimal {
		return ErrMetadata
	}
	if digitFacetViolation(f, value.atom.decimal.totalDigits, value.atom.decimal.fractionDigits) {
		return errDigitFacet
	}
	return nil
}

func digitFacetViolation(f *facetProgram, total, fraction uint32) bool {
	return f.totalDigits.Present && total > f.totalDigits.Value ||
		f.fractionDigits.Present && fraction > f.fractionDigits.Value
}

// applyPatternFacets matches normalized against every group ending at last, a
// base's groups before those a restriction adds (patternGroup.baseFirst), and
// stops at the first group that fails or exhausts budget. It nests one call a
// group, and a type declares at most one, so BuilderOptions.MaxDepth bounds
// the nesting.
func applyPatternFacets(last *patternGroup, normalized string, scratch *Scratch, budget *evaluationBudget) error {
	if last == nil {
		return nil
	}
	if last.inherited != nil {
		if err := applyPatternFacets(last.inherited, normalized, scratch, budget); err != nil {
			return err
		}
	}
	matched, err := matchPatternGroupString(last.alternatives, normalized, scratch, budget)
	if err != nil {
		return err
	}
	if !matched {
		return errPatternFacet
	}
	return nil
}

func matchPatternGroupString(group []*Pattern, lexical string, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	for _, pattern := range group {
		matched, err := budget.matchString(pattern, lexical, scratch)
		if err != nil {
			return false, err
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}

func applyEnumerationFacets(f *facetProgram, value *parsedValue) error {
	if f.enumeration == nil {
		return nil
	}
	if f.enumBase64 {
		prepareBase64EnumerationValue(value)
	}
	if !f.enumeration.contains(value) {
		return errEnumerationFacet
	}
	return nil
}

// prepareBase64EnumerationValue compacts a base64Binary value. A list needs
// none: an item's text holds no whitespace.
func prepareBase64EnumerationValue(value *parsedValue) {
	if !value.isList && value.atom.kind == primitiveBase64Binary {
		prepareBase64Canonical(&value.atom.lexical)
	}
}

// applyBounds orders value against the effective bound of each side of a
// type (sideBounds); a nil bound leaves its side open.
func applyBounds(lower, upper *boundValue, value *parsedValue) error {
	if lower != nil {
		relation, ok := compareAtomic(&value.atom, &lower.value)
		if !ok || !orderedFacetLowerBoundAccepts(lower.exclusive, relation) {
			return errLowerBoundFacet
		}
	}
	if upper != nil {
		relation, ok := compareAtomic(&value.atom, &upper.value)
		if !ok || !orderedFacetUpperBoundAccepts(upper.exclusive, relation) {
			return errUpperBoundFacet
		}
	}
	return nil
}
