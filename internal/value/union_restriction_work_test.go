package value_test

import (
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/value"
)

func TestRestrictionOfAUnionReadsNoMember(t *testing.T) {
	t.Parallel()
	const (
		members, restrictions = 200_000, 20_000
		// A restriction that reads every member when it is completed, and
		// again when the builder is sealed, takes over thirty seconds; one
		// that reads its base alone takes milliseconds.
		bound = time.Second
	)
	union := make([]value.TypeID, members)
	for i := range union {
		union[i] = value.BuiltinType([]value.PrimitiveKind{value.PrimitiveDecimal, value.PrimitiveString}[i%2])
	}
	builder := value.NewBuilder(value.BuilderOptions{})
	complete := func(spec value.TypeSpec) value.TypeID {
		t.Helper()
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
	start := time.Now()
	for range restrictions {
		complete(value.TypeSpec{Base: base, ListItem: value.NoType})
	}
	if _, err := value.SealAll(builder); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > bound {
		t.Fatalf("completing and sealing %d restrictions of a union of %d members took %v, want under %v", restrictions, members, elapsed, bound)
	}
}
