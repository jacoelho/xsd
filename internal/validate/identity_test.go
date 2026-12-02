package validate

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func identityValueForTest(tb testing.TB, typeName, lexical string, needs value.Needs) value.Value {
	tb.Helper()
	id, ok := builtinTypeID(typeName)
	if !ok {
		tb.Fatalf("builtinTypeID(%q) failed", typeName)
	}
	program, err := sealAll(value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62}))
	if err != nil {
		tb.Fatalf("value program construction failed: %v", err)
	}
	result, err := program.Validate(id, lexical, value.Resolver{}, needs, value.EvaluationLimits{Work: defaultMaxInstanceValueWork, PatternWork: 1 << 30, PatternTotal: testPatternTotal()}, new(value.Scratch))
	if err != nil {
		tb.Fatalf("Validate(%s, %q) failed: %v", typeName, lexical, err)
	}
	return result
}

// identityTestPaths lets parallel identity tests name retained paths without
// building a document.
var identityTestPaths = &identityTestPathRegistry{}

type identityTestPathRegistry struct {
	mu    sync.Mutex
	texts []string
}

func explicitRetainedPath(text string) retainedPath {
	r := identityTestPaths
	r.mu.Lock()
	defer r.mu.Unlock()
	r.texts = append(r.texts, text)
	return retainedPath{ref: documentPathRef{node: len(r.texts), end: len(text)}}
}

func (*identityTestPathRegistry) PathString() string {
	panic("identity test paths have no live path")
}

func (*identityTestPathRegistry) PathStringAtDepth(int) string {
	panic("identity test paths have no live path")
}

func (*identityTestPathRegistry) retainPathAtDepth(int) retainedPath {
	panic("identity test paths have no live path")
}

func (r *identityTestPathRegistry) retainedPathString(path retainedPath) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.texts[path.ref.node-1]
}

type identityTestPathSource struct {
	text string
	path retainedPath
}

func (s identityTestPathSource) PathString() string {
	return s.text
}

func (s identityTestPathSource) PathStringAtDepth(int) string {
	return s.text
}

func (s identityTestPathSource) retainPathAtDepth(int) retainedPath {
	return s.path
}

func (identityTestPathSource) retainedPathString(path retainedPath) string {
	return identityTestPaths.retainedPathString(path)
}

func identityTestContext(path string, line, column int) startContext {
	pathSource := identityTestPathSource{text: path, path: explicitRetainedPath(path)}
	return startContext{
		document: pathSource,
		Path:     path,
		Line:     line,
		Column:   column,
	}
}

func TestIdentityStateRecordIDREFSReusesStaging(t *testing.T) {
	for _, refs := range []int{1, 1000} {
		t.Run(strconv.Itoa(refs), func(t *testing.T) {
			evaluation := identityEvaluation{limits: identityLimits{
				Entries:    defaultMaxIdentityEntries,
				TupleBytes: defaultMaxIdentityTupleBytes,
			}}
			value := strings.Repeat("id ", refs)
			ctx := identityTestContext("/refs", 2, 3)
			if err := evaluation.recordIdentityFields(ctx, 0, "", value); err != nil {
				t.Fatal(err)
			}
			evaluation.reset()

			var recordErr error
			allocs := testing.AllocsPerRun(100, func() {
				recordErr = evaluation.recordIdentityFields(ctx, 0, "", value)
				evaluation.reset()
			})
			if recordErr != nil {
				t.Fatal(recordErr)
			}
			if allocs != 0 {
				t.Fatalf("recordIdentityFields() allocations = %v, want 0", allocs)
			}
		})
	}
}

func TestIdentityStateLimitsBoundStaging(t *testing.T) {
	tests := []struct {
		name      string
		limits    identityLimits
		refs      string
		message   string
		maxStaged int
	}{
		{name: "entries", limits: identityLimits{Entries: 1, TupleBytes: defaultMaxIdentityTupleBytes}, refs: "a b c", message: "identity entry limit exceeded: 2 exceeds MaxIdentityEntries=1", maxStaged: 1},
		{name: "tuple bytes", limits: identityLimits{Entries: defaultMaxIdentityEntries, TupleBytes: 1}, refs: "aa bb", message: "identity tuple byte limit exceeded: 2 exceeds MaxIdentityTupleBytes=1", maxStaged: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			evaluation := identityEvaluation{limits: tt.limits}
			err := evaluation.stageIdentityRefs(identityTestContext("/refs", 2, 3), tt.refs)
			expectXSDCode(t, err, xsderrors.CodeValidationLimit)
			expectXSDMessage(t, err, tt.message)
			if got := len(evaluation.fieldStaging.values); got > tt.maxStaged {
				t.Fatalf("staged values = %d, want at most %d", got, tt.maxStaged)
			}
		})
	}
}

// startSelectionForTest starts a selection under the default entry limit for white-box state tests.
func (s *identityState) startSelectionForTest(ctx startContext, scope, depth int, constraint schema.IdentityConstraintID, fieldCount int) {
	if err := s.startSelection(ctx, scope, depth, constraint, fieldCount, defaultMaxIdentityEntries); err != nil {
		panic(err)
	}
}

func TestIdentitySelectionLimitPrecedesPendingStateAllocation(t *testing.T) {
	var state identityState
	state.startSelectionForTest(identityTestContext("/root/a", 2, 3), 0, 1, 0, 2)
	wantSelections := len(state.selections)
	wantFields := len(state.fieldValues)
	wantNodeID := state.nextNodeID

	err := state.startSelection(identityTestContext("/root/a/a", 4, 5), 0, 2, 0, 3, 1)
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)
	if len(state.selections) != wantSelections || len(state.fieldValues) != wantFields || state.nextNodeID != wantNodeID {
		t.Fatalf(
			"denied selection mutated state: selections=%d fields=%d node=%d, want %d/%d/%d",
			len(state.selections),
			len(state.fieldValues),
			state.nextNodeID,
			wantSelections,
			wantFields,
			wantNodeID,
		)
	}
}

