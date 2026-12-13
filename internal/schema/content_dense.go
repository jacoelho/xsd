package schema

import (
	"math"

	"github.com/jacoelho/xsd/xsderrors"
)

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
	return len(row.Edges) >= denseDFAMinEdges && row.indexKind() == publishedDFAMap && len(row.index.data) == 0
}

// prepareDenseDFAIndexes stages dense name indexes while budget lasts.
// Preparation leaves the shared rows untouched and visits them in source
// order. Exhaustion stops the phase; the remaining rows keep their complete
// map indexes. A dense index spans the local-name IDs of a row's elements, so
// which rows get one depends on the compilation order that assigns name IDs.
// A map index position outside its row is an internal invariant, reported
// before any row changes representation.
func prepareDenseDFAIndexes(models []compiledModelRead, budget *denseIndexBudget) (denseDFAIndexes, error) {
	var converted []denseDFARow
	for i := range models {
		if !budget.spend(1) {
			break
		}
		model := &models[i]
		if model.Kind != compiledModelDFA {
			continue
		}
		var exhausted bool
		var err error
		converted, exhausted, err = appendDenseDFARows(converted, model.Rows, budget)
		if err != nil {
			return nil, err
		}
		if exhausted {
			break
		}
	}
	return converted, nil
}

type denseDFAIndexes []denseDFARow

func (indexes denseDFAIndexes) install() {
	for _, conversion := range indexes {
		*conversion.row.index = publishedDFAIndex{kind: publishedDFADense, data: conversion.data}
	}
}

type denseDFARow struct {
	row  *compiledModelRowRead
	data []uint32
}

func appendDenseDFARows(converted []denseDFARow, rows []compiledModelRowRead, budget *denseIndexBudget) (_ []denseDFARow, exhausted bool, _ error) {
	for j := range rows {
		if !budget.spend(1) {
			return converted, true, nil
		}
		row := &rows[j]
		if !mayUseDenseDFA(row) {
			continue
		}
		data, exhausted, err := newDenseDFAData(row, budget)
		if err != nil || exhausted {
			return converted, exhausted, err
		}
		if data != nil {
			converted = append(converted, denseDFARow{row: row, data: data})
		}
	}
	return converted, false, nil
}

// A nil array without exhaustion means the row is ineligible. No partial array
// escapes a failed admission.
func newDenseDFAData(row *compiledModelRowRead, budget *denseIndexBudget) (data []uint32, exhausted bool, err error) {
	index := row.index.nameToEdge
	count := len(index)
	if count > 256 {
		return nil, false, nil
	}
	if !budget.spend(uint64(count)) {
		return nil, true, nil
	}
	bounds, valid := scanDenseIndexBounds(index, len(row.Edges))
	if !valid {
		return nil, false, xsderrors.InternalInvariant("DFA row name index position is outside its row", nil)
	}
	span := bounds.span(count)
	if span == 0 || span > 256 {
		return nil, false, nil
	}
	// Both complete passes have fixed charges independent of map iteration.
	// The final four units zero and fill the two metadata cells.
	if !budget.admit(4*(span+denseEdgeSlotsOffset), 2*uint64(count)+span+4) {
		return nil, true, nil
	}
	return newDenseIndexData(bounds, span, index), false, nil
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

func (idx *publishedDFAIndex) denseEdge(name QName) int {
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
	var bounds denseNameBounds
	first, valid := true, true
	for name, pos := range index {
		if first {
			bounds = newDenseNameBounds(name)
			first = false
		}
		bounds.include(name)
		valid = valid && pos != math.MaxUint32 && uint64(pos) < uint64(edgeCount) // #nosec G115 -- edgeCount is a slice length, which is not negative.
	}
	return bounds, valid
}
