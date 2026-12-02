package value_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestBuilderTruncateRejectsARemainingTypeNamingARemovedType(t *testing.T) {
	t.Parallel()
	references := map[string]func(removed value.TypeID) value.TypeText{
		"base": func(removed value.TypeID) value.TypeText {
			spec := atomicFacetType(value.PrimitiveString, value.FacetText{})
			spec.Base = removed
			return spec
		},
		"list item": func(removed value.TypeID) value.TypeText {
			return value.TypeText{Base: value.NoType, ListItem: removed}
		},
		"union member": func(removed value.TypeID) value.TypeText {
			return value.TypeText{Base: value.NoType, ListItem: value.NoType, Union: []value.TypeID{value.BuiltinType(value.PrimitiveBoolean), removed}}
		},
	}
	for name, referencing := range references {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			remaining, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			removed, err := builder.Reserve()
			if err != nil {
				t.Fatal(err)
			}
			if completeErr := value.CompleteText(builder, removed, atomicFacetType(value.PrimitiveString, value.FacetText{})); completeErr != nil {
				t.Fatal(completeErr)
			}
			if completeErr := value.CompleteText(builder, remaining, referencing(removed)); completeErr != nil {
				t.Fatal(completeErr)
			}
			if truncateErr := builder.Truncate(removed, value.NoType); !errors.Is(truncateErr, value.ErrMetadata) {
				t.Fatalf("Truncate = %v; want a metadata error", truncateErr)
			}
			if _, available := builder.TypeView(removed); !available {
				t.Fatal("a rejected Truncate removed the type")
			}
		})
	}
}

func TestBuilderTruncateRejectsARemainingTypeNamingTheKeptType(t *testing.T) {
	t.Parallel()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	ids := make([]value.TypeID, 3)
	for i := range ids {
		id, err := builder.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	remaining, removed, kept := ids[0], ids[1], ids[2]
	for _, id := range []value.TypeID{removed, kept} {
		if completeErr := value.CompleteText(builder, id, atomicFacetType(value.PrimitiveString, value.FacetText{})); completeErr != nil {
			t.Fatal(completeErr)
		}
	}
	spec := atomicFacetType(value.PrimitiveString, value.FacetText{})
	spec.Base = kept
	if completeErr := value.CompleteText(builder, remaining, spec); completeErr != nil {
		t.Fatal(completeErr)
	}
	if truncateErr := builder.Truncate(removed, kept); !errors.Is(truncateErr, value.ErrMetadata) {
		t.Fatalf("Truncate = %v; want a metadata error", truncateErr)
	}
}
