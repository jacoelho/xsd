package validate

import (
	"math"
	"testing"
)

func TestAttributePresenceForgetsEverySlotWhenItsGenerationWraps(t *testing.T) {
	t.Parallel()

	const uses, slot = 70, 69
	var presence attributePresence
	seen := presence.next(uses)
	seen.mark(slot)
	if !seen.has(slot) {
		t.Fatalf("has(%d) = false after mark", slot)
	}
	presence.generation = math.MaxUint32
	seen = presence.next(uses)
	if seen.has(slot) {
		t.Fatalf("has(%d) = true on the element after the generation wrapped", slot)
	}
	seen.mark(slot)
	if !seen.has(slot) || seen.has(slot-1) {
		t.Fatalf("has(%d), has(%d) = %v, %v after mark(%d); want true, false", slot, slot-1, seen.has(slot), seen.has(slot-1), slot)
	}
}
