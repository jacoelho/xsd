package value

// validateFacetSource checks the facet families declared by one type before
// typed facet literals are compiled. Type shape is the source of truth for
// facet applicability; restriction derivation checks the declared facets
// against the inherited ones (deriveFacetProgram).
func validateFacetSource(t typeDef, facets FacetSpec, declared FacetMask, own facetProgram) error {
	if err := validateFacetShape(t, own); err != nil {
		return err
	}
	if declared&^allowedFacetMask(t.variety, t.primitive) != 0 {
		return errFacetNotAllowed
	}
	if facets.Fixed&(FacetPattern|FacetEnumeration) != 0 {
		return errFixedPatternEnumeration
	}
	return nil
}

func validateFacetShape(t typeDef, f facetProgram) error {
	if invalidBoundKinds(f) {
		return ErrMetadata
	}
	if err := facetVarietyError(t, f); err != nil {
		return err
	}
	if f.totalDigits.Present && f.totalDigits.Value == 0 {
		return errTotalDigitsPositive
	}
	return facetCardinalityViolation(f)
}

// invalidBoundKinds reports a step that declares both bounds of one side,
// which the schema compiler rejects before it hands the step over.
func invalidBoundKinds(f facetProgram) bool {
	return f.present&(FacetMinInclusive|FacetMinExclusive) == FacetMinInclusive|FacetMinExclusive || f.present&(FacetMaxInclusive|FacetMaxExclusive) == FacetMaxInclusive|FacetMaxExclusive
}

func facetVarietyError(t typeDef, f facetProgram) error {
	unsupported := f.present &^ allowedFacetMask(t.variety, t.primitive)
	if unsupported&orderedFacetMask != 0 {
		return errOrderedAtomicRequired
	}
	if unsupported&(FacetTotalDigits|FacetFractionDigits) != 0 {
		return errAtomicDecimalRequired
	}
	if unsupported&lengthFacetMask != 0 && t.variety == Atomic {
		return errLengthCapableRequired
	}
	if unsupported&lengthFacetMask != 0 && t.variety == Union {
		return errUnionLengthForbidden
	}
	return nil
}

// FacetAllowed reports whether a restriction of the completed type base may
// declare facet, which is allowed only when it is exactly one facet. ok is
// false when base is not a completed type.
func (b *Builder) FacetAllowed(base TypeID, facet FacetMask) (allowed, ok bool) {
	t, ok := b.completedTypeDef(base)
	if !ok {
		return false, false
	}
	return facet != 0 && facet&(facet-1) == 0 && facet&allowedFacetMask(t.variety, t.primitive) != 0, true
}

func allowedFacetMask(variety Variety, primitive primitiveKind) FacetMask {
	const common = FacetPattern | FacetEnumeration
	switch variety { //nolint:exhaustive // default rejects varietyDiscarded.
	case List:
		return common | FacetWhiteSpace | lengthFacetMask
	case Union:
		return common
	case Atomic:
		mask := common | FacetWhiteSpace
		switch primitive {
		case primitiveBoolean:
			return FacetPattern | FacetWhiteSpace
		case primitiveString, primitiveAnyURI, primitiveHexBinary, primitiveBase64Binary,
			primitiveQName, primitiveNotation:
			return mask | lengthFacetMask
		case primitiveDecimal:
			return mask | orderedFacetMask | FacetTotalDigits | FacetFractionDigits
		case primitiveFloat, primitiveDouble, primitiveDuration,
			primitiveDateTime, primitiveTime, primitiveDate, primitiveGYearMonth,
			primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
			return mask | orderedFacetMask
		default:
			return mask
		}
	default:
		return 0
	}
}

