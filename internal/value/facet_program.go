package value

import "slices"

// FacetSpec is the temporary source form of a type's facets. Patterns are the
// alternatives of the one pattern group a type declares: a value must match
// one of them, and one of each group its base chain declares. Complete does
// not retain the slice. Bounds and enumeration values are literals the
// builder admitted against the restriction base, so only a restriction can
// hold them.
type FacetSpec struct {
	Patterns       []*Pattern
	Enumeration    []EnumerationLiteral
	MinInclusive   BoundLiteral
	MaxExclusive   BoundLiteral
	MinExclusive   BoundLiteral
	MaxInclusive   BoundLiteral
	MinLength      CardinalityFacet
	FractionDigits CardinalityFacet
	TotalDigits    CardinalityFacet
	MaxLength      CardinalityFacet
	Length         CardinalityFacet
	Whitespace     WhitespaceFacet
	Fixed          FacetMask
}

// FacetMask records the facet families present on a type.
type FacetMask uint16

const (
	// FacetLength identifies the exact-length constraining facet.
	FacetLength FacetMask = 1 << iota
	// FacetMinLength identifies the minimum-length constraining facet.
	FacetMinLength
	// FacetMaxLength identifies the maximum-length constraining facet.
	FacetMaxLength
	// FacetTotalDigits identifies the totalDigits constraining facet.
	FacetTotalDigits
	// FacetFractionDigits identifies the fractionDigits constraining facet.
	FacetFractionDigits
	// FacetMinInclusive identifies the inclusive lower-bound facet.
	FacetMinInclusive
	// FacetMaxInclusive identifies the inclusive upper-bound facet.
	FacetMaxInclusive
	// FacetMinExclusive identifies the exclusive lower-bound facet.
	FacetMinExclusive
	// FacetMaxExclusive identifies the exclusive upper-bound facet.
	FacetMaxExclusive
	// FacetEnumeration identifies the enumeration constraining facet.
	FacetEnumeration
	// FacetPattern identifies the pattern constraining facet.
	FacetPattern
	// FacetWhiteSpace identifies the whiteSpace constraining facet.
	FacetWhiteSpace
)

const orderedFacetMask = FacetMinInclusive | FacetMaxInclusive | FacetMinExclusive | FacetMaxExclusive

const lengthFacetMask = FacetLength | FacetMinLength | FacetMaxLength

// CardinalityFacet is the source and effective form of an optional
// non-negative facet value.
type CardinalityFacet struct {
	Value   uint32
	Present bool
}

// WhitespaceFacet is an optional whiteSpace facet.
type WhitespaceFacet struct {
	Mode    WhitespaceMode
	Present bool
}

// facetBound is one bound field of a FacetSpec with the facet it declares.
type facetBound struct {
	literal BoundLiteral
	facet   FacetMask
}

// bounds returns the four bound fields of f, lower bounds first.
func (f *FacetSpec) bounds() [4]facetBound {
	return [4]facetBound{
		{literal: f.MinInclusive, facet: FacetMinInclusive},
		{literal: f.MinExclusive, facet: FacetMinExclusive},
		{literal: f.MaxInclusive, facet: FacetMaxInclusive},
		{literal: f.MaxExclusive, facet: FacetMaxExclusive},
	}
}

type facetProgram struct {
	// enumeration is the group of the nearest step that declares an
	// enumeration, or nil; enumItemLimit and enumBase64 describe its literals.
	// Rejected: holding the group by value, which saves its allocation but
	// makes every type of a program 32 bytes larger, the builtins included.
	enumeration *enumerationGroup
	// patterns is the last pattern group a value must match, or nil.
	patterns       *patternGroup
	lower          sideBounds
	upper          sideBounds
	raw            rawEvaluationKind
	minLength      CardinalityFacet
	fractionDigits CardinalityFacet
	totalDigits    CardinalityFacet
	maxLength      CardinalityFacet
	length         CardinalityFacet
	enumItemLimit  uint32
	enumBase64     bool
	present        FacetMask
	fixed          FacetMask
}

// boundValue is one compiled bound facet. timeDayOffset is, for an xs:time
// bound, how many days normalization moved the literal from its lexical day
// (parseTimeOnDay). It belongs to the facet, not to the value, and only the
// same-side restriction order reads it (compareDerivationBounds).
type boundValue struct {
	value         atomicValue
	exclusive     bool
	timeDayOffset int8
}

