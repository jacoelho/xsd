package schema

import "unsafe"

type identityFieldDispatchReadWithoutWidestRun struct {
	_ IdentityPathProgramRead
	_ int
	_ IdentityConstraintID
}

const widestRunBytes = unsafe.Sizeof(IdentityFieldDispatchRead{}) - unsafe.Sizeof(identityFieldDispatchReadWithoutWidestRun{})

// The cost the comment on IdentityFieldDispatchRead.widestRun states: none
// where a word is eight bytes, four bytes where it is four.
var _ = [1]struct{}{}[widestRunBytes-(8-unsafe.Sizeof(uintptr(0)))]
