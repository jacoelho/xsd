package validate

import (
	"math"
	"slices"

	"github.com/jacoelho/xsd/internal/schema"
)

// noIdentitySelection ends a chain of pending selections.
const noIdentitySelection int32 = -1

// selectionProbeFactor is how many field path candidates field dispatch reads
// from the pending selections for each candidate a node's name selects before
// it follows the paths instead. A path that matches reads the constraint map,
// several times the cost of reading a candidate.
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

// reserveActivities creates the activity storage of a document, sized for
// constraints, unless the document already has it.
func (e *identityEvaluation) reserveActivities(constraints int) {
	if e.activityByConstraint != nil {
		return
	}
	e.activityByConstraint = make(map[schema.IdentityConstraintID]identityActivityIndex, constraints)
	e.activities = slices.Grow(e.activities, constraints)
}

// constraintActivity returns the index of the activity of a constraint,
// which it creates on first use in a document.
func (e *identityEvaluation) constraintActivity(id schema.IdentityConstraintID) identityActivityIndex {
	if index, ok := e.activityByConstraint[id]; ok {
		return index
	}
	e.reserveActivities(0)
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
// path of entries can match from. It reads at most selectionProbeFactor
// candidates for each path of entries, and then the matches, never every
// pending selection.
func (e *identityEvaluation) appendFieldMatches(
	matches []identityFieldMatch,
	entries schema.IdentityFieldDispatchReads,
	start, end, depth int,
) []identityFieldMatch {
	count := entries.Len()
	if count == 0 {
		return matches
	}
	if joinsFieldsBySelection(end-start, entries) {
		return e.appendFieldMatchesBySelection(matches, entries, start, end, depth)
	}
	return e.appendFieldMatchesByPath(matches, entries, depth)
}

// joinsFieldsBySelection reports whether reading, for each of selections
// pending selections, the candidates of its constraint among entries stays
// within selectionProbeFactor candidates for each path of entries. A
// selection reads at most the widest run of one constraint, so the product
// bounds the join whichever constraints the selections belong to.
func joinsFieldsBySelection(selections int, entries schema.IdentityFieldDispatchReads) bool {
	return int64(selections)*int64(entries.WidestConstraintRun()) <= selectionProbeFactor*int64(entries.Len())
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
			if from, to := path.BaseDepths(e.path, depth); from <= sel.depth && sel.depth < to {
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
	unwalked := unwalkedFieldDepths{field: -1}
	for index := range entries.Len() {
		entry, ok := entries.At(index)
		if !ok {
			continue
		}
		path := entry.Path()
		from, to := path.BaseDepths(e.path, depth)
		if from, to = unwalked.narrow(entry.Constraint(), entry.Field(), from, to); from != to {
			matches = e.appendChainFieldMatches(matches, entry, from, to)
		}
	}
	return matches
}

// unwalkedFieldDepths holds, while field dispatch follows the candidates of
// one name test, the base depths the paths of one field have yet to walk:
// those less than below. [schema.IdentityFieldDispatchReads] orders the paths
// of a field so that each matches from base depths at or below those of the
// path before it, which makes one bound enough: a selection that several
// paths of a field match from is visited once.
type unwalkedFieldDepths struct {
	constraint schema.IdentityConstraintID
	field      int
	below      int
}

// narrow returns the part of [from, to), the base depths a path of field of
// constraint matches from, that no earlier path of that field walked, and
// counts it as walked.
func (u *unwalkedFieldDepths) narrow(constraint schema.IdentityConstraintID, field, from, to int) (walkFrom, walkTo int) {
	if constraint != u.constraint || field != u.field {
		*u = unwalkedFieldDepths{constraint: constraint, field: field, below: math.MaxInt}
	}
	to = min(to, u.below)
	if from >= to {
		return 0, 0
	}
	u.below = from
	return from, to
}

// appendChainFieldMatches walks the chain of the constraint of entry for the
// selections at a depth in [from, to), base depths its path matches from:
// prevShallower passes the deeper selections one depth at a time, at most one
// more than the steps of the path, and prevSame visits those of the range.
func (e *identityEvaluation) appendChainFieldMatches(
	matches []identityFieldMatch,
	entry schema.IdentityFieldDispatchRead,
	from, to int,
) []identityFieldMatch {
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