func TestIdentitySelectionFieldValueLimitPrecedesAllocation(t *testing.T) {
	t.Run("exact", func(t *testing.T) {
		var state identityState
		if err := state.startSelection(identityTestContext("/root/a", 0, 0), 0, 1, 0, 2, 4); err != nil {
			t.Fatal(err)
		}
		if err := state.startSelection(identityTestContext("/root/a/a", 0, 0), 0, 2, 0, 2, 4); err != nil {
			t.Fatal(err)
		}
		if len(state.selections) != 2 || len(state.fieldValues) != 4 || state.nextNodeID != 2 {
			t.Fatalf(
				"exact limit state: selections=%d fields=%d node=%d, want 2/4/2",
				len(state.selections),
				len(state.fieldValues),
				state.nextNodeID,
			)
		}
	})

	for _, test := range []struct {
		name       string
		fieldCount int
	}{
		{name: "exceeded", fieldCount: 3},
		{name: "overflow-sized request", fieldCount: math.MaxInt},
	} {
		t.Run(test.name, func(t *testing.T) {
			var state identityState
			if err := state.startSelection(identityTestContext("/root/a", 0, 0), 0, 1, 0, 2, 4); err != nil {
				t.Fatal(err)
			}
			wantSelections := len(state.selections)
			wantSelectionCap := cap(state.selections)
			wantFields := len(state.fieldValues)
			wantFieldCap := cap(state.fieldValues)
			wantNodeID := state.nextNodeID

			err := state.startSelection(identityTestContext("/root/a/a", 0, 0), 0, 2, 0, test.fieldCount, 4)
			expectXSDCode(t, err, xsderrors.CodeValidationLimit)
			if len(state.selections) != wantSelections || cap(state.selections) != wantSelectionCap ||
				len(state.fieldValues) != wantFields || cap(state.fieldValues) != wantFieldCap ||
				state.nextNodeID != wantNodeID {
				t.Fatalf(
					"denied selection mutated state: selections=%d/%d fields=%d/%d node=%d, want %d/%d %d/%d %d",
					len(state.selections),
					cap(state.selections),
					len(state.fieldValues),
					cap(state.fieldValues),
					state.nextNodeID,
					wantSelections,
					wantSelectionCap,
					wantFields,
					wantFieldCap,
					wantNodeID,
				)
			}
		})
	}
}

func TestIdentitySelectionRejectsDecreasingDepth(t *testing.T) {
	t.Parallel()

	var state identityState
	state.startSelectionForTest(identityTestContext("/root/child", 0, 0), 0, 2, 0, 1)
	wantSelections := len(state.selections)
	wantFields := len(state.fieldValues)
	wantNodeID := state.nextNodeID

	err := state.startSelection(identityTestContext("/root", 0, 0), 0, 1, 0, 1, defaultMaxIdentityEntries)
	expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
	if len(state.selections) != wantSelections || len(state.fieldValues) != wantFields || state.nextNodeID != wantNodeID {
		t.Fatal("rejected selection changed identity state")
	}
}

func TestIdentityStateRejectsDuplicateIDWithoutMutating(t *testing.T) {
	t.Parallel()

	evaluation := identityEvaluation{limits: testIdentityLimits}
	ctx := identityTestContext("/first", 2, 3)
	if err := evaluation.recordIdentityFields(ctx, 0, "a", ""); err != nil {
		t.Fatalf("recordIdentityFields(first) error = %v", err)
	}
	err := evaluation.recordIdentityFields(identityTestContext("/second", 4, 5), 0, "a", "")
	expectXSDCode(t, err, xsderrors.CodeValidationType)
	expectXSDMessage(t, err, `duplicate ID "a"; first seen at /first`)
	if evaluation.entries != 1 {
		t.Fatalf("entries = %d, want 1", evaluation.entries)
	}
	if len(evaluation.fieldStaging.ids) != 0 || len(evaluation.fieldStaging.values) != 0 {
		t.Fatalf("duplicate ID retained staging: %+v", evaluation.fieldStaging)
	}
	if got := identityTestPaths.retainedPathString(evaluation.ids["a"]); got != "/first" {
		t.Fatalf("ids[a] = %q, want /first", got)
	}

	batch := identityEvaluation{limits: identityLimits{Entries: 1, TupleBytes: defaultMaxIdentityTupleBytes}}
	err = batch.recordIdentityFields(identityTestContext("/batch", 6, 7), 0, "a a", "")
	expectXSDCode(t, err, xsderrors.CodeValidationType)
	expectXSDMessage(t, err, `duplicate ID "a"; first seen at /batch`)
	if len(batch.ids) != 0 || batch.entries != 0 {
		t.Fatalf("duplicate ID batch mutated state: ids=%v entries=%d", batch.ids, batch.entries)
	}
	if len(batch.fieldStaging.ids) != 0 || len(batch.fieldStaging.values) != 0 {
		t.Fatalf("duplicate ID batch retained staging: %+v", batch.fieldStaging)
	}
}

func TestIdentityStateResolvesIDREFAgainstLaterID(t *testing.T) {
	t.Parallel()

	evaluation := identityEvaluation{limits: testIdentityLimits}
	if err := evaluation.recordIdentityFields(identityTestContext("/ref", 2, 3), 0, "", "a"); err != nil {
		t.Fatalf("recordIdentityFields(IDREF) error = %v", err)
	}
	if err := evaluation.recordIdentityFields(identityTestContext("/id", 4, 5), 0, "a", ""); err != nil {
		t.Fatalf("recordIdentityFields(ID) error = %v", err)
	}
	err := evaluation.checkIDRefs(identityTestPaths, func(err error) error {
		t.Fatalf("checkIDRefs reported resolved ref: %v", err)
		return nil
	})

	if err != nil {
		t.Fatalf("checkIDRefs() error = %v", err)
	}
}

