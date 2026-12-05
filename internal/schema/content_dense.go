package schema

import "math"

const (
	denseDFAMinEdges     = 16
	denseNamespaceOffset = 0
	denseMinLocalOffset  = 1
	denseEdgeSlotsOffset = 2
)

// denseIndexBudget bounds the optional conversion of DFA rows to dense
// indexes, which charges no content-work budget: bytes counts the requested
// array backing, including both metadata cells, and work the conversion steps.
type denseIndexBudget struct {
	bytes uint64
	work  uint64
}

func defaultDenseIndexBudget() denseIndexBudget {
	return denseIndexBudget{bytes: 4 << 20, work: 16_000_000}
}

func (b *denseIndexBudget) spend(work uint64) bool {
	if work > b.work {
		return false
	}
	b.work -= work
	return true
}

func (b *denseIndexBudget) admit(bytes, work uint64) bool {
	if bytes > b.bytes || work > b.work {
		return false
	}
	b.bytes -= bytes
	b.work -= work
	return true
}

func mayUseDenseDFA(row *compiledModelRowRead) bool {
	return len(row.Edges) >= denseDFAMinEdges && row.indexKind == publishedDFAMap && len(row.index.data) == 0
}

// addDenseDFAIndexes gives rows dense name indexes while budget lasts.
// Conversion follows mandatory publication and visits models/rows in source
// order. Exhaustion stops the phase; the remaining rows keep their complete
// map indexes. A dense index spans the local-name IDs of a row's elements, so
// which rows get one depends on the compilation order that assigns name IDs.
func addDenseDFAIndexes(models []compiledModelRead, budget *denseIndexBudget) {
	for i := range models {
		if !budget.spend(1) {
			return
		}
		model := &models[i]
		if model.Kind == compiledModelDFA && addDenseDFARows(model.Rows, budget) {
			return
		}
	}
}

func addDenseDFARows(rows []compiledModelRowRead, budget *denseIndexBudget) (exhausted bool) {
	for j := range rows {
		if !budget.spend(1) {
			return true
		}
		row := &rows[j]
		if !mayUseDenseDFA(row) {
			continue
		}
		data, exhausted := newDenseDFAData(row, budget)
		if exhausted {
			return true
		}
		if data != nil {
			row.index = publishedDFAIndex{data: data}
			row.indexKind = publishedDFADense
		}
	}
	return false
}

// A nil array without exhaustion means the row is ineligible. No partial array
// or representation change escapes a failed admission.
func newDenseDFAData(row *compiledModelRowRead, budget *denseIndexBudget) (data []uint32, exhausted bool) {
	index := row.index.nameToEdge
	count := len(index)
	if count < 2 || count > 256 {
		return nil, false
	}
	if !budget.spend(uint64(count)) {
		return nil, true
	}
	bounds, valid := scanDenseIndexBounds(index, len(row.Edges))
	span := bounds.span(count)
	if !valid || span == 0 || span > 256 {
		return nil, false
	}
	// Both complete passes have fixed charges independent of map iteration.
	// The final four units zero and fill the two metadata cells.
	if !budget.admit(4*(span+denseEdgeSlotsOffset), 2*uint64(count)+span+4) {
		return nil, true
	}
	return newDenseIndexData(bounds, span, index), false
}

// newDenseIndexData is the only writer of the dense layout denseEdge reads:
// the namespace, the lowest local-name ID, then one slot per local-name ID of
// span holding the name's position plus one, or zero for a name outside
// positions.
func newDenseIndexData(bounds denseNameBounds, span uint64, positions map[QName]uint32) []uint32 {
	data := make([]uint32, span+denseEdgeSlotsOffset)
	data[denseNamespaceOffset] = uint32(bounds.namespace)
	data[denseMinLocalOffset] = uint32(bounds.minLocal)
	for name, pos := range positions {
		data[uint64(name.local)-uint64(bounds.minLocal)+denseEdgeSlotsOffset] = pos + 1
	}
	return data
}

func (idx publishedDFAIndex) denseEdge(name QName) int {
	if name.namespace != namespaceID(idx.data[denseNamespaceOffset]) || name.local < localNameID(idx.data[denseMinLocalOffset]) {
		return -1
	}
	offset := uint64(name.local) - uint64(idx.data[denseMinLocalOffset])
	slots := idx.data[denseEdgeSlotsOffset:]
	if offset >= uint64(len(slots)) || slots[offset] == 0 {
		return -1
	}
	return int(slots[offset] - 1)
}

type denseNameBounds struct {
	namespace namespaceID
	minLocal  localNameID
	maxLocal  localNameID
	mixed     bool
}

func newDenseNameBounds(name QName) denseNameBounds {
	return denseNameBounds{namespace: name.namespace, minLocal: name.local, maxLocal: name.local}
}

func (b *denseNameBounds) include(name QName) {
	b.mixed = b.mixed || name.namespace != b.namespace
	b.minLocal = min(b.minLocal, name.local)
	b.maxLocal = max(b.maxLocal, name.local)
}

// span returns the number of local-name IDs a dense index of count names
// covers, or 0 when the names take no dense index: fewer than two, more than
// one namespace, or a span above twice their count.
func (b *denseNameBounds) span(count int) uint64 {
	span := uint64(b.maxLocal) - uint64(b.minLocal) + 1
	if b.mixed || count < 2 || span > 2*uint64(count) {
		return 0
	}
	return span
}

func scanDenseIndexBounds(index map[QName]uint32, edgeCount int) (denseNameBounds, bool) {
	if edgeCount < 0 {
		return denseNameBounds{}, false
	}
	var bounds denseNameBounds
	first, valid := true, true
	for name, pos := range index {
		if first {
			bounds = newDenseNameBounds(name)
			first = false
		}
		bounds.include(name)
		valid = valid && pos != math.MaxUint32 && uint64(pos) < uint64(edgeCount)
	}
	return bounds, valid
}
