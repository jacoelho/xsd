package validate

import (
	"slices"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

// noIdentitySelection ends a chain of pending selections.
const noIdentitySelection int32 = -1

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

type identityActiveScope struct {
	index int
	order int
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

// registerIdentityScope adds the scope to the activity of each of its
// constraints and leaves in selectorHits a hit for each whose selector union
// has a self branch ("." or an equivalent such as "./."). That branch matches
// only at its scope's depth, at the element that opens the scope, and the
// schema dispatch index carries no self branches, so the hits are made here,
// where registration holds each activity, and startElement hands them to
// advanceIdentitySelectors.
//
//nolint:gocognit // One pass reads each constraint of the scope once for its activity and for its self hit.
func (e *identityEvaluation) registerIdentityScope(scopeIndex int) error {
	if scopeIndex < 0 || scopeIndex >= len(e.scopes) {
		return xsderrors.InternalInvariant("identity scope index is invalid", nil)
	}
	scope := e.scopes[scopeIndex]
	// A document's first scope uses every one of its constraints for the
	// first time, so the storage starts at their number instead of growing to
	// it.
	e.reserveActivities(scope.constraints.Len())
	hits := e.selectorHits[:0]
	for order := range scope.constraints.Len() {
		id, ok := scope.constraints.At(order)
		if !ok {
			return xsderrors.InternalInvariant("identity scope metadata is invalid", nil)
		}
		program, ok := e.dispatch.Program(id)
		if !ok {
			return xsderrors.InternalInvariant("identity constraint metadata is invalid", nil)
		}
		index := e.constraintActivity(id)
		activity := &e.activities[index]
		activity.scopes = append(activity.scopes, identityActiveScope{index: scopeIndex, order: order})
		if program.SelectsSelf() {
			hits = append(hits, identitySelectorHit{activity: index, scope: scopeIndex, order: order, constraint: id})
		}
		if program.Kind() == schema.IdentityKeyRef {
			e.activities[e.constraintActivity(program.Refer())].referringScopes++
		}
	}
	e.selectorHits = hits
	return nil
}

// unregisterIdentityScope removes only this scope's entries, from the tail in
// reverse order, so it also unwinds a partial registration.
func (e *identityEvaluation) unregisterIdentityScope(scopeIndex int, constraints schema.IdentityConstraintIDs) {
	for order := constraints.Len() - 1; order >= 0; order-- {
		id, ok := constraints.At(order)
		if !ok || !e.popActiveScope(id, identityActiveScope{index: scopeIndex, order: order}) {
			continue
		}
		if program, ok := e.dispatch.Program(id); ok && program.Kind() == schema.IdentityKeyRef {
			e.activeConstraint(program.Refer()).referringScopes--
		}
	}
}

func (e *identityEvaluation) popActiveScope(id schema.IdentityConstraintID, scope identityActiveScope) bool {
	activity := e.activeConstraint(id)
	if activity == nil || len(activity.scopes) == 0 {
		return false
	}
	last := len(activity.scopes) - 1
	if activity.scopes[last] != scope {
		return false
	}
	activity.scopes[last] = identityActiveScope{}
	activity.scopes = activity.scopes[:last]
	return true
}

// readByOpenKeyref reports whether an open scope declares a keyref that
// refers to the constraint.
func (e *identityEvaluation) readByOpenKeyref(id schema.IdentityConstraintID) bool {
	activity := e.activeConstraint(id)
	return activity != nil && activity.referringScopes != 0
}

// recycleActivities empties the activities of a finished document and keeps
// their bounded capacity, so session reuse does not allocate on every reset.
// A wide schema does not pin its one-off activities across documents.
func (e *identityEvaluation) recycleActivities() ([]identityConstraintActivity, map[schema.IdentityConstraintID]identityActivityIndex) {
	if len(e.activityByConstraint) > maxRetainedMapLen {
		return nil, nil
	}
	for index := range e.activities {
		activity := &e.activities[index]
		activity.scopes = resetRetainedValues(activity.scopes, maxRetainedSliceCap)
		activity.lastSelection = noIdentitySelection
		activity.referringScopes = 0
	}
	return e.activities, e.activityByConstraint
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
