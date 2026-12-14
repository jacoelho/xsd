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
		e.registerIdentityScope(len(e.scopes) - 1)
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
	e.commitIdentityFields(ctx, depth, pendingIDs, pendingRefs)
	return nil
}

func (e *identityEvaluation) stageIdentityIDs(ctx startContext, ids string) (int, error) {
	for canonical := range lex.XMLFieldsSeq(ids) {
		if prev, exists := e.ids[canonical]; exists {
			return 0, validation(ctx, xsderrors.CodeValidationType, duplicateIDMessage(canonical, ctx.document.retainedPathString(prev)))
		}
		if e.fieldStaging.duplicateID(canonical) {
			return 0, validation(ctx, xsderrors.CodeValidationType, duplicateIDMessage(canonical, ctx.document.pathString()))
		}
		if err := e.stageIdentityField(ctx, canonical); err != nil {
			return 0, err
		}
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

func (e *identityEvaluation) commitIdentityFields(ctx startContext, depth int, pendingIDs, pendingRefs []string) {
	var path retainedPath
	if len(pendingIDs) != 0 {
		if e.ids == nil {
			e.ids = make(map[string]retainedPath, len(pendingIDs))
		}
		path = ctx.document.retainPathAtDepth(depth)
		for _, canonical := range pendingIDs {
			e.ids[canonical] = path
		}
	}
	for _, canonical := range pendingRefs {
		if _, found := e.ids[canonical]; found {
			e.idrefs.resolved++
			continue
		}
		if path.node == 0 {
			path = ctx.document.retainPathAtDepth(depth)
		}
		e.idrefs.add(identityRef{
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
	return e.finishSelections(in.context, depth, 0, report)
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
	if last := len(e.scopes) - 1; last >= 0 && e.scopes[last].depth == depth {
		return e.finishSelections(in.context, depth, last, report)
	}
	return nil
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
	if in.nilled {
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

// startSelectorHits orders each depth by scope, so the current scope's
// selections form a suffix. Once they finish, the ancestor scopes' selections
// at the same depth form the next suffix. Finish each in declaration order.
func (e *identityEvaluation) finishSelections(ctx startContext, depth, firstScope int, report func(error) error) error {
	start, err := e.selectionSuffix(depth, firstScope)
	if err != nil {
		return err
	}
	if start == len(e.selections) {
		return nil
	}
	e.unlinkSelectionsFrom(start)
	for i := start; i < len(e.selections); i++ {
		sel := e.selections[i]
		program := e.dispatch.Program(sel.constraint)
		if err := e.finishSelectionWithConstraint(ctx, e.rt, program.Kind(), program.Refer(), sel, e.limits); err != nil {
			if stop := e.finishSelectionError(sel, err, report); stop != nil {
				return stop
			}
		}
	}
	clear(e.selections[start:])
	e.selections = e.selections[:start]
	e.truncateFieldValues()
	return nil
}

func (e *identityEvaluation) selectionSuffix(depth, firstScope int) (int, error) {
	start := len(e.selections)
	for start > 0 {
		sel := &e.selections[start-1]
		if sel.depth < depth || sel.scope < firstScope {
			break
		}
		if sel.depth > depth {
			return 0, xsderrors.InternalInvariant("pending identity selection is deeper than the ending element", nil)
		}
		start--
	}
	return start, nil
}

func (e *identityEvaluation) finishSelectionError(sel identitySelection, err error, report func(error) error) error {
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
		path:                 resetRetained(e.path, maxRetainedSliceCap),
		fieldMatchMarks:      e.fieldMatchMarks,
		activities:           activities,
		activityByConstraint: activityByConstraint,
		selectorHits:         resetRetained(e.selectorHits, maxRetainedSliceCap),
	}
	e.generation++
}

func (e *identityEvaluation) discard() {
	activities, activityByConstraint := e.recycleActivities()
	e.identityDocument = identityDocument{
		activities:           activities,
		activityByConstraint: activityByConstraint,
		selectorHits:         resetRetained(e.selectorHits, maxRetainedSliceCap),
	}
	e.generation++
}
