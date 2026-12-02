//go:build !(386 || arm || mips || mipsle || wasm)

package schema_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// inheritedValueConstraintGrowthLimit lies above the measured growth of 1.01
// and below the growth of 2.52 measured when publication executes one
// statement for each field of an inherited default once per use.
const inheritedValueConstraintGrowthLimit = 1.4

// TestInheritingTypesDoNotReadTheInheritedDefault requires the statements of
// internal/schema per charged step of two added types that inherit one
// attribute to grow by at most inheritedValueConstraintGrowthLimit when the
// attribute's default grows from 64 fields to 4096. An inheriting type is
// charged for the use, not for the text of its value constraint, so a pass
// that reads the constraint once per use executes statements per field that
// no step pays for. The measurement limits of
// TestContentModelCompileWorkGrowsWithChargedSteps apply.
func TestInheritingTypesDoNotReadTheInheritedDefault(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	driver := buildCompileWorkDriver(t, dir)
	const small, large = 64, 4096
	sizes := [4][2]int{{1, small}, {3, small}, {1, large}, {3, large}}
	var samples [4]compileWorkSample
	var errs [4]error
	var wg sync.WaitGroup
	for i, size := range sizes {
		wg.Go(func() {
			schema := inheritedDefaultSchema(size[0], size[1])
			samples[i], errs[i] = measureCompileWork(t.Context(), driver, filepath.Join(dir, fmt.Sprintf("inherited-%d-%d", size[0], size[1])), schema, compiled)
		})
	}
	wg.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		t.Fatal(err)
	}
	addedSmall := samples[1].minus(samples[0])
	addedLarge := samples[3].minus(samples[2])
	for _, added := range []compileWorkSample{addedSmall, addedLarge} {
		if added.work <= 0 || added.steps <= 0 {
			t.Fatalf("two added types measured work %d and steps %d, want both positive", added.work, added.steps)
		}
	}
	growth := addedLarge.perStep() / addedSmall.perStep()
	if !(growth <= inheritedValueConstraintGrowthLimit) {
		t.Errorf("two added types: %d fields: work %d / steps %d = %.2f; %d fields: work %d / steps %d = %.2f; growth %.3f, want at most %.2f",
			small, addedSmall.work, addedSmall.steps, addedSmall.perStep(), large, addedLarge.work, addedLarge.steps, addedLarge.perStep(), growth, inheritedValueConstraintGrowthLimit)
	}
}
