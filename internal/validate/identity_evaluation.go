package validate

import (
	"encoding/xml"
	"slices"

	"github.com/jacoelho/xsd/internal/lex"
	xsdSchema "github.com/jacoelho/xsd/internal/schema"
	xsdValue "github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

type identityValueKind uint8

const (
	identityElementValue identityValueKind = iota + 1
	identityAttributeValue
)

type identityValuePhase uint8

const (
	identityTargetInactive identityValuePhase = iota
	identityTargetPrepared
	identityTargetRecorded
	identityTargetCaptured
)

// attributeFieldName is what attribute field paths match in an attribute
// name: its QName when the schema knows the name, else its namespace. It
// carries no rendering text, so field dispatch reads no name table.
type attributeFieldName struct {
	namespace string
	name      xsdSchema.QName
	known     bool
}

func attributeFieldNameOf(rn xsdSchema.RuntimeName) attributeFieldName {
	if q, ok := rn.QName(); ok {
		return attributeFieldName{name: q, known: true}
	}
	return attributeFieldName{namespace: rn.Namespace()}
}

func (n attributeFieldName) matches(names xsdSchema.IdentityNamespaceResolver, path xsdSchema.IdentityPathProgramRead) bool {
	if n.known {
		return path.KnownAttributeMatches(n.name)
	}
	return path.UnknownAttributeMatches(names, n.namespace)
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
	Name    xsdSchema.RuntimeName
	Element xsdSchema.ElementID
	Mode    elementMode
}

// identityElementEnd carries the ending element's facts from its frame, the
// one place they are stored.
type identityElementEnd struct {
	Context           startContext
	Element           xsdSchema.ElementID
	Mode              elementMode
	Nilled            bool
	SimpleContent     bool
	ContentCaptured   bool
	AssessmentInvalid bool
}

type identityElementResult struct {
	AssessmentInvalid bool
}

type identityElementAssessment uint8

const (
	identityElementAssessmentUnknown identityElementAssessment = iota
	identityElementAssessmentValid
	identityElementAssessmentInvalid
)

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

	rt       *xsdSchema.Schema
	dispatch xsdSchema.IdentityDispatchRead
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

	activeByConstraint map[xsdSchema.IdentityConstraintID][]identityActiveScope
	targetKey          string
	path               []xsdSchema.RuntimeName
	attributeScratch   []identityFieldMatch
	selectorHits       []identitySelectorHit
	fieldDispatch      identityFieldDispatchScratch
	targetTextBytes    int
	targetKind         identityValueKind
	targetPhase        identityValuePhase
	// seenIDAttribute reports that the attribute pass in progress recorded an
	// ID-typed attribute (cvc-complex-type 5.1).
	seenIDAttribute bool
}

func newIdentityEvaluation(rt *xsdSchema.Schema) identityEvaluation {
	dispatch := xsdSchema.IdentityDispatchRead{}
	if rt != nil {
		dispatch = rt.IdentityDispatch()
	}
	return identityEvaluation{
		rt:                 rt,
		dispatch:           dispatch,
		constraintsEnabled: rt.HasIdentityConstraints(),
	}
}

func (e *identityEvaluation) ensureIdentityProgram(id xsdSchema.IdentityConstraintID) (identityConstraintProgram, error) {
	program, ok := e.dispatch.Program(id)
	if !ok {
		return identityConstraintProgram{}, internalIdentityMetadataError("identity constraint metadata is invalid")
	}
	return program, nil
}

func (e *identityEvaluation) registerIdentityScope(scopeIndex int) error {
	if scopeIndex < 0 || scopeIndex >= len(e.scopes) {
		return xsderrors.InternalInvariant("identity scope index is invalid", nil)
	}
	scope := e.scopes[scopeIndex]
	for order := range scope.constraints.Len() {
		id, ok := scope.constraints.At(order)
		if !ok {
			return xsderrors.InternalInvariant("identity scope metadata is invalid", nil)
		}
		if _, err := e.ensureIdentityProgram(id); err != nil {
			return err
		}
		if e.activeByConstraint == nil {
			e.activeByConstraint = make(map[xsdSchema.IdentityConstraintID][]identityActiveScope)
		}
		e.activeByConstraint[id] = append(e.activeByConstraint[id], identityActiveScope{index: scopeIndex, order: order})
	}
	return nil
}

