package validate

import (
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
	context startContext
	name    schema.RuntimeName
	element schema.ElementID
	mode    elementMode
}

// identityElementEnd carries the ending element's facts from its frame, the
// one place they are stored.
type identityElementEnd struct {
	context           startContext
	element           schema.ElementID
	mode              elementMode
	nilled            bool
	nillable          bool
	simpleContent     bool
	contentCaptured   bool
	assessmentInvalid bool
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
	switch in.mode {
	case elementAssessed, elementWildcardSkipped:
	default:
		return xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
	e.path = append(e.path, in.name)
	// Skipped subtrees retain structural depth for the element end, but contribute
	// no identity nodes, scopes, or selector rows; their fields stay absent, so
	// an assessed ancestor's key still requires complete fields.
	if in.mode != elementAssessed {
		return nil
	}
	depth := len(e.path)
	scopesBefore := len(e.scopes)
	if err := e.startElementScope(in.context, e.rt, in.element, depth, e.limits.scopes); err != nil {
		return err
	}
	selfHits := e.selectorHits[:0]
	if len(e.scopes) != scopesBefore {
		if err := e.registerIdentityScope(len(e.scopes) - 1); err != nil {
			return err
		}
		selfHits = e.selectorHits
	}
	return e.advanceIdentitySelectors(in.context, selfHits)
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
	path := ctx.document.retainPathAtDepth(depth)
	e.commitIdentityFields(ctx, pendingIDs, pendingRefs, path)
	return nil
}

func (e *identityEvaluation) stageIdentityIDs(ctx startContext, ids string) (int, error) {
	for canonical := range lex.XMLFieldsSeq(ids) {
		if prev, exists := e.ids[canonical]; exists {
			return 0, validation(ctx, xsderrors.CodeValidationType, duplicateIDMessage(canonical, ctx.document.retainedPathString(prev)))
		}
		if _, exists := e.fieldStaging.ids[canonical]; exists {
			return 0, validation(ctx, xsderrors.CodeValidationType, duplicateIDMessage(canonical, ctx.document.pathString()))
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
			value: canonical,
			path:  path,
			line:  ctx.line,
			col:   ctx.column,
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
	if in.mode == elementWildcardSkipped {
		return nil
	}
	depth := len(e.path)
	if err := e.finishCurrentIdentityScope(in, depth, report); err != nil {
		return err
	}
	scopeInvalid, err := e.closeScopes(depth, in.context.document, report)
	if err != nil {
		return err
	}
	if scopeInvalid && in.nillable {
		if err := e.invalidateFields(e.dispatchElementFieldMatches()); err != nil {
			return err
		}
	}
	return e.finishSelections(in.context, depth, identitySelectionsOwnedByAncestorScope, report)
}

func (e *identityEvaluation) finishCurrentIdentityScope(in identityElementEnd, depth int, report func(error) error) error {
	if err := e.finishElementValue(in, report); err != nil {
		return err
	}
	if in.nillable {
		if err := e.finishNillableElementFields(in); err != nil {
			return err
		}
	}
	return e.finishSelections(in.context, depth, identitySelectionsOwnedByCurrentScope, report)
}

// finishNillableElementFields settles the fields that selected the ending
// element of a nillable declaration: an invalid assessment invalidates them,
// and a valid one marks the key fields among them.
func (e *identityEvaluation) finishNillableElementFields(in identityElementEnd) error {
	matches := e.dispatchElementFieldMatches()
	if in.assessmentInvalid {
		return e.invalidateFields(matches)
	}
	return e.markNillableKeyFields(e.rt, matches)
}

func (e *identityEvaluation) finishElementValue(in identityElementEnd, report func(error) error) error {
	switch in.mode {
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
		return reportIdentityError(e.captureFields(in.context, e.rt, e.dispatchElementFieldMatches(), identityFieldValue{state: identityFieldNilled}), report)
	case endIdentityCaptureComplexElement:
		return reportIdentityError(e.rejectFieldsWithoutSimpleValue(in.context, e.rt, e.dispatchElementFieldMatches()), report)
	default:
		return xsderrors.InternalInvariant("unknown end identity capture action", nil)
	}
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
	if in.contentCaptured {
		return endIdentityCaptureNone
	}
	if !in.simpleContent {
		return endIdentityCaptureComplexElement
	}
	if in.nilled && in.element != schema.NoElement {
		return endIdentityCaptureNilledElement
	}
	return endIdentityCaptureNone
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
		if err := e.unregisterIdentityScope(index, scope.constraints); err != nil {
			return true, err
		}
		e.closeScope(e.readByOpenKeyref)
	}
	return invalid, nil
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
		path:                 resetRetainedReferences(e.path),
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
