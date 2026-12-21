package validate

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestIdentityStateRecordIDREFSReusesStorage(t *testing.T) {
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

func TestIdentityStateLimitsStopWithinOneValue(t *testing.T) {
	tests := []struct {
		name    string
		message string
		limits  identityLimits
		refs    string
		stored  int
	}{
		{name: "entries", limits: identityLimits{entries: 1, tupleBytes: defaultMaxIdentityTupleBytes}, refs: "a b c", message: "identity entry limit exceeded: 2 exceeds MaxIdentityEntries=1", stored: 1},
		{name: "tuple bytes", limits: identityLimits{entries: defaultMaxIdentityEntries, tupleBytes: 1}, refs: "aa bb", message: "identity tuple byte limit exceeded: 2 exceeds MaxIdentityTupleBytes=1", stored: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			evaluation := identityEvaluation{limits: tt.limits}
			err := evaluation.recordIdentityFields(identityTestContext("/refs", 2, 3), 0, "", tt.refs)
			expectXSDCode(t, err, xsderrors.CodeValidationLimit)
			expectXSDMessage(t, err, tt.message)
			if got := evaluation.idrefs.count(); got != tt.stored {
				t.Fatalf("stored IDREFs = %d, want %d", got, tt.stored)
			}
		})
	}
}

func TestIdentityStateStoresADuplicateIDOnce(t *testing.T) {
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
	if got := identityTestPaths.retainedPathString(evaluation.ids["a"]); got != "/first" {
		t.Fatalf("ids[a] = %q, want /first", got)
	}

	batch := identityEvaluation{limits: identityLimits{entries: 1, tupleBytes: defaultMaxIdentityTupleBytes}}
	err = batch.recordIdentityFields(identityTestContext("/batch", 6, 7), 0, "a a", "")
	expectXSDCode(t, err, xsderrors.CodeValidationType)
	expectXSDMessage(t, err, `duplicate ID "a"; first seen at /batch`)
	if len(batch.ids) != 1 || batch.entries != 1 {
		t.Fatalf("ID repeated in one value: ids=%v entries=%d, want one of each", batch.ids, batch.entries)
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

func TestIdentityStateLimitFailuresStoreNothingOverTheLimit(t *testing.T) {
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

	tooLong := identityEvaluation{limits: identityLimits{entries: defaultMaxIdentityEntries, tupleBytes: 3}}
	err = tooLong.recordIdentityFields(identityTestContext("/ref", 2, 3), 0, "", "a abcd")
	expectXSDCode(t, err, xsderrors.CodeValidationLimit)
	if tooLong.idrefs.count() != 1 || tooLong.entries != 1 {
		t.Fatalf("tuple limit stored idrefs=%d entries=%d, want only the IDREF before it", tooLong.idrefs.count(), tooLong.entries)
	}
}