func TestIdentityStateReportsMissingIDREFAtOriginalLocation(t *testing.T) {
	t.Parallel()

	evaluation := identityEvaluation{limits: testIdentityLimits}
	if err := evaluation.recordIdentityFields(identityTestContext("/ref", 2, 3), 0, "", "missing"); err != nil {
		t.Fatalf("recordIdentityFields(IDREF) error = %v", err)
	}
	var got error
	err := evaluation.checkIDRefs(identityTestPaths, func(err error) error {
		got = err
		return nil
	})

	if err != nil {
		t.Fatalf("checkIDRefs() error = %v", err)
	}
	expectXSDCode(t, got, xsderrors.CodeValidationType)
	expectXSDMessage(t, got, `IDREF "missing" does not match any xs:ID value in the document`)
	expectXSDLocation(t, got, "/ref", 2, 3)
}

func TestIdentityStateUsesXMLWhitespaceFields(t *testing.T) {
	t.Parallel()

	evaluation := identityEvaluation{limits: testIdentityLimits}
	if err := evaluation.recordIdentityFields(identityTestContext("/ids", 2, 3), 0, "a\tb\nc", ""); err != nil {
		t.Fatalf("recordIdentityFields(IDs) error = %v", err)
	}
	if len(evaluation.ids) != 3 {
		t.Fatalf("ids = %d, want 3", len(evaluation.ids))
	}
	if err := evaluation.recordIdentityFields(identityTestContext("/refs", 4, 5), 0, "", "a\u00a0b"); err != nil {
		t.Fatalf("recordIdentityFields(IDRefs) error = %v", err)
	}
	var got error
	if err := evaluation.checkIDRefs(identityTestPaths, func(err error) error {
		got = err
		return nil
	}); err != nil {
		t.Fatalf("checkIDRefs() error = %v", err)
	}
	expectXSDMessage(t, got, `IDREF "a\u00a0b" does not match any xs:ID value in the document`)
}

func TestValueIdentityKey(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		typeName  string
		lexical   string
		needs     value.Needs
		want      string
		wantValid bool
	}{
		{
			name:      "string identity projection",
			typeName:  "string",
			lexical:   "precomputed",
			needs:     value.NeedIdentity,
			want:      "\x00\x1eprecomputed",
			wantValid: true,
		},
		{
			name:      "boolean identity projection",
			typeName:  "boolean",
			lexical:   "1",
			needs:     value.NeedIdentity,
			want:      "\x01\x1etrue",
			wantValid: true,
		},
		{
			name:      "identity omitted",
			typeName:  "string",
			lexical:   "text",
			needs:     0,
			wantValid: false,
		},
		{
			name:      "zero value",
			wantValid: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var candidate value.Value
			if tt.typeName != "" {
				candidate = identityValueForTest(t, tt.typeName, tt.lexical, tt.needs)
			}
			got, ok := simpleValueIdentityKey(candidate)
			if ok != tt.wantValid {
				t.Fatalf("simpleValueIdentityKey() ok = %v, want %v", ok, tt.wantValid)
			}
			if got != tt.want {
				t.Fatalf("simpleValueIdentityKey() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIdentityStateLimitFailuresDoNotAppendOrInsert(t *testing.T) {
	t.Parallel()

	evaluation := identityEvaluation{limits: identityLimits{Entries: 1, TupleBytes: defaultMaxIdentityTupleBytes}}
	if err := evaluation.recordIdentityFields(identityTestContext("/id", 2, 3), 0, "a", ""); err != nil {
		t.Fatalf("recordIdentityFields(ID) error = %v", err)
	}
	err := evaluation.recordIdentityFields(identityTestContext("/ref", 4, 5), 0, "", "b")
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)
	if len(evaluation.idrefs) != 0 {
		t.Fatalf("idrefs = %d, want 0 after failed reserve", len(evaluation.idrefs))
	}
	if evaluation.entries != 1 {
		t.Fatalf("entries = %d, want 1", evaluation.entries)
	}
	if len(evaluation.fieldStaging.ids) != 0 || len(evaluation.fieldStaging.values) != 0 {
		t.Fatalf("entry limit retained staging: %+v", evaluation.fieldStaging)
	}

	tooLong := identityEvaluation{limits: identityLimits{Entries: defaultMaxIdentityEntries, TupleBytes: 3}}
	err = tooLong.recordIdentityFields(identityTestContext("/ref", 2, 3), 0, "", "a abcd")
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)
	if len(tooLong.idrefs) != 0 || tooLong.entries != 0 {
		t.Fatalf("tuple limit mutated state: idrefs=%d entries=%d", len(tooLong.idrefs), tooLong.entries)
	}
	if len(tooLong.fieldStaging.ids) != 0 || len(tooLong.fieldStaging.values) != 0 {
		t.Fatalf("tuple limit retained staging: %+v", tooLong.fieldStaging)
	}
}

func TestIdentityStateResetClearsAndDropsOversizedState(t *testing.T) {
	t.Parallel()

	constraints := scopeIdentityConstraintsForTest(t, 1)
	state := identityState{
		ids: map[string]retainedPath{"a": explicitRetainedPath("/id")},
		idrefs: append(make([]identityRef, 0, 2),
			identityRef{Value: "a"},
		),
		fieldStaging: identityFieldStaging{
			ids:    map[string]struct{}{"a": {}},
			values: append(make([]string, 0, 2), "a"),
		},
		scopes: append(make([]identityScope, 0, 2),
			identityScope{
				tables: map[schema.IdentityConstraintID]map[string]identityTableEntry{
					1: {"a": {path: explicitRetainedPath("/id")}},
				},
				constraints: constraints,
				refs:        []identityTupleRef{{key: "a"}},
			},
		),
		selections: append(make([]identitySelection, 0, 2),
			identitySelection{fieldStart: 0, fieldLen: 1},
		),
		fieldValues: append(make([]identityFieldValue, 0, 2),
			identityFieldValue{value: "a", state: identityFieldPresent},
		),
		matches: append(make([]identityFieldMatch, 0, 2),
			identityFieldMatch{Selection: 1, Field: 2},
		),
		entries:    3,
		nextNodeID: 4,
	}
	state = state.recycled()
	if state.ids == nil {
		t.Fatalf("Reset() dropped bounded ID map")
	}
	if len(state.ids) != 0 ||
		len(state.idrefs) != 0 ||
		len(state.fieldStaging.ids) != 0 ||
		len(state.fieldStaging.values) != 0 ||
		len(state.scopes) != 0 ||
		len(state.selections) != 0 ||
		len(state.fieldValues) != 0 ||
		len(state.matches) != 0 ||
		state.entries != 0 ||
		state.nextNodeID != 0 {
		t.Fatalf(
			"Reset() retained state: ids=%d idrefs=%d staged_ids=%d staged_values=%d scopes=%d selections=%d fields=%d matches=%d entries=%d nextNodeID=%d",
			len(state.ids),
			len(state.idrefs),
			len(state.fieldStaging.ids),
			len(state.fieldStaging.values),
			len(state.scopes),
			len(state.selections),
			len(state.fieldValues),
			len(state.matches),
			state.entries,
			state.nextNodeID,
		)
	}
	if got := state.scopes[:cap(state.scopes)][0]; got.tables != nil || got.constraints.Len() != 0 || got.refs != nil {
		t.Fatalf("Reset() retained scoped identity references: %+v", got)
	}
	if got := state.fieldValues[:cap(state.fieldValues)][0]; got.state != identityFieldAbsent || got.value != "" {
		t.Fatalf("Reset() retained field value: %+v", got)
	}
	if got := state.fieldStaging.values[:cap(state.fieldStaging.values)][0]; got != "" {
		t.Fatalf("Reset() retained staged identity value %q", got)
	}

	const oversized = maxRetainedSliceCap + 1
	state.ids = make(map[string]retainedPath, maxRetainedMapLen+1)
	stagedIDs := make(map[string]struct{}, maxRetainedMapLen+1)
	for i := range maxRetainedMapLen + 1 {
		id := strconv.Itoa(i)
		state.ids[id] = explicitRetainedPath("/a")
		stagedIDs[id] = struct{}{}
	}
	state.idrefs = append(make([]identityRef, 0, oversized), identityRef{Value: "a"})
	state.fieldStaging = identityFieldStaging{
		ids:    stagedIDs,
		values: append(make([]string, 0, oversized), "a"),
	}
	state.scopes = append(make([]identityScope, 0, oversized), identityScope{})
	state.selections = append(make([]identitySelection, 0, oversized), identitySelection{})
	state.fieldValues = append(make([]identityFieldValue, 0, oversized), identityFieldValue{})
	state.matches = append(make([]identityFieldMatch, 0, oversized), identityFieldMatch{})
	state.entries = 2
	state.nextNodeID = 5
	state = state.recycled()
	if state.ids != nil ||
		state.idrefs != nil ||
		state.fieldStaging.ids != nil ||
		state.fieldStaging.values != nil ||
		state.scopes != nil ||
		state.selections != nil ||
		state.fieldValues != nil ||
		state.matches != nil ||
		state.entries != 0 ||
		state.nextNodeID != 0 {
		t.Fatalf(
			"Reset() retained oversized state: ids=%v idrefs=%v staged_ids=%v staged_values=%v scopes=%v selections=%v fields=%v matches=%v entries=%d nextNodeID=%d",
			state.ids,
			state.idrefs,
			state.fieldStaging.ids,
			state.fieldStaging.values,
			state.scopes,
			state.selections,
			state.fieldValues,
			state.matches,
			state.entries,
			state.nextNodeID,
		)
	}
}

func TestIdentityStateStartScopeEnforcesLimit(t *testing.T) {
	t.Parallel()

	var state identityState
	const id schema.IdentityConstraintID = 1
	constraints := scopeIdentityConstraintsForTest(t, id)
	ctx := identityTestContext("/root", 2, 3)
	if err := state.startScope(ctx, constraints, 1, 1); err != nil {
		t.Fatalf("startScope(first) error = %v", err)
	}
	err := state.startScope(ctx, constraints, 2, 1)
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)
	expectXSDMessage(t, err, "identity scope limit exceeded: 2 exceeds MaxIdentityScopes=1")
	if len(state.scopes) != 1 {
		t.Fatalf("scopes = %d, want 1", len(state.scopes))
	}
}

