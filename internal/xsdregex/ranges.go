package xsdregex

import (
	"math/bits"
	"sort"
)

// runeRange is inclusive. A rangeSet is kept sorted, disjoint, and immutable
// after construction so compiled patterns can safely share it between matches.
type runeRange struct {
	lo rune
	hi rune
}

type rangeSet struct {
	ranges []runeRange
}

func (s rangeSet) contains(r rune) bool {
	if len(s.ranges) == 1 {
		current := s.ranges[0]
		return current.lo <= r && r <= current.hi
	}
	i := sort.Search(len(s.ranges), func(i int) bool { return s.ranges[i].hi >= r })
	return i < len(s.ranges) && s.ranges[i].lo <= r
}

func singletonSet(r rune) rangeSet {
	return rangeSet{ranges: []runeRange{{lo: r, hi: r}}}
}

func setFromRanges(ranges []runeRange) rangeSet {
	if len(ranges) == 0 {
		return rangeSet{}
	}
	copyRanges := append([]runeRange(nil), ranges...)
	sort.Slice(copyRanges, func(i, j int) bool {
		if copyRanges[i].lo != copyRanges[j].lo {
			return copyRanges[i].lo < copyRanges[j].lo
		}
		return copyRanges[i].hi < copyRanges[j].hi
	})
	out := copyRanges[:0]
	for _, current := range copyRanges {
		out = appendMergedRange(out, current)
	}
	return rangeSet{ranges: out}
}

func appendMergedRange(out []runeRange, current runeRange) []runeRange {
	if current.lo > current.hi {
		return out
	}
	if len(out) == 0 || current.lo > out[len(out)-1].hi+1 {
		return append(out, current)
	}
	if current.hi > out[len(out)-1].hi {
		out[len(out)-1].hi = current.hi
	}
	return out
}

func unionSets(a, b rangeSet) rangeSet {
	if len(a.ranges) == 0 {
		return b
	}
	if len(b.ranges) == 0 {
		return a
	}
	ranges := make([]runeRange, 0, len(a.ranges)+len(b.ranges))
	ranges = append(ranges, a.ranges...)
	ranges = append(ranges, b.ranges...)
	return setFromRanges(ranges)
}

// holdsArray reports whether sets holds set itself: the same ranges in the
// same array, not an equal copy.
func holdsArray(sets []rangeSet, set rangeSet) bool {
	for _, held := range sets {
		if len(held.ranges) == len(set.ranges) && (len(set.ranges) == 0 || &held.ranges[0] == &set.ranges[0]) {
			return true
		}
	}
	return false
}

// buildBudget meters one phase of compiling a pattern in steps of bounded cost:
// the set algebra of parsing, or DFA construction. Each phase costs at most a
// fixed amount whatever the pattern holds.
type buildBudget struct {
	remaining uint64
}

func (b *buildBudget) spend(steps int) bool {
	if steps < 0 || uint64(steps) > b.remaining {
		return false
	}
	b.remaining -= uint64(steps)
	return true
}

// unionMany, xmlCharactersOf, subtractSets and complementXML are the set algebra
// of a parse. Each spends the ranges it reads before it reads them and reports
// false, building nothing, when budget does not hold them. A union of K sets
// spends each range once per level of its merge heap, 1 + bits.Len(K).
func unionMany(sets []rangeSet, budget *buildBudget) (rangeSet, bool) {
	nonEmpty, total := 0, 0
	var single rangeSet
	for _, set := range sets {
		if len(set.ranges) == 0 {
			continue
		}
		nonEmpty++
		total += len(set.ranges)
		single = set
	}
	if nonEmpty == 0 {
		return rangeSet{}, true
	}
	if nonEmpty == 1 {
		return single, true
	}
	if !budget.spend(total * (1 + bits.Len(uint(nonEmpty)))) {
		return rangeSet{}, false
	}
	return rangeSet{ranges: mergeRangeSets(sets, nonEmpty)}, true
}

func mergeRangeSets(sets []rangeSet, nonEmpty int) []runeRange {
	// Each input is already sorted and disjoint, so merging their heads costs
	// O(R log K) work for R input ranges across K nonempty sets and O(K + U)
	// temporary storage for U output ranges, where flattening and sorting
	// would hold all R.
	heap := makeRangeHeap(sets, nonEmpty)
	var out []runeRange
	for len(heap) != 0 {
		current, next := popRangeHeap(heap, sets)
		out = appendMergedRange(out, current)
		heap = next
	}
	return out
}

