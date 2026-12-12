package value_test

import (
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestTypeViewListItemAndMembersAvailabilityAndLifetime(t *testing.T) {
	t.Parallel()
	assertUses := func(view value.TypeView, item value.TypeID, members ...value.TypeID) {
		t.Helper()
		if view.ListItem != item || !slices.Equal(view.Members, members) {
			t.Fatalf("list item, members = %d, %v; want %d, %v", view.ListItem, view.Members, item, members)
		}
	}
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	anySimple := value.AnySimpleTypeID
	boolean := value.BuiltinBoolean
	reserved, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	atomic, ok := builder.TypeView(anySimple)
	if !ok {
		t.Fatal("built-in atomic definition unavailable")
	}
	assertUses(atomic, value.NoType)
	if err = value.CompleteText(builder, reserved, value.TypeText{
		Base: value.NoType, ListItem: anySimple,
	}); err != nil {
		t.Fatal(err)
	}
	list, ok := builder.TypeView(reserved)
	if !ok {
		t.Fatal("completed list unavailable")
	}
	assertUses(list, anySimple)
	members := []value.TypeID{boolean, anySimple, boolean}
	unionID := completeConstructorType(t, builder, value.TypeText{
		Base: value.NoType, ListItem: value.NoType, Union: members,
	})
	union, ok := builder.TypeView(unionID)
	if !ok {
		t.Fatal("completed union unavailable")
	}
	members[0] = anySimple
	assertUses(union, value.NoType, boolean, anySimple, boolean)
	for range 256 {
		completeConstructorType(t, builder, atomicFacetType(value.BuiltinString, value.FacetText{}))
	}
	if _, err := value.SealAll(builder); err != nil {
		t.Fatal(err)
	}
	assertUses(list, anySimple)
	assertUses(union, value.NoType, boolean, anySimple, boolean)
	for _, id := range []value.TypeID{anySimple, reserved, unionID} {
		if _, ok := builder.TypeView(id); ok {
			t.Fatalf("sealed builder exposed TypeView(%d)", id)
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
