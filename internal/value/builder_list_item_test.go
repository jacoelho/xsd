package value_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestBuilderCompleteRejectsAListItemThatHoldsAList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		item func(*testing.T, *value.Builder) value.TypeID
	}{
		{name: "builtin list", item: func(*testing.T, *value.Builder) value.TypeID { return value.BuiltinNMTOKENS }},
		{name: "user list", item: func(t *testing.T, b *value.Builder) value.TypeID {
			t.Helper()
			return completeListItemType(t, b, value.TypeText{Base: value.NoType, ListItem: value.BuiltinInt})
		}},
		{name: "restriction of a list", item: func(t *testing.T, b *value.Builder) value.TypeID {
			t.Helper()
			return completeListItemType(t, b, value.TypeText{Base: value.BuiltinIDREFS, ListItem: value.NoType})
		}},
		{name: "union with a list member", item: func(t *testing.T, b *value.Builder) value.TypeID {
			t.Helper()
			return completeListItemType(t, b, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinBoolean, value.BuiltinNMTOKENS}})
		}},
		{name: "union with a union member that has a list member", item: func(t *testing.T, b *value.Builder) value.TypeID {
			t.Helper()
			inner := completeListItemType(t, b, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinNMTOKENS}})
			return completeListItemType(t, b, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinBoolean, inner}})
		}},
		{name: "restriction of a union with a list member", item: func(t *testing.T, b *value.Builder) value.TypeID {
			t.Helper()
			union := completeListItemType(t, b, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinBoolean, value.BuiltinNMTOKENS}})
			return completeListItemType(t, b, value.TypeText{Base: union, ListItem: value.NoType})
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			item := test.item(t, builder)
			list, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if err := value.CompleteText(builder, list, value.TypeText{Base: value.NoType, ListItem: item}); !errors.Is(err, value.ErrMetadata) {
				t.Fatalf("Complete() error = %v, want ErrMetadata", err)
			}
			if _, available := builder.InputRequirements(list); available {
				t.Fatal("rejected list became available")
			}
		})
	}
}

func TestBuilderCompleteAdmitsAListOfAUnionWithoutListMembers(t *testing.T) {
	t.Parallel()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	inner := completeListItemType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinInt, value.BuiltinNMTOKEN}})
	union := completeListItemType(t, builder, value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinBoolean, inner}})
	restricted := completeListItemType(t, builder, value.TypeText{Base: union, ListItem: value.NoType})
	list := completeListItemType(t, builder, value.TypeText{Base: value.NoType, ListItem: restricted})
	got, err := builder.Validate(list, " true 7 a ", value.Resolver{}, value.NeedCanonical)
	if err != nil || got.CanonicalText() != "true 7 a" {
		t.Fatalf("Validate() = %q, %v, want \"true 7 a\", nil", got.CanonicalText(), err)
	}
}

func completeListItemType(t *testing.T, builder *value.Builder, spec value.TypeText) value.TypeID {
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
