package value

import (
	"errors"
	"strconv"
	"testing"
	"unsafe"
)

func TestFacetStorageWeightsCoverStructSizes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		weight uint64
		size   uintptr
	}{
		{"enumerationLiteral", enumerationLiteralBytes, unsafe.Sizeof(enumerationLiteral{})},
		{"typeDef", typeStorageBase, unsafe.Sizeof(typeDef{})},
	}
	for _, test := range tests {
		if test.weight < uint64(test.size) {
			t.Errorf("%s weight %d is below its element size %d", test.name, test.weight, test.size)
		}
	}
}

func TestBuilderChargesABoundItsDocumentedWeight(t *testing.T) {
	t.Parallel()
	if strconv.IntSize != 64 {
		t.Skip("docs/RESOURCE_LIMITS.md states the bound record size for 64-bit platforms")
	}
	// docs/RESOURCE_LIMITS.md: a type slot is 512 bytes, and a bound is its
	// 464-byte record plus twice its text.
	const charge = uint64(512 + 464 + 2*len("7"))
	complete := func(maxStorage uint64) error {
		b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: maxStorage})
		id, err := b.Reserve()
		if err != nil {
			return err
		}
		return CompleteText(b, id, decimalRestriction(BuiltinType(PrimitiveDecimal), FacetText{MinInclusive: decimalBound("7")}))
	}
	if err := complete(charge - 1); !errors.Is(err, ErrStorageLimit) {
		t.Fatalf("one bound under %d bytes: error = %v, want ErrStorageLimit", charge, err)
	}
	if err := complete(charge); err != nil {
		t.Fatalf("one bound at %d bytes: error = %v, want nil", charge, err)
	}
}