func TestIdentityStateCaptureFieldsRejectsInvalidAndDuplicateMatches(t *testing.T) {
	t.Parallel()

	var state identityState
	const id schema.IdentityConstraintID = 1
	startIdentityScope(t, &state, []schema.IdentityConstraintID{id}, 1, "/root")
	state.startSelectionForTest(identityTestContext("/row", 4, 5), 0, 2, id, 1)

	err := state.captureFields(identityTestContext("/row/id", 6, 7), emptySchemaForTest(), []identityFieldMatch{{Selection: 1, Field: 0}}, identityFieldValue{value: "a", state: identityFieldPresent})
	expectXSDCode(t, err, xsderrors.CodeInternalInvariant)

	err = state.captureFields(identityTestContext("/row/id", 6, 7), emptySchemaForTest(), []identityFieldMatch{{Selection: 0, Field: 0}}, identityFieldValue{value: "a", state: identityFieldPresent})
	if err != nil {
		t.Fatalf("captureFields(first) error = %v", err)
	}
	err = state.captureFields(identityTestContext("/row", 8, 9), emptySchemaForTest(), []identityFieldMatch{{Selection: 0, Field: 0}}, identityFieldValue{value: "b", state: identityFieldPresent})
	expectXSDCode(t, err, xsderrors.CodeValidationIdentity)
	expectXSDMessage(t, err, "identity constraint, field 1: selects multiple nodes; at most one is allowed")
	expectXSDLocation(t, err, "/row", 8, 9)
	if state.fieldValues[0].state != identityFieldInvalid {
		t.Fatal("duplicate field match did not invalidate field")
	}
	if !state.scopes[0].invalid {
		t.Fatal("duplicate field match did not invalidate its owning scope")
	}
	if err := state.finishSelectionWithConstraint(identityTestContext("/row", 10, 11), emptySchemaForTest(),
		schema.IdentityUnique,
		unreadReferForTest,
		state.selections[0],
		testIdentityLimits,
	); err != nil {
		t.Fatalf("finishSelectionWithInfo(invalid duplicate) error = %v", err)
	}
	if state.scopes[0].tables != nil {
		t.Fatal("invalid duplicate field published an identity tuple")
	}
}

