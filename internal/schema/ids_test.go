package schema

import (
	"errors"
	"math"
	"strconv"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestNextIDRejectsUnrepresentableRows(t *testing.T) {
	t.Parallel()

	if _, err := nextID[ElementID](0, "element declaration"); err != nil {
		t.Fatalf("nextID(0) error = %v", err)
	}
	rows := []int{-1}
	if strconv.IntSize > 32 {
		rows = append(rows, min(math.MaxInt, math.MaxUint32))
	}
	for _, n := range rows {
		id, err := nextID[ElementID](n, "element declaration")
		expectSchemaLimitDiagnostic(t, err, "element declaration limit exceeded")
		if id != NoElement {
			t.Errorf("nextID(%d) = %d, want the absent sentinel", n, id)
		}
	}
}

func TestCheckedUint32IndexDiagnostic(t *testing.T) {
	t.Parallel()

	id, err := checkedUint32Index(2, "index limit exceeded")
	if err != nil || id != 2 {
		t.Fatalf("CheckedUint32Index(2) = %d, %v, want 2, nil", id, err)
	}
	_, err = checkedUint32Index(-1, "index limit exceeded")
	expectSchemaLimitDiagnostic(t, err, "index limit exceeded")
}

func expectSchemaLimitDiagnostic(t *testing.T, err error, msg string) {
	t.Helper()

	x, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("error = %T %[1]v, want *xsderrors.Error", err)
	}
	if x.Category() != xsderrors.CategorySchema || x.Code() != xsderrors.CodeSchemaLimit || x.Message() != msg {
		t.Fatalf("diagnostic = (%s, %s, %q), want (%s, %s, %q)", x.Category(), x.Code(), x.Message(), xsderrors.CategorySchema, xsderrors.CodeSchemaLimit, msg)
	}
}

func TestCompileIDAllocationMatchesRuntimeIDs(t *testing.T) {
	t.Parallel()

	id, err := nextID[ElementID](3, "element declaration")
	if err != nil {
		t.Fatalf("NextElementID(3) error = %v", err)
	}
	if id != ElementID(3) {
		t.Fatalf("NextElementID(3) = %d, want 3", id)
	}
}
