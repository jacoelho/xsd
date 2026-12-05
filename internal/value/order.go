package value

// orderedFacetRelation compares one value against another. Incomparable is
// required for the partial orders of duration and timezone-absent temporals.
type orderedFacetRelation uint8

const (
	// orderedFacetLess means the left value is below the right value.
	orderedFacetLess orderedFacetRelation = iota
	// orderedFacetEqual means the values are equal in the ordered value space.
	orderedFacetEqual
	// orderedFacetGreater means the left value is above the right value.
	orderedFacetGreater
	// orderedFacetIncomparable means the primitive's order is partial.
	orderedFacetIncomparable
)

func orderedFacetRelationFromInt(n int) orderedFacetRelation {
	switch {
	case n < 0:
		return orderedFacetLess
	case n > 0:
		return orderedFacetGreater
	default:
		return orderedFacetEqual
	}
}

func (r orderedFacetRelation) valid() bool { return r <= orderedFacetIncomparable }

// orderedFacetLowerBoundAccepts reports whether relation satisfies an admitted
// lower bound with the given exclusivity.
func orderedFacetLowerBoundAccepts(exclusive bool, relation orderedFacetRelation) bool {
	if !relation.valid() {
		return false
	}
	return relation == orderedFacetGreater || relation == orderedFacetEqual && !exclusive
}

// orderedFacetUpperBoundAccepts reports whether relation satisfies an admitted
// upper bound with the given exclusivity.
func orderedFacetUpperBoundAccepts(exclusive bool, relation orderedFacetRelation) bool {
	if !relation.valid() {
		return false
	}
	return relation == orderedFacetLess || relation == orderedFacetEqual && !exclusive
}

// orderedFacetLowerRestricts reports whether an admitted derived lower bound
// narrows an admitted base lower bound.
func orderedFacetLowerRestricts(derivedExclusive, baseExclusive bool, relation orderedFacetRelation) bool {
	if !relation.valid() {
		return false
	}
	return relation == orderedFacetGreater || relation == orderedFacetEqual && (derivedExclusive || !baseExclusive)
}

// orderedFacetUpperRestricts reports whether an admitted derived upper bound
// narrows an admitted base upper bound.
func orderedFacetUpperRestricts(derivedExclusive, baseExclusive bool, relation orderedFacetRelation) bool {
	if !relation.valid() {
		return false
	}
	return relation == orderedFacetLess || relation == orderedFacetEqual && (derivedExclusive || !baseExclusive)
}