// unreadReferForTest is the refer of a key or unique constraint, which
// finishSelectionWithConstraint reads for a keyref only.
const unreadReferForTest schema.IdentityConstraintID = 0

func TestIdentityStateCompleteRowOfUnknownKindIsAnInternalInvariant(t *testing.T) {
	t.Parallel()

	var state identityState
	const id schema.IdentityConstraintID = 1
	startIdentityScope(t, &state, []schema.IdentityConstraintID{id}, 1, "/root")
	state.startSelectionForTest(identityTestContext("/root/item", 4, 5), 0, 2, id, 1)
	captureIdentityField(t, &state, 0, "a")

	err := state.finishSelectionWithConstraint(identityTestContext("/root/item", 6, 7), emptySchemaForTest(),
		schema.IdentityKeyRef+1,
		unreadReferForTest,
		state.selections[0],
		testIdentityLimits,
	)
	expectXSDCode(t, err, xsderrors.CodeInternalInvariant)
	if state.entries != 0 || state.scopes[0].tables != nil || state.scopes[0].refs != nil {
		t.Fatalf("row of unknown kind stored: entries=%d tables=%v refs=%v", state.entries, state.scopes[0].tables, state.scopes[0].refs)
	}
}

func TestIdentityStateRejectFieldsWithoutSimpleValueInvalidatesField(t *testing.T) {
	t.Parallel()

	var state identityState
	const id schema.IdentityConstraintID = 1
	startIdentityScope(t, &state, []schema.IdentityConstraintID{id}, 1, "/root")
	state.startSelectionForTest(identityTestContext("/root/item", 4, 5), 0, 2, id, 1)

	err := state.rejectFieldsWithoutSimpleValue(identityTestContext("/root/item", 6, 7), emptySchemaForTest(),
		[]identityFieldMatch{{Selection: 0, Field: 0}},
	)
	expectXSDCode(t, err, xsderrors.CodeValidationIdentity)
	expectXSDMessage(t, err, "identity constraint, field 1: selects a node without a simple value")
	expectXSDLocation(t, err, "/root/item", 6, 7)
	if state.fieldValues[0].state != identityFieldInvalid {
		t.Fatal("field not invalid after rejected field node")
	}
	if !state.scopes[0].invalid {
		t.Fatal("rejected field node did not invalidate its owning scope")
	}
	if err := state.finishSelectionWithConstraint(identityTestContext("/root/item", 8, 9), emptySchemaForTest(),
		schema.IdentityKey,
		unreadReferForTest,
		state.selections[0],
		testIdentityLimits,
	); err != nil {
		t.Fatalf("finishSelectionWithInfo(invalid key field) error = %v", err)
	}
}

func TestEndIdentityCapture(t *testing.T) {
	t.Parallel()

	const elem schema.ElementID = 1
	tests := []struct {
		name string
		end  identityElementEnd
		want endIdentityCaptureAction
	}{
		{
			name: "simple content already captured",
			end:  identityElementEnd{Element: elem, Nilled: true, ContentCaptured: true},
			want: endIdentityCaptureNone,
		},
		{
			name: "nilled declared element with simple content",
			end:  identityElementEnd{Element: elem, Nilled: true, SimpleContent: true},
			want: endIdentityCaptureNilledElement,
		},
		{
			name: "nilled declared element with complex content",
			end:  identityElementEnd{Element: elem, Nilled: true},
			want: endIdentityCaptureComplexElement,
		},
		{
			name: "nilled undeclared element without simple content",
			end:  identityElementEnd{Element: schema.NoElement, Nilled: true},
			want: endIdentityCaptureComplexElement,
		},
		{
			name: "complex element",
			end:  identityElementEnd{Element: elem},
			want: endIdentityCaptureComplexElement,
		},
		{
			name: "simple element without captured field",
			end:  identityElementEnd{Element: elem, SimpleContent: true},
			want: endIdentityCaptureNone,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := endIdentityCapture(tt.end)
			if got != tt.want {
				t.Fatalf("endIdentityCapture() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIdentityStateFinishSelectionsReportsMissingKeyField(t *testing.T) {
	t.Parallel()

	var state identityState
	const keyID schema.IdentityConstraintID = 1
	startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 1, "/root")
	state.startSelectionForTest(identityTestContext("/row", 4, 5), 0, 2, keyID, 1)

	var got error
	err := finishSelectionsForTest(identityTestContext("/row", 6, 7), &state, identityInfo(map[schema.IdentityConstraintID]identityConstraintInfoForTest{
		keyID: {Kind: schema.IdentityKey},
	}), 2, func(err error) error {
		got = err
		return nil
	})
	if err != nil {
		t.Fatalf("FinishSelections() error = %v", err)
	}
	expectXSDCode(t, got, xsderrors.CodeValidationIdentity)
	expectXSDMessage(t, got, "identity constraint, field 1: a key requires a value, but the selected node is absent or nilled")
	expectXSDLocation(t, got, "/row", 6, 7)
	if len(state.selections) != 0 || len(state.fieldValues) != 0 {
		t.Fatalf("unfinished selection state: selections=%d fields=%d", len(state.selections), len(state.fieldValues))
	}
}

func TestIdentityStateFinishSelectionsRejectsDuplicateKeyWithoutSecondReserve(t *testing.T) {
	t.Parallel()

	var state identityState
	const keyID schema.IdentityConstraintID = 1
	startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 1, "/root")
	info := identityInfo(map[schema.IdentityConstraintID]identityConstraintInfoForTest{
		keyID: {Kind: schema.IdentityKey},
	})
	state.startSelectionForTest(identityTestContext("/first", 4, 5), 0, 2, keyID, 1)
	captureIdentityField(t, &state, 0, "a")
	if err := finishSelectionsForTest(identityTestContext("/first", 4, 5), &state, info, 2, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections(first) error = %v", err)
	}

	state.startSelectionForTest(identityTestContext("/second", 6, 7), 0, 2, keyID, 1)
	captureIdentityField(t, &state, 0, "a")

	var got error
	err := finishSelectionsForTest(identityTestContext("/second", 8, 9), &state, info, 2, func(err error) error {
		got = err
		return nil
	})
	if err != nil {
		t.Fatalf("FinishSelections() error = %v", err)
	}
	expectXSDCode(t, got, xsderrors.CodeValidationIdentity)
	expectXSDMessage(t, got, "duplicate value for identity constraint; first seen at /first")
	expectXSDLocation(t, got, "/second", 8, 9)
	if state.entries != 1 {
		t.Fatalf("entries = %d, want 1", state.entries)
	}
}

func TestIdentityStateCloseScopesResolvesKeyRefWithinScope(t *testing.T) {
	t.Parallel()

	var state identityState
	const (
		keyID schema.IdentityConstraintID = 1
		refID schema.IdentityConstraintID = 2
	)
	info := identityInfo(map[schema.IdentityConstraintID]identityConstraintInfoForTest{
		keyID: {Kind: schema.IdentityKey},
		refID: {Kind: schema.IdentityKeyRef, Refer: keyID},
	})
	startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID, refID}, 1, "/root")
	state.startSelectionForTest(identityTestContext("/key", 4, 5), 0, 2, keyID, 1)
	state.startSelectionForTest(identityTestContext("/ref", 6, 7), 0, 2, refID, 1)
	captureIdentityField(t, &state, 0, "a")
	captureIdentityField(t, &state, 1, "a")
	if err := finishSelectionsForTest(identityTestContext("/root", 8, 9), &state, info, 2, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections() error = %v", err)
	}
	invalid, err := closeIdentityScopesForTest(&state, 1, failIdentityReport(t))
	if err != nil {
		t.Fatalf("closeScopes() error = %v", err)
	}
	if invalid {
		t.Fatal("closeScopes() invalid = true for resolved constraints")
	}
}

