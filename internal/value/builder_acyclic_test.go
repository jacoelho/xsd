package value_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func TestBuilderRejectsEveryMutationWhileATypeIsBeingCompleted(t *testing.T) {
	t.Parallel()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	first, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	second, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	referencingFirst := value.TypeSpec{Base: value.NoType, ListItem: value.NoType, Variety: value.Union, Union: []value.TypeID{first}}
	called := false
	spec := constructionQNameSpec(func(lexical string) (value.ExpandedName, bool) {
		called = true
		if id, reserveErr := builder.Reserve(); id != value.NoType || !errors.Is(reserveErr, value.ErrMetadata) {
			t.Errorf("Reserve during Complete = %v, %v; want NoType and a metadata error", id, reserveErr)
		}
		if capacityErr := builder.ReserveCapacity(8); !errors.Is(capacityErr, value.ErrMetadata) {
			t.Errorf("ReserveCapacity during Complete = %v; want a metadata error", capacityErr)
		}
		if completeErr := builder.Complete(second, referencingFirst); !errors.Is(completeErr, value.ErrMetadata) {
			t.Errorf("Complete during Complete = %v; want a metadata error", completeErr)
		}
		if truncateErr := builder.Truncate(second, value.NoType); !errors.Is(truncateErr, value.ErrMetadata) {
			t.Errorf("Truncate during Complete = %v; want a metadata error", truncateErr)
		}
		if program, sealErr := builder.SealKeeping([]bool{true, true}); program != nil || !errors.Is(sealErr, value.ErrMetadata) {
			t.Errorf("SealKeeping during Complete = %v, %v; want nil and a metadata error", program, sealErr)
		}
		return constructionQName(lexical)
	})
	if completeErr := builder.Complete(first, spec); completeErr != nil || !called {
		t.Fatalf("Complete = %v, resolver called = %t", completeErr, called)
	}
	if _, available := builder.TypeView(second); available {
		t.Fatal("the type a resolver tried to complete is available")
	}
	if completeErr := builder.Complete(second, referencingFirst); completeErr != nil {
		t.Fatalf("Complete after the outer Complete returned = %v", completeErr)
	}
}

func TestBuilderRefundsAndAcceptsMutationsAfterACompleteFailsOrPanics(t *testing.T) {
	t.Parallel()
	token := &struct{ label string }{"resolver panic"}
	newBuilder := func() (*value.Builder, value.TypeID) {
		builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62, MaxStorageBytes: 8192})
		id, err := builder.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		return builder, id
	}
	reservesLeft := func(builder *value.Builder) int {
		count := 0
		for {
			if _, err := builder.Reserve(); err != nil {
				if !errors.Is(err, value.ErrStorageLimit) {
					t.Fatalf("Reserve = %v; want the storage limit", err)
				}
				return count
			}
			count++
		}
	}
	control, controlID := newBuilder()
	if err := control.Complete(controlID, constructionQNameSpec(constructionQName)); err != nil {
		t.Fatal(err)
	}
	want := reservesLeft(control)
	failures := map[string]func(string) (value.ExpandedName, bool){
		"fails":  func(string) (value.ExpandedName, bool) { return value.ExpandedName{}, false },
		"panics": func(string) (value.ExpandedName, bool) { panic(token) },
	}
	for name, resolve := range failures {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			builder, id := newBuilder()
			func() {
				defer func() {
					if recovered := recover(); recovered != nil && recovered != token {
						panic(recovered)
					}
				}()
				if completeErr := builder.Complete(id, constructionQNameSpec(resolve)); completeErr == nil {
					t.Error("Complete with a failing resolver returned nil")
				}
			}()
			if _, available := builder.TypeView(id); available {
				t.Fatal("the failed type is available")
			}
			if completeErr := builder.Complete(id, constructionQNameSpec(constructionQName)); completeErr != nil {
				t.Fatalf("Complete after the failed Complete = %v", completeErr)
			}
			if got := reservesLeft(builder); got != want || want == 0 {
				t.Fatalf("Reserve succeeded %d times after the retry, want %d as without a failure", got, want)
			}
		})
	}
}

func TestBuilderTruncateRejectsARemainingTypeNamingARemovedType(t *testing.T) {
	t.Parallel()
	references := map[string]func(removed value.TypeID) value.TypeSpec{
		"base": func(removed value.TypeID) value.TypeSpec {
			spec := atomicFacetType(value.PrimitiveString, value.FacetSpec{})
			spec.Base = removed
			return spec
		},
		"list item": func(removed value.TypeID) value.TypeSpec {
			return value.TypeSpec{Base: value.NoType, ListItem: removed, Variety: value.List}
		},
		"union member": func(removed value.TypeID) value.TypeSpec {
			return value.TypeSpec{Base: value.NoType, ListItem: value.NoType, Variety: value.Union, Union: []value.TypeID{value.BuiltinType(value.PrimitiveBoolean), removed}}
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
			if completeErr := builder.Complete(removed, atomicFacetType(value.PrimitiveString, value.FacetSpec{})); completeErr != nil {
				t.Fatal(completeErr)
			}
			if completeErr := builder.Complete(remaining, referencing(removed)); completeErr != nil {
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
		if completeErr := builder.Complete(id, atomicFacetType(value.PrimitiveString, value.FacetSpec{})); completeErr != nil {
			t.Fatal(completeErr)
		}
	}
	spec := atomicFacetType(value.PrimitiveString, value.FacetSpec{})
	spec.Base = kept
	if completeErr := builder.Complete(remaining, spec); completeErr != nil {
		t.Fatal(completeErr)
	}
	if truncateErr := builder.Truncate(removed, kept); !errors.Is(truncateErr, value.ErrMetadata) {
		t.Fatalf("Truncate = %v; want a metadata error", truncateErr)
	}
}
