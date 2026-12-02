//go:build !(386 || arm || mips || mipsle || wasm)

package schema_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// unionRestrictionGrowthLimit lies above the measured growth of 0.96 to 1.03
// and below the growth measured when statements execute for each member of
// the union: 21 when a restriction of the union reads them, and 14 when a
// union reads them for each restriction it names.
const unionRestrictionGrowthLimit = 1.5

// TestRestrictionsOfAUnionDoNotReadItsMembers requires the statements of
// internal/schema that two added restrictions of a union execute to grow by
// at most unionRestrictionGrowthLimit when the union grows from 64 members to
// 4096. A restriction shares the members of its base, so a pass that reads
// them once for each restriction executes statements in proportion to members
// the restriction does not hold. The members are anonymous types: a named
// type is interned, and the probes of the interner vary from run to run by
// more than two restrictions execute. The measurement limits of
// TestContentModelCompileWorkGrowsWithChargedSteps apply.
func TestRestrictionsOfAUnionDoNotReadItsMembers(t *testing.T) {
	t.Parallel()

	driver := buildCompileWorkDriver(t, t.TempDir())
	tests := []struct{ name, facets string }{
		{"without a facet", ""},
		{"with a pattern", `<xs:pattern value="1"/>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			requireAddedUnionRestrictionWorkIndependentOfMembers(t, driver, func(members, restrictions int) string {
				return unionRestrictionChain(members, restrictions, test.facets)
			})
		})
	}
}

// TestAUnionReadsTheMembersItsMembersShareOnce requires the statements of
// internal/schema that two added restrictions of a union execute, each
// without a facet and each named by one other union, to grow by at most
// unionRestrictionGrowthLimit when the restricted union grows from 64 members
// to 4096. The restrictions share one member list, so a union that reads the
// list for each restriction it names executes statements in proportion to
// members it already holds. The measurement limits of
// TestRestrictionsOfAUnionDoNotReadItsMembers apply.
func TestAUnionReadsTheMembersItsMembersShareOnce(t *testing.T) {
	t.Parallel()

	driver := buildCompileWorkDriver(t, t.TempDir())
	tests := []struct {
		name string
		base func(restriction int) string
	}{
		{"restrictions of the union", func(int) string { return "u" }},
		{"restrictions of each other", func(restriction int) string {
			if restriction == 0 {
				return "u"
			}
			return fmt.Sprintf("r%d", restriction-1)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			requireAddedUnionRestrictionWorkIndependentOfMembers(t, driver, func(members, restrictions int) string {
				return unionNamingRestrictions(members, restrictions, test.base)
			})
		})
	}
}

// requireAddedUnionRestrictionWorkIndependentOfMembers measures the schemas
// that hold one restriction and three restrictions of a union of 64 members
// and of 4096.
func requireAddedUnionRestrictionWorkIndependentOfMembers(t *testing.T, driver string, schemaFor func(members, restrictions int) string) {
	t.Helper()
	const small, large = 64, 4096
	sizes := [4][2]int{{small, 1}, {small, 3}, {large, 1}, {large, 3}}
	dir := t.TempDir()
	var samples [4]compileWorkSample
	var errs [4]error
	var wg sync.WaitGroup
	for i, size := range sizes {
		wg.Go(func() {
			samples[i], errs[i] = measureCompileWork(t.Context(), driver, filepath.Join(dir, fmt.Sprintf("union-%d-%d", size[0], size[1])), schemaFor(size[0], size[1]), compiled)
		})
	}
	wg.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		t.Fatal(err)
	}
	addedSmall, addedLarge := samples[1].work-samples[0].work, samples[3].work-samples[2].work
	if addedSmall <= 0 {
		t.Fatalf("two added restrictions of a union of %d members measured work %d, want it positive", small, addedSmall)
	}
	growth := float64(addedLarge) / float64(addedSmall)
	if !(growth <= unionRestrictionGrowthLimit) {
		t.Errorf("two added restrictions: %d members: work %d; %d members: work %d; growth %.3f, want at most %.2f",
			small, addedSmall, large, addedLarge, growth, unionRestrictionGrowthLimit)
	}
}