func makeRangeHeap(sets []rangeSet, nonEmpty int) []rangeCursor {
	heap := make([]rangeCursor, 0, nonEmpty)
	for setIndex, set := range sets {
		if len(set.ranges) != 0 {
			heap = append(heap, rangeCursor{set: setIndex})
		}
	}
	for i := len(heap) / 2; i > 0; {
		i--
		siftDownRangeHeap(heap, i, sets)
	}
	return heap
}

func popRangeHeap(heap []rangeCursor, sets []rangeSet) (runeRange, []rangeCursor) {
	cursor := heap[0]
	current := sets[cursor.set].ranges[cursor.index]
	cursor.index++
	if cursor.index < len(sets[cursor.set].ranges) {
		heap[0] = cursor
		siftDownRangeHeap(heap, 0, sets)
		return current, heap
	}
	last := len(heap) - 1
	if last == 0 {
		return current, nil
	}
	heap[0] = heap[last]
	heap = heap[:last]
	siftDownRangeHeap(heap, 0, sets)
	return current, heap
}

type rangeCursor struct {
	set   int
	index int
}

func lessRangeCursor(a, b rangeCursor, sets []rangeSet) bool {
	ar := sets[a.set].ranges[a.index]
	br := sets[b.set].ranges[b.index]
	if ar.lo != br.lo {
		return ar.lo < br.lo
	}
	if ar.hi != br.hi {
		return ar.hi < br.hi
	}
	return a.set < b.set
}

func siftDownRangeHeap(heap []rangeCursor, root int, sets []rangeSet) {
	for {
		left := root*2 + 1
		if left >= len(heap) {
			return
		}
		smaller := left
		right := left + 1
		if right < len(heap) && lessRangeCursor(heap[right], heap[left], sets) {
			smaller = right
		}
		if !lessRangeCursor(heap[smaller], heap[root], sets) {
			return
		}
		heap[root], heap[smaller] = heap[smaller], heap[root]
		root = smaller
	}
}

// xmlCharactersOf returns the XML characters of a.
func xmlCharactersOf(a rangeSet, budget *buildBudget) (rangeSet, bool) {
	b := xmlCharacters
	if len(a.ranges) == 0 {
		return rangeSet{}, true
	}
	if !budget.spend(len(a.ranges) + len(b.ranges)) {
		return rangeSet{}, false
	}
	ranges := make([]runeRange, 0, len(a.ranges)+len(b.ranges)-1)
	i, j := 0, 0
	for i < len(a.ranges) && j < len(b.ranges) {
		lo := max(a.ranges[i].lo, b.ranges[j].lo)
		hi := min(a.ranges[i].hi, b.ranges[j].hi)
		if lo <= hi {
			ranges = append(ranges, runeRange{lo: lo, hi: hi})
		}
		if a.ranges[i].hi < b.ranges[j].hi {
			i++
		} else {
			j++
		}
	}
	return rangeSet{ranges: exactly(ranges)}, true
}

func subtractSets(a, b rangeSet, budget *buildBudget) (rangeSet, bool) {
	if len(a.ranges) == 0 || len(b.ranges) == 0 {
		return a, true
	}
	if !budget.spend(len(a.ranges) + len(b.ranges)) {
		return rangeSet{}, false
	}
	out := make([]runeRange, 0, len(a.ranges)+len(b.ranges))
	j := 0
	for _, ar := range a.ranges {
		out, j = subtractRange(out, ar, b.ranges, j)
	}
	return rangeSet{ranges: exactly(out)}, true
}

// exactly returns ranges in an array of its length. A pattern may retain the
// result, and RetainedBytes charges an array by capacity.
func exactly(ranges []runeRange) []runeRange {
	if len(ranges) == cap(ranges) {
		return ranges
	}
	exact := make([]runeRange, len(ranges))
	copy(exact, ranges)
	return exact
}

func subtractRange(out []runeRange, ar runeRange, ranges []runeRange, start int) ([]runeRange, int) {
	lo := ar.lo
	for start < len(ranges) && ranges[start].hi < lo {
		start++
	}
	k := start
	for k < len(ranges) && ranges[k].lo <= ar.hi {
		br := ranges[k]
		if br.lo > lo {
			out = append(out, runeRange{lo: lo, hi: br.lo - 1})
		}
		if br.hi >= ar.hi {
			lo = ar.hi + 1
			break
		}
		lo = br.hi + 1
		k++
	}
	if lo <= ar.hi {
		out = append(out, runeRange{lo: lo, hi: ar.hi})
	}
	return out, k
}

func complementXML(set rangeSet, budget *buildBudget) (rangeSet, bool) {
	return subtractSets(xmlCharacters, set, budget)
}
