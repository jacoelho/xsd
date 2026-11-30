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
	canonical string
	// The immutable identity payload excludes framing until IdentityKey is used.
	identity string
	// projection holds the xs:ID projection followed by the xs:IDREF
	// projection; idsLength splits them. A list or union value can carry both.
	projection        string
	identityTextBytes int
	typeID            TypeID
	idsLength         uint32
	identityKind      PrimitiveKind
	flags             valueFlags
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
)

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
type parsedValue struct {
	canonical          string
	identity           string
	ids                string
	idrefs             string
	items              []parsedValue
	atom               atomicValue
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
// durations (durationValue); FloatValue states how NaN relates. String,
// boolean, hexBinary, base64Binary, anyURI, QName and NOTATION values have no
// order.
//
// A value type holds a value and representations of it, never a fact that
// only one schema relation reads. Such a fact belongs to the owner of that
// relation, as the day offset of an xs:time bound belongs to boundValue.
type atomicValue struct {
	expandedName ExpandedName
	lexical      lexicalValue
	time         timeValue
	duration     durationValue
	temporal     temporalValue
	decimal      decimalValue
	g            gValue
	float        float64
	kind         PrimitiveKind
	boolean      bool
}

type lexicalValue struct {
	Canonical string
	Length    uint32
	// canonicalReady distinguishes compact base64 text from admitted lexical text.
	canonicalReady bool
}

// Type returns the type program ID that accepted the value.
func (v Value) Type() TypeID { return v.typeID }

// CanonicalText returns the canonical lexical projection when requested.
func (v Value) CanonicalText() string { return v.canonical }

// HasQualifiedNames reports whether the accepted value contains QName or NOTATION values.
func (v Value) HasQualifiedNames() bool { return v.flags&valueQualifiedNames != 0 }

// HasIdentity reports whether the value-space identity projection was requested.
func (v Value) HasIdentity() bool { return v.flags&valueHasIdentity != 0 }

// IdentityTextBytes returns the byte length of v's canonical text when
// HasIdentity is true, and 0 otherwise.
func (v Value) IdentityTextBytes() int { return v.identityTextBytes }

// IdentityKey serializes the value-space identity projection when requested.
func (v Value) IdentityKey() string {
	if !v.HasIdentity() {
		return ""
	}
	if v.flags&valueList != 0 {
		return framedListIdentityKey(v.identity)
	}
	return primitiveIdentityKey(v.identityKind, v.identity)
}

// IDs returns the space-separated xs:ID document-identity projection.
func (v Value) IDs() string { return v.projection[:v.idsLength] }

// IDRefs returns the space-separated xs:IDREF document-identity projection.
func (v Value) IDRefs() string { return v.projection[v.idsLength:] }

// CarriesDocumentIdentity reports whether v has an ID or IDREF projection or
// an ID-carrying type, the facts document identity records.
func (v Value) CarriesDocumentIdentity() bool {
	return v.projection != "" || v.flags&valueIDTyped != 0
}

// IDTyped reports whether the validating type carries xs:ID (I-016),
// independently of whether this value selected an ID member or item.
func (v Value) IDTyped() bool { return v.flags&valueIDTyped != 0 }

// Equal compares values in their typed value space. It does not compare source
// lexical or canonical spellings.
func (v Value) Equal(other Value) bool {
	if !v.HasIdentity() || !other.HasIdentity() {
		return false
	}
	if v.flags&valueList != other.flags&valueList {
		return false
	}
	// List identities frame each item with its own primitive kind, so empty
	// lists of any item type are equal (I-017).
	if v.flags&valueList == 0 && v.identityKind != other.identityKind {
		return false
	}
	return v.identity == other.identity
}

// Validate parses, normalizes, and validates one lexical value against an
// immutable type program. limits bound this value evaluation; every field must
// be positive.
func (p *Program) Validate(id TypeID, lexical string, resolver Resolver, needs Needs, limits EvaluationLimits, scratch *Scratch) (Value, error) {
	if p == nil || !p.sealed {
		return Value{}, ErrMetadata
	}
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return Value{}, err
	}
	return p.validateValueWithBudget(id, lexical, &evaluationRequest{
		resolver: resolver, needs: needs, scratch: scratch, budget: &budget,
	})
}

// ValidateBytes validates UTF-8 XML 1.0 character data already admitted by
// the stream boundary. It does not repeat XML character validation. The input
// is borrowed for the call and is never retained by the result or program.
func (p *Program) ValidateBytes(id TypeID, lexical []byte, resolver Resolver, needs Needs, limits EvaluationLimits, scratch *Scratch) (Value, error) {
	if p == nil || !p.sealed {
		return Value{}, ErrMetadata
	}
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return Value{}, err
	}
	return p.validateBorrowedBytes(id, lexical, resolver, needs, scratch, &budget)
}