// unregisterIdentityScope removes only this scope's entries, from the tail in
// reverse order, so it also unwinds a partial registration.
func (e *identityEvaluation) unregisterIdentityScope(scopeIndex int, constraints xsdSchema.IdentityConstraintIDs) {
	for order := constraints.Len() - 1; order >= 0; order-- {
		id, ok := constraints.At(order)
		if !ok {
			continue
		}
		active := e.activeByConstraint[id]
		if len(active) == 0 {
			continue
		}
		last := len(active) - 1
		entry := active[last]
		if entry.index != scopeIndex || entry.order != order {
			continue
		}
		active[last] = identityActiveScope{}
		e.activeByConstraint[id] = active[:last]
	}
}

// closeScopes owns scope membership cleanup because activeByConstraint is an
// evaluator dispatch projection rather than canonical identity state. A scope
// is removed from that projection before it is merged, cleared, and popped.
// Keyrefs are checked before tables complete. A failed close leaves the scope
// registered with its tables uncompleted and its storage live until reset.
func (e *identityEvaluation) closeScopes(depth int, paths pathSource, report func(error) error) (bool, error) {
	if e == nil {
		return false, nil
	}
	invalid := false
	for len(e.scopes) > 0 && e.scopes[len(e.scopes)-1].depth == depth {
		index := len(e.scopes) - 1
		scope := &e.scopes[index]
		if err := validateIdentityScopeRefs(e.rt, scope, paths, report); err != nil {
			return true, err
		}
		invalid = invalid || scope.invalid
		scope.completeTables()
		e.unregisterIdentityScope(index, scope.constraints)
		e.propagateClosedIdentityScope()
	}
	return invalid, nil
}

type identitySelectorHit struct {
	scope      int
	order      int
	constraint xsdSchema.IdentityConstraintID
}

func (e *identityEvaluation) advanceIdentitySelectors(ctx startContext) error {
	if len(e.scopes) == 0 || len(e.path) == 0 {
		return nil
	}
	depth := len(e.path)
	hits := e.selectorHits[:0]
	name := e.path[len(e.path)-1]
	if q, known := name.QName(); known {
		hits = e.appendIdentitySelectorHits(hits, e.dispatch.SelectorExact(q), depth)
	}
	hits = e.appendIdentitySelectorHits(hits, e.dispatch.SelectorNamespace(name.Namespace()), depth)
	hits = e.appendIdentitySelectorHits(hits, e.dispatch.SelectorAny(), depth)
	hits, err := e.appendSelfSelectorHits(hits, depth)
	if err != nil {
		e.selectorHits = hits[:0]
		return err
	}
	if err := e.startSelectorHits(ctx, hits, depth); err != nil {
		e.selectorHits = hits[:0]
		return err
	}
	e.selectorHits = hits[:0]
	return nil
}

// appendSelfSelectorHits adds a hit for each constraint whose selector union
// has a self branch ("." or an equivalent such as "./."). That branch matches only at its scope's depth, so
// only scopes opened at this element are visited; the schema dispatch index
// carries no self branches. Scopes are stacked by non-decreasing depth, so the
// scan stops at the first shallower scope. A deeper scope remains only after a
// failed close, which ends identity evaluation; it is skipped.
func (e *identityEvaluation) appendSelfSelectorHits(hits []identitySelectorHit, depth int) ([]identitySelectorHit, error) {
	for index := len(e.scopes) - 1; index >= 0 && e.scopes[index].depth >= depth; index-- {
		if e.scopes[index].depth != depth {
			continue
		}
		var err error
		if hits, err = e.appendScopeSelfSelectorHits(hits, index); err != nil {
			return hits, err
		}
	}
	return hits, nil
}

