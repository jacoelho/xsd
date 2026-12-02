package validate

import (
	"slices"

	"github.com/jacoelho/xsd/internal/schema"
)

// noIdentitySelection ends a chain of pending selections.
const noIdentitySelection int32 = -1

// selectionProbeFactor is how many pending selections field dispatch probes
// for each field path a node's name selects before it follows the paths
// instead. A selection probe is a search among those paths; a path probe
// reads the constraint map, several times the cost.
const selectionProbeFactor = 8

// identityConstraintActivity is the dispatch projection of one constraint:
// its open scopes, shallowest first, and the chain of its pending selections.
// Scope registration and selection start and finish are its only writers.
type identityConstraintActivity struct {
	scopes []identityActiveScope
	// lastSelection indexes the constraint's last pending selection, or is
	// noIdentitySelection. identitySelection.prevSame continues the chain.
	lastSelection int32
	// referringScopes counts the open scopes that declare a keyref whose
	// refer is the constraint.
	referringScopes int32
}

// identityActivityIndex indexes identityDocument.activities. A constraint has
// at most one activity, so the indexes fit the width of its ID.
type identityActivityIndex uint32

// identityFieldMatchMarks deduplicates the matches of one value by field slot.
// It is pointer-free, one bit per admitted field slot; a collection without
// matches allocates no bitmap.
type identityFieldMatchMarks struct {
	matched []uint64 // Zero between collections; unique outputs own cleanup.
}

func (s *identityFieldMatchMarks) prepare(fields int) {
	words := fields / 64
	if fields%64 != 0 {
		words++
	}
	s.matched = slices.Grow(s.matched[:0], words)[:words]
}

func (s *identityFieldMatchMarks) reset() {
	// Reset also runs while unwinding a panic that interrupted collection.
	clear(s.matched)
	s.matched = resetRetainedValues(s.matched, (maxRetainedSliceCap+63)/64)
}

// constraintActivity returns the index of the activity of a constraint,
// which it creates on first use in a document.
func (e *identityEvaluation) constraintActivity(id schema.IdentityConstraintID) identityActivityIndex {
	if index, ok := e.activityByConstraint[id]; ok {
		return index
	}
	if e.activityByConstraint == nil {
		e.activityByConstraint = make(map[schema.IdentityConstraintID]identityActivityIndex)
	}
	index := identityActivityIndex(len(e.activities)) //nolint:gosec // One activity for each constraint ID, a uint32.
	e.activities = append(e.activities, identityConstraintActivity{lastSelection: noIdentitySelection})
	e.activityByConstraint[id] = index
	return index
}

// activeConstraint returns the activity of a constraint, valid until the
// next constraintActivity call, or nil when the document has not used it.
func (e *identityEvaluation) activeConstraint(id schema.IdentityConstraintID) *identityConstraintActivity {
	index, ok := e.activityByConstraint[id]
	if !ok {
		return nil
	}
	return &e.activities[index]
}

// linkSelection appends the selection at index, the last one, to the chain
// of its constraint.
func (e *identityEvaluation) linkSelection(index int, activityIndex identityActivityIndex) {
	sel := &e.selections[index]
	activity := &e.activities[activityIndex]
	sel.activity = activityIndex
	sel.prevSame = activity.lastSelection
	sel.prevShallower = noIdentitySelection
	if prev := activity.lastSelection; prev != noIdentitySelection {
		if e.selections[prev].depth < sel.depth {
			sel.prevShallower = prev
		} else {
			sel.prevShallower = e.selections[prev].prevShallower
		}
	}
	activity.lastSelection = int32(index) //nolint:gosec // startSelection keeps the selections within maxIdentityEntries.
}

// unlinkSelectionsFrom removes the selections from start on from their
// chains. The first of a constraint among them links to the chain below start.
func (e *identityEvaluation) unlinkSelectionsFrom(start int) {
	for index := start; index < len(e.selections); index++ {
		sel := &e.selections[index]
		if activity := &e.activities[sel.activity]; int(activity.lastSelection) >= start {
			activity.lastSelection = sel.prevSame
		}
	}
}

