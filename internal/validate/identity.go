package validate

import (
	"encoding/binary"
	"math/bits"
	"slices"
	"sort"
	"strings"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

// identityLimits bounds retained identity values while validating a document.
type identityLimits struct {
	Entries    int
	TupleBytes int64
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

// simpleValueIdentityKey returns the comparable identity field key for a
// validated simple value.
func simpleValueIdentityKey(v value.Value) (string, bool) {
	key := v.IdentityKey()
	if key == "" {
		return "", false
	}
	return key, true
}

// identityState stores the evaluator's document-wide ID/IDREF and
// key/unique/keyref data.
type identityState struct {
	ids          map[string]retainedPath
	idrefs       []identityRef
	idleRefs     []identityTupleRef
	idleTable    map[string]identityTableEntry
	fieldStaging identityFieldStaging
	scopes       []identityScope
	selections   []identitySelection // Ordered by nondecreasing selection depth.
	fieldValues  []identityFieldValue
	matches      []identityFieldMatch
	entries      int
	nextNodeID   uint64
}

// identityFieldStaging owns the temporary ID/IDREF batch until validation
// succeeds. Values are cleared after every batch so source strings cannot be
// retained across validation calls.
type identityFieldStaging struct {
	ids    map[string]struct{}
	values []string
}

func (s *identityFieldStaging) reset() {
	if len(s.ids) > maxRetainedMapLen {
		s.ids = nil
	} else {
		clear(s.ids)
	}
	s.values = resetRetainedReferences(s.values, maxRetainedSliceCap)
}

type identityRef struct {
	Value string
	Path  retainedPath
	Line  int
	Col   int
}

type identityScope struct {
	tables      map[schema.IdentityConstraintID]map[string]identityTableEntry
	constraints schema.IdentityConstraintIDs
	refs        []identityTupleRef
	depth       int
	// Implicit table frames inherit this prefix count without consuming a
	// declared-scope allowance. Truncation restores it on pop.
	declaredScopes   int
	mayHaveConflicts bool
	tablesMerged     bool
	invalid          bool
}

// identityTableEntry records where a key tuple was first seen. originDepth is
// the immutable depth of the scope that published the tuple; it remains
// unchanged when the entry is propagated to an ancestor. Conflict marks tuples
// for which all retained candidates came from descendant scopes with differing
// nodes.
type identityTableEntry struct {
	path        retainedPath
	node        uint64
	originDepth int
	conflict    bool
}

type identityTupleRef struct {
	key   string
	path  retainedPath
	line  int
	col   int
	refer schema.IdentityConstraintID
	// unmatched marks a row holding an unknown field value; it resolves to
	// no key and has no key text.
	unmatched bool
}

// identitySelection retains its selected depth, not a path; immediate
// diagnostics project the depth from the live document path.
type identitySelection struct {
	node  uint64
	scope int
	depth int
	line  int
	col   int
	// fieldStart and fieldLen index fieldValues, and the links below index
	// selections; maxIdentityEntries bounds both lists.
	fieldStart int32
	fieldLen   int32
	constraint schema.IdentityConstraintID
	// activity, prevSame and prevShallower belong to the evaluator's dispatch
	// projection: prevSame is the previous pending selection of the same
	// constraint and prevShallower the previous one at a smaller depth, each
	// noIdentitySelection at the end of its chain.
	activity      identityActivityIndex
	prevSame      int32
	prevShallower int32
}

func (s identitySelection) fieldSlot(field int) int {
	return int(s.fieldStart) + field
}

func (s identitySelection) pathString(ctx startContext) string {
	return ctx.PathStringAtDepth(s.depth)
}

func (s identitySelection) retainedPath(ctx startContext) retainedPath {
	return ctx.retainPathAtDepth(s.depth)
}

type identityFieldState uint8

const (
	identityFieldAbsent identityFieldState = iota
	identityFieldPresent
	identityFieldNilled
	identityFieldInvalid
	// identityFieldUnknown records a selected attribute that lax assessment
	// left without a declaration: the field is present but its value equals
	// no other value. A selected node with a value supersedes it, and it adds
	// no field cardinality. See I-022 in docs/spec/INTERPRETATIONS.md.
	identityFieldUnknown
)

type identityFieldValue struct {
	value string
	// textBytes is the canonical text length of the value, the measure of
	// MaxIdentityTupleBytes; value is its identity key, not that text.
	textBytes int
	state     identityFieldState
	nillable  bool
}

// identityFieldMatch identifies one active identity field selected by element
// or attribute content.
type identityFieldMatch struct {
	Selection int
	Field     int
}

// recycled returns the state for the next document. Fields named in the
// literal keep bounded capacity; every other field is zero.
func (s *identityState) recycled() identityState {
	for _, scope := range s.scopes {
		s.retainScopeRefs(scope.refs)
		if scope.holdsOneUnmergedTable() {
			for _, table := range scope.tables {
				s.retainTable(table)
			}
		}
	}
	s.fieldStaging.reset()
	ids := s.ids
	if len(ids) > maxRetainedMapLen {
		ids = nil
	} else {
		clear(ids)
	}
	return identityState{
		ids:          ids,
		idrefs:       resetRetainedReferences(s.idrefs, maxRetainedSliceCap),
		idleRefs:     s.idleRefs,
		idleTable:    s.idleTable,
		fieldStaging: s.fieldStaging,
		scopes:       resetRetainedReferences(s.scopes, maxRetainedSliceCap),
		selections:   resetRetainedReferences(s.selections, maxRetainedSliceCap),
		fieldValues:  resetRetainedReferences(s.fieldValues, maxRetainedSliceCap),
		matches:      resetRetainedValues(s.matches, maxRetainedSliceCap),
	}
}

// reserveEntry reserves one identity entry against global identity limits.
func (s *identityState) reserveEntry(ctx startContext, limits identityLimits) error {
	if s.entries >= limits.Entries {
		return validation(ctx, xsderrors.CodeValidationLimit, limitMessage("identity entry", optionMaxIdentityEntries, int64(s.entries)+1, int64(limits.Entries)))
	}
	s.entries++
	return nil
}

// releaseEntries returns count reserved entries that are not stored.
func (s *identityState) releaseEntries(count int) {
	s.entries -= count
}

// checkIDRefs reports unresolved IDREFs through report.
func (s *identityState) checkIDRefs(paths pathSource, report func(error) error) error {
	if len(s.idrefs) == 0 {
		return nil
	}
	for _, ref := range s.idrefs {
		if _, ok := s.ids[ref.Value]; ok {
			continue
		}
		err := validation(startContext{Path: paths.retainedPathString(ref.Path), Line: ref.Line, Column: ref.Col}, xsderrors.CodeValidationType, unresolvedIDREFMessage(ref.Value))
		if recoverErr := report(err); recoverErr != nil {
			return recoverErr
		}
	}
	return nil
}

func (s *identityState) startScope(ctx startContext, constraints schema.IdentityConstraintIDs, depth int, maxScopes int) error {
	if constraints.Len() == 0 {
		return nil
	}
	declared := s.declaredScopeCount()
	if declared >= maxScopes {
		return validation(ctx, xsderrors.CodeValidationLimit, limitMessage("identity scope", optionMaxIdentityScopes, int64(declared)+1, int64(maxScopes)))
	}
	s.scopes = append(s.scopes, identityScope{
		depth:          depth,
		constraints:    constraints,
		declaredScopes: declared + 1,
	})
	return nil
}

// startElementScope starts an identity scope declared on elem.
func (s *identityState) startElementScope(ctx startContext, rt *schema.Schema, elem schema.ElementID, depth int, maxScopes int) error {
	if elem == schema.NoElement {
		return nil
	}
	constraints, ok := rt.ElementIdentityConstraints(elem)
	if !ok {
		return xsderrors.InternalInvariant("element identity constraint metadata is invalid", nil)
	}
	return s.startScope(ctx, constraints, depth, maxScopes)
}

// startSelection starts collecting fields for one matched identity selector
// after enforcing the pending-selection and field-value bounds.
func (s *identityState) startSelection(ctx startContext, scope, depth int, constraint schema.IdentityConstraintID, fieldCount, maxEntries int) error {
	if len(s.selections) >= maxEntries || fieldCount > maxEntries-len(s.fieldValues) {
		return validation(ctx, xsderrors.CodeValidationLimit, limitMessage("identity pending selection or field entry", optionMaxIdentityEntries, max(int64(len(s.selections))+1, int64(len(s.fieldValues))+int64(fieldCount)), int64(maxEntries)))
	}
	if len(s.selections) != 0 && s.selections[len(s.selections)-1].depth > depth {
		return xsderrors.InternalInvariant("identity selections are not ordered by depth", nil)
	}
	fieldStart := len(s.fieldValues)
	// Every truncation clears the slots it releases, so the reserved slots
	// are zero.
	s.fieldValues = slices.Grow(s.fieldValues, fieldCount)[:fieldStart+fieldCount]
	s.nextNodeID++
	s.selections = append(s.selections, identitySelection{
		scope:      scope,
		constraint: constraint,
		depth:      depth,
		fieldStart: int32(fieldStart), //nolint:gosec // The check above keeps it below maxEntries, at most maxIdentityEntries.
		fieldLen:   int32(fieldCount), //nolint:gosec // The check above keeps it within maxEntries, at most maxIdentityEntries.
		node:       s.nextNodeID,
		line:       ctx.Line,
		col:        ctx.Column,
	})
	return nil
}

func (s *identityState) selectionStartAtDepth(depth int) (int, bool) {
	start := s.selectionsBelowDepth(len(s.selections), depth)
	return start, start < len(s.selections) && s.selections[start].depth == depth
}

// selectionsBelowDepth returns how many of the first count selections have a
// depth less than depth.
func (s *identityState) selectionsBelowDepth(count, depth int) int {
	return sort.Search(count, func(i int) bool {
		return s.selections[i].depth >= depth
	})
}

// selectionWindow returns the run [start, end) of selections with a depth in
// [from, to).
func (s *identityState) selectionWindow(from, to int) (start, end int) {
	if from >= to {
		return 0, 0
	}
	end = len(s.selections)
	if end != 0 && s.selections[end-1].depth >= to {
		end = s.selectionsBelowDepth(end, to)
	}
	return s.selectionsBelowDepth(end, from), end
}

// captureFields records one selected node in all matched fields. Nilled nodes
// still count toward field cardinality even though they supply no tuple value;
// unknown nodes do not.
func (s *identityState) captureFields(ctx startContext, rt *schema.Schema, matches []identityFieldMatch, captured identityFieldValue) error {
	if err := s.validateFieldMatches(matches); err != nil {
		return err
	}
	var duplicatePath string
	var duplicateConstraint schema.IdentityConstraintID
	var duplicateField int
	for _, match := range matches {
		sel := &s.selections[match.Selection]
		fieldIndex := sel.fieldSlot(match.Field)
		multiple, err := s.captureField(fieldIndex, captured)
		if err != nil {
			return err
		}
		if !multiple {
			continue
		}
		s.scopes[sel.scope].invalid = true
		if duplicatePath == "" {
			duplicatePath = sel.pathString(ctx)
			duplicateConstraint = sel.constraint
			duplicateField = match.Field
		}
	}
	if duplicatePath != "" {
		return validation(startContext{Path: duplicatePath, Line: ctx.Line, Column: ctx.Column}, xsderrors.CodeValidationIdentity, identityFieldMessage(rt, duplicateConstraint, duplicateField, msgIdentityMultipleNodes))
	}
	return nil
}

// captureField applies one captured node to one field slot and reports whether
// the slot now holds a second value. An unknown capture fills only an absent
// slot; a value or nil capture replaces an unknown one.
func (s *identityState) captureField(fieldIndex int, captured identityFieldValue) (bool, error) {
	field := &s.fieldValues[fieldIndex]
	switch field.state {
	case identityFieldAbsent, identityFieldUnknown:
		if captured.state == identityFieldUnknown {
			if field.state == identityFieldAbsent {
				field.state = identityFieldUnknown
			}
			return false, nil
		}
		field.value = captured.value
		field.textBytes = captured.textBytes
		field.state = captured.state
		return false, nil
	case identityFieldPresent, identityFieldNilled:
		if captured.state == identityFieldUnknown {
			return false, nil
		}
		field.value = ""
		field.textBytes = 0
		field.state = identityFieldInvalid
		return true, nil
	case identityFieldInvalid:
		return false, nil
	default:
		return false, xsderrors.InternalInvariant("identity field state is invalid", nil)
	}
}

// markNillableKeyFields records successfully captured key fields selected from
// nillable element declarations. The rule is enforced only after the complete
// key sequence is known to be qualified.
func (s *identityState) markNillableKeyFields(rt *schema.Schema, matches []identityFieldMatch) error {
	if len(matches) == 0 {
		return nil
	}
	if err := s.validateFieldMatches(matches); err != nil {
		return err
	}
	for _, match := range matches {
		sel := &s.selections[match.Selection]
		constraint, ok := rt.IdentityDispatch().Program(sel.constraint)
		if !ok {
			return xsderrors.InternalInvariant("identity constraint metadata is invalid", nil)
		}
		if constraint.Kind() != schema.IdentityKey {
			continue
		}
		field := &s.selectionFields(*sel)[match.Field]
		if field.state == identityFieldPresent {
			field.nillable = true
		}
	}
	return nil
}

// rejectFieldsWithoutSimpleValue invalidates selected field nodes that have no
// assessment-derived simple value.
func (s *identityState) rejectFieldsWithoutSimpleValue(ctx startContext, rt *schema.Schema, matches []identityFieldMatch) error {
	if len(matches) == 0 {
		return nil
	}
	if err := s.invalidateFields(matches); err != nil {
		return err
	}
	path := s.selections[matches[0].Selection].pathString(ctx)
	return validation(startContext{Path: path, Line: ctx.Line, Column: ctx.Column}, xsderrors.CodeValidationIdentity, identityFieldMessage(rt, s.selections[matches[0].Selection].constraint, matches[0].Field, msgIdentityNoSimpleValue))
}

// invalidateFields prevents selected field nodes from being reclassified as
// absent or published as identity tuples after another validation failure.
func (s *identityState) invalidateFields(matches []identityFieldMatch) error {
	if err := s.validateFieldMatches(matches); err != nil {
		return err
	}
	for _, match := range matches {
		sel := &s.selections[match.Selection]
		fieldIndex := sel.fieldSlot(match.Field)
		field := &s.fieldValues[fieldIndex]
		field.value = ""
		field.textBytes = 0
		field.state = identityFieldInvalid
		s.scopes[sel.scope].invalid = true
	}
	return nil
}

func (s *identityState) validateFieldMatches(matches []identityFieldMatch) error {
	for _, match := range matches {
		if match.Selection < 0 || match.Selection >= len(s.selections) {
			return xsderrors.InternalInvariant("identity field match references invalid selection", nil)
		}
		sel := &s.selections[match.Selection]
		if sel.scope < 0 || sel.scope >= len(s.scopes) {
			return xsderrors.InternalInvariant("identity selection references invalid scope", nil)
		}
		if match.Field < 0 || match.Field >= int(sel.fieldLen) {
			return xsderrors.InternalInvariant("identity field match references invalid field", nil)
		}
	}
	return nil
}

func (s *identityState) selectionOwnedAtDepth(sel identitySelection, depth int) (bool, error) {
	if sel.scope < 0 || sel.scope >= len(s.scopes) {
		return false, xsderrors.InternalInvariant("identity selection references invalid scope", nil)
	}
	return s.scopes[sel.scope].depth == depth, nil
}

func (s *identityState) invalidateSelectionScope(sel identitySelection) error {
	if sel.scope < 0 || sel.scope >= len(s.scopes) {
		return xsderrors.InternalInvariant("identity selection references invalid scope", nil)
	}
	s.scopes[sel.scope].invalid = true
	return nil
}

func (s *identityState) finishSelectionWithConstraint(
	ctx startContext, rt *schema.Schema,
	kind schema.IdentityKind,
	refer schema.IdentityConstraintID,
	sel identitySelection,
	limits identityLimits,
) error {
	fields := s.selectionFields(sel)
	disposition, err := classifyIdentityFields(fields)
	if err != nil {
		return err
	}
	switch disposition {
	case identityFieldsInvalid:
		return nil
	case identityFieldsUnknown:
		return s.finishUnknownSelection(ctx, rt, kind, refer, sel, limits)
	case identityFieldsComplete, identityFieldsAbsent:
	default:
		return xsderrors.InternalInvariant("identity fields disposition is invalid", nil)
	}
	if disposition == identityFieldsAbsent {
		if kind == schema.IdentityKey {
			return validation(startContext{Path: sel.pathString(ctx), Line: ctx.Line, Column: ctx.Column}, xsderrors.CodeValidationIdentity, missingKeyFieldMessage(rt, sel.constraint, fields))
		}
		return nil
	}
	if fieldErr := validateIdentityKeyFields(ctx, rt, kind, fields, sel); fieldErr != nil {
		return fieldErr
	}
	key, err := identityTupleKey(ctx, fields, limits)
	if err != nil {
		return err
	}
	scope, err := s.selectionScope(sel)
	if err != nil {
		return err
	}
	return s.publishIdentityTuple(ctx, rt, identityTuplePublication{
		scope:     scope,
		selection: sel,
		key:       key,
		kind:      kind,
		refer:     refer,
	}, limits)
}

type identityFieldsDisposition uint8

const (
	identityFieldsComplete identityFieldsDisposition = iota
	identityFieldsAbsent
	identityFieldsInvalid
	// identityFieldsUnknown is a complete row with at least one unknown field.
	identityFieldsUnknown
)

// classifyIdentityFields ranks a row as invalid, then absent, then unknown,
// then complete: an absent field leaves the row unqualified whatever the
// other fields hold.
func classifyIdentityFields(fields []identityFieldValue) (identityFieldsDisposition, error) {
	disposition := identityFieldsComplete
	for _, field := range fields {
		switch field.state {
		case identityFieldAbsent, identityFieldNilled:
			if disposition == identityFieldsComplete || disposition == identityFieldsUnknown {
				disposition = identityFieldsAbsent
			}
		case identityFieldUnknown:
			if disposition == identityFieldsComplete {
				disposition = identityFieldsUnknown
			}
		case identityFieldPresent:
		case identityFieldInvalid:
			disposition = identityFieldsInvalid
		default:
			return identityFieldsInvalid, xsderrors.InternalInvariant("identity field state is invalid", nil)
		}
	}
	return disposition, nil
}

// finishUnknownSelection completes a qualified row whose value equals no other
// row: unique and key publish nothing, and a keyref records a reference that
// resolves to no key.
func (s *identityState) finishUnknownSelection(
	ctx startContext, rt *schema.Schema,
	kind schema.IdentityKind,
	refer schema.IdentityConstraintID,
	sel identitySelection,
	limits identityLimits,
) error {
	fields := s.selectionFields(sel)
	if err := validateIdentityKeyFields(ctx, rt, kind, fields, sel); err != nil {
		return err
	}
	if kind != schema.IdentityKeyRef {
		return nil
	}
	scope, err := s.selectionScope(sel)
	if err != nil {
		return err
	}
	return s.appendIdentityKeyRef(ctx, scope, identityTupleRef{refer: refer, unmatched: true}, sel, limits)
}

func validateIdentityKeyFields(ctx startContext, rt *schema.Schema, kind schema.IdentityKind, fields []identityFieldValue, sel identitySelection) error {
	if kind != schema.IdentityKey {
		return nil
	}
	for index, field := range fields {
		if field.nillable {
			return validation(startContext{Path: sel.pathString(ctx), Line: ctx.Line, Column: ctx.Column}, xsderrors.CodeValidationIdentity, identityFieldMessage(rt, sel.constraint, index, msgIdentityNillableKey))
		}
	}
	return nil
}

func (s *identityState) selectionScope(sel identitySelection) (*identityScope, error) {
	if sel.scope < 0 || sel.scope >= len(s.scopes) {
		return nil, xsderrors.InternalInvariant("identity selection references invalid scope", nil)
	}
	return &s.scopes[sel.scope], nil
}

type identityTuplePublication struct {
	scope     *identityScope
	key       string
	selection identitySelection
	kind      schema.IdentityKind
	refer     schema.IdentityConstraintID
}

func (s *identityState) publishIdentityTuple(ctx startContext, rt *schema.Schema, publication identityTuplePublication, limits identityLimits) error {
	switch publication.kind {
	case schema.IdentityUnique, schema.IdentityKey:
		return s.publishIdentityKey(ctx, rt, publication.scope, publication.selection, publication.key, limits)
	case schema.IdentityKeyRef:
		return s.appendIdentityKeyRef(ctx, publication.scope, identityTupleRef{refer: publication.refer, key: publication.key}, publication.selection, limits)
	default:
		return nil
	}
}

func (s *identityState) publishIdentityKey(ctx startContext, rt *schema.Schema, scope *identityScope, sel identitySelection, key string, limits identityLimits) error {
	table := scope.tables[sel.constraint]
	prev, stored := table[key]
	if stored && prev.originDepth == scope.depth {
		return validation(startContext{Path: sel.pathString(ctx), Line: ctx.Line, Column: ctx.Column}, xsderrors.CodeValidationIdentity, identityDuplicateMessage(rt, sel.constraint, ctx.retainedPathString(prev.path)))
	}
	// A local row that replaces an inherited one stores no further entry.
	if !stored {
		if err := s.reserveEntry(ctx, limits); err != nil {
			return err
		}
	}
	if table == nil {
		table = s.openTable(scope, sel.constraint)
	}
	table[key] = identityTableEntry{path: sel.retainedPath(ctx), node: sel.node, originDepth: scope.depth}
	return nil
}

func (s *identityState) openTable(scope *identityScope, constraint schema.IdentityConstraintID) map[string]identityTableEntry {
	table := s.idleTable
	s.idleTable = nil
	if table == nil {
		table = make(map[string]identityTableEntry)
	}
	if scope.tables == nil {
		scope.tables = make(map[schema.IdentityConstraintID]map[string]identityTableEntry)
	}
	scope.tables[constraint] = table
	return table
}

// appendIdentityKeyRef retains ref, located at sel, for resolution when its
// scope closes.
func (s *identityState) appendIdentityKeyRef(ctx startContext, scope *identityScope, ref identityTupleRef, sel identitySelection, limits identityLimits) error {
	if err := s.reserveEntry(ctx, limits); err != nil {
		return err
	}
	if scope.refs == nil {
		scope.refs = s.idleRefs
		s.idleRefs = nil
	}
	ref.path = sel.retainedPath(ctx)
	ref.line = sel.line
	ref.col = sel.col
	scope.refs = append(scope.refs, ref)
	return nil
}

// An idle slice has no live tuple/path references and one future scope owner.
func (s *identityState) retainScopeRefs(refs []identityTupleRef) {
	if cap(refs) > maxRetainedSliceCap || cap(refs) <= cap(s.idleRefs) {
		return
	}
	clear(refs)
	s.idleRefs = refs[:0]
}

// holdsOneUnmergedTable reports whether the scope's tables are one table that
// took no merge. Such a table has never deleted entries, so its cardinality
// bounds its storage; a merged one may have pruned a much larger conflict set.
func (scope *identityScope) holdsOneUnmergedTable() bool {
	return len(scope.tables) == 1 && !scope.tablesMerged
}

// retainTable keeps the storage of a table no scope holds for one later
// scope. It bounds cardinality, not Go map backing bytes. The idle table is
// handed to a scope only after entry admission succeeds.
func (s *identityState) retainTable(table map[string]identityTableEntry) {
	if s.idleTable != nil || len(table) == 0 || len(table) > maxRetainedMapLen {
		return
	}
	clear(table)
	s.idleTable = table
}

func (s *identityState) selectionFields(sel identitySelection) []identityFieldValue {
	return s.fieldValues[sel.fieldStart : sel.fieldStart+sel.fieldLen]
}

// truncateFieldValues releases the slots past the last selection. Slots are
// reserved in selection order and removal keeps that order, so the last
// selection ends the used range.
func (s *identityState) truncateFieldValues() {
	n := 0
	if last := len(s.selections) - 1; last >= 0 {
		n = s.selections[last].fieldSlot(int(s.selections[last].fieldLen))
	}
	clear(s.fieldValues[n:])
	s.fieldValues = s.fieldValues[:n]
}

// checkIdentityTextBytes enforces MaxIdentityTupleBytes, the one rule that
// measures an identity entry by the canonical text of its values.
func checkIdentityTextBytes(ctx startContext, textBytes int64, limits identityLimits) error {
	if textBytes > limits.TupleBytes {
		return validation(ctx, xsderrors.CodeValidationLimit, limitMessage("identity tuple byte", optionMaxIdentityTupleBytes, textBytes, limits.TupleBytes))
	}
	return nil
}

// identityTupleKey returns the key of a row from the keys of its fields. Every
// field key but the last is framed with its length. The rows of a table, and
// the keyref rows resolved against it, have one field count, so two of them
// share a key only when each field key is equal, whatever bytes it holds.
func identityTupleKey(ctx startContext, fields []identityFieldValue, limits identityLimits) (string, error) {
	textBytes := int64(0)
	encodedBytes := 0
	last := len(fields) - 1
	for i, field := range fields {
		if i > 0 {
			textBytes++
		}
		if i < last {
			encodedBytes += uvarintLen(len(field.value))
		}
		textBytes += int64(field.textBytes)
		encodedBytes += len(field.value)
	}
	if err := checkIdentityTextBytes(ctx, textBytes, limits); err != nil {
		return "", err
	}
	if len(fields) == 1 {
		return fields[0].value, nil
	}
	var b strings.Builder
	b.Grow(encodedBytes)
	var frame [binary.MaxVarintLen64]byte
	for i, field := range fields {
		if i < last {
			b.Write(frame[:binary.PutUvarint(frame[:], uint64(len(field.value)))])
		}
		b.WriteString(field.value)
	}
	return b.String(), nil
}

// uvarintLen returns the bytes binary.PutUvarint writes for n.
func uvarintLen(n int) int {
	return (bits.Len(uint(n)|1) + 6) / 7
}

func validateIdentityScopeRefs(rt *schema.Schema, scope *identityScope, paths pathSource, report func(error) error) error {
	for _, ref := range scope.refs {
		if !ref.unmatched {
			if entry, ok := scope.tables[ref.refer][ref.key]; ok && !entry.conflict {
				continue
			}
		}
		scope.invalid = true
		unresolvedErr := validation(startContext{Path: paths.retainedPathString(ref.path), Line: ref.line, Column: ref.col}, xsderrors.CodeValidationIdentity, identityReferenceMessage(rt, ref.refer))
		if reportErr := report(unresolvedErr); reportErr != nil {
			return reportErr
		}
	}
	return nil
}

func (s *identityState) declaredScopeCount() int {
	if len(s.scopes) == 0 {
		return 0
	}
	return s.scopes[len(s.scopes)-1].declaredScopes
}

// completeTables excludes conflicting descendant tuples and returns their
// entries to the count. mayHaveConflicts is a conservative hint that lets
// clean tables skip the scan; once set it stays set until completion, so
// dirty completion work is bounded by admitted entries times instance depth.
func (s *identityState) completeTables(scope *identityScope) {
	if !scope.mayHaveConflicts {
		return
	}
	for _, table := range scope.tables {
		for key, entry := range table {
			if entry.conflict {
				delete(table, key)
				s.entries--
			}
		}
	}
	scope.mayHaveConflicts = false
}

// closeScope pops the last frame, which is completed and unregistered, and
// returns its keyref rows to the entry count. Only a keyref of a scope that is
// still open resolves against the keys of a closed one, so a table moves to
// the frame of the parent element only while read reports such a keyref for
// its constraint; any other table is released and its entries return to the
// count. A parent without a frame gets a sparse inherited one, so their count
// is bounded by instance depth.
func (s *identityState) closeScope(read func(schema.IdentityConstraintID) bool) {
	index := len(s.scopes) - 1
	closed := s.scopes[index]
	s.scopes[index] = identityScope{}
	s.scopes = s.scopes[:index]
	s.entries -= len(closed.refs)
	s.retainScopeRefs(closed.refs)
	reusable := closed.holdsOneUnmergedTable()
	for id, table := range closed.tables {
		if read(id) {
			continue
		}
		s.entries -= len(table)
		delete(closed.tables, id)
		if reusable {
			s.retainTable(table)
		}
	}
	if len(closed.tables) == 0 {
		return
	}
	parentDepth := closed.depth - 1
	if len(s.scopes) == 0 || s.scopes[len(s.scopes)-1].depth < parentDepth {
		parent := identityScope{depth: parentDepth, declaredScopes: s.declaredScopeCount()}
		s.scopes = append(s.scopes, parent)
	}
	s.mergeIdentityTables(&s.scopes[len(s.scopes)-1], &closed)
}

// mergeIdentityTables moves the tables of src into dst. Two rows with one key
// become one, which returns an entry to the count.
func (s *identityState) mergeIdentityTables(dst, src *identityScope) {
	if len(src.tables) == 0 {
		return
	}
	dst.tablesMerged = true
	if dst.tables == nil {
		dst.tables = src.tables
		return
	}
	larger, smaller := dst.tables, src.tables
	parentIsLarger := len(larger) >= len(smaller)
	if !parentIsLarger {
		larger, smaller = smaller, larger
	}
	for id, child := range smaller {
		parent := larger[id]
		if parent == nil {
			larger[id] = child
			continue
		}
		if !parentIsLarger {
			parent, child = child, parent
		}
		rows := len(parent) + len(child)
		merged, conflict := mergeIdentityTable(parent, child, dst.depth)
		s.entries -= rows - len(merged)
		larger[id] = merged
		dst.mayHaveConflicts = dst.mayHaveConflicts || conflict
	}
	dst.tables = larger
}

func mergeIdentityTable(parent, child map[string]identityTableEntry, parentDepth int) (map[string]identityTableEntry, bool) {
	larger, smaller := parent, child
	parentIsLarger := len(parent) >= len(child)
	if !parentIsLarger {
		larger, smaller = child, parent
	}
	conflict := false
	for key, childEntry := range smaller {
		parentEntry, exists := larger[key]
		if !exists {
			larger[key] = childEntry
			continue
		}
		if !parentIsLarger {
			parentEntry, childEntry = childEntry, parentEntry
		}
		merged := mergeIdentityTableEntry(parentEntry, childEntry, parentDepth)
		larger[key] = merged
		conflict = conflict || merged.conflict
	}
	return larger, conflict
}

// mergeIdentityTableEntry keeps a parent scope's local entry over descendant
// entries. Descendant entries from different nodes become conflicts, which
// scope completion excludes before propagation.
func mergeIdentityTableEntry(parent, child identityTableEntry, parentDepth int) identityTableEntry {
	if parent.originDepth == parentDepth {
		return parent
	}
	if parent.conflict || child.conflict || parent.node != child.node {
		parent.conflict = true
	}
	return parent
}
