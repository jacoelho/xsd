package xsderrors

import (
	"errors"
	"fmt"
	"testing"
)

func TestFlattenUsesCanonicalAggregateProjection(t *testing.T) {
	t.Parallel()

	first := New(CodeValidationType, "bad type", nil)
	second := New(CodeUnsupportedEntity, "unsupported entity", nil)
	aggregate := NewErrors(first, second)
	flat := Flatten(fmt.Errorf("outer: %w", aggregate))
	if len(flat) != 2 || flat[0] != first || flat[1] != second { //nolint:errorlint // Child identity and order are the projection contract.
		t.Fatalf("Flatten() = %#v", flat)
	}
}

func TestFlattenTraversesEveryJoinedAggregateInOrder(t *testing.T) {
	t.Parallel()

	first := New(CodeValidationType, "first", nil)
	second := New(CodeValidationType, "second", nil)
	third := New(CodeValidationType, "third", nil)
	fourth := New(CodeValidationType, "fourth", nil)
	leaf := errors.New("leaf")
	err := errors.Join(
		NewErrors(first, second),
		fmt.Errorf("wrapped aggregate: %w", NewErrors(third, fourth)),
		leaf,
	)
	flat := Flatten(err)
	want := []error{first, second, third, fourth, leaf}
	if len(flat) != len(want) {
		t.Fatalf("Flatten() = %#v, want %#v", flat, want)
	}
	for i := range want {
		if flat[i] != want[i] { //nolint:errorlint // Exact identity and order are the projection contract.
			t.Fatalf("Flatten()[%d] = %#v, want %#v", i, flat[i], want[i])
		}
	}
	flat[0] = nil
	if got := Flatten(err); got[0] != first { //nolint:errorlint // Returned storage must be owned.
		t.Fatal("Flatten() returned aliased storage")
	}
}

func TestFlattenKeepsPublicDiagnosticAsLeaf(t *testing.T) {
	t.Parallel()

	child := NewErrors(errors.New("first"), errors.New("second"))
	diagnostic := New(CodeValidationType, "invalid type", child)
	flat := Flatten(diagnostic)
	if len(flat) != 1 || flat[0] != diagnostic { //nolint:errorlint // Public diagnostic context is terminal.
		t.Fatalf("Flatten() = %#v, want diagnostic leaf", flat)
	}
}