// appendFieldMatches joins entries, the field paths a node's name selects,
// with the pending selections in [start, end), which hold every selection a
// path of entries can match from. Its work is the smaller side of the join
// plus the matches, never every pending selection.
func (e *identityEvaluation) appendFieldMatches(
	matches []identityFieldMatch,
	entries schema.IdentityFieldDispatchReads,
	start, end, depth int,
) []identityFieldMatch {
	count := entries.Len()
	if count == 0 {
		return matches
	}
	if end-start <= selectionProbeFactor*count {
		return e.appendFieldMatchesBySelection(matches, entries, start, end, depth)
	}
	return e.appendFieldMatchesByPath(matches, entries, depth)
}

func (e *identityEvaluation) appendFieldMatchesBySelection(
	matches []identityFieldMatch,
	entries schema.IdentityFieldDispatchReads,
	start, end, depth int,
) []identityFieldMatch {
	for index := start; index < end; index++ {
		sel := &e.selections[index]
		candidates := entries.ForConstraint(sel.constraint)
		for candidate := range candidates.Len() {
			entry, ok := candidates.At(candidate)
			if !ok {
				continue
			}
			path := entry.Path()
			if from, to := path.BaseDepths(e.rt, e.path, depth); from <= sel.depth && sel.depth < to {
				matches = e.appendIdentityFieldMatch(matches, index, entry.Field())
			}
		}
	}
	return matches
}

func (e *identityEvaluation) appendFieldMatchesByPath(
	matches []identityFieldMatch,
	entries schema.IdentityFieldDispatchReads,
	depth int,
) []identityFieldMatch {
	for index := range entries.Len() {
		if entry, ok := entries.At(index); ok {
			matches = e.appendPathFieldMatches(matches, entry, depth)
		}
	}
	return matches
}

// appendPathFieldMatches matches the path of entry once and walks the chain
// of its constraint: prevShallower passes the selections deeper than the base
// depths one depth at a time, at most one for each step of the path, and
// prevSame visits the selections the path matches from.
func (e *identityEvaluation) appendPathFieldMatches(
	matches []identityFieldMatch,
	entry schema.IdentityFieldDispatchRead,
	depth int,
) []identityFieldMatch {
	path := entry.Path()
	from, to := path.BaseDepths(e.rt, e.path, depth)
	if from == to {
		return matches
	}
	activity := e.activeConstraint(entry.Constraint())
	if activity == nil {
		return matches
	}
	selection := activity.lastSelection
	for selection != noIdentitySelection && e.selections[selection].depth >= to {
		selection = e.selections[selection].prevShallower
	}
	first := len(matches)
	for selection != noIdentitySelection && e.selections[selection].depth >= from {
		matches = e.appendIdentityFieldMatch(matches, int(selection), entry.Field())
		selection = e.selections[selection].prevSame
	}
	slices.Reverse(matches[first:])
	return matches
}

// appendIdentityFieldMatch deduplicates by field-value slot, bounding output
// by active field storage.
func (e *identityEvaluation) appendIdentityFieldMatch(matches []identityFieldMatch, selection, field int) []identityFieldMatch {
	if len(matches) == 0 {
		e.fieldMatchMarks.prepare(len(e.fieldValues))
	}
	index := e.selections[selection].fieldSlot(field)
	word, mask := index/64, uint64(1)<<(index%64)
	if e.fieldMatchMarks.matched[word]&mask != 0 {
		return matches
	}
	e.fieldMatchMarks.matched[word] |= mask
	return append(matches, identityFieldMatch{Selection: selection, Field: field})
}

// Every marked slot has one unique output match. Clearing those words after
// collection avoids work proportional to all pending fields on every value.
func (e *identityEvaluation) clearIdentityFieldMatches(matches []identityFieldMatch) {
	for _, match := range matches {
		index := e.selections[match.Selection].fieldSlot(match.Field)
		e.fieldMatchMarks.matched[index/64] = 0
	}
}