func TestIdentityStateCloseScopesReportsUnresolvedKeyRef(t *testing.T) {
	t.Parallel()

	var state identityState
	const (
		keyID schema.IdentityConstraintID = 1
		refID schema.IdentityConstraintID = 2
	)
	startIdentityScope(t, &state, []schema.IdentityConstraintID{refID}, 1, "/root")
	state.startSelectionForTest(identityTestContext("/ref", 4, 5), 0, 2, refID, 1)
	captureIdentityField(t, &state, 0, "missing")
	if err := finishSelectionsForTest(identityTestContext("/ref", 6, 7), &state, identityInfo(map[schema.IdentityConstraintID]identityConstraintInfoForTest{
		refID: {Kind: schema.IdentityKeyRef, Refer: keyID},
	}), 2, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections() error = %v", err)
	}

	var got error
	invalid, err := closeIdentityScopesForTest(&state, 1, func(err error) error {
		got = err
		return nil
	})
	if err != nil {
		t.Fatalf("closeScopes() error = %v", err)
	}
	if !invalid {
		t.Fatal("closeScopes() invalid = false, want true")
	}
	expectXSDCode(t, got, xsderrors.CodeValidationIdentity)
	expectXSDMessage(t, got, "keyref value does not match any value of referenced identity constraint")
	expectXSDLocation(t, got, "/ref", 4, 5)
}

func TestIdentityStateMergedChildKeyConflictKeepsParentKeyRefUnresolved(t *testing.T) {
	t.Parallel()

	var state identityState
	const (
		keyID schema.IdentityConstraintID = 1
		refID schema.IdentityConstraintID = 2
	)
	info := identityInfo(map[schema.IdentityConstraintID]identityConstraintInfoForTest{
		keyID: {Kind: schema.IdentityKey},
		refID: {Kind: schema.IdentityKeyRef, Refer: keyID},
	})
	startIdentityScope(t, &state, []schema.IdentityConstraintID{refID}, 1, "/root")

	startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 2, "/root/a")
	state.startSelectionForTest(identityTestContext("/root/a/id", 4, 5), 1, 3, keyID, 1)
	captureIdentityField(t, &state, 0, "x")
	if err := finishSelectionsForTest(identityTestContext("/root/a", 6, 7), &state, info, 3, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections(first child) error = %v", err)
	}
	if _, err := closeIdentityScopesForTest(&state, 2, failIdentityReport(t)); err != nil {
		t.Fatalf("closeScopes(first child) error = %v", err)
	}

	startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 2, "/root/b")
	state.startSelectionForTest(identityTestContext("/root/b/id", 8, 9), 1, 3, keyID, 1)
	captureIdentityField(t, &state, 0, "x")
	if err := finishSelectionsForTest(identityTestContext("/root/b", 10, 11), &state, info, 3, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections(second child) error = %v", err)
	}
	if _, err := closeIdentityScopesForTest(&state, 2, failIdentityReport(t)); err != nil {
		t.Fatalf("closeScopes(second child) error = %v", err)
	}

	state.startSelectionForTest(identityTestContext("/root/ref", 12, 13), 0, 3, refID, 1)
	captureIdentityField(t, &state, 0, "x")
	if err := finishSelectionsForTest(identityTestContext("/root/ref", 14, 15), &state, info, 3, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections(ref) error = %v", err)
	}

	var got error
	if _, err := closeIdentityScopesForTest(&state, 1, func(err error) error {
		got = err
		return nil
	}); err != nil {
		t.Fatalf("closeScopes(parent) error = %v", err)
	}
	expectXSDCode(t, got, xsderrors.CodeValidationIdentity)
	expectXSDMessage(t, got, "keyref value does not match any value of referenced identity constraint")
	expectXSDLocation(t, got, "/root/ref", 12, 13)
}