// sideBounds holds the bounds a type has on one side of its range, lower or
// upper: of each kind, inclusive and exclusive, the bound declared nearest
// the type along its restriction chain. Each is the record of the step that
// declared it, shared by every type that inherits it.
type sideBounds struct {
	// effective is the bound declared nearest the type, and the only bound a
	// value is ordered against. Builder.AdmitBound admits a bound literal as
	// a value of the base it restricts, or as a restatement of the base's
	// exclusive bound of its facet, so the order being transitive puts every
	// value within effective within each bound declared before it. That holds
	// for xs:time too: its restriction clause orders bounds by un-wrapped
	// time (compareDerivationBounds), but admission orders the literal as a
	// value.
	effective *boundValue
	// superseded is the nearest bound of the other kind when a step before
	// the one declaring effective declared it. Restriction derivation reads
	// it, because a fixed facet and a restated exclusive bound name the
	// bound of one kind (ofKind).
	superseded *boundValue
}

// ofKind returns the inclusive or the exclusive bound of the side, or nil.
//
//nolint:revive // Exclusivity is the kind of bound this lookup seeks.
func (s sideBounds) ofKind(exclusive bool) *boundValue {
	for _, bound := range s.declared() {
		if bound != nil && bound.exclusive == exclusive {
			return bound
		}
	}
	return nil
}

// declared returns the bounds of the side, nearest first; either may be nil.
func (s sideBounds) declared() [2]*boundValue {
	return [2]*boundValue{s.effective, s.superseded}
}

// restrictedBy returns the side of a type that restricts a type with side s
// and declares own, which may be nil. The bound of own's kind that s holds is
// dropped. own restricts it (validateDeclaredOrderedRestriction) and
// restriction is transitive, so a later step restricts it by restricting own,
// and a lookup by kind finds own, the nearer of the two.
func (s sideBounds) restrictedBy(own *boundValue) sideBounds {
	if own == nil {
		return s
	}
	if s.effective != nil && s.effective.exclusive != own.exclusive {
		return sideBounds{effective: own, superseded: s.effective}
	}
	return sideBounds{effective: own, superseded: s.superseded}
}

// newBoundValue returns the bound of an atomic value parsed from normalized.
func newBoundValue(atom atomicValue, normalized string) (boundValue, error) {
	bound := boundValue{value: atom}
	if atom.kind != primitiveTime {
		return bound, nil
	}
	_, days, err := parseTimeOnDay(normalized)
	if err != nil {
		return boundValue{}, ErrMetadata
	}
	bound.timeDayOffset = int8(days) // #nosec G115 -- the hour 24 and an offset of at most 14 hours move a time by at most one day.
	return bound, nil
}

// compileFacets installs the effective facet program of t, the type being
// completed. A type shares with its base every facet entry it inherits, so
// its spec charge (typeSpecStorage) covers what it retains.
func (p *Program) compileFacets(t *typeDef, source FacetSpec) error {
	declared := declaredFacets(source)
	own := newFacetProgram(source, declared)
	if sourceErr := validateFacetSource(*t, source, declared, own); sourceErr != nil {
		return sourceErr
	}
	compileBounds(source, &own)
	compileEnumeration(source, &own, p.namespaces)
	base, ok := p.typeDef(t.base)
	if !ok {
		return ErrMetadata
	}
	facets, err := deriveFacetProgram(*t, *base, own)
	if err != nil {
		return err
	}
	facets.patterns = base.facets.patterns.restrictedBy(source.Patterns)
	t.facets = facets
	prepareRawValuePlans(p, t)
	return nil
}

// newFacetProgram starts the facet program of the declared facets. The
// whitespace mode lives on the type, so the program's presence mask leaves
// whiteSpace out and a type constrained only by whitespace has no facets to
// check.
func newFacetProgram(source FacetSpec, declared FacetMask) facetProgram {
	return facetProgram{
		present:        declared &^ FacetWhiteSpace,
		fixed:          source.Fixed,
		length:         source.Length,
		minLength:      source.MinLength,
		maxLength:      source.MaxLength,
		totalDigits:    source.TotalDigits,
		fractionDigits: source.FractionDigits,
	}
}

// compileBounds takes the bounds of source as the bounds a type declares. A
// restriction step declares at most one bound of each side
// (invalidBoundKinds).
func compileBounds(source FacetSpec, own *facetProgram) {
	for _, entry := range source.bounds() {
		if entry.literal.bound == nil {
			continue
		}
		if entry.facet&(FacetMinInclusive|FacetMinExclusive) != 0 {
			own.lower.effective = entry.literal.bound
		} else {
			own.upper.effective = entry.literal.bound
		}
	}
}

