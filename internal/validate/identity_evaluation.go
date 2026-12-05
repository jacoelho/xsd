package validate

import (
	"slices"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

type identityValueKind uint8

const (
	identityElementValue identityValueKind = iota + 1
	identityAttributeValue
)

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

// identityValueTarget is the one borrowed value target active at a time.
// Callers prepare it and hand the validated value to assessValue, which owns
// the rest of its sequence.
type identityValueTarget struct {
	generation uint64
	depth      int
	kind       identityValueKind
	matched    bool
}

func (t identityValueTarget) needsIdentity() bool {
	return t.matched
}

type identityElementStart struct {
	Context startContext
	Name    schema.RuntimeName
	Element schema.ElementID
	Mode    elementMode
}

// identityElementEnd carries the ending element's facts from its frame, the
// one place they are stored.
type identityElementEnd struct {
	Context           startContext
	Element           schema.ElementID
	Mode              elementMode
	Nilled            bool
	Nillable          bool
	SimpleContent     bool
	ContentCaptured   bool
	AssessmentInvalid bool
}

type identityActiveScope struct {
	index int
	order int
}

// identityEvaluation owns all document-local XML and XSD identity state.
//
// Rejected: a generic event-sink or matcher/evaluator interface, because there
// is one evaluator and one validation caller; it would hide the required
// element-lifecycle sequencing without creating a substitution boundary.
type identityEvaluation struct {
	identityDocument

	rt       *schema.Schema
	dispatch schema.IdentityDispatchRead
	limits   identityLimits
	// generation outlives a document so a target borrowed before a reset or
	// discard never matches a later one.
	generation         uint64
	maxScopes          int
	constraintsEnabled bool
}

// identityDocument is the evaluator's state for one document. reset and
// discard rebuild it with a composite literal, so a field they do not name is
// zero for the next document; naming a field only opts it into capacity reuse.
//
//nolint:govet // The embedded state leads, so its trailing counters precede this struct's pointers.
type identityDocument struct {
	identityState

	// activities holds one identityConstraintActivity for each constraint the
	// session has used, at the index activityByConstraint gives.
	activities           []identityConstraintActivity
	activityByConstraint map[schema.IdentityConstraintID]identityActivityIndex
	path                 []schema.RuntimeName
	selectorHits         []identitySelectorHit
	fieldMatchMarks      identityFieldMatchMarks
	targetKind           identityValueKind
	// targetActive reports that a prepared target matched fields and has not
	// been assessed, rejected or captured yet.
	targetActive bool
	// seenIDAttribute reports that the attribute pass in progress recorded an
	// ID-typed attribute (cvc-complex-type 5.1).
	seenIDAttribute bool
}

func newIdentityEvaluation(rt *schema.Schema) identityEvaluation {
	return identityEvaluation{
		rt:                 rt,
		dispatch:           rt.IdentityDispatch(),
		constraintsEnabled: rt.HasIdentityConstraints(),
	}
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

// closeScopes owns scope membership cleanup because activities is an
// evaluator dispatch projection rather than canonical identity state. A scope
// is removed from that projection before its tables are released or merged
// and it is popped, so readByOpenKeyref counts its ancestors only.
// Keyrefs are checked before tables complete. A failed close leaves the scope
// registered with its tables uncompleted and its storage live until reset.
func (e *identityEvaluation) closeScopes(depth int, paths pathSource, report func(error) error) (bool, error) {
	invalid := false
	for len(e.scopes) > 0 && e.scopes[len(e.scopes)-1].depth == depth {
		index := len(e.scopes) - 1
		scope := &e.scopes[index]
		if err := validateIdentityScopeRefs(e.rt, scope, paths, report); err != nil {
			return true, err
		}
		invalid = invalid || scope.invalid
		e.completeTables(scope)
		e.unregisterIdentityScope(index, scope.constraints)
		e.closeScope(e.readByOpenKeyref)
	}
	return invalid, nil
}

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
	if err := e.startSelection(ctx, hit.scope, depth, hit.constraint, program.FieldCount(), e.limits.Entries); err != nil {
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

// sortIdentityFieldMatches orders matches by selection, then field, which is
// the diagnostic precedence of field cardinality and value errors.
func sortIdentityFieldMatches(matches []identityFieldMatch) {
	slices.SortStableFunc(matches, func(a, b identityFieldMatch) int {
		if a.Selection < b.Selection {
			return -1
		}
		if a.Selection > b.Selection {
			return 1
		}
		if a.Field < b.Field {
			return -1
		}
		if a.Field > b.Field {
			return 1
		}
		return 0
	})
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

func (e *identityEvaluation) hasConstraints() bool {
	return e.constraintsEnabled
}

// beginAttributes starts the attribute pass of one element start.
func (e *identityEvaluation) beginAttributes() {
	e.seenIDAttribute = false
}

func (e *identityEvaluation) startElement(in identityElementStart) error {
	if e.targetActive {
		return xsderrors.InternalInvariant("identity value target remains active at element start", nil)
	}
	switch in.Mode {
	case elementAssessed, elementWildcardSkipped:
	default:
		return xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
	e.path = append(e.path, in.Name)
	// Skipped subtrees retain structural depth for the element end, but contribute
	// no identity nodes, scopes, or selector rows; their fields stay absent, so
	// an assessed ancestor's key still requires complete fields.
	if in.Mode != elementAssessed {
		return nil
	}
	depth := len(e.path)
	scopesBefore := len(e.scopes)
	if err := e.startElementScope(in.Context, e.rt, in.Element, depth, e.maxScopes); err != nil {
		return err
	}
	selfHits := e.selectorHits[:0]
	if len(e.scopes) != scopesBefore {
		if err := e.registerIdentityScope(len(e.scopes) - 1); err != nil {
			return err
		}
		selfHits = e.selectorHits
	}
	return e.advanceIdentitySelectors(in.Context, selfHits)
}

// prepareElementValue returns the target of the element value at depth.
// Without identity constraints no field can match, so the target only
// locates the value's IDs and IDREFs. It and prepareAttributeValue stay
// within the inlining budget, so a document without constraints pays no call
// for a target; the named results and bare returns are what fits.
func (e *identityEvaluation) prepareElementValue(depth int) (target identityValueTarget, err error) {
	if e.constraintsEnabled || depth <= 0 {
		target, err = e.matchElementValue(depth)
		return
	}
	target.depth, target.kind = depth, identityElementValue
	return
}

// prepareAttributeValue is prepareElementValue for the value of the
// attribute name of the element at depth.
func (e *identityEvaluation) prepareAttributeValue(name schema.RuntimeName, depth int) (target identityValueTarget, err error) {
	if e.constraintsEnabled || depth <= 0 {
		target, err = e.matchRuntimeAttributeValue(name, depth)
		return
	}
	target.depth, target.kind = depth, identityAttributeValue
	return
}

// prepareDeclaredAttributeValue is prepareAttributeValue for a declared
// attribute known by its QName.
func (e *identityEvaluation) prepareDeclaredAttributeValue(name schema.QName, depth int) (identityValueTarget, error) {
	if e.constraintsEnabled || depth <= 0 {
		return e.matchAttributeValue(attributeFieldName{name: name, known: true}, depth)
	}
	return identityValueTarget{depth: depth, kind: identityAttributeValue}, nil
}

func (e *identityEvaluation) matchElementValue(depth int) (identityValueTarget, error) {
	if !e.targetFree(depth) {
		return identityValueTarget{}, e.targetNotFree(depth)
	}
	return e.activateTarget(identityElementValue, depth, e.dispatchElementFieldMatches()), nil
}

func (e *identityEvaluation) matchRuntimeAttributeValue(name schema.RuntimeName, depth int) (identityValueTarget, error) {
	return e.matchAttributeValue(attributeFieldNameOf(name), depth)
}

func (e *identityEvaluation) matchAttributeValue(name attributeFieldName, depth int) (identityValueTarget, error) {
	if !e.targetFree(depth) {
		return identityValueTarget{}, e.targetNotFree(depth)
	}
	return e.activateTarget(identityAttributeValue, depth, e.dispatchAttributeFieldMatches(name)), nil
}

func (e *identityEvaluation) targetFree(depth int) bool {
	return !e.targetActive && depth > 0 && len(e.path) != 0
}

func (e *identityEvaluation) targetNotFree(depth int) error {
	switch {
	case e.targetActive:
		return xsderrors.InternalInvariant("identity value target already active", nil)
	case depth <= 0:
		return xsderrors.InternalInvariant("identity value depth is invalid", nil)
	default:
		return xsderrors.InternalInvariant("identity value has no active element", nil)
	}
}

// activateTarget returns the target of a value of kind at depth. With
// matches it becomes the one active target, which owns them until released.
func (e *identityEvaluation) activateTarget(kind identityValueKind, depth int, matches []identityFieldMatch) identityValueTarget {
	target := identityValueTarget{depth: depth, kind: kind}
	if len(matches) == 0 {
		return target
	}
	e.matches = matches
	e.generation++
	if e.generation == 0 {
		e.generation++
	}
	e.targetKind = kind
	e.targetActive = true
	target.generation = e.generation
	target.matched = true
	return target
}

// assessValue is the one sequence that takes a value into identity state:
// its IDs and IDREFs are recorded, then the fields target matched either take
// the value or, on a fixed-value violation, become invalid, and the target is
// released. mismatch is the diagnostic of a value that violates its fixed
// constraint, nil when none applies. A mismatch invalidates the matched fields
// exactly as a type-invalid value does, so later nodes selected by those
// fields are absorbed, leaving the one diagnostic of the violation. A value no
// identity state reads, the common case on the attribute and element hot
// paths, returns before any of these steps.
func (e *identityEvaluation) assessValue(ctx startContext, target identityValueTarget, v value.Value, mismatch error) error {
	if mismatch == nil && !target.matched && !e.targetActive && !v.CarriesDocumentIdentity() {
		return nil
	}
	if err := e.validateTarget(target); err != nil {
		return err
	}
	if err := e.recordDocumentIdentityValue(ctx, target, v); err != nil {
		return err
	}
	if !target.matched {
		return mismatch
	}
	var err error
	switch {
	case !v.HasIdentity():
		err = xsderrors.InternalInvariant("identity field value has no identity projection", nil)
	case mismatch != nil:
		if err = e.invalidateFields(e.matches); err == nil {
			err = mismatch
		}
	default:
		err = e.captureFields(ctx, e.rt, e.matches, identityFieldValue{value: v.IdentityKey(), textBytes: v.IdentityTextBytes(), state: identityFieldPresent})
	}
	e.releaseTarget()
	return err
}

func (e *identityEvaluation) recordDocumentIdentityValue(ctx startContext, target identityValueTarget, v value.Value) error {
	ids, idrefs := v.IDs(), v.IDRefs()
	// cvc-complex-type 5.1 counts attributes by their ID-carrying type, not
	// by the member a union value selected (I-016).
	if target.kind == identityAttributeValue && v.IDTyped() {
		if e.seenIDAttribute {
			err := validation(ctx, xsderrors.CodeValidationType, msgMultipleIDAttributes)
			return e.rejectAfterRecordFailure(target, err)
		}
		e.seenIDAttribute = true
	}
	if err := e.recordIdentityFields(ctx, target.depth, ids, idrefs); err != nil {
		return e.rejectAfterRecordFailure(target, err)
	}
	return nil
}

// rejectValue invalidates the fields target matched after its value failed
// assessment.
func (e *identityEvaluation) rejectValue(target identityValueTarget) error {
	if err := e.validateTarget(target); err != nil {
		return err
	}
	if !target.matched {
		return nil
	}
	defer e.releaseTarget()
	return e.invalidateFields(e.matches)
}

// captureUnknownValue records target, an attribute that lax assessment left
// without a declaration, as an unknown value in the fields it matched.
func (e *identityEvaluation) captureUnknownValue(ctx startContext, target identityValueTarget) error {
	if err := e.validateTarget(target); err != nil {
		return err
	}
	if !target.matched {
		return nil
	}
	defer e.releaseTarget()
	return e.captureFields(ctx, e.rt, e.matches, identityFieldValue{state: identityFieldUnknown})
}

// captureXSIAttribute records the XSI attribute value lexical, which
// evaluation evaluates, in the fields target matched.
func (e *identityEvaluation) captureXSIAttribute(target identityValueTarget, evaluation *xsiEvaluation, lexical string) error {
	if err := e.validateTarget(target); err != nil {
		return err
	}
	if !target.matched {
		return nil
	}
	defer e.releaseTarget()
	identity, err := evaluation.identityKey(lexical)
	if err != nil {
		return err
	}
	if identity.invalid {
		return e.invalidateFields(e.matches)
	}
	return e.captureFields(evaluation.ctx, e.rt, e.matches, identityFieldValue{value: identity.key, textBytes: identity.textBytes, state: identityFieldPresent})
}

func (e *identityEvaluation) validateTarget(target identityValueTarget) error {
	if !target.matched {
		if e.targetActive {
			return xsderrors.InternalInvariant("inactive identity value target overlaps an active target", nil)
		}
		if target.kind != identityElementValue && target.kind != identityAttributeValue {
			return xsderrors.InternalInvariant("identity value target kind is invalid", nil)
		}
		return nil
	}
	if !e.targetActive || target.generation == 0 || target.generation != e.generation || target.kind != e.targetKind {
		return xsderrors.InternalInvariant("identity value target is stale", nil)
	}
	return nil
}

func (e *identityEvaluation) rejectAfterRecordFailure(target identityValueTarget, recordErr error) error {
	if !target.matched {
		return recordErr
	}
	invalidateErr := e.invalidateFields(e.matches)
	e.releaseTarget()
	if invalidateErr != nil {
		return invalidateErr
	}
	return recordErr
}

func (e *identityEvaluation) releaseTarget() {
	e.matches = e.matches[:0]
	e.targetKind = 0
	e.targetActive = false
}

// recordIdentityFields records the IDs and IDREFs of a value of the element at
// depth.
func (e *identityEvaluation) recordIdentityFields(ctx startContext, depth int, ids, idrefs string) error {
	if ids == "" && idrefs == "" {
		return nil
	}
	staging := &e.fieldStaging
	staging.reset()
	defer staging.reset()

	pendingIDCount, err := e.stageIdentityIDs(ctx, ids)
	if err == nil {
		err = e.stageIdentityRefs(ctx, idrefs)
	}
	if err != nil {
		e.releaseEntries(len(staging.values))
		return err
	}
	pendingIDs := staging.values[:pendingIDCount]
	pendingRefs := staging.values[pendingIDCount:]
	if len(pendingIDs) == 0 && len(pendingRefs) == 0 {
		return nil
	}
	path := ctx.retainPathAtDepth(depth)
	e.commitIdentityFields(ctx, pendingIDs, pendingRefs, path)
	return nil
}

func (e *identityEvaluation) stageIdentityIDs(ctx startContext, ids string) (int, error) {
	for canonical := range lex.XMLFieldsSeq(ids) {
		if prev, exists := e.ids[canonical]; exists {
			return 0, validation(ctx, xsderrors.CodeValidationType, duplicateIDMessage(canonical, ctx.retainedPathString(prev)))
		}
		if _, exists := e.fieldStaging.ids[canonical]; exists {
			return 0, validation(ctx, xsderrors.CodeValidationType, duplicateIDMessage(canonical, ctx.PathString()))
		}
		if err := e.stageIdentityField(ctx, canonical); err != nil {
			return 0, err
		}
		if e.fieldStaging.ids == nil {
			e.fieldStaging.ids = make(map[string]struct{}, 1)
		}
		e.fieldStaging.ids[canonical] = struct{}{}
	}
	return len(e.fieldStaging.values), nil
}

func (e *identityEvaluation) stageIdentityRefs(ctx startContext, idrefs string) error {
	for canonical := range lex.XMLFieldsSeq(idrefs) {
		if err := e.stageIdentityField(ctx, canonical); err != nil {
			return err
		}
	}
	return nil
}

// stageIdentityField reserves an entry for each value it stages, so a caller
// that drops the staged values releases as many entries.
func (e *identityEvaluation) stageIdentityField(ctx startContext, lexical string) error {
	if err := checkIdentityTextBytes(ctx, int64(len(lexical)), e.limits); err != nil {
		return err
	}
	if err := e.reserveEntry(ctx, e.limits); err != nil {
		return err
	}
	e.fieldStaging.values = append(e.fieldStaging.values, lexical)
	return nil
}

func (e *identityEvaluation) commitIdentityFields(ctx startContext, pendingIDs, pendingRefs []string, path retainedPath) {
	if len(pendingIDs) != 0 && e.ids == nil {
		e.ids = make(map[string]retainedPath, len(pendingIDs))
	}
	for _, canonical := range pendingIDs {
		e.ids[canonical] = path
	}
	for _, canonical := range pendingRefs {
		e.idrefs = append(e.idrefs, identityRef{
			Value: canonical,
			Path:  path,
			Line:  ctx.Line,
			Col:   ctx.Column,
		})
	}
}

// endElement finishes identity in a fixed order: selections owned by this
// element's scope take the current nillable-field markers and finish; the
// scope closes; scope-local failure invalidates still-pending ancestor-owned
// fields; then ancestor selections finish.
func (e *identityEvaluation) endElement(in identityElementEnd, report func(error) error) error {
	if e.targetActive {
		return xsderrors.InternalInvariant("identity value target remains active at element end", nil)
	}
	if len(e.path) == 0 {
		return xsderrors.InternalInvariant("identity element stack is empty", nil)
	}
	defer e.popElement()
	if in.Mode == elementWildcardSkipped {
		return nil
	}
	depth := len(e.path)
	if err := e.finishCurrentIdentityScope(in, depth, report); err != nil {
		return err
	}
	scopeInvalid, err := e.closeScopes(depth, in.Context.document, report)
	if err != nil {
		return err
	}
	if scopeInvalid && in.Nillable {
		if err := e.invalidateFields(e.dispatchElementFieldMatches()); err != nil {
			return err
		}
	}
	return e.finishSelections(in.Context, depth, identitySelectionsOwnedByAncestorScope, report)
}

func (e *identityEvaluation) finishCurrentIdentityScope(in identityElementEnd, depth int, report func(error) error) error {
	if err := e.finishElementValue(in, report); err != nil {
		return err
	}
	if in.Nillable {
		if err := e.finishNillableElementFields(in); err != nil {
			return err
		}
	}
	return e.finishSelections(in.Context, depth, identitySelectionsOwnedByCurrentScope, report)
}

// finishNillableElementFields settles the fields that selected the ending
// element of a nillable declaration: an invalid assessment invalidates them,
// and a valid one marks the key fields among them.
func (e *identityEvaluation) finishNillableElementFields(in identityElementEnd) error {
	matches := e.dispatchElementFieldMatches()
	if in.AssessmentInvalid {
		return e.invalidateFields(matches)
	}
	return e.markNillableKeyFields(e.rt, matches)
}

func (e *identityEvaluation) finishElementValue(in identityElementEnd, report func(error) error) error {
	switch in.Mode {
	case elementWildcardSkipped:
		return xsderrors.InternalInvariant("skipped element reached identity value assessment", nil)
	case elementAssessed:
	default:
		return xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
	action := endIdentityCapture(in)
	switch action {
	case endIdentityCaptureNone:
		return nil
	case endIdentityCaptureNilledElement:
		return reportIdentityError(e.captureFields(in.Context, e.rt, e.dispatchElementFieldMatches(), identityFieldValue{state: identityFieldNilled}), report)
	case endIdentityCaptureComplexElement:
		return reportIdentityError(e.rejectFieldsWithoutSimpleValue(in.Context, e.rt, e.dispatchElementFieldMatches()), report)
	default:
		return xsderrors.InternalInvariant("unknown end identity capture action", nil)
	}
}

type identitySelectionOwnership uint8

const (
	identitySelectionsOwnedByCurrentScope identitySelectionOwnership = iota
	identitySelectionsOwnedByAncestorScope
)

func (e *identityEvaluation) finishSelections(
	ctx startContext, depth int,
	ownership identitySelectionOwnership,
	report func(error) error,
) error {
	start, ok := e.selectionsToFinish(depth, ownership)
	if !ok {
		return nil
	}
	e.unlinkSelectionsFrom(start)
	orig := e.selections
	dst := e.selections[:start]
	for i := start; i < len(e.selections); i++ {
		sel := e.selections[i]
		result, err := e.finishSelectionCandidate(ctx, sel, depth, ownership, report)
		if result.keep {
			dst = append(dst, sel)
		}
		if err != nil {
			remainder := i
			if result.consumed {
				remainder++
			}
			e.keepSelections(orig, append(dst, orig[remainder:]...), start)
			return err
		}
	}
	e.keepSelections(orig, dst, start)
	return nil
}

// selectionsToFinish returns where the selections at depth start, when one
// of them can have the ownership.
func (e *identityEvaluation) selectionsToFinish(depth int, ownership identitySelectionOwnership) (int, bool) {
	// A scope that owns a selection at depth opened there and is the last one.
	if ownership == identitySelectionsOwnedByCurrentScope && (len(e.scopes) == 0 || e.scopes[len(e.scopes)-1].depth < depth) {
		return 0, false
	}
	return e.selectionStartAtDepth(depth)
}

// keepSelections makes kept, a prefix of orig's storage that agrees with it
// below unlinked, the pending selections and links the rest of it again.
func (e *identityEvaluation) keepSelections(orig, kept []identitySelection, unlinked int) {
	clear(orig[len(kept):])
	e.selections = kept
	for index := unlinked; index < len(kept); index++ {
		e.linkSelection(index, kept[index].activity)
	}
	e.truncateFieldValues()
}

type identitySelectionFinishResult struct {
	keep     bool
	consumed bool
}

func (e *identityEvaluation) finishSelectionCandidate(ctx startContext, sel identitySelection, depth int, ownership identitySelectionOwnership, report func(error) error) (identitySelectionFinishResult, error) {
	if sel.depth != depth {
		return identitySelectionFinishResult{keep: true, consumed: true}, nil
	}
	ownedHere, err := e.selectionOwnedAtDepth(sel, depth)
	if err != nil {
		return identitySelectionFinishResult{}, err
	}
	if ownedHere != (ownership == identitySelectionsOwnedByCurrentScope) {
		return identitySelectionFinishResult{keep: true, consumed: true}, nil
	}
	program, ok := e.dispatch.Program(sel.constraint)
	if !ok {
		return identitySelectionFinishResult{consumed: true}, e.finishSelectionError(sel, xsderrors.InternalInvariant("identity constraint metadata is invalid", nil), report)
	}
	if err := e.finishSelectionWithConstraint(ctx, e.rt, program.Kind(), program.Refer(), sel, e.limits); err != nil {
		return identitySelectionFinishResult{consumed: true}, e.finishSelectionError(sel, err, report)
	}
	clear(e.selectionFields(sel))
	return identitySelectionFinishResult{consumed: true}, nil
}

func (e *identityEvaluation) finishSelectionError(sel identitySelection, err error, report func(error) error) error {
	clear(e.selectionFields(sel))
	if xsderrors.IsConclusiveValidation(err) {
		if invalidateErr := e.invalidateSelectionScope(sel); invalidateErr != nil {
			return invalidateErr
		}
	}
	return reportIdentityError(err, report)
}

func reportIdentityError(err error, report func(error) error) error {
	if err == nil {
		return nil
	}
	return report(err)
}

func (e *identityEvaluation) popElement() {
	pathIndex := len(e.path) - 1
	e.path[pathIndex] = schema.RuntimeName{}
	e.path = e.path[:pathIndex]
}

func (e *identityEvaluation) reset() {
	e.fieldMatchMarks.reset()
	activities, activityByConstraint := e.recycleActivities()
	e.identityDocument = identityDocument{
		identityState:        e.recycled(),
		path:                 resetRetainedReferences(e.path, maxRetainedSliceCap),
		fieldMatchMarks:      e.fieldMatchMarks,
		activities:           activities,
		activityByConstraint: activityByConstraint,
		selectorHits:         resetRetainedValues(e.selectorHits, maxRetainedSliceCap),
	}
	e.generation++
}

func (e *identityEvaluation) discard() {
	activities, activityByConstraint := e.recycleActivities()
	e.identityDocument = identityDocument{
		activities:           activities,
		activityByConstraint: activityByConstraint,
		selectorHits:         resetRetainedValues(e.selectorHits, maxRetainedSliceCap),
	}
	e.generation++
}

func (s *session) checkIDRefs() error {
	return s.doc.identity.checkIDRefs(&s.doc.xmlDocument, func(err error) error {
		return s.recover(err)
	})
}

// endIdentityCaptureAction identifies the identity field capture needed after
// element content validation.
type endIdentityCaptureAction uint8

const (
	// endIdentityCaptureNone means end-of-element handling has no identity value.
	endIdentityCaptureNone endIdentityCaptureAction = iota
	// endIdentityCaptureNilledElement records a selected node without a value.
	endIdentityCaptureNilledElement
	// endIdentityCaptureComplexElement rejects fields without simple content.
	endIdentityCaptureComplexElement
)

func endIdentityCapture(in identityElementEnd) endIdentityCaptureAction {
	if in.ContentCaptured {
		return endIdentityCaptureNone
	}
	if !in.SimpleContent {
		return endIdentityCaptureComplexElement
	}
	if in.Nilled && in.Element != schema.NoElement {
		return endIdentityCaptureNilledElement
	}
	return endIdentityCaptureNone
}