func TestIdentityTableLocalEntryWinsPropagatedChildInEitherCompletionOrder(t *testing.T) {
	t.Parallel()

	const keyID schema.IdentityConstraintID = 1

	t.Run("local before child", func(t *testing.T) {
		t.Parallel()

		var state identityState
		startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 1, "/root")
		startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 2, "/root/root")
		parentDepth := state.scopes[0].depth
		childDepth := state.scopes[1].depth
		state.scopes[0].tables = map[schema.IdentityConstraintID]map[string]identityTableEntry{
			keyID: {"x": {path: explicitRetainedPath("/root"), node: 1, originDepth: parentDepth}},
		}
		state.scopes[1].tables = map[schema.IdentityConstraintID]map[string]identityTableEntry{
			keyID: {"x": {path: explicitRetainedPath("/root/root"), node: 2, originDepth: childDepth}},
		}

		if _, err := closeIdentityScopesForTest(&state, 2, failIdentityReport(t)); err != nil {
			t.Fatal(err)
		}
		got := state.scopes[0].tables[keyID]["x"]
		if got.originDepth != parentDepth || got.node != 1 || got.conflict {
			t.Fatalf("merged local entry = %+v, want parent origin depth/node and no conflict", got)
		}
	})

	t.Run("child before local", func(t *testing.T) {
		t.Parallel()

		var state identityState
		startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 1, "/root")
		startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 2, "/root/root")
		parentDepth := state.scopes[0].depth
		childDepth := state.scopes[1].depth
		state.scopes[1].tables = map[schema.IdentityConstraintID]map[string]identityTableEntry{
			keyID: {"x": {path: explicitRetainedPath("/root/root"), node: 2, originDepth: childDepth}},
		}
		state.entries = 1
		if _, err := closeIdentityScopesForTest(&state, 2, failIdentityReport(t)); err != nil {
			t.Fatal(err)
		}

		err := state.publishIdentityKey(identityTestContext("/root", 2, 3), emptySchemaForTest(),
			&state.scopes[0],
			identitySelection{constraint: keyID, depth: 1, node: 1},
			"x",
			testIdentityLimits,
		)
		if err != nil {
			t.Fatalf("publishIdentityKey() error = %v", err)
		}
		got := state.scopes[0].tables[keyID]["x"]
		if got.originDepth != parentDepth || got.node != 1 || got.conflict {
			t.Fatalf("published local entry = %+v, want parent origin depth/node and no conflict", got)
		}
		if state.entries != 1 {
			t.Fatalf("entries = %d, want 1: the local row replaces the inherited one", state.entries)
		}
	})
}

func TestMergeIdentityTableUsesLargerMapWithoutChangingParentPrecedence(t *testing.T) {
	t.Parallel()
	const (
		parentDepth = 1
		childDepth  = 2
	)
	parentEntry := identityTableEntry{path: explicitRetainedPath("/parent"), node: 1, originDepth: parentDepth}
	parent := map[string]identityTableEntry{
		"same": parentEntry,
	}
	child := map[string]identityTableEntry{
		"same":   {path: explicitRetainedPath("/child"), node: 1, originDepth: childDepth},
		"other1": {path: explicitRetainedPath("/child/1"), node: 2, originDepth: childDepth},
		"other2": {path: explicitRetainedPath("/child/2"), node: 3, originDepth: childDepth},
	}
	merged, _ := mergeIdentityTable(parent, child, parentDepth)
	if got := merged["same"]; got != parentEntry {
		t.Fatalf("same-node entry = %+v, want parent entry", got)
	}
	if len(merged) != 3 {
		t.Fatalf("merged table len = %d, want 3", len(merged))
	}

	parentEntry = identityTableEntry{path: explicitRetainedPath("/parent"), node: 1, originDepth: childDepth}
	conflict, _ := mergeIdentityTable(
		map[string]identityTableEntry{"same": parentEntry},
		map[string]identityTableEntry{
			"same":   {path: explicitRetainedPath("/child"), node: 2, originDepth: childDepth},
			"other1": {node: 3, originDepth: childDepth},
			"other2": {node: 4, originDepth: childDepth},
		},
		parentDepth,
	)
	parentEntry.conflict = true
	if got := conflict["same"]; got != parentEntry {
		t.Fatalf("conflict entry = %+v, want parent location and node", got)
	}
}

func TestIdentityStateMergedChildKeyConflictUsesSelectedNodeNotPath(t *testing.T) {
	t.Parallel()

	var state identityState
	const (
		keyID schema.IdentityConstraintID = 1
		refID schema.IdentityConstraintID = 2
	)
	info := identityInfo(map[schema.IdentityConstraintID]identityConstraintInfoForTest{
		keyID: {Kind: schema.IdentityKey},
		refID: {Kind: schema.IdentityKeyRef, Refer: keyID},
	})
	startIdentityScope(t, &state, []schema.IdentityConstraintID{refID}, 1, "/root")

	startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 2, "/root/group")
	state.startSelectionForTest(identityTestContext("/root/group/id", 4, 5), 1, 3, keyID, 1)
	captureIdentityField(t, &state, 0, "x")
	if err := finishSelectionsForTest(identityTestContext("/root/group", 6, 7), &state, info, 3, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections(first child) error = %v", err)
	}
	if _, err := closeIdentityScopesForTest(&state, 2, failIdentityReport(t)); err != nil {
		t.Fatalf("closeScopes(first child) error = %v", err)
	}

	startIdentityScope(t, &state, []schema.IdentityConstraintID{keyID}, 2, "/root/group")
	state.startSelectionForTest(identityTestContext("/root/group/id", 8, 9), 1, 3, keyID, 1)
	captureIdentityField(t, &state, 0, "x")
	if err := finishSelectionsForTest(identityTestContext("/root/group", 10, 11), &state, info, 3, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections(second child) error = %v", err)
	}
	if _, err := closeIdentityScopesForTest(&state, 2, failIdentityReport(t)); err != nil {
		t.Fatalf("closeScopes(second child) error = %v", err)
	}

	state.startSelectionForTest(identityTestContext("/root/ref", 12, 13), 0, 3, refID, 1)
	captureIdentityField(t, &state, 0, "x")
	if err := finishSelectionsForTest(identityTestContext("/root/ref", 14, 15), &state, info, 3, failIdentityReport(t)); err != nil {
		t.Fatalf("FinishSelections(ref) error = %v", err)
	}

	var got error
	if _, err := closeIdentityScopesForTest(&state, 1, func(err error) error {
		got = err
		return nil
	}); err != nil {
		t.Fatalf("closeScopes(parent) error = %v", err)
	}
	expectXSDCode(t, got, xsderrors.CodeValidationIdentity)
	expectXSDMessage(t, got, "keyref value does not match any value of referenced identity constraint")
	expectXSDLocation(t, got, "/root/ref", 12, 13)
}