// ValidateAdmitted validates UTF-8 XML 1.0 character data that the caller has
// already admitted at its input boundary. It does not repeat XML admission;
// returned canonical or identity projections may retain the immutable input
// string.
func (p *Program) ValidateAdmitted(id TypeID, lexical string, resolver Resolver, needs Needs, limits EvaluationLimits, scratch *Scratch) (Value, error) {
	if p == nil || !p.sealed {
		return Value{}, ErrMetadata
	}
	budget, err := newEvaluationBudget(limits)
	if err != nil {
		return Value{}, err
	}
	return p.validateValueWithBudget(id, lexical, &evaluationRequest{
		resolver: resolver, needs: needs, scratch: scratch, budget: &budget, admitted: true,
	})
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
		resolver: resolver, needs: needs, scratch: &b.scratch, budget: &budget,
	})
}

// AdmitEnumeration returns lexical as an enumeration literal of a restriction
// of base. It must be a value of base, every facet of base included, as an
// instance value is; resolver supplies its QName and NOTATION context. Each
// call is one top-level evaluation and charges the builder's aggregate pattern
// account, as Validate does.
func (b *Builder) AdmitEnumeration(base TypeID, lexical string, resolver Resolver) (EnumerationLiteral, error) {
	budget, err := b.literalBudget()
	if err != nil {
		return EnumerationLiteral{}, err
	}
	literal := EnumerationLiteral{admission: b.admission(base), lexicalBytes: len(lexical)}
	_, err = b.program.eval(base, lexical, evalOptions{
		resolver:           resolver,
		needs:              NeedCanonical | NeedIdentity,
		retainAllListItems: true,
		enforceFacets:      true,
		scratch:            &b.scratch,
		work:               &budget,
	}, &literal.value)
	if err != nil {
		return EnumerationLiteral{}, describeValueFailure(b.program, base, lexical, &literal.value, err)
	}
	return literal, nil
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
		return BoundLiteral{}, facetFailure(msgOrderedAtomicRequired)
	}
	var v parsedValue
	normalized, err := p.eval(base, lexical, evalOptions{scratch: &b.scratch, work: &budget}, &v)
	if err != nil {
		return BoundLiteral{}, describeValueFailure(p, base, lexical, &v, err)
	}
	admission := newBoundAdmission(&t.facets, facet, &v.atom)
	if err = admission.applyNonBound(&v, normalized, &b.scratch, &budget); err != nil {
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
	lower, upper := a.base.lower, a.base.upper
	switch a.restated {
	case lowerBoundSide:
		if err := applyInclusiveBounds(lowerBoundSide, lower, v); err != nil {
			return err
		}
		return applyBounds(nil, upper, v)
	case upperBoundSide:
		if err := applyBounds(lower, nil, v); err != nil {
			return err
		}
		return applyInclusiveBounds(upperBoundSide, upper, v)
	case noBoundSide:
	}
	return applyBounds(lower, upper, v)
}

// applyInclusiveBounds orders value against the inclusive bounds among
// bounds, the bounds of one side.
func applyInclusiveBounds(side boundSide, bounds []boundValue, value *parsedValue) error {
	for i := range bounds {
		if bounds[i].exclusive {
			continue
		}
		lowers, uppers := bounds[i:i+1], []boundValue(nil)
		if side == upperBoundSide {
			lowers, uppers = uppers, lowers
		}
		if err := applyBounds(lowers, uppers, value); err != nil {
			return err
		}
	}
	return nil
}

func (a boundAdmission) nonBoundFacets() facetProgram {
	if a.restated != noBoundSide {
		return facetProgram{patterns: a.base.patterns}
	}
	nonBound := *a.base
	nonBound.lower, nonBound.upper = nil, nil
	return nonBound
}

func (a boundAdmission) boundFacets() facetProgram {
	checked := facetProgram{lower: a.base.lower, upper: a.base.upper}
	switch a.restated {
	case lowerBoundSide:
		checked.lower = inclusiveBounds(checked.lower)
	case upperBoundSide:
		checked.upper = inclusiveBounds(checked.upper)
	case noBoundSide:
	}
	return checked
}

// typeWithFacets returns t restricted to checked, the facets a rejected
// literal was checked against, for describing the failure.
func typeWithFacets(t *typeDef, checked facetProgram) typeDef {
	described := *t
	described.facets = checked
	return described
}

// restatesExclusiveBound reports whether literal equals the effective
// exclusive bound among side, the bounds of base on the restated facet's side.
func restatesExclusiveBound(side []boundValue, literal *atomicValue) bool {
	effective, ok := findBound(side, true)
	if !ok {
		return false
	}
	return equalAtomic(literal, &effective.value)
}

func inclusiveBounds(bounds []boundValue) []boundValue {
	return slices.DeleteFunc(slices.Clone(bounds), func(bound boundValue) bool { return bound.exclusive })
}

// validateBorrowedBytes admits raw bytes and retains the accumulated work when
// an unsupported raw shape falls through to normalized evaluation.
func (p *Program) validateBorrowedBytes(id TypeID, lexical []byte, resolver Resolver, needs Needs, scratch *Scratch, budget *evaluationBudget) (Value, error) {
	if needs == 0 && (id == AnySimpleTypeID || id == builtinString) {
		if err := budget.charge(lexicalLength(len(lexical))); err != nil {
			return Value{}, err
		}
		return Value{typeID: id}, nil
	}
	if id == NoType || needs != 0 {
		return p.validateValueWithBudget(id, string(lexical), &evaluationRequest{
			resolver: resolver, needs: needs, scratch: scratch, budget: budget, admitted: true,
		})
	}
	handled, err := p.evalBytes(id, lexical, scratch, budget, 0)
	if err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	if handled {
		return Value{typeID: id}, nil
	}
	return p.validateValueWithBudget(id, string(lexical), &evaluationRequest{
		resolver: resolver, needs: needs, scratch: scratch, budget: budget, admitted: true,
	})
}

