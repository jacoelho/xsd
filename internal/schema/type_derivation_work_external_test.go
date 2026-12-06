package schema_test

import "testing"

// TestTypeDerivationWorkDoesNotReadAMemberList requires an xsi:type check to
// read no list whose length a schema sets: a union base is answered by one
// binary search over its members, which costs their logarithm.
func TestTypeDerivationWorkDoesNotReadAMemberList(t *testing.T) {
	t.Parallel()
	requireLoopFreeWork(t, "Schema.LookupTypeDerivation", "slices.BinarySearchFunc", "cmp.Compare")
}