type identityConstraintInfoForTest struct {
	Kind  schema.IdentityKind
	Refer schema.IdentityConstraintID
}

type identityInfoRuntime map[schema.IdentityConstraintID]identityConstraintInfoForTest

func identityInfo(in map[schema.IdentityConstraintID]identityConstraintInfoForTest) identityInfoRuntime {
	return identityInfoRuntime(in)
}

func finishSelectionsForTest(
	ctx startContext, s *identityState,
	infoByID identityInfoRuntime,
	depth int,
	report func(error) error,
) error {
	if s == nil || len(s.selections) == 0 {
		return nil
	}
	orig := s.selections
	dst := s.selections[:0]
	for i := range s.selections {
		sel := s.selections[i]
		if sel.depth != depth {
			dst = append(dst, sel)
			continue
		}
		info, ok := infoByID[sel.constraint]
		if !ok {
			return xsderrors.InternalInvariant("identity constraint metadata is invalid", nil)
		}
		if err := s.finishSelectionWithConstraint(ctx, emptySchemaForTest(), info.Kind, info.Refer, sel, testIdentityLimits); err != nil {
			clear(s.selectionFields(sel))
			if recoverErr := report(err); recoverErr != nil {
				dst = append(dst, orig[i+1:]...)
				clear(orig[len(dst):])
				s.selections = dst
				s.truncateFieldValues()
				return recoverErr
			}
			continue
		}
		clear(s.selectionFields(sel))
	}
	clear(orig[len(dst):])
	s.selections = dst
	s.truncateFieldValues()
	return nil
}

// closeIdentityScopesForTest closes the scopes at depth as if the root
// declared a keyref to every constraint, so a scope below the root hands its
// tables to its parent.
func closeIdentityScopesForTest(s *identityState, depth int, report func(error) error) (bool, error) {
	evaluation := identityEvaluation{rt: emptySchemaForTest(), identityState: *s}
	if depth > 1 {
		for _, scope := range evaluation.scopes {
			for id := range scope.tables {
				evaluation.activities[evaluation.constraintActivity(id)].referringScopes = 1
			}
		}
	}
	invalid, err := evaluation.closeScopes(depth, identityTestPaths, report)
	*s = evaluation.identityState
	return invalid, err
}

func startIdentityScope(t *testing.T, state *identityState, constraints []schema.IdentityConstraintID, depth int, path string) {
	t.Helper()
	err := state.startScope(identityTestContext(path, 0, 0), scopeIdentityConstraintsForTest(t, constraints...), depth, defaultMaxIdentityScopes)
	if err != nil {
		t.Fatalf("startScope(depth=%d) error = %v", depth, err)
	}
}

// scopeIdentityConstraintsForTest returns the constraints a compiled schema
// attaches to its scope element, which declares ids; ids must ascend without
// gaps, because the compiler numbers constraints in document order and the
// preceding filler elements take the lower IDs.
func scopeIdentityConstraintsForTest(tb testing.TB, ids ...schema.IdentityConstraintID) schema.IdentityConstraintIDs {
	tb.Helper()
	if len(ids) == 0 {
		tb.Fatal("scope needs at least one identity constraint")
	}
	unique := func(id int) string {
		return `<xs:unique name="u` + strconv.Itoa(id) + `"><xs:selector xpath="."/><xs:field xpath="."/></xs:unique>`
	}
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for id := range int(ids[0]) {
		b.WriteString(`<xs:element name="filler` + strconv.Itoa(id) + `" type="xs:string">` + unique(id) + `</xs:element>`)
	}
	b.WriteString(`<xs:element name="scope" type="xs:string">`)
	for index, id := range ids {
		if id != ids[0]+schema.IdentityConstraintID(index) {
			tb.Fatalf("scope identity constraints %v do not ascend without gaps", ids)
		}
		b.WriteString(unique(int(id)))
	}
	b.WriteString(`</xs:element></xs:schema>`)
	rt, err := compileSources([]source.Source{source.Bytes("scope.xsd", []byte(b.String()))})
	if err != nil {
		tb.Fatalf("compile scope schema: %v", err)
	}
	element, ok := rt.GlobalElement(rt.ResolveName("", "scope"))
	if !ok {
		tb.Fatal("scope element is missing")
	}
	constraints, ok := rt.ElementIdentityConstraints(element)
	if !ok || constraints.Len() != len(ids) {
		tb.Fatalf("scope constraints = %d, %v; want %v", constraints.Len(), ok, ids)
	}
	for index, want := range ids {
		if got, _ := constraints.At(index); got != want {
			tb.Fatalf("scope constraint %d = %d, want %d", index, got, want)
		}
	}
	return constraints
}

func captureIdentityField(t *testing.T, state *identityState, selection int, lexical string) {
	t.Helper()
	err := state.captureFields(identityTestContext("/field", 1, 1), emptySchemaForTest(), []identityFieldMatch{{Selection: selection, Field: 0}}, identityFieldValue{value: lexical, state: identityFieldPresent})
	if err != nil {
		t.Fatalf("captureFields(selection=%d) error = %v", selection, err)
	}
}

func failIdentityReport(t *testing.T) func(error) error {
	t.Helper()
	return func(err error) error {
		t.Fatalf("unexpected identity error: %v", err)
		return nil
	}
}

func expectXSDLocation(t *testing.T, err error, path string, line, col int) {
	t.Helper()
	var x *xsderrors.Error
	if !errors.As(err, &x) {
		t.Fatalf("error = %v, want *xsderrors.Error", err)
	}
	if x.Path() != path || x.Line() != line || x.Column() != col {
		t.Fatalf("error location = %s %d:%d, want %s %d:%d", x.Path(), x.Line(), x.Column(), path, line, col)
	}
}