func (e *identityEvaluation) appendScopeSelfSelectorHits(hits []identitySelectorHit, scope int) ([]identitySelectorHit, error) {
	constraints := e.scopes[scope].constraints
	for order := range constraints.Len() {
		id, ok := constraints.At(order)
		if !ok {
			return hits, xsderrors.InternalInvariant("identity scope metadata is invalid", nil)
		}
		program, ok := e.dispatch.Program(id)
		if !ok {
			return hits, internalIdentityMetadataError("identity constraint metadata is invalid")
		}
		if program.SelectsSelf() {
			hits = append(hits, identitySelectorHit{scope: scope, order: order, constraint: id})
		}
	}
	return hits, nil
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
	return e.startSelection(ctx, hit.scope, depth, hit.constraint, program.FieldCount(), e.limits.Entries)
}

func (e *identityEvaluation) appendIdentitySelectorHits(
	hits []identitySelectorHit,
	branches xsdSchema.IdentitySelectorDispatchReads,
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
	branch xsdSchema.IdentitySelectorDispatchRead,
	depth int,
) []identitySelectorHit {
	constraint := branch.Constraint()
	path := branch.Path()
	for _, active := range e.activeByConstraint[constraint] {
		if active.index < 0 || active.index >= len(e.scopes) {
			continue
		}
		scope := e.scopes[active.index]
		if !path.Matches(e.rt, e.path, scope.depth, depth) {
			continue
		}
		hits = append(hits, identitySelectorHit{scope: active.index, order: active.order, constraint: constraint})
	}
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
	depth := len(e.path)
	name := e.path[depth-1]
	self := e.dispatch.ElementSelf()
	exact := xsdSchema.IdentityFieldDispatchReads{}
	if q, known := name.QName(); known {
		exact = e.dispatch.ElementExact(q)
	}
	ns := e.dispatch.ElementNamespace(name.Namespace())
	anyName := e.dispatch.ElementAny()
	matches := e.matches[:0]
	if self.Len()+exact.Len()+ns.Len()+anyName.Len() == 0 || len(e.selections) == 0 {
		e.matches = matches
		return matches
	}
	// A single candidate or selection needs only a linear join. Building an
	// index there adds work without reducing cross-constraint comparisons.
	if len(e.selections) > 1 && self.Len()+exact.Len()+ns.Len()+anyName.Len() > 1 {
		e.fieldDispatch.prepare(e.selections)
	} else {
		e.fieldDispatch.selections = e.fieldDispatch.selections[:0]
	}
	matches = e.appendElementDispatchMatches(matches, self, depth)
	matches = e.appendElementDispatchMatches(matches, exact, depth)
	matches = e.appendElementDispatchMatches(matches, ns, depth)
	matches = e.appendElementDispatchMatches(matches, anyName, depth)
	sortIdentityFieldMatches(matches)
	e.clearIdentityFieldMatches(matches)
	e.matches = matches
	return matches
}

func (e *identityEvaluation) appendElementDispatchMatches(
	matches []identityFieldMatch,
	entries xsdSchema.IdentityFieldDispatchReads,
	depth int,
) []identityFieldMatch {
	for index := range entries.Len() {
		entry, ok := entries.At(index)
		if !ok {
			continue
		}
		matches = e.appendElementDispatchEntry(matches, entry, depth)
	}
	return matches
}

func (e *identityEvaluation) appendElementDispatchEntry(
	matches []identityFieldMatch,
	entry xsdSchema.IdentityFieldDispatchRead,
	depth int,
) []identityFieldMatch {
	if len(e.fieldDispatch.selections) == 0 {
		return e.appendScannedFieldMatches(matches, entry, depth)
	}
	return e.appendIndexedFieldMatches(matches, entry, depth)
}

func (e *identityEvaluation) appendScannedFieldMatches(
	matches []identityFieldMatch,
	entry xsdSchema.IdentityFieldDispatchRead,
	depth int,
) []identityFieldMatch {
	constraint := entry.Constraint()
	path := entry.Path()
	for index, sel := range e.selections {
		if sel.constraint == constraint && path.Matches(e.rt, e.path, sel.depth, depth) {
			matches = e.appendIdentityFieldMatch(matches, index, entry.Field())
		}
	}
	return matches
}

