package value

import "unsafe"

// typeSpecStorage estimates the storage of the type spec defines: its slot
// and what it declares. What it inherits it shares with its base, the union
// members of a restricted union included.
func typeSpecStorage(spec TypeSpec) (uint64, bool) {
	// This is a conservative admission estimate for copied source metadata and
	// the immutable facet records produced by SealKeeping. It charges bound
	// text twice because both source and sealed records may retain it during
	// construction.
	estimate := storageEstimate{total: typeStorageBase}
	if !estimate.addCount(uint64(len(spec.Union)), 4) {
		return 0, false
	}
	if !estimate.addLiterals(spec.Facets.Enumeration) {
		return 0, false
	}
	for _, bound := range spec.Facets.bounds() {
		if bound.literal.bound == nil {
			continue
		}
		//nolint:gosec // lexicalBytes is a string length and never negative
		if !estimate.add(boundValueBytes) || !estimate.addCount(uint64(bound.literal.lexicalBytes), 2) {
			return 0, false
		}
	}
	if !estimate.addPatterns(spec.Facets.Patterns) {
		return 0, false
	}
	return estimate.total, true
}

func typeSlotStorage(slots int) (uint64, bool) {
	if slots < 0 {
		return 0, false
	}
	count := uint64(slots)
	if count != 0 && typeStorageBase > ^uint64(0)/count {
		return 0, false
	}
	return count * typeStorageBase, true
}

type storageEstimate struct {
	total uint64
}

func (e *storageEstimate) add(n uint64) bool {
	if e.total > ^uint64(0)-n {
		return false
	}
	e.total += n
	return true
}

func (e *storageEstimate) addCount(count, size uint64) bool {
	if count != 0 && size > ^uint64(0)/count {
		return false
	}
	return e.add(count * size)
}

// enumerationLiteralBytes is the fixed charge of one enumeration literal. It
// covers the literal's record, its index entry (a key slot and a control
// byte, at most 40 bytes at the 7/16 load a table sized by doubling can
// have), the prefix of a text literal's key in a value-keyed group and the
// allocator's rounding of its strings.
const enumerationLiteralBytes = uint64(96)

// addLiterals charges each literal enumerationLiteralBytes, its text and its
// key. The text is the longer of the lexical and the canonical form, because
// canonical text can share the lexical's storage; a text literal's key is its
// text once more when its group is value-keyed.
func (e *storageEstimate) addLiterals(literals []EnumerationLiteral) bool {
	for i := range literals {
		literal := &literals[i]
		key := literal.valueKeyBytes()
		if literal.text {
			key = len(literal.canonical)
		}
		if !e.add(enumerationLiteralBytes) || !e.add(uint64(max(literal.lexicalBytes, len(literal.canonical)))) || !e.add(uint64(key)) {
			return false
		}
	}
	return true
}

// addPatterns charges what a type keeps of the pattern group it declares: one
// patternGroup and one reference a pattern (patternGroup.restrictedBy). A
// compiled pattern's own bytes belong to whoever compiled it and are not
// charged here.
func (e *storageEstimate) addPatterns(alternatives []*Pattern) bool {
	return len(alternatives) == 0 || e.add(patternGroupBytes) && e.addCount(uint64(len(alternatives)), patternReferenceBytes)
}

const (
	boundValueBytes       = uint64(unsafe.Sizeof(boundValue{}))
	patternGroupBytes     = uint64(unsafe.Sizeof(patternGroup{}))
	patternReferenceBytes = uint64(unsafe.Sizeof((*Pattern)(nil)))
)
