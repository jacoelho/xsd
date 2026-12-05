package schema

import "math/bits"

// occurrenceRange is an occurrence range derived from declared ranges by the
// sums and products of Effective Total Range (Structures §3.8.6). Its bounds
// are uint64, so a derived bound above the uint32 cap of a declared maxOccurs
// stays above every declared bound. A bound past uint64 saturates; no range
// it is compared with reaches the cap, since every base range is a declared
// range or the product of two.
type occurrenceRange struct {
	Min       uint64
	Max       uint64
	Unbounded bool
}

func declaredRange(o occurrence) occurrenceRange {
	return occurrenceRange{Min: uint64(o.Min), Max: uint64(o.Max), Unbounded: o.Unbounded}
}

// mapAndSumRange returns the range of a sequence restricting a choice that
// Particle Derivation OK (Sequence:Choice -- MapAndSum) clause 2 compares with
// the choice's range; it is not the sequence's Effective Total Range (§3.8.6).
func mapAndSumRange(sequence restrictionGroup) occurrenceRange {
	particleCount := uint64(len(sequence.model.Particles))
	return occurrenceRange{
		Min:       saturatingMul(sequence.occurs.Min, particleCount),
		Max:       saturatingMul(sequence.occurs.Max, particleCount),
		Unbounded: sequence.occurs.Unbounded,
	}
}

// plus returns the range of a sequence of r and s.
func (r occurrenceRange) plus(s occurrenceRange) occurrenceRange {
	return occurrenceRange{Min: saturatingAdd(r.Min, s.Min), Max: saturatingAdd(r.Max, s.Max), Unbounded: r.Unbounded || s.Unbounded}
}

// union returns the range accepted by either r or s.
func (r occurrenceRange) union(s occurrenceRange) occurrenceRange {
	minOccurs := min(r.Min, s.Min)
	if r.Unbounded || s.Unbounded {
		return occurrenceRange{Min: minOccurs, Unbounded: true}
	}
	return occurrenceRange{Min: minOccurs, Max: max(r.Max, s.Max)}
}

// times returns the range of r repeated o times, as Effective Total Range
// (Structures §3.8.6) defines it.
func (r occurrenceRange) times(o occurrence) occurrenceRange {
	if r == (occurrenceRange{}) || o.IsAbsent() {
		return occurrenceRange{}
	}
	minOccurs := saturatingMul(r.Min, uint64(o.Min))
	if r.Unbounded || o.Unbounded {
		return occurrenceRange{Min: minOccurs, Unbounded: true}
	}
	return occurrenceRange{Min: minOccurs, Max: saturatingMul(r.Max, uint64(o.Max))}
}

// subsetOf reports whether every count of r is a count of base.
func (r occurrenceRange) subsetOf(base occurrenceRange) bool {
	if r.Min < base.Min {
		return false
	}
	if base.Unbounded {
		return true
	}
	if r.Unbounded {
		return false
	}
	return r.Max <= base.Max
}

// repeats reports whether r admits more than one count.
func (r occurrenceRange) repeats() bool {
	return r.Unbounded || r.Max > r.Min
}

// occurrenceProduct returns the range of a repeated range, and false when a
// bound of the product overflows the uint32 bounds of a declared occurrence.
func occurrenceProduct(a, b occurrence) (occurrence, bool) {
	if a.IsAbsent() || b.IsAbsent() {
		return occurrence{}, true
	}
	minOccurs, ok := checkedMul(a.Min, b.Min)
	if !ok {
		return occurrence{}, false
	}
	if a.Unbounded || b.Unbounded {
		return occurrence{Min: minOccurs, Unbounded: true}, true
	}
	maxOccurs, ok := checkedMul(a.Max, b.Max)
	if !ok {
		return occurrence{}, false
	}
	return occurrence{Min: minOccurs, Max: maxOccurs}, true
}

func saturatingAdd(a, b uint64) uint64 {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 {
		return ^uint64(0)
	}
	return sum
}

func saturatingMul(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi != 0 {
		return ^uint64(0)
	}
	return lo
}

// checkedMul returns a*b, and false when the product overflows uint32.
func checkedMul(a, b uint32) (uint32, bool) {
	product := uint64(a) * uint64(b)
	return uint32(product), product <= uint64(^uint32(0)) // #nosec G115 -- the truncated product is returned only with false.
}