func (e *identityEvaluation) appendIndexedFieldMatches(
	matches []identityFieldMatch,
	entry xsdSchema.IdentityFieldDispatchRead,
	depth int,
) []identityFieldMatch {
	constraint := entry.Constraint()
	path := entry.Path()
	for _, candidate := range e.fieldDispatch.forConstraint(constraint) {
		sel := e.selections[candidate.selection]
		if sel.constraint == constraint && path.Matches(e.rt, e.path, sel.depth, depth) {
			matches = e.appendIdentityFieldMatch(matches, candidate.selection, entry.Field())
		}
	}
	return matches
}

func (e *identityEvaluation) dispatchAttributeFieldMatches(name attributeFieldName) ([]identityFieldMatch, error) {
	if len(e.path) == 0 || len(e.selections) == 0 {
		return nil, nil
	}
	// Selections are ordered by depth, so the schema-wide base-depth window is
	// one contiguous run; selections outside it cannot match any attribute field.
	from, to := e.dispatch.AttributeFieldBaseDepths(len(e.path))
	start, _ := e.selectionStartAtDepth(from)
	matches := e.attributeScratch[:0]
	for index := start; index < len(e.selections) && e.selections[index].depth < to; index++ {
		sel := e.selections[index]
		program, ok := e.dispatch.Program(sel.constraint)
		if !ok {
			e.clearIdentityFieldMatches(matches)
			return nil, internalIdentityMetadataError("identity attribute dispatch metadata is invalid")
		}
		var exact xsdSchema.IdentityCompiledFieldProgramReads
		if name.known {
			exact = program.AttributeFields(name.name)
		}
		matches = e.appendAttributeProgramFieldMatches(matches, index, sel.depth, name, exact)
		matches = e.appendAttributeProgramFieldMatches(matches, index, sel.depth, name, program.AttributeWildcardFields())
	}
	sortIdentityFieldMatches(matches)
	e.clearIdentityFieldMatches(matches)
	e.attributeScratch = matches
	return matches, nil
}

func (e *identityEvaluation) appendAttributeProgramFieldMatches(
	matches []identityFieldMatch,
	selection, depth int,
	name attributeFieldName,
	fields xsdSchema.IdentityCompiledFieldProgramReads,
) []identityFieldMatch {
	for fieldIndex := range fields.Len() {
		field, ok := fields.At(fieldIndex)
		if !ok {
			continue
		}
		for pathIndex := range field.PathCount() {
			path, ok := field.Path(pathIndex)
			if !ok || !name.matches(e.rt, path) || !path.Matches(e.rt, e.path, depth, len(e.path)) {
				continue
			}
			matches = e.appendIdentityFieldMatch(matches, selection, field.Field())
			break
		}
	}
	return matches
}

// recycledActiveScopes empties the scope membership of a finished document
// and keeps its bounded capacity, so session reuse does not allocate on every
// reset. A wide schema does not pin its one-off map across documents.
func recycledActiveScopes(active map[xsdSchema.IdentityConstraintID][]identityActiveScope, maxRetainedMapLen, maxRetainedSliceCap int) map[xsdSchema.IdentityConstraintID][]identityActiveScope {
	if len(active) > maxRetainedMapLen {
		return nil
	}
	for id, scopes := range active {
		active[id] = resetRetainedValues(scopes, maxRetainedSliceCap)
	}
	return active
}

func (e *identityEvaluation) hasConstraints() bool {
	return e != nil && e.constraintsEnabled
}

// beginAttributes starts the attribute pass of one element start.
func (e *identityEvaluation) beginAttributes() {
	e.seenIDAttribute = false
}

