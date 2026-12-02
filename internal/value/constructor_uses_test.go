package value_test

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestConstructorUsesAvailabilityAndLifetime(t *testing.T) {
	t.Parallel()
	assertUses := func(view value.ConstructorUses, want ...value.TypeID) {
		t.Helper()
		if view.Len() != len(want) {
			t.Fatalf("Len() = %d; want %d", view.Len(), len(want))
		}
		for i, id := range want {
			if got, ok := view.At(i); !ok || got != id {
				t.Fatalf("At(%d) = %d, %t; want %d, true", i, got, ok, id)
			}
		}
		for _, i := range []int{-1, len(want)} {
			if _, ok := view.At(i); ok {
				t.Fatalf("At(%d) accepted an out-of-bounds index", i)
			}
		}
	}
	assertUses(value.ConstructorUses{})
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	anySimple := value.AnySimpleTypeID
	boolean := value.BuiltinType(value.PrimitiveBoolean)
	reserved, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		builder *value.Builder
		id      value.TypeID
	}{
		{nil, anySimple}, {new(value.Builder), anySimple},
		{builder, value.NoType}, {builder, reserved}, {builder, reserved + 1},
	} {
		if view, ok := test.builder.ConstructorUses(test.id); ok || view.Len() != 0 {
			t.Fatalf("unavailable ConstructorUses(%d) = %#v, %t", test.id, view, ok)
		}
	}
	atomic, ok := builder.ConstructorUses(anySimple)
	if !ok {
		t.Fatal("built-in atomic definition unavailable")
	}
	assertUses(atomic)
	if err := value.CompleteText(builder, reserved, value.TypeText{
		Base: value.NoType, ListItem: anySimple,
	}); err != nil {
		t.Fatal(err)
	}
	list, ok := builder.ConstructorUses(reserved)
	if !ok {
		t.Fatal("completed list unavailable")
	}
	assertUses(list, anySimple)
	members := []value.TypeID{boolean, anySimple, boolean}
	unionID := completeConstructorType(t, builder, value.TypeText{
		Base: value.NoType, ListItem: value.NoType, Union: members,
	})
	union, ok := builder.ConstructorUses(unionID)
	if !ok {
		t.Fatal("completed union unavailable")
	}
	members[0] = anySimple
	assertUses(union, boolean, anySimple, boolean)
	for range 256 {
		completeConstructorType(t, builder, atomicFacetType(value.PrimitiveString, value.FacetText{}))
	}
	if _, err := value.SealAll(builder); err != nil {
		t.Fatal(err)
	}
	assertUses(list, anySimple)
	assertUses(union, boolean, anySimple, boolean)
	for _, id := range []value.TypeID{anySimple, reserved, unionID} {
		if _, ok := builder.ConstructorUses(id); ok {
			t.Fatalf("sealed builder exposed ConstructorUses(%d)", id)
		}
	}
}

func completeConstructorType(t *testing.T, builder *value.Builder, spec value.TypeText) value.TypeID {
	t.Helper()
	id, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if err := value.CompleteText(builder, id, spec); err != nil {
		t.Fatal(err)
	}
	return id
}