// compileEnumeration retains the admitted literals of source as one group.
func compileEnumeration(source FacetSpec, own *facetProgram, namespaces *namespaceTable) {
	if len(source.Enumeration) == 0 {
		return
	}
	for i := range source.Enumeration {
		literal := &source.Enumeration[i]
		own.enumItemLimit = max(own.enumItemLimit, literal.listItems)
		own.enumBase64 = own.enumBase64 || literal.containsBase64
	}
	own.enumeration = newEnumerationGroup(source.Enumeration, namespaces)
}

func mergeFacetPrograms(base, own facetProgram) facetProgram {
	if own.present == 0 && own.fixed == 0 {
		return base
	}
	out := base
	out.length = overrideCardinality(base.length, own.length)
	out.minLength = overrideCardinality(base.minLength, own.minLength)
	out.maxLength = overrideCardinality(base.maxLength, own.maxLength)
	out.totalDigits = overrideCardinality(base.totalDigits, own.totalDigits)
	out.fractionDigits = overrideCardinality(base.fractionDigits, own.fractionDigits)
	out.present |= own.present
	out.fixed |= own.fixed
	out.lower = base.lower.restrictedBy(own.lower.effective)
	out.upper = base.upper.restrictedBy(own.upper.effective)
	if own.enumeration != nil {
		out.enumeration, out.enumItemLimit, out.enumBase64 = own.enumeration, own.enumItemLimit, own.enumBase64
	}
	return out
}

func overrideCardinality(base, own CardinalityFacet) CardinalityFacet {
	if own.Present {
		return own
	}
	return base
}

// declaredFacets returns the facets f declares.
func declaredFacets(f FacetSpec) FacetMask {
	var declared FacetMask
	for _, entry := range []struct {
		flag    FacetMask
		present bool
	}{
		{FacetLength, f.Length.Present},
		{FacetMinLength, f.MinLength.Present},
		{FacetMaxLength, f.MaxLength.Present},
		{FacetTotalDigits, f.TotalDigits.Present},
		{FacetFractionDigits, f.FractionDigits.Present},
		{FacetMinInclusive, f.MinInclusive.bound != nil},
		{FacetMaxInclusive, f.MaxInclusive.bound != nil},
		{FacetMinExclusive, f.MinExclusive.bound != nil},
		{FacetMaxExclusive, f.MaxExclusive.bound != nil},
		{FacetEnumeration, len(f.Enumeration) != 0},
		{FacetPattern, len(f.Patterns) != 0},
		{FacetWhiteSpace, f.Whitespace.Present},
	} {
		if entry.present {
			declared |= entry.flag
		}
	}
	return declared
}

func validFacetSpec(f FacetSpec) bool {
	return f.Fixed&^declaredFacets(f) == 0 && !slices.Contains(f.Patterns, nil) && (!f.Whitespace.Present || f.Whitespace.Mode.valid())
}

func validateFacetShape(spec typeDef, f facetProgram) error {
	if invalidBoundKinds(f) {
		return errBoundKindsConflict
	}
	if err := facetVarietyError(spec, f); err != nil {
		return err
	}
	if f.totalDigits.Present && f.totalDigits.Value == 0 {
		return errTotalDigitsPositive
	}
	if facetCardinalityViolation(f) != nil {
		return errFacetCardinality
	}
	return nil
}

func invalidBoundKinds(f facetProgram) bool {
	return f.present&(FacetMinInclusive|FacetMinExclusive) == FacetMinInclusive|FacetMinExclusive || f.present&(FacetMaxInclusive|FacetMaxExclusive) == FacetMaxInclusive|FacetMaxExclusive
}

func facetVarietyError(spec typeDef, f facetProgram) error {
	unsupported := f.present &^ allowedFacetMask(spec.variety, spec.primitive)
	if unsupported&orderedFacetMask != 0 {
		return errOrderedAtomicRequired
	}
	if unsupported&(FacetTotalDigits|FacetFractionDigits) != 0 {
		return errAtomicDecimalRequired
	}
	if unsupported&lengthFacetMask != 0 && spec.variety == Atomic {
		return errLengthCapableRequired
	}
	if unsupported&lengthFacetMask != 0 && spec.variety == Union {
		return errUnionLengthForbidden
	}
	return nil
}
