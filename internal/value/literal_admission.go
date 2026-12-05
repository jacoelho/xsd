package value

// EnumerationLiteral is an enumeration facet value that a Builder admitted
// against a restriction base (Builder.AdmitEnumeration). Only Complete of a
// restriction of that base, on that builder, accepts it, in any number of
// restrictions. The zero value was admitted against nothing.
type EnumerationLiteral struct {
	// canonical is the literal's canonical text, except that it names the
	// namespace of a QName or NOTATION by reference (writeNameReference). It
	// is also the equality key of a text literal: a non-list string, anyURI
	// or base64Binary value.
	canonical string
	// longKey is enumerationKey's encoding of any other literal when it
	// does not fit shortKey.
	longKey      string
	admission    literalAdmission
	lexicalBytes int
	listItems    uint32
	// shortKey holds an encoding of at most enumerationInlineKeyBytes bytes,
	// shortKeyBytes of them, so admitting such a literal allocates no key.
	// newEnumerationGroup copies the short keys of a group into one string.
	shortKey       [enumerationInlineKeyBytes]byte
	shortKeyBytes  uint8
	textKind       primitiveKind
	text           bool
	containsBase64 bool
}

// BoundLiteral is an ordered-bound facet value that a Builder admitted
// against a restriction base for one facet (Builder.AdmitBound). Only
// Complete of a restriction of that base, on that builder, accepts it, in any
// number of restrictions and only in the field of that facet. The zero value
// is an absent bound.
type BoundLiteral struct {
	// bound is the compiled bound, the record a completed type keeps as the
	// effective bound of that side (compileBounds). Nothing writes it after
	// admission, so every type that holds it shares it.
	bound        *boundValue
	admission    literalAdmission
	lexicalBytes int
	facet        FacetMask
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
// ordered facets fails as a facet violation. Each call is one top-level evaluation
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

// enumerationInlineKeyBytes is the longest value key an EnumerationLiteral
// holds inline. It fits a decimal of 19 digits and a dateTime with a timezone
// and microseconds.
const enumerationInlineKeyBytes = 23

// valueKeyBytes returns the length of the value key of a literal that is not
// a text literal.
func (l *EnumerationLiteral) valueKeyBytes() int {
	return len(l.longKey) + int(l.shortKeyBytes)
}

// literalAdmission records which builder admitted a facet literal, against
// which base, and how many Truncate calls the builder had run: a later
// Truncate may have given the ID of a user base to another type.
type literalAdmission struct {
	builder     *Builder
	base        TypeID
	truncations uint32
}

// admission returns the record of a literal that b admits against base.
func (b *Builder) admission(base TypeID) literalAdmission {
	return literalAdmission{builder: b, base: base, truncations: b.truncations}
}

// admitted reports whether a is an admission by b against base that still
// names the type it was admitted against.
func (b *Builder) admitted(a literalAdmission, base TypeID) bool {
	return a.builder == b && a.base == base && (base < BuiltinTypeCount || a.truncations == b.truncations)
}

// admittedLiterals reports whether b admitted every literal of spec against
// spec.Base, each bound for the facet that holds it.
func (b *Builder) admittedLiterals(spec TypeSpec) bool {
	for _, bound := range spec.Facets.bounds() {
		if bound.literal.bound != nil && (bound.literal.facet != bound.facet || !b.admitted(bound.literal.admission, spec.Base)) {
			return false
		}
	}
	for i := range spec.Facets.Enumeration {
		if !b.admitted(spec.Facets.Enumeration[i].admission, spec.Base) {
			return false
		}
	}
	return true
}
