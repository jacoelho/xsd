package validate

import (
	"math"
	"slices"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

type identitySelectorHit struct {
	scope      int
	order      int
	constraint schema.IdentityConstraintID
	activity   identityActivityIndex
}

// advanceIdentitySelectors starts a selection for each of hits, the self hits
// of a scope the element opens, and for each selector branch the element's
// name selects from an open scope. hits is the storage of selectorHits.
func (e *identityEvaluation) advanceIdentitySelectors(ctx startContext, hits []identitySelectorHit) error {
	if len(e.scopes) == 0 || len(e.path) == 0 {
		return nil
	}
	depth := len(e.path)
	name := e.path[len(e.path)-1]
	q, known := name.QName()
	if known {
		hits = e.appendIdentitySelectorHits(hits, e.dispatch.SelectorExact(q), depth)
	}
	hits = e.appendIdentitySelectorHits(hits, e.dispatch.SelectorNamespace(q), depth)
	hits = e.appendIdentitySelectorHits(hits, e.dispatch.SelectorAny(), depth)
	err := e.startSelectorHits(ctx, hits, depth)
	e.selectorHits = hits[:0]
	return err
}

func (e *identityEvaluation) startSelectorHits(ctx startContext, hits []identitySelectorHit, depth int) error {
	if len(hits) > 1 {
		sortIdentitySelectorHits(hits)
	}
	for index, hit := range hits {
		if index != 0 && hits[index-1].scope == hit.scope && hits[index-1].constraint == hit.constraint {
			continue
		}
		if err := e.startIdentitySelectorHit(ctx, hit, depth); err != nil {
			return err
		}
	}
	return nil
}

func sortIdentitySelectorHits(hits []identitySelectorHit) {
	slices.SortStableFunc(hits, func(a, b identitySelectorHit) int {
		if a.scope < b.scope {
			return -1
		}
		if a.scope > b.scope {
			return 1
		}
		if a.order < b.order {
			return -1
		}
		if a.order > b.order {
			return 1
		}
		return 0
	})
}

func (e *identityEvaluation) startIdentitySelectorHit(ctx startContext, hit identitySelectorHit, depth int) error {
	program, ok := e.dispatch.Program(hit.constraint)
	if !ok {
		return xsderrors.InternalInvariant("identity field count metadata is invalid", nil)
	}
	if err := e.startSelection(ctx, hit.scope, depth, hit.constraint, program.FieldCount(), e.limits.entries); err != nil {
		return err
	}
	e.linkSelection(len(e.selections)-1, hit.activity)
	return nil
}

func (e *identityEvaluation) appendIdentitySelectorHits(
	hits []identitySelectorHit,
	branches schema.IdentitySelectorDispatchReads,
	depth int,
) []identitySelectorHit {
	for index := range branches.Len() {
		branch, ok := branches.At(index)
		if !ok {
			continue
		}
		hits = e.appendSelectorBranchHits(hits, branch, depth)
	}
	return hits
}

func (e *identityEvaluation) appendSelectorBranchHits(
	hits []identitySelectorHit,
	branch schema.IdentitySelectorDispatchRead,
	depth int,
) []identitySelectorHit {
	constraint := branch.Constraint()
	activity, ok := e.activityByConstraint[constraint]
	if !ok || len(e.activities[activity].scopes) == 0 {
		return hits
	}
	path := branch.Path()
	from, to := path.BaseDepths(e.path, depth)
	if from == to {
		return hits
	}
	return e.appendScopeHits(hits, activity, constraint, from, to)
}

// appendScopeHits adds a hit for each open scope of the constraint at a depth
// in [from, to). The scopes of a constraint are one for each depth,
// shallowest first, so at most one for each step of the selector path is
// passed before the range.
func (e *identityEvaluation) appendScopeHits(
	hits []identitySelectorHit,
	activity identityActivityIndex,
	constraint schema.IdentityConstraintID,
	from, to int,
) []identitySelectorHit {
	first := len(hits)
	for _, active := range slices.Backward(e.activities[activity].scopes) {
		if active.index < 0 || active.index >= len(e.scopes) {
			continue
		}
		scopeDepth := e.scopes[active.index].depth
		if scopeDepth < from {
			break
		}
		if scopeDepth < to {
			hits = append(hits, identitySelectorHit{activity: activity, scope: active.index, order: active.order, constraint: constraint})
		}
	}
	slices.Reverse(hits[first:])
	return hits
}

// attributeFieldName is what attribute field paths match in an attribute
// name: its QName, which finds the tests of its namespace whether or not the
// schema knows the name. It carries no rendering text, so field dispatch
// reads no name.
type attributeFieldName struct {
	name  schema.QName
	known bool
}

func attributeFieldNameOf(rn schema.RuntimeName) attributeFieldName {
	q, known := rn.QName()
	return attributeFieldName{name: q, known: known}
}

func (e *identityEvaluation) dispatchElementFieldMatches() []identityFieldMatch {
	if len(e.path) == 0 {
		return nil
	}
	matches := e.matches[:0]
	pending := len(e.selections)
	if pending == 0 {
		e.matches = matches
		return matches
	}
	depth := len(e.path)
	name := e.path[depth-1]
	matches = e.appendFieldMatches(matches, e.dispatch.ElementSelf(), 0, pending, depth)
	q, known := name.QName()
	if known {
		matches = e.appendFieldMatches(matches, e.dispatch.ElementExact(q), 0, pending, depth)
	}
	matches = e.appendFieldMatches(matches, e.dispatch.ElementNamespace(q), 0, pending, depth)
	matches = e.appendFieldMatches(matches, e.dispatch.ElementAny(), 0, pending, depth)
	return e.collectedFieldMatches(matches)
}

func (e *identityEvaluation) dispatchAttributeFieldMatches(name attributeFieldName) []identityFieldMatch {
	if len(e.path) == 0 || len(e.selections) == 0 {
		return nil
	}
	depth := len(e.path)
	// Selections are ordered by depth, so the schema-wide base-depth window is
	// one contiguous run; an empty run reads no field path.
	start, end := e.selectionWindow(e.dispatch.AttributeFieldBaseDepths(depth))
	matches := e.matches[:0]
	if start == end {
		e.matches = matches
		return matches
	}
	if name.known {
		matches = e.appendFieldMatches(matches, e.dispatch.AttributeExact(name.name), start, end, depth)
	}
	matches = e.appendFieldMatches(matches, e.dispatch.AttributeNamespace(name.name), start, end, depth)
	matches = e.appendFieldMatches(matches, e.dispatch.AttributeAny(), start, end, depth)
	return e.collectedFieldMatches(matches)
}

// awaitsAttributeFields reports whether a pending selection can take an
// attribute of the current element in a field: whether the window that
// dispatchAttributeFieldMatches reads holds a selection. A helper shared
// with it would add a call to every attribute dispatch.
func (e *identityEvaluation) awaitsAttributeFields() bool {
	start, end := e.selectionWindow(e.dispatch.AttributeFieldBaseDepths(len(e.path)))
	return start != end
}

func (e *identityEvaluation) collectedFieldMatches(matches []identityFieldMatch) []identityFieldMatch {
	if len(matches) > 1 {
		sortIdentityFieldMatches(matches)
	}
	e.clearIdentityFieldMatches(matches)
	e.matches = matches
	return matches
}

// sortIdentityFieldMatches orders matches by selection, then field, which is
// the diagnostic precedence of field cardinality and value errors.
func sortIdentityFieldMatches(matches []identityFieldMatch) {
	slices.SortStableFunc(matches, func(a, b identityFieldMatch) int {
		if a.selection < b.selection {
			return -1
		}
		if a.selection > b.selection {
			return 1
		}
		if a.field < b.field {
			return -1
		}
		if a.field > b.field {
			return 1
		}
		return 0
	})
}

// selectionProbeFactor is how many field path candidates field dispatch reads
// from the pending selections for each candidate a node's name selects before
// it follows the paths instead. A path that matches reads the constraint map,
// several times the cost of reading a candidate.
const selectionProbeFactor = 8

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
	return append(matches, identityFieldMatch{selection: selection, field: field})
}

// Every marked slot has one unique output match. Clearing those words after
// collection avoids work proportional to all pending fields on every value.
func (e *identityEvaluation) clearIdentityFieldMatches(matches []identityFieldMatch) {
	for _, match := range matches {
		index := e.selections[match.selection].fieldSlot(match.field)
		e.fieldMatchMarks.matched[index/64] = 0
	}
}