func (e *identityEvaluation) startElement(in identityElementStart) error {
	if e.targetPhase != identityTargetInactive {
		return xsderrors.InternalInvariant("identity value target remains active at element start", nil)
	}
	switch in.Mode {
	case elementAssessed, elementWildcardSkipped:
	default:
		return xsderrors.InternalInvariant("element assessment mode is invalid", nil)
	}
	if !e.constraintsEnabled {
		return nil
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
	if len(e.scopes) != scopesBefore {
		if err := e.registerIdentityScope(len(e.scopes) - 1); err != nil {
			return err
		}
	}
	return e.advanceIdentitySelectors(in.Context)
}

func (e *identityEvaluation) prepareElementValue(depth int) (identityValueTarget, error) {
	return e.prepareValue(identityElementValue, attributeFieldName{}, depth)
}

func (e *identityEvaluation) prepareAttributeValue(name xsdSchema.RuntimeName, depth int) (identityValueTarget, error) {
	return e.prepareValue(identityAttributeValue, attributeFieldNameOf(name), depth)
}

// prepareDeclaredAttributeValue prepares the target of a declared attribute
// known by its QName.
func (e *identityEvaluation) prepareDeclaredAttributeValue(name xsdSchema.QName, depth int) (identityValueTarget, error) {
	return e.prepareValue(identityAttributeValue, attributeFieldName{name: name, known: true}, depth)
}

// prepareValue returns the target of a value at depth. Without identity
// constraints no field can match, so the target only locates the value's IDs
// and IDREFs.
func (e *identityEvaluation) prepareValue(kind identityValueKind, name attributeFieldName, depth int) (identityValueTarget, error) {
	if !e.constraintsEnabled && depth > 0 {
		return identityValueTarget{depth: depth, kind: kind}, nil
	}
	return e.prepareFieldValue(kind, name, depth)
}

func (e *identityEvaluation) prepareFieldValue(kind identityValueKind, name attributeFieldName, depth int) (identityValueTarget, error) {
	if e.targetPhase != identityTargetInactive {
		return identityValueTarget{}, xsderrors.InternalInvariant("identity value target already active", nil)
	}
	if depth <= 0 {
		return identityValueTarget{}, xsderrors.InternalInvariant("identity value depth is invalid", nil)
	}
	if len(e.path) == 0 {
		return identityValueTarget{}, xsderrors.InternalInvariant("identity value has no active element", nil)
	}
	target := identityValueTarget{depth: depth, kind: kind}
	var (
		matches []identityFieldMatch
		err     error
	)
	switch kind {
	case identityElementValue:
		matches = e.dispatchElementFieldMatches()
	case identityAttributeValue:
		matches, err = e.dispatchAttributeFieldMatches(name)
	default:
		return identityValueTarget{}, xsderrors.InternalInvariant("identity value target kind is invalid", nil)
	}
	if err != nil {
		return identityValueTarget{}, err
	}
	if len(matches) == 0 {
		return target, nil
	}
	e.matches = matches
	e.generation++
	if e.generation == 0 {
		e.generation++
	}
	e.targetKind = kind
	e.targetKey = ""
	e.targetTextBytes = 0
	e.targetPhase = identityTargetPrepared
	target.generation = e.generation
	target.matched = true
	return target, nil
}

// assessValue is the one sequence that takes a value into identity state:
// record, then fixed check, then capture, then commit. mismatch is the
// diagnostic of a value that violates its fixed constraint, nil when none
// applies. A mismatch rejects the target before capture, so the fields the
// value matched become invalid exactly as for a type-invalid value and later
// nodes selected by those fields are absorbed, leaving the one diagnostic of
// the violation. A satisfied value is captured and committed. A value
// no identity state reads, the common case on the attribute and element hot
// paths, returns before any of these steps.
func (e *identityEvaluation) assessValue(ctx startContext, target identityValueTarget, value xsdValue.Value, mismatch error) error {
	if mismatch == nil && !target.matched && e.targetPhase == identityTargetInactive && !value.CarriesDocumentIdentity() {
		return nil
	}
	if err := e.recordValue(ctx, target, value); err != nil {
		return err
	}
	if mismatch != nil {
		if err := e.rejectValue(target); err != nil {
			return err
		}
		return mismatch
	}
	if err := e.captureValue(ctx, target); err != nil {
		return err
	}
	return e.commitValue(target)
}

func (e *identityEvaluation) recordValue(ctx startContext, target identityValueTarget, value xsdValue.Value) error {
	if !target.matched && e.targetPhase == identityTargetInactive && !value.CarriesDocumentIdentity() {
		return nil
	}
	return e.recordTargetValue(ctx, target, value)
}

func (e *identityEvaluation) recordTargetValue(ctx startContext, target identityValueTarget, value xsdValue.Value) error {
	if err := e.validateTarget(target); err != nil {
		return err
	}
	if target.matched && e.targetPhase != identityTargetPrepared {
		return xsderrors.InternalInvariant("identity value target recorded more than once", nil)
	}
	if err := e.recordDocumentIdentityValue(ctx, target, value); err != nil {
		return err
	}
	if !target.matched {
		return nil
	}
	key, ok := simpleValueIdentityKey(value)
	if !ok {
		e.releaseTarget()
		return xsderrors.InternalInvariant("identity field value references invalid simple type", nil)
	}
	e.targetKey = key
	e.targetTextBytes = value.IdentityTextBytes()
	e.targetPhase = identityTargetRecorded
	return nil
}

func (e *identityEvaluation) recordDocumentIdentityValue(ctx startContext, target identityValueTarget, value xsdValue.Value) error {
	ids, idrefs := value.IDs(), value.IDRefs()
	// cvc-complex-type 5.1 counts attributes by their ID-carrying type, not
	// by the member a union value selected (I-016).
	if target.kind == identityAttributeValue && value.IDTyped() {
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

func (e *identityEvaluation) captureValue(ctx startContext, target identityValueTarget) error {
	if err := e.validateTarget(target); err != nil {
		return err
	}
	if !target.matched {
		return nil
	}
	if e.targetPhase == identityTargetPrepared {
		return xsderrors.InternalInvariant("identity value target captured before recording", nil)
	}
	if e.targetPhase == identityTargetCaptured {
		return xsderrors.InternalInvariant("identity value target captured more than once", nil)
	}
	if e.targetPhase != identityTargetRecorded {
		return xsderrors.InternalInvariant("identity value target is not ready for capture", nil)
	}
	if err := e.captureFields(ctx, e.rt, e.matches, identityFieldValue{value: e.targetKey, textBytes: e.targetTextBytes, state: identityFieldPresent}); err != nil {
		e.releaseTarget()
		return err
	}
	e.targetPhase = identityTargetCaptured
	return nil
}

func (e *identityEvaluation) commitValue(target identityValueTarget) error {
	if err := e.validateTarget(target); err != nil {
		return err
	}
	if !target.matched {
		return nil
	}
	if e.targetPhase != identityTargetCaptured {
		return xsderrors.InternalInvariant("identity value target committed before capture", nil)
	}
	e.releaseTarget()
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
	if e.targetPhase != identityTargetPrepared {
		return xsderrors.InternalInvariant("unknown identity value target is not ready for capture", nil)
	}
	defer e.releaseTarget()
	return e.captureFields(ctx, e.rt, e.matches, identityFieldValue{state: identityFieldUnknown})
}

func (e *identityEvaluation) captureXSIAttribute(
	ctx startContext, target identityValueTarget,
	name xml.Name,
	lexical string,
	resolve xsdValue.QNameResolver,
	eval xsdValue.EvaluationLimits,
) error {
	if err := e.validateTarget(target); err != nil {
		return err
	}
	if !target.matched {
		return nil
	}
	if e.targetPhase != identityTargetPrepared {
		return xsderrors.InternalInvariant("xsi identity value target is not ready for capture", nil)
	}
	defer e.releaseTarget()
	identity, err := xsiAttributeIdentityKey(ctx, e.rt, name, lexical, resolve, eval)
	if err != nil {
		if invalidateErr := e.invalidateFields(e.matches); invalidateErr != nil {
			return invalidateErr
		}
		if !xsderrors.IsConclusiveValidation(err) {
			return err
		}
		// Start assessment owns XSI validity diagnostics; this conversion only
		// derives the identity-field key.
		return nil
	}
	if !identity.present {
		return nil
	}
	return e.captureFields(ctx, e.rt, e.matches, identityFieldValue{value: identity.key, textBytes: identity.textBytes, state: identityFieldPresent})
}

func (e *identityEvaluation) validateTarget(target identityValueTarget) error {
	if !target.matched {
		if e.targetPhase != identityTargetInactive {
			return xsderrors.InternalInvariant("inactive identity value target overlaps an active target", nil)
		}
		if target.kind != identityElementValue && target.kind != identityAttributeValue {
			return xsderrors.InternalInvariant("identity value target kind is invalid", nil)
		}
		return nil
	}
	if e.targetPhase == identityTargetInactive || target.generation == 0 || target.generation != e.generation || target.kind != e.targetKind {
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
	e.targetPhase = identityTargetInactive
	e.targetKey = ""
	e.targetTextBytes = 0
}

// recordIdentityFields records the IDs and IDREFs of a value of the element at
// depth.
func (e *identityEvaluation) recordIdentityFields(ctx startContext, depth int, ids, idrefs string) error {
	if ids == "" && idrefs == "" {
		return nil
	}
	staging := &e.fieldStaging
	staging.reset(maxRetainedMapLen, maxRetainedSliceCap)
	defer staging.reset(maxRetainedMapLen, maxRetainedSliceCap)

	pendingIDCount, err := e.stageIdentityIDs(ctx, ids)
	if err != nil {
		return err
	}
	if err := e.stageIdentityRefs(ctx, idrefs); err != nil {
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

func (e *identityEvaluation) stageIdentityField(ctx startContext, value string) error {
	staged := len(e.fieldStaging.values)
	if e.entries >= e.limits.Entries || staged >= e.limits.Entries-e.entries {
		return validation(ctx, xsderrors.CodeValidationLimit, limitMessage("identity entry", "MaxIdentityEntries", int64(e.entries)+int64(staged)+1, int64(e.limits.Entries)))
	}
	if err := checkIdentityTextBytes(ctx, int64(len(value)), e.limits); err != nil {
		return err
	}
	e.fieldStaging.values = append(e.fieldStaging.values, value)
	return nil
}

func (e *identityEvaluation) commitIdentityFields(ctx startContext, pendingIDs, pendingRefs []string, path retainedPath) {
	entryCount := len(pendingIDs) + len(pendingRefs)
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
	e.entries += entryCount
}

// endElement finishes identity in a fixed order: selections owned by this
// element's scope take the current nillable-field markers and finish; the
// scope closes; scope-local failure folds into the element assessment and
// invalidates still-pending ancestor-owned fields; then ancestor selections
// finish.
func (e *identityEvaluation) endElement(in identityElementEnd, report func(error) error) (identityElementResult, error) {
	result := identityElementResult{AssessmentInvalid: in.AssessmentInvalid}
	if e.targetPhase != identityTargetInactive {
		return result, xsderrors.InternalInvariant("identity value target remains active at element end", nil)
	}
	if !e.constraintsEnabled {
		return result, nil
	}
	if len(e.path) == 0 {
		return result, xsderrors.InternalInvariant("identity element stack is empty", nil)
	}
	defer e.popElement()
	if in.Mode == elementWildcardSkipped {
		return result, nil
	}
	depth := len(e.path)
	if err := e.finishCurrentIdentityScope(in, depth, report); err != nil {
		return result, err
	}
	invalid, err := e.closeScopes(depth, in.Context.document, report)
	if err != nil {
		return result, err
	}
	assessment := identityElementAssessmentValid
	if invalid {
		assessment = identityElementAssessmentInvalid
	}
	return e.finishAncestorIdentitySelections(ancestorIdentityFinish{
		result: result, end: in, depth: depth, assessment: assessment,
	}, report)
}

func (e *identityEvaluation) finishCurrentIdentityScope(in identityElementEnd, depth int, report func(error) error) error {
	if err := e.finishElementValue(in, report); err != nil {
		return err
	}
	assessment := identityElementAssessmentValid
	if in.AssessmentInvalid {
		assessment = identityElementAssessmentInvalid
	}
	if err := e.finishNillableKeyFields(in.Element, assessment); err != nil {
		return err
	}
	return e.finishSelections(in.Context, depth, identitySelectionsOwnedByCurrentScope, report)
}

type ancestorIdentityFinish struct {
	end        identityElementEnd
	depth      int
	result     identityElementResult
	assessment identityElementAssessment
}

func (e *identityEvaluation) finishAncestorIdentitySelections(in ancestorIdentityFinish, report func(error) error) (identityElementResult, error) {
	switch in.assessment {
	case identityElementAssessmentValid:
	case identityElementAssessmentInvalid:
		in.result.AssessmentInvalid = true
		if err := e.finishNillableKeyFields(in.end.Element, identityElementAssessmentInvalid); err != nil {
			return in.result, err
		}
	case identityElementAssessmentUnknown:
		return in.result, xsderrors.InternalInvariant("identity element assessment is invalid", nil)
	default:
		err := xsderrors.InternalInvariant("identity element assessment is invalid", nil)
		return in.result, err
	}
	if err := e.finishSelections(in.end.Context, in.depth, identitySelectionsOwnedByAncestorScope, report); err != nil {
		return in.result, err
	}
	return in.result, nil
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

func (e *identityEvaluation) finishNillableKeyFields(element xsdSchema.ElementID, assessment identityElementAssessment) error {
	if element == xsdSchema.NoElement {
		return nil
	}
	decl, ok := e.rt.Element(element)
	if !ok {
		return xsderrors.InternalInvariant("element declaration metadata is invalid", nil)
	}
	if !decl.Nillable {
		return nil
	}
	matches := e.dispatchElementFieldMatches()
	switch assessment {
	case identityElementAssessmentValid:
		return e.markNillableKeyFields(e.rt, matches)
	case identityElementAssessmentInvalid:
		return e.invalidateFields(matches)
	case identityElementAssessmentUnknown:
		return xsderrors.InternalInvariant("identity element assessment is invalid", nil)
	default:
	}
	return xsderrors.InternalInvariant("identity element assessment is invalid", nil)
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
	start, ok := e.selectionStartAtDepth(depth)
	if !ok {
		return nil
	}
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
			e.restoreSelectionsAfterError(orig, dst, remainder)
			return err
		}
	}
	clear(orig[len(dst):])
	e.selections = dst
	e.truncateFieldValues()
	return nil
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

func (e *identityEvaluation) restoreSelectionsAfterError(orig, dst []identitySelection, remainder int) {
	dst = append(dst, orig[remainder:]...)
	clear(orig[len(dst):])
	e.selections = dst
	e.truncateFieldValues()
}

func reportIdentityError(err error, report func(error) error) error {
	if err == nil {
		return nil
	}
	if report == nil {
		return err
	}
	return report(err)
}

func (e *identityEvaluation) endDocument(paths pathSource, report func(error) error) error {
	return e.checkIDRefs(paths, report)
}

func (e *identityEvaluation) popElement() {
	pathIndex := len(e.path) - 1
	e.path[pathIndex] = xsdSchema.RuntimeName{}
	e.path = e.path[:pathIndex]
}

func (e *identityEvaluation) reset(maxRetainedIDs, maxRetainedSlices int) {
	e.fieldDispatch.reset(maxRetainedSlices)
	e.identityDocument = identityDocument{
		identityState:      e.recycled(maxRetainedIDs, maxRetainedSlices),
		path:               resetRetainedReferences(e.path, maxRetainedSlices),
		attributeScratch:   resetRetainedValues(e.attributeScratch, maxRetainedSlices),
		fieldDispatch:      e.fieldDispatch,
		activeByConstraint: recycledActiveScopes(e.activeByConstraint, maxRetainedIDs, maxRetainedSlices),
		selectorHits:       resetRetainedValues(e.selectorHits, maxRetainedSlices),
	}
	e.generation++
}

func (e *identityEvaluation) discard() {
	e.identityDocument = identityDocument{
		activeByConstraint: recycledActiveScopes(e.activeByConstraint, maxRetainedMapLen, maxRetainedSliceCap),
		selectorHits:       resetRetainedValues(e.selectorHits, maxRetainedSliceCap),
	}
	e.generation++
}
