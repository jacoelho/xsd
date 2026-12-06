package schema

import "testing"

func TestElementTextContentRead(t *testing.T) {
	t.Parallel()

	fixed := &ElementValueConstraint{value: ValueConstraintRead{application: "x"}, owner: simpleRef(3), fixed: true}
	content := ElementTextContent{constraint: fixed, kind: contentMixed}
	if !content.AllowsMixedContent() {
		t.Fatal("AllowsMixedContent() = false, want true")
	}
	if !content.HasFixedElementValue() {
		t.Fatal("HasFixedElementValue() = false, want true")
	}
	if !content.HasValueConstraint() {
		t.Fatal("HasValueConstraint() = false, want true")
	}
	if got, ok := content.ValueConstraint(); !ok || got != *fixed {
		t.Fatalf("ValueConstraint() = %+v, %v; want %+v, true", got, ok, *fixed)
	}
	defaulted := ElementTextContent{constraint: &ElementValueConstraint{owner: simpleRef(3)}, kind: contentMixed}
	if defaulted.HasFixedElementValue() || !defaulted.HasValueConstraint() {
		t.Fatalf("default ElementTextContent = %+v, want a value constraint that is not fixed", defaulted)
	}
	if content.IsEmptyContent() {
		t.Fatal("IsEmptyContent() = true, want false for mixed content")
	}

	var zero ElementTextContent
	if zero.AllowsMixedContent() || zero.HasFixedElementValue() || zero.HasValueConstraint() {
		t.Fatalf("zero ElementTextContent = %+v, want no flags", zero)
	}
	if got, ok := zero.ValueConstraint(); ok || got != (ElementValueConstraint{}) {
		t.Fatalf("zero ValueConstraint() = %+v, %v; want zero, false", got, ok)
	}
	empty := ElementTextContent{kind: contentEmpty}
	if !empty.IsEmptyContent() || empty.AllowsMixedContent() {
		t.Fatalf("empty ElementTextContent = %+v, want empty and non-mixed", empty)
	}
}
