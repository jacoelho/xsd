package value

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/jacoelho/xsd/internal/xsdregex"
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

func TestBuilderChargesAPatternReferenceItsDocumentedWeight(t *testing.T) {
	t.Parallel()
	if strconv.IntSize != 64 {
		t.Skip("docs/RESOURCE_LIMITS.md states the pattern reference size for 64-bit platforms")
	}
	pattern, err := xsdregex.Compile(strings.Repeat("a", 1000))
	if err != nil {
		t.Fatal(err)
	}
	// docs/RESOURCE_LIMITS.md: a type slot is 512 bytes, and a pattern facet
	// is 24 bytes for each group and 8 bytes for each pattern, whatever the
	// length of the pattern.
	const charge = uint64(512 + 24 + 8)
	complete := func(maxStorage uint64) error {
		b := NewBuilder(BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: maxStorage})
		id, err := b.Reserve()
		if err != nil {
			return err
		}
		return b.Complete(id, TypeSpec{
			Base: BuiltinType(PrimitiveString), ListItem: NoType,
			Facets: FacetSpec{Patterns: [][]*Pattern{{pattern}}},
		})
	}
	if err := complete(charge - 1); !errors.Is(err, ErrStorageLimit) {
		t.Fatalf("one pattern under %d bytes: error = %v, want ErrStorageLimit", charge, err)
	}
	if err := complete(charge); err != nil {
		t.Fatalf("one pattern at %d bytes: error = %v, want nil", charge, err)
	}
}
