package value_test

import (
	"testing"

	"github.com/jacoelho/xsd/internal/timeratio"
	"github.com/jacoelho/xsd/internal/value"
)

func TestRestrictionOfAUnionReadsNoMember(t *testing.T) {
	const members, restrictions = 200_000, 20_000
	// completing returns a workload that completes a union of the given
	// number of members and restrictions of it, and seals them.
	completing := func(members, restrictions int) func() {
		union := make([]value.TypeID, members)
		for i := range union {
			union[i] = []value.TypeID{value.BuiltinDecimal, value.BuiltinString}[i%2]
		}
		return func() {
			builder := value.NewBuilder(value.BuilderOptions{})
			complete := func(spec value.TypeSpec) value.TypeID {
				id, err := builder.Reserve()
				if err != nil {
					t.Fatal(err)
				}
				if err := builder.Complete(id, spec); err != nil {
					t.Fatal(err)
				}
				return id
			}
			base := complete(value.TypeSpec{Base: value.NoType, ListItem: value.NoType, Union: union})
			for range restrictions {
				complete(value.TypeSpec{Base: base, ListItem: value.NoType})
			}
			if _, err := value.SealAll(builder); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The controls complete and seal the union under one restriction, and
	// the restrictions of a union of two members. A restriction that reads
	// every member when it is completed, and again when the builder is
	// sealed, takes hundreds of times as long.
	timeratio.WithinControls(t, completing(members, restrictions), completing(members, 1), completing(2, restrictions))
}