// deriveFacetProgram owns the restriction contract between a type and its
// direct base. validateFacetSource has checked the declared facets' shape, so
// this step checks only what they inherit.
// An enumeration literal was admitted as a value of the base, so it already
// satisfies every enumeration the base inherits.
func deriveFacetProgram(derived, base typeDef, own facetProgram) (facetProgram, error) {
	if err := validateWhitespaceDerivation(derived.whitespace, base.whitespace); err != nil {
		return facetProgram{}, err
	}
	if err := validateDeclaredCardinalityRestriction(own, base.facets); err != nil {
		return facetProgram{}, err
	}
	if err := validateDeclaredOrderedRestriction(own, base.facets); err != nil {
		return facetProgram{}, err
	}
	candidate := mergeFacetPrograms(base.facets, own)
	if err := facetCardinalityViolation(candidate); err != nil {
		return facetProgram{}, err
	}
	if err := validateLengthAncestry(candidate, base.facets); err != nil {
		return facetProgram{}, err
	}
	if err := validateFixedFacetDerivation(derived, own, candidate, base); err != nil {
		return facetProgram{}, err
	}
	if err := validateDeclaredBoundPairs(own, base.facets); err != nil {
		return facetProgram{}, err
	}
	return candidate, nil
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

func validateWhitespaceDerivation(derived, base WhitespaceMode) error {
	if derived < base {
		return errWhitespaceLoosensBase
	}
	return nil
}

func facetCardinalityViolation(f facetProgram) error {
	if f.length.Present && f.minLength.Present && f.length.Value < f.minLength.Value {
		return errLengthBelowMinLength
	}
	if f.length.Present && f.maxLength.Present && f.length.Value > f.maxLength.Value {
		return errLengthAboveMaxLength
	}
	if f.minLength.Present && f.maxLength.Present && f.minLength.Value > f.maxLength.Value {
		return errMinLengthAboveMaxLength
	}
	if f.totalDigits.Present && f.fractionDigits.Present && f.fractionDigits.Value > f.totalDigits.Value {
		return errFractionDigitsAboveTotalDigits
	}
	return nil
}

func validateDeclaredCardinalityRestriction(derived, base facetProgram) error {
	if derived.length.Present && base.length.Present && derived.length.Value != base.length.Value {
		return errLengthChangesBase
	}
	if derived.minLength.Present && base.minLength.Present && derived.minLength.Value < base.minLength.Value {
		return errMinLengthLoosensBase
	}
	if derived.maxLength.Present && base.maxLength.Present && derived.maxLength.Value > base.maxLength.Value {
		return errMaxLengthLoosensBase
	}
	if derived.totalDigits.Present && base.totalDigits.Present && derived.totalDigits.Value > base.totalDigits.Value {
		return errTotalDigitsLoosensBase
	}
	if derived.fractionDigits.Present && base.fractionDigits.Present && derived.fractionDigits.Value > base.fractionDigits.Value {
		return errFractionDigitsLoosensBase
	}
	return nil
}

func validateLengthAncestry(candidate, base facetProgram) error {
	if !candidate.length.Present {
		return nil
	}
	if candidate.minLength.Present && !sameCardinality(candidate.minLength, base.minLength) {
		return errLengthRequiresBaseMinLength
	}
	if candidate.maxLength.Present && !sameCardinality(candidate.maxLength, base.maxLength) {
		return errLengthRequiresBaseMaxLength
	}
	return nil
}

func sameCardinality(a, b CardinalityFacet) bool {
	return a.Present == b.Present && (!a.Present || a.Value == b.Value)
}

func validateDeclaredOrderedRestriction(own, base facetProgram) error {
	if !restrictsEach(own.lower.effective, base.lower, orderedFacetLowerRestricts) {
		return errLowerBoundLoosensBase
	}
	if !restrictsEach(own.upper.effective, base.upper, orderedFacetUpperRestricts) {
		return errUpperBoundLoosensBase
	}
	return nil
}

// restrictsEach reports whether own, the bound a step declares on a side, is
// absent or restricts each bound its base holds on that side, as restricts
// decides from the order of the two.
func restrictsEach(own *boundValue, base sideBounds, restricts func(ownExclusive, baseExclusive bool, relation orderedFacetRelation) bool) bool {
	if own == nil {
		return true
	}
	for _, inherited := range base.declared() {
		if inherited == nil {
			continue
		}
		relation, ok := compareDerivationBounds(own, inherited)
		if !ok || !restricts(own.exclusive, inherited.exclusive, relation) {
			return false
		}
	}
	return true
}

// validateDeclaredBoundPairs checks every pair of a lower and an upper bound
// that holds a bound the restriction step declares. The pairs among the
// bounds of base were checked when the steps declaring them completed, so a
// step that declares no bound checks none.
func validateDeclaredBoundPairs(own, base facetProgram) error {
	lower, upper := own.lower.effective, own.upper.effective
	inheritedLower, inheritedUpper := base.lower.declared(), base.upper.declared()
	for _, pair := range [...]struct{ lower, upper *boundValue }{
		{lower, upper},
		{lower, inheritedUpper[0]},
		{lower, inheritedUpper[1]},
		{inheritedLower[0], upper},
		{inheritedLower[1], upper},
	} {
		if pair.lower != nil && pair.upper != nil && !validBoundPair(pair.lower, pair.upper) {
			return errInvalidOrderedBounds
		}
	}
	return nil
}

func validBoundPair(lower, upper *boundValue) bool {
	relation, ok := compareAtomic(&lower.value, &upper.value)
	// The pair constraints require the order to relate the endpoints, so
	// incomparable endpoints are inconsistent, the reading for unordered
	// values that docs/spec/INTERPRETATIONS.md records.
	return ok && (relation == orderedFacetLess || relation == orderedFacetEqual && lower.exclusive == upper.exclusive)
}

// compareDerivationBounds orders a derived bound against the base bound of
// the same side. xs:time bounds are ordered there by their timezone-normalized
// time before it is wrapped into one day, so a base maxInclusive of
// 12:00:00-10:00 makes a derived 12:00:00-14:00 invalid (W3C
// time_maxInclusive007_119). Every other relation between bounds and values
// uses compareAtomic, which knows no day (the time value reading in
// docs/spec/INTERPRETATIONS.md).
func compareDerivationBounds(derived, base *boundValue) (orderedFacetRelation, bool) {
	if derived.value.kind != primitiveTime || base.value.kind != primitiveTime {
		return compareAtomic(&derived.value, &base.value)
	}
	return compareTimePartial(unwrappedTime(derived), unwrappedTime(base)), true
}

func unwrappedTime(bound *boundValue) timeValue {
	time := bound.value.time
	time.second += int(bound.timeDayOffset) * daySeconds
	return time
}

func validateFixedFacetDerivation(derived typeDef, own, candidate facetProgram, base typeDef) error {
	fixed := base.facets.fixed
	if fixed&^fixedFacetMask != 0 {
		return ErrMetadata
	}
	if fixed&FacetWhiteSpace != 0 && derived.whitespace != base.whitespace {
		return errFixedWhitespaceChanges
	}
	if err := validateFixedCardinality(fixed, candidate, base.facets); err != nil {
		return err
	}
	return validateFixedBounds(fixed, own, base.facets)
}

func validateFixedCardinality(fixed FacetMask, candidate, base facetProgram) error {
	for _, entry := range []struct {
		flag FacetMask
		base CardinalityFacet
		got  CardinalityFacet
	}{
		{FacetLength, base.length, candidate.length},
		{FacetMinLength, base.minLength, candidate.minLength},
		{FacetMaxLength, base.maxLength, candidate.maxLength},
		{FacetTotalDigits, base.totalDigits, candidate.totalDigits},
		{FacetFractionDigits, base.fractionDigits, candidate.fractionDigits},
	} {
		if fixed&entry.flag != 0 && !sameCardinality(entry.got, entry.base) {
			return errFixedCardinalityChanges
		}
	}
	return nil
}

func validateFixedBounds(fixed FacetMask, own, base facetProgram) error {
	for _, entry := range []struct {
		own  sideBounds
		base sideBounds
		flag FacetMask
	}{
		{own: own.lower, base: base.lower, flag: FacetMinInclusive},
		{own: own.lower, base: base.lower, flag: FacetMinExclusive},
		{own: own.upper, base: base.upper, flag: FacetMaxInclusive},
		{own: own.upper, base: base.upper, flag: FacetMaxExclusive},
	} {
		if err := validateFixedBound(fixed, entry.flag, entry.own, entry.base); err != nil {
			return err
		}
	}
	return nil
}

func validateFixedBound(fixed FacetMask, flag FacetMask, own, base sideBounds) error {
	if fixed&flag == 0 {
		return nil
	}
	exclusive := flag == FacetMinExclusive || flag == FacetMaxExclusive
	baseBound := base.ofKind(exclusive)
	if baseBound == nil {
		return ErrMetadata
	}
	if declared := own.ofKind(exclusive); declared != nil && !equalAtomic(&declared.value, &baseBound.value) {
		return errFixedOrderedChanges
	}
	return nil
}

const fixedFacetMask = FacetLength |
	FacetMinLength |
	FacetMaxLength |
	FacetTotalDigits |
	FacetFractionDigits |
	FacetMinInclusive |
	FacetMaxInclusive |
	FacetMinExclusive |
	FacetMaxExclusive |
	FacetWhiteSpace