func (p *Program) evalBytes(id TypeID, lexical []byte, scratch *Scratch, budget *evaluationBudget, depth int) (bool, error) {
	if err := budget.charge(lexicalLength(len(lexical))); err != nil {
		return true, err
	}
	if p.maxDepth != 0 && depth >= int(p.maxDepth) {
		return true, ErrLimit
	}
	t, ok := p.typeDef(id)
	if !ok {
		return true, ErrMetadata
	}
	switch t.variety { //nolint:exhaustive // default rejects varietyDiscarded.
	case Atomic:
		return validateAtomicBytesFast(t, lexical, scratch, budget)
	case Union:
		return p.evalUnionBytes(t, lexical, scratch, budget, depth)
	case List:
		return p.evalListBytes(t, lexical, budget, depth)
	default:
		return true, ErrMetadata
	}
}

func (p *Program) evalListBytes(t *typeDef, lexical []byte, budget *evaluationBudget, depth int) (bool, error) {
	if t.facets.raw.kind != rawPlanNMTokens {
		return false, nil
	}
	return true, p.scanNMTokensListBytes(t, lexical, budget, depth)
}

func (p *Program) evalUnionBytes(t *typeDef, lexical []byte, scratch *Scratch, budget *evaluationBudget, depth int) (bool, error) {
	if t.carriers != 0 || t.facets.present != 0 || hasXMLWhitespaceBytes(lexical) {
		return false, nil
	}
	var last, unsupported error
	for _, member := range t.union {
		handled, err := p.evalBytes(member, lexical, scratch, budget, depth+1)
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
// its per-group work instead.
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
	if b == nil || b.limit == 0 {
		return ErrMetadata
	}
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
	if f.raw.kind.scansWhitespaceFreeText() && hasXMLWhitespaceBytes(text) {
		return false, nil
	}
	var err error
	switch f.raw.kind {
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
	if len(f.patterns) == 0 && len(f.enumGroups) == 0 {
		return nil
	}
	return applyPatternAndEnumerationBytes(f, text, scratch, budget)
}

func applyPatternAndEnumerationBytes(f *facetProgram, text []byte, scratch *Scratch, budget *evaluationBudget) error {
	if len(f.patterns) != 0 {
		if err := applyPatternFacetsBytes(f.patterns, text, scratch, budget); err != nil {
			return err
		}
	}
	for i := range f.enumGroups {
		if !f.enumGroups[i].matchesBytes(text) {
			return errEnumerationFacet
		}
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
	length, err := checkedUint32(count, msgStringLengthLimit)
	if err != nil {
		return err
	}
	if lengthFacetViolation(f, length) {
		return errLengthFacet
	}
	return nil
}

func applyPatternFacetsBytes(patterns [][]*Pattern, lexical []byte, scratch *Scratch, budget *evaluationBudget) error {
	for _, group := range patterns {
		matched, err := matchPatternGroupBytes(group, lexical, scratch, budget)
		if err != nil {
			return err
		}
		if !matched {
			return errPatternFacet
		}
	}
	return nil
}

func matchPatternGroupBytes(group []*Pattern, lexical []byte, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	for _, pattern := range group {
		matcherScratch := (*xsdregex.Scratch)(nil)
		if scratch != nil {
			matcherScratch = &scratch.pattern
		}
		matched, err := budget.matchBytes(pattern, lexical, matcherScratch)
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
// whitespace inside. base64Binary admits whitespace between its characters,
// so such a value has no normal form within the borrowed bytes; a name or an
// anyURI with whitespace inside is the typed evaluator's to reject.
func (k rawEvaluationKind) scansWhitespaceFreeText() bool {
	return k == rawPlanName || k == rawPlanAnyURI || k == rawPlanPrimitive
}

// validateNameOrAnyURIText admits text, free of XML whitespace, to the lexical
// space of a type whose raw plan is rawPlanName or rawPlanAnyURI and applies
// its length facets.
func validateNameOrAnyURIText(t *typeDef, text []byte) error {
	if t.facets.raw.kind == rawPlanAnyURI {
		return validateAnyURIText(&t.facets, text)
	}
	if err := validateNameLexicalBytes(t.builtin, text); err != nil {
		return err
	}
	return validateTextLengthBytes(&t.facets, text)
}

// validateNameLexicalBytes checks text against the built-in rule of a string
// type that rawLexicalKind gives rawPlanName, as validateBuiltinDerived does.
func validateNameLexicalBytes(builtin BuiltinKind, text []byte) error {
	switch builtin { //nolint:exhaustive // rawLexicalKind gives rawPlanName to these rules only.
	case builtinNameLexical:
		if !lex.IsXMLNameBytes(text) {
			return errors.New(msgInvalidName)
		}
	case builtinNCNameLexical:
		if !lex.IsNCNameBytes(text) {
			return errors.New(msgInvalidNCName)
		}
	case builtinNMTOKENLexical:
		if !lex.IsNMTOKENBytes(text) {
			return errors.New(msgInvalidNMTOKEN)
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
	length, err := checkedUint32(characters, msgAnyURILengthLimit)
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
func validatePrimitiveLexicalBytes(primitive PrimitiveKind, text []byte) error {
	switch primitive {
	case PrimitiveBoolean:
		return validateBooleanLexical(text)
	case PrimitiveFloat:
		return validateFloatLexical(text, 32)
	case PrimitiveDouble:
		return validateFloatLexical(text, 64)
	case PrimitiveDuration:
		return validateDurationLexical(text)
	case PrimitiveDateTime, primitiveTime, primitiveDate, primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return validateTemporalLexical(primitive, text)
	case PrimitiveHexBinary:
		return validateHexBinaryLexical(text)
	case PrimitiveBase64Binary:
		return validateBase64BinaryLexical(text)
	case PrimitiveString, PrimitiveDecimal, PrimitiveAnyURI, PrimitiveQName, PrimitiveNotation:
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
	t.facets.raw = rawEvaluationPlan{}
	switch t.variety { //nolint:exhaustive // unions select a member; they have no plan of their own.
	case List:
		if rawNMTokensPlan(t, item) {
			t.facets.raw.kind = rawPlanNMTokens
		}
	case Atomic:
		if kind := rawLexicalKind(t); t.facets.present&^rawTextFacets(t, kind) == 0 {
			t.facets.raw.kind = kind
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
	case PrimitiveString:
		switch t.builtin { //nolint:exhaustive // every other built-in rule keeps the typed evaluator.
		case BuiltinNone:
			return rawPlanString
		case builtinNameLexical, builtinNCNameLexical, builtinNMTOKENLexical:
			return rawPlanName
		}
	case PrimitiveAnyURI:
		return rawPlanAnyURI
	case PrimitiveDecimal:
		switch t.builtin { //nolint:exhaustive // every other built-in rule belongs to a string type.
		case BuiltinNone:
			return rawPlanDecimal
		case BuiltinInteger:
			return rawPlanInteger
		}
	case PrimitiveBoolean, PrimitiveFloat, PrimitiveDouble, PrimitiveDuration,
		primitiveDate, PrimitiveDateTime, primitiveTime,
		primitiveGYearMonth, primitiveGYear, primitiveGMonthDay,
		primitiveGDay, primitiveGMonth, PrimitiveHexBinary, PrimitiveBase64Binary:
		return rawPlanPrimitive
	case PrimitiveQName, PrimitiveNotation:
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
		if textEnumerationBytesSupported(t.facets.enumGroups, t.primitive) {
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
	if item.variety != Atomic || item.primitive != PrimitiveString || item.builtin != builtinNMTOKENLexical ||
		item.carriers != 0 || item.whitespace != WhitespaceCollapse || item.facets.present != 0 {
		return false
	}
	return true
}

// textEnumerationBytesSupported reports whether every literal of groups is a
// value of kind, string or anyURI, whose normal form is its equality key.
func textEnumerationBytesSupported(groups []enumerationGroup, kind PrimitiveKind) bool {
	for i := range groups {
		literals := groups[i].literals
		if len(literals) == 0 {
			return false
		}
		for j := range literals {
			literal := &literals[j]
			if !textEnumerationLiteralSupported(literal, kind) {
				return false
			}
		}
	}
	return true
}

func textEnumerationLiteralSupported(literal *parsedValue, kind PrimitiveKind) bool {
	if literal.isList || literal.atom.kind != kind {
		return false
	}
	return literal.atom.lexical.Canonical != "" || literal.canonical == ""
}

//nolint:gocognit // One scanner keeps item discovery, work and depth admission, and lexical validation in evaluation order.
func (p *Program) scanNMTokensListBytes(t *typeDef, lexical []byte, budget *evaluationBudget, depth int) error {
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
		// Only an actual item enters the next evaluation depth; empty lists
		// must still reach their facets and any enclosing union fallback.
		if p.maxDepth != 0 && depth+1 >= int(p.maxDepth) {
			return ErrLimit
		}
		if !lex.IsNMTOKENBytes(field) {
			return errors.New(msgInvalidNMTOKEN)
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
	admitted bool
}

func (p *Program) validateValueWithBudget(id TypeID, lexical string, request *evaluationRequest) (Value, error) {
	if p == nil || id == NoType {
		return Value{}, ErrMetadata
	}
	t, ok := p.typeDef(id)
	if !ok {
		return Value{}, ErrMetadata
	}
	if out, handled, err := validatePlainString(id, t, lexical, request); handled {
		return out, err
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
		admitted:      request.admitted,
	}, &v)
	if err != nil {
		return Value{}, describeValueFailure(p, id, lexical, &v, err)
	}
	out := projectValue(&v, request.needs)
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
		out.flags |= valueIDTyped
	}
	ids, idrefs := value.ids, value.idrefs
	idsLength, err := checkedUint32(len(ids), "identity projection exceeds limit")
	if err != nil {
		return ErrLimit
	}
	// Concatenation returns the non-empty operand without allocating.
	out.projection = ids + idrefs
	out.idsLength = idsLength
	return nil
}

func validatePlainString(id TypeID, t *typeDef, lexical string, request *evaluationRequest) (Value, bool, error) {
	if t.variety != Atomic || t.primitive != PrimitiveString || t.builtin != BuiltinNone ||
		t.whitespace != WhitespacePreserve || t.carriers != 0 || t.facets.present != 0 {
		return Value{}, false, nil
	}
	if err := request.budget.charge(lexicalLength(len(lexical))); err != nil {
		return Value{}, true, err
	}
	if !request.admitted {
		if err := validateXMLString(lexical); err != nil {
			return Value{}, true, err
		}
	}
	out := Value{typeID: id}
	if request.needs.Has(NeedCanonical) {
		out.canonical = lexical
	}
	if request.needs.Has(NeedIdentity) {
		out.identity = lexical
		out.identityKind = PrimitiveString
		out.identityTextBytes = len(lexical)
		out.flags |= valueHasIdentity
	}
	return out, true, nil
}

func canValidateUnprojectedName(t *typeDef, needs Needs) bool {
	return needs == 0 && t.variety == Atomic && t.builtin == BuiltinNone &&
		t.carriers == 0 && t.facets.present == 0 &&
		(t.primitive == PrimitiveQName || t.primitive == PrimitiveNotation)
}

func (p *Program) validateUnprojectedName(id TypeID, t *typeDef, lexical string, request *evaluationRequest) (Value, error) {
	if err := p.admitEvaluation(id, lexical, evalOptions{
		work: request.budget, admitted: request.admitted,
	}); err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	var name ExpandedName
	if err := parseNameAtomic(&name, t.primitive, normalize(lexical, t.whitespace), request.resolver); err != nil {
		return Value{}, describeValueFailure(p, id, lexical, nil, err)
	}
	return Value{typeID: id, flags: valueQualifiedNames}, nil
}

func projectValue(v *parsedValue, needs Needs) Value {
	out := Value{typeID: v.typeID}
	if needs.Has(NeedCanonical) {
		out.canonical = v.canonical
	}
	if needs.Has(NeedIdentity) {
		out.identity = v.identity
		out.identityKind = v.atom.kind
		out.identityTextBytes = v.textBytes()
		out.flags |= valueHasIdentity
	}
	if v.isList {
		out.flags |= valueList
	}
	if v.hasQualifiedNames() {
		out.flags |= valueQualifiedNames
	}
	return out
}

// textBytes is the byte length of the canonical text. A list's canonical text
// is built only on request, so the list builder keeps its length.
func (v *parsedValue) textBytes() int {
	if v.isList {
		return v.canonicalTextBytes
	}
	return len(v.canonical)
}

func (v *parsedValue) hasQualifiedNames() bool {
	return v.listQualifiedNames || v.atom.kind == PrimitiveQName || v.atom.kind == PrimitiveNotation
}

type evalOptions struct {
	resolver           Resolver
	scratch            *Scratch
	work               *evaluationBudget
	depth              int
	listItemLimit      uint32
	needs              Needs
	retainAllListItems bool
	enforceFacets      bool
	admitted           bool
}

func (p *Program) eval(id TypeID, lexical string, options evalOptions, out *parsedValue) (string, error) {
	if err := p.admitEvaluation(id, lexical, options); err != nil {
		return "", err
	}
	options.depth++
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

func (p *Program) admitEvaluation(id TypeID, lexical string, options evalOptions) error {
	if id == NoType {
		return ErrMetadata
	}
	if options.work != nil {
		if err := options.work.charge(lexicalLength(len(lexical))); err != nil {
			return err
		}
	} // Normalization and list tokenization preserve admitted XML characters.
	if options.depth == 0 && !options.admitted {
		if err := validateXMLString(lexical); err != nil {
			return err
		}
	}

	if p.maxDepth != 0 && options.depth >= int(p.maxDepth) {
		return ErrLimit
	}
	return nil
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
	if parseNeeds.Has(primitiveNeedCanonical) && (value.canonical == "" || t.builtin == BuiltinInteger) {
		value.canonical = atomicCanonical(t.builtin, &value.atom, normalized)
	}
	return nil
}

func (p *Program) evalList(id TypeID, t *typeDef, normalized string, options evalOptions) (parsedValue, error) {
	builder, err := p.newListValueBuilder(id, t, normalized, options)
	if err != nil {
		return parsedValue{}, err
	}
	for start := 0; ; {
		field, next, ok := lex.NextXMLField(normalized, start)
		if !ok {
			break
		}
		item, err := p.evalListField(&builder.value, t, field, options)
		if err != nil {
			return parsedValue{}, err
		}
		builder.append(item)
		start = next
	}
	return builder.finish(), nil
}

type listValueBuilder struct {
	canonical      strings.Builder
	identity       strings.Builder
	ids            strings.Builder
	idrefs         strings.Builder
	value          parsedValue
	identityLength [20]byte
	needs          Needs
	keepItems      bool
	// canonicalProjection is the carrier of an atomic item type: each item
	// projects its canonical text, so the canonical list is the projection.
	canonicalProjection identityCarriers
	// collectItemIDs concatenates the ID/IDREF projection of each item when
	// the projection depends on the union member that accepted it.
	collectItemIDs bool
}

// newListValueBuilder retains items only for enumeration comparison.
// Enumeration-literal construction (retainAllListItems) keeps every item under
// its construction limits. Otherwise, with K the largest list-literal item
// count of any applicable enumeration, an input of N items retains all of them
// when N <= K and none otherwise, so temporary storage is at most K parsed
// values; a list that retained fewer items than it holds equals no literal.
// Every item is still evaluated and charged.
func (p *Program) newListValueBuilder(id TypeID, t *typeDef, normalized string, options evalOptions) (listValueBuilder, error) {
	itemLimit := max(options.listItemLimit, t.facets.enumItemLimit)
	b := listValueBuilder{
		value: parsedValue{typeID: id, isList: true},
		needs: options.needs,
	}
	if item, ok := p.typeDef(t.listItem); ok && item.variety == Atomic {
		b.canonicalProjection = item.carriers
	} else {
		b.collectItemIDs = t.carriers != 0
	}
	if !options.retainAllListItems && itemLimit == 0 {
		return b, nil
	}
	count := uint64(lex.XMLFieldCount(normalized)) //nolint:gosec // A field count is non-negative.
	if count > uint64(^uint32(0)) {
		return listValueBuilder{}, ErrLimit
	}
	retained := count
	if !options.retainAllListItems && count > uint64(itemLimit) {
		retained = 0
	}
	if retained != 0 {
		b.keepItems = true
		b.value.items = make([]parsedValue, 0, int(retained))
	}
	return b, nil
}

func (p *Program) evalListField(value *parsedValue, t *typeDef, field string, options evalOptions) (parsedValue, error) {
	if value.count == ^uint32(0) {
		return parsedValue{}, ErrLimit
	}
	value.count++
	// Literal construction may skip the containing list's own facets, but an
	// item is a value of its declared item type and must always satisfy that
	// type's facets.
	options.enforceFacets = true
	var item parsedValue
	_, err := p.eval(t.listItem, field, options, &item)
	return item, err
}

func (b *listValueBuilder) append(item parsedValue) {
	b.value.listQualifiedNames = b.value.listQualifiedNames || item.hasQualifiedNames()
	if b.keepItems {
		b.value.items = append(b.value.items, item)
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

func (b *listValueBuilder) appendCanonical(text string) {
	if b.canonical.Len() != 0 {
		b.canonical.WriteByte(' ')
	}
	b.canonical.WriteString(text)
}

func (b *listValueBuilder) appendIdentity(item parsedValue) {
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
	return errors.New(msgNoUnionMember)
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

func validateXMLString(lexical string) error {
	if !utf8.ValidString(lexical) {
		return errors.New(msgInvalidUTF8)
	}
	for _, r := range lexical {
		if !lex.IsXMLChar(r) {
			return errors.New(msgInvalidXMLCharacter)
		}
	}
	return nil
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
	if err := validateBuiltinDerived(builtinDerivedInput{Norm: normalized, Kind: t.builtin}); err != nil {
		return err
	}
	out.atom.kind = t.primitive
	switch t.primitive {
	case PrimitiveString, PrimitiveAnyURI, PrimitiveBoolean, PrimitiveDecimal, PrimitiveFloat, PrimitiveDouble, PrimitiveDuration:
		return parseScalarAtomic(out, t.primitive, normalized, needs)
	case primitiveDate, PrimitiveDateTime, primitiveTime, primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return parseTemporalAtomic(out, t.primitive, normalized, needs)
	case PrimitiveHexBinary, PrimitiveBase64Binary:
		return parseBinaryAtomic(&out.atom, t.primitive, normalized, needs)
	case PrimitiveQName, PrimitiveNotation:
		return parseNameAtomic(&out.atom.expandedName, t.primitive, normalized, resolver)
	default:
		return ErrMetadata
	}
}

func parseScalarAtomic(out *parsedValue, kind PrimitiveKind, normalized string, needs primitiveValueNeed) error {
	//nolint:exhaustive // parseAtomic routes only scalar primitive kinds here.
	switch kind {
	case PrimitiveString, PrimitiveAnyURI:
		v, err := parseTextValue(kind, normalized, needs)
		out.atom.lexical = lexicalValue{Canonical: v.Canonical, Length: v.Length}
		return err
	case PrimitiveBoolean:
		v, err := ParseBooleanValue(normalized)
		out.atom.boolean = v
		return err
	case PrimitiveDecimal:
		v, err := parseDecimalValue(normalized)
		if needs.Has(primitiveNeedCanonical) && err == nil {
			v.Canonical = v.CanonicalText()
			v.IntegerCanonical = v.IntegerCanonicalText()
		}
		out.atom.decimal = v
		return err
	case PrimitiveFloat, PrimitiveDouble:
		v, err := parseFloatValue(kind, normalized, needs)
		out.atom.float = v.Value
		out.canonical = v.Canonical
		return err
	case PrimitiveDuration:
		v, err := parseDurationValue(normalized)
		out.atom.duration = v
		return err
	default:
		return ErrMetadata
	}
}

func parseTemporalAtomic(out *parsedValue, kind PrimitiveKind, normalized string, needs primitiveValueNeed) error {
	//nolint:exhaustive // parseAtomic routes only temporal primitive kinds here.
	switch kind {
	case primitiveDate:
		v, err := parseDateValue(normalized)
		if err != nil {
			return err
		}
		out.atom.temporal = v.Temporal()
		if needs.Has(primitiveNeedCanonical) {
			out.canonical = v.CanonicalText()
		}
		return nil
	case PrimitiveDateTime:
		v, err := parseDateTimeValue(normalized)
		if err != nil {
			return err
		}
		out.atom.temporal = v.Temporal()
		if needs.Has(primitiveNeedCanonical) {
			out.canonical = v.CanonicalText()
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

func parseBinaryAtomic(out *atomicValue, kind PrimitiveKind, normalized string, needs primitiveValueNeed) error {
	v, err := parseBinaryValue(kind, normalized, needs)
	out.lexical = lexicalValue(v)
	return err
}

// parseNameAtomic resolves one expanded name before the NOTATION declaration
// check. The resolver result is revalidated here. Without namespace context
// only an unprefixed NCName resolves, and a nil Notation callback declares no
// notation, so absent context cannot bypass the declaration check.
func parseNameAtomic(out *ExpandedName, kind PrimitiveKind, normalized string, resolver Resolver) error {
	var name ExpandedName
	if resolver.QName == nil {
		if !lex.IsNCName(normalized) {
			return qnameFailure(normalized)
		}
		name = ExpandedName{Local: normalized}
	} else {
		resolved, ok := resolver.QName(normalized)
		if !ok || !utf8.ValidString(resolved.Namespace) || !lex.IsNCName(resolved.Local) {
			return qnameFailure(normalized)
		}
		name = resolved
	}
	if kind == PrimitiveNotation && (resolver.Notation == nil || !resolver.Notation(name.Namespace, name.Local)) {
		return errors.New(msgUndeclaredNotation)
	}
	*out = name
	return nil
}

// qnameFailure separates a lexical QName syntax error from a well-formed name
// whose prefix has no binding. It runs only after admission has failed.
func qnameFailure(normalized string) error {
	if _, ok := lex.SplitQName(normalized); !ok {
		return errors.New(msgInvalidQName)
	}
	return errors.New(msgUnresolvedQName)
}

func atomicCanonical(builtin BuiltinKind, atom *atomicValue, source string) string {
	if builtin == BuiltinInteger {
		return atom.decimal.IntegerCanonicalText()
	}
	switch atom.kind {
	case PrimitiveString, PrimitiveAnyURI, PrimitiveHexBinary, PrimitiveBase64Binary:
		return atom.lexical.Canonical
	case PrimitiveBoolean:
		if atom.boolean {
			return "true"
		}
		return "false"
	case PrimitiveDecimal:
		return atom.decimal.CanonicalText()
	case PrimitiveDuration:
		// XSD 1.0 has no canonical duration lexical form. Keep the
		// whitespace-normalized source as the lexical projection while the
		// duration coordinates remain the value-space identity.
		return source
	case primitiveTime:
		return atom.time.CanonicalText()
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return atom.g.CanonicalText()
	case PrimitiveQName, PrimitiveNotation:
		return formatExpandedName(atom.expandedName.Namespace, atom.expandedName.Local)
	case primitiveDate, PrimitiveDateTime, PrimitiveFloat, PrimitiveDouble:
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
	if v.atom.kind == PrimitiveDuration {
		return durationIdentityCanonical(v.atom.duration)
	}
	if v.atom.kind == PrimitiveDecimal {
		// Integer-derived builtins share the decimal value space; their
		// integer presentation must not change equality with xs:decimal.
		return v.atom.decimal.CanonicalText()
	}
	//nolint:exhaustive // Only g* values need a separate value-space identity projection.
	switch v.atom.kind {
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return v.atom.g.identityCanonical()
	}
	return v.canonical
}

func formatExpandedName(ns, local string) string {
	if ns == "" {
		return local
	}
	return "{" + ns + "}" + local
}

func equalAtomic(a, b *atomicValue) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case PrimitiveString, PrimitiveAnyURI:
		return equalTextValues(&a.lexical, &b.lexical)
	case PrimitiveBoolean:
		return a.boolean == b.boolean
	case PrimitiveDecimal:
		return equalDecimalValues(a.decimal, b.decimal)
	case PrimitiveFloat, PrimitiveDouble:
		return equalFloatValues(a.float, b.float)
	case PrimitiveDuration:
		return equalDurationValues(a.duration, b.duration)
	case primitiveDate, PrimitiveDateTime:
		return equalTemporalValues(a.temporal, b.temporal)
	case primitiveTime:
		return equalTimeValues(a.time, b.time)
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return equalTemporalValues(a.g.temporal(), b.g.temporal())
	case PrimitiveHexBinary:
		return equalHexBinaryValues(&a.lexical, &b.lexical)
	case PrimitiveBase64Binary:
		return equalBase64BinaryValues(&a.lexical, &b.lexical)
	case PrimitiveQName, PrimitiveNotation:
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
	case PrimitiveDecimal:
		return orderedFacetRelationFromInt(compareDecimalValues(a.decimal, b.decimal)), true
	case PrimitiveFloat, PrimitiveDouble:
		return floatRelation(a.float, b.float), true
	case PrimitiveDuration:
		return compareDurationValues(a.duration, b.duration), true
	case primitiveDate, PrimitiveDateTime:
		return compareTemporalValues(a.temporal, b.temporal), true
	case primitiveTime:
		return compareTimePartial(a.time, b.time), true
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return compareTemporalValues(a.g.temporal(), b.g.temporal()), true
	case PrimitiveString, PrimitiveBoolean, PrimitiveHexBinary, PrimitiveBase64Binary, PrimitiveAnyURI, PrimitiveQName, PrimitiveNotation:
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
	binary.Canonical = removeXMLWhitespace(binary.Canonical)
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
	if err := applyBounds(f.lower, f.upper, value); err != nil {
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

func parsedValueContainsBase64(value *parsedValue) bool {
	if value.isList {
		for i := range value.items {
			if parsedValueContainsBase64(&value.items[i]) {
				return true
			}
		}
		return false
	}
	return value.atom.kind == PrimitiveBase64Binary
}

func applyLengthFacet(f *facetProgram, value *parsedValue) error {
	if !f.length.Present && !f.minLength.Present && !f.maxLength.Present {
		return nil
	}
	// XSD 1.0 treats QName and NOTATION length facets as always satisfied;
	// their lexical namespace spelling is schema-owned.
	if !value.isList && (value.atom.kind == PrimitiveQName || value.atom.kind == PrimitiveNotation) {
		return nil
	}
	length := value.count
	if !value.isList {
		length = value.atom.lexical.Length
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
	if value.atom.kind != PrimitiveDecimal {
		return ErrMetadata
	}
	if digitFacetViolation(f, value.atom.decimal.TotalDigits, value.atom.decimal.FractionDigits) {
		return errDigitFacet
	}
	return nil
}

func digitFacetViolation(f *facetProgram, total, fraction uint32) bool {
	return f.totalDigits.Present && total > f.totalDigits.Value ||
		f.fractionDigits.Present && fraction > f.fractionDigits.Value
}

func applyPatternFacets(patterns [][]*Pattern, normalized string, scratch *Scratch, budget *evaluationBudget) error {
	for _, group := range patterns {
		matched, err := matchPatternGroupString(group, normalized, scratch, budget)
		if err != nil {
			return err
		}
		if !matched {
			return errPatternFacet
		}
	}
	return nil
}

func matchPatternGroupString(group []*Pattern, lexical string, scratch *Scratch, budget *evaluationBudget) (bool, error) {
	for _, pattern := range group {
		matcherScratch := (*xsdregex.Scratch)(nil)
		if scratch != nil {
			matcherScratch = &scratch.pattern
		}
		matched, err := budget.matchString(pattern, lexical, matcherScratch)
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
	if f.enumBase64 {
		prepareBase64EnumerationValue(value)
	}
	if matchEnumerationGroups(f.enumGroups, value) >= 0 {
		return errEnumerationFacet
	}
	return nil
}

func prepareBase64EnumerationValue(value *parsedValue) {
	if value.isList {
		for i := range value.items {
			prepareBase64EnumerationValue(&value.items[i])
		}
		return
	}
	if value.atom.kind == PrimitiveBase64Binary {
		prepareBase64Canonical(&value.atom.lexical)
	}
}

func applyBounds(lowers, uppers []boundValue, value *parsedValue) error {
	for i := range lowers {
		bound := &lowers[i]
		relation, ok := compareAtomic(&value.atom, &bound.value)
		if !ok || !orderedFacetLowerBoundAccepts(bound.exclusive, relation) {
			return errLowerBoundFacet
		}
	}
	for i := range uppers {
		bound := &uppers[i]
		relation, ok := compareAtomic(&value.atom, &bound.value)
		if !ok || !orderedFacetUpperBoundAccepts(bound.exclusive, relation) {
			return errUpperBoundFacet
		}
	}
	return nil
}

func equalParsed(a, b *parsedValue) bool {
	if !a.isList && !b.isList {
		return equalAtomic(&a.atom, &b.atom)
	}
	return equalParsedList(a, b)
}

func equalParsedList(a, b *parsedValue) bool {
	if !a.isList || !b.isList || a.count != b.count ||
		uint64(len(a.items)) != uint64(a.count) || uint64(len(b.items)) != uint64(b.count) {
		return false
	}
	for i := range a.items {
		if !equalParsed(&a.items[i], &b.items[i]) {
			return false
		}
	}
	return true
}
