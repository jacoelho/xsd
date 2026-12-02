package schema

import "unsafe"

const wordBytes = unsafe.Sizeof(uintptr(0))

// The cost the comment on IdentityFieldDispatchRead.widestRun states: where a
// word is eight bytes the field starts at the fifth byte of one, the half the
// fields before it leave unused, and where a word is four it starts one.
var _ = [1]struct{}{}[unsafe.Offsetof(IdentityFieldDispatchRead{}.widestRun)%wordBytes-4%wordBytes]
