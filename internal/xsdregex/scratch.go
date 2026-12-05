package xsdregex

import "math"

// Scratch owns the temporary storage used by one matcher. It may be reused
// sequentially, but a Scratch value must not be shared by concurrent calls.
// Pattern instances are immutable and can be matched concurrently when each
// call has its own Scratch value.
type Scratch struct {
	linear linearScratch
	nfa    nfaScratch
}

// Reset releases the storage sized by an input longer than maxRetainedRunes
// runes: the decoded runes and rows of the run-length matcher. The caller owns
// that bound because a validation session may process one unusually large
// lexical value followed by many small values.
//
// Storage sized by a pattern stays, because every later match of that pattern
// needs it again: the markers and thread lists of the NFA runner. The state
// bound caps it at about 11 MB, for a pattern of 100,000 states that tracks
// 300,000 (4 bytes of visit marker per tracked state, 8 bytes of count per
// state and three thread lists of 8 bytes per tracked state, which grow by
// appending). docs/RESOURCE_LIMITS.md publishes the bound.
func (s *Scratch) Reset(maxRetainedRunes int) {
	s.linear.reset(maxRetainedRunes)
}

func resetRetained[T any](values []T, maxCapacity int) []T {
	if cap(values) > maxCapacity {
		return nil
	}
	return values[:0]
}

// retainedStateLimit returns the size of the two rows of maxRetainedRunes
// runes. It saturates, so a bound too large to double keeps every row.
func retainedStateLimit(maxRetainedRunes int) int {
	if maxRetainedRunes > (math.MaxInt-2)/2 {
		return math.MaxInt
	}
	return 2 * (maxRetainedRunes + 1)
}
