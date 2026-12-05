package schema

// mapAndSumRange returns the range of a sequence restricting a choice that
// Particle Derivation OK (Sequence:Choice -- MapAndSum) clause 2 compares with
// the choice's range; it is not the sequence's Effective Total Range (§3.8.6).
func mapAndSumRange(model contentModelNode) occurrence {
	particleCount := saturatingUint32(len(model.Particles))
	if model.Occurs.Unbounded {
		return occurrence{Min: saturatingMul(model.Occurs.Min, particleCount), Unbounded: true}
	}
	return occurrence{Min: saturatingMul(model.Occurs.Min, particleCount), Max: saturatingMul(model.Occurs.Max, particleCount)}
}

// addOccurrenceRanges saturates sequence ranges before applying occurrence limits.
func addOccurrenceRanges(a, b occurrence) occurrence {
	return occurrence{Min: saturatingAdd(a.Min, b.Min), Max: saturatingAdd(a.Max, b.Max), Unbounded: a.Unbounded || b.Unbounded}
}

// unionOccurrenceRanges returns the range accepted by either occurrence range.
func unionOccurrenceRanges(a, b occurrence) occurrence {
	minOccurs := min(b.Min, a.Min)
	if a.Unbounded || b.Unbounded {
		return occurrence{Min: minOccurs, Unbounded: true}
	}
	maxOccurs := max(b.Max, a.Max)
	return occurrence{Min: minOccurs, Max: maxOccurs}
}

// multiplyOccurrence returns the range of a repeated range, as Effective
// Total Range (Structures §3.8.6) defines it.
func multiplyOccurrence(a, b occurrence) occurrence {
	if a.IsAbsent() || b.IsAbsent() {
		return occurrence{}
	}
	minOccurs := saturatingMul(a.Min, b.Min)
	if a.Unbounded || b.Unbounded {
		return occurrence{Min: minOccurs, Unbounded: true}
	}
	return occurrence{Min: minOccurs, Max: saturatingMul(a.Max, b.Max)}
}

// occurrenceRangeSubset reports whether derived is a subset of base.
func occurrenceRangeSubset(derived, base occurrence) bool {
	if derived.Min < base.Min {
		return false
	}
	if base.Unbounded {
		return true
	}
	if derived.Unbounded {
		return false
	}
	return derived.Max <= base.Max
}

func saturatingUint32(n int) uint32 {
	if n < 0 || uint64(n) > uint64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(n)
}

func saturatingAdd(a, b uint32) uint32 {
	if ^uint32(0)-a < b {
		return ^uint32(0)
	}
	return a + b
}

func saturatingMul(a, b uint32) uint32 {
	product, ok := checkedMul(a, b)
	if !ok {
		return ^uint32(0)
	}
	return product
}

// checkedMul returns a*b, and false when the product overflows uint32.
func checkedMul(a, b uint32) (uint32, bool) {
	if a != 0 && b > ^uint32(0)/a {
		return 0, false
	}
	return a * b, true
}
