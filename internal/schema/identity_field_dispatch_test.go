package schema

import (
	"fmt"
	"slices"
	"testing"
)

func TestForConstraintReturnsEveryCandidateOfTheConstraintAndNoOther(t *testing.T) {
	t.Parallel()

	for _, constraints := range [][]IdentityConstraintID{
		{0, 0, 1, 1, 2, 2},
		{3, 3, 4, 4, 5, 5},
		{1, 2, 2, 2, 3},
		{0, 0, 0, 1, 4, 4, 4},
		{4, 6, 6, 6, 7, 7},
		{2, 2, 3, 5, 5, 5, 6},
		{0, 1, 5, 5, 5},
		{7},
	} {
		t.Run(fmt.Sprint(constraints), func(t *testing.T) {
			t.Parallel()
			reads := identityFieldDispatchReadsOf(constraints)
			last := constraints[len(constraints)-1]
			for constraint := range last + 3 {
				requireCandidatesOf(t, "the whole view", reads, constraints, constraint)
			}
			for _, viewed := range slices.Compact(slices.Clone(constraints)) {
				view := reads.ForConstraint(viewed)
				for constraint := range last + 3 {
					requireCandidatesOf(t, fmt.Sprintf("the view of constraint %d", viewed), view, constraints, constraint)
				}
			}
		})
	}
}

// identityFieldDispatchReadsOf returns the candidates of one name test, one
// for each entry of constraints, whose field is the index of its entry.
func identityFieldDispatchReadsOf(constraints []IdentityConstraintID) IdentityFieldDispatchReads {
	var widest, run uint32
	for index, constraint := range constraints {
		if index == 0 || constraints[index-1] != constraint {
			run = 0
		}
		run++
		widest = max(widest, run)
	}
	values := make([]IdentityFieldDispatchRead, len(constraints))
	for index, constraint := range constraints {
		values[index] = IdentityFieldDispatchRead{field: index, constraint: constraint, widestRun: widest}
	}
	return IdentityFieldDispatchReads{values: values}
}

func requireCandidatesOf(t *testing.T, view string, reads IdentityFieldDispatchReads, constraints []IdentityConstraintID, constraint IdentityConstraintID) {
	t.Helper()
	var want []int
	for index := range reads.Len() {
		candidate, _ := reads.At(index)
		if candidate.Constraint() == constraint {
			want = append(want, candidate.Field())
		}
	}
	got := reads.ForConstraint(constraint)
	var fields []int
	for index := range got.Len() {
		candidate, _ := got.At(index)
		fields = append(fields, candidate.Field())
	}
	if !slices.Equal(fields, want) {
		t.Fatalf("ForConstraint(%d) of %s of %v = fields %v, want %v", constraint, view, constraints, fields, want)
	}
}
