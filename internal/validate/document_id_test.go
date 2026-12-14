package validate

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestIdentityStateRecordIDREFSReusesStaging(t *testing.T) {
	for _, refs := range []int{1, 1000} {
		t.Run(strconv.Itoa(refs), func(t *testing.T) {
			evaluation := identityEvaluation{limits: identityLimits{
				entries:    defaultMaxIdentityEntries,
				tupleBytes: defaultMaxIdentityTupleBytes,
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
		{name: "entries", limits: identityLimits{entries: 1, tupleBytes: defaultMaxIdentityTupleBytes}, refs: "a b c", message: "identity entry limit exceeded: 2 exceeds MaxIdentityEntries=1", maxStaged: 1},
		{name: "tuple bytes", limits: identityLimits{entries: defaultMaxIdentityEntries, tupleBytes: 1}, refs: "aa bb", message: "identity tuple byte limit exceeded: 2 exceeds MaxIdentityTupleBytes=1", maxStaged: 0},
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

	batch := identityEvaluation{limits: identityLimits{entries: 1, tupleBytes: defaultMaxIdentityTupleBytes}}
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

func TestIdentityBatchRejectsNonAdjacentDuplicateBeforeCommit(t *testing.T) {
	t.Parallel()
	evaluation := identityEvaluation{limits: testIdentityLimits}
	ctx := identityTestContext("/batch", 2, 3)
	err := evaluation.recordIdentityFields(ctx, 0, "a b c a", "")
	expectXSDCode(t, err, xsderrors.CodeValidationType)
	expectXSDMessage(t, err, `duplicate ID "a"; first seen at /batch`)
	if err := evaluation.recordIdentityFields(ctx, 0, "a b c", "c b a"); err != nil {
		t.Fatal(err)
	}
	if evaluation.entries != 6 {
		t.Fatalf("got %d entries, want three IDs and three IDREFs", evaluation.entries)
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

func TestIdentityStateLimitFailuresDoNotAppendOrInsert(t *testing.T) {
	t.Parallel()

	evaluation := identityEvaluation{limits: identityLimits{entries: 1, tupleBytes: defaultMaxIdentityTupleBytes}}
	if err := evaluation.recordIdentityFields(identityTestContext("/id", 2, 3), 0, "a", ""); err != nil {
		t.Fatalf("recordIdentityFields(ID) error = %v", err)
	}
	err := evaluation.recordIdentityFields(identityTestContext("/ref", 4, 5), 0, "", "b")
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)
	if evaluation.idrefs.count() != 0 {
		t.Fatalf("idrefs = %d, want 0 after failed reserve", evaluation.idrefs.count())
	}
	if evaluation.entries != 1 {
		t.Fatalf("entries = %d, want 1", evaluation.entries)
	}
	if len(evaluation.fieldStaging.ids) != 0 || len(evaluation.fieldStaging.values) != 0 {
		t.Fatalf("entry limit retained staging: %+v", evaluation.fieldStaging)
	}

	tooLong := identityEvaluation{limits: identityLimits{entries: defaultMaxIdentityEntries, tupleBytes: 3}}
	err = tooLong.recordIdentityFields(identityTestContext("/ref", 2, 3), 0, "", "a abcd")
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)
	if tooLong.idrefs.count() != 0 || tooLong.entries != 0 {
		t.Fatalf("tuple limit mutated state: idrefs=%d entries=%d", tooLong.idrefs.count(), tooLong.entries)
	}
	if len(tooLong.fieldStaging.ids) != 0 || len(tooLong.fieldStaging.values) != 0 {
		t.Fatalf("tuple limit retained staging: %+v", tooLong.fieldStaging)
	}
}
