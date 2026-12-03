//go:build !(386 || arm || mips || mipsle || wasm)

package schema_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// unionMemberSetGrowthLimit lies above the measured growth of 1.98 to 2.06
// and below 3.4, the growth computed for a search that compares the member
// set of each union with that of every other, one statement for each pair.
const unionMemberSetGrowthLimit = 2.3

// distinctUnionMemberSets declares 256 simple types and the given number of
// unions, each of four of the types and no two of the same four.
func distinctUnionMemberSets(unions int) string {
	const pool = 64
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for i := range 4 * pool {
		fmt.Fprintf(&b, `<xs:simpleType name="m%d"><xs:restriction base="xs:string"/></xs:simpleType>`, i)
	}
	for i := range unions {
		fmt.Fprintf(&b, `<xs:simpleType name="u%d"><xs:union memberTypes="`, i)
		for at, member := range [4]int{i % pool, i / pool % pool, i / (pool * pool) % pool, i * 7 % pool} {
			fmt.Fprintf(&b, "m%d ", at*pool+member)
		}
		b.WriteString(`"/></xs:simpleType>`)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

// TestUnionMemberSetWorkGrowsWithTheUnions requires the statements of
// internal/schema that 8000 added unions of distinct member sets execute to
// be at most unionMemberSetGrowthLimit times those of 4000 added unions.
// Publication gives the unions of one member set one ordered list, so it
// looks for the set of every union, and a search that reads the sets of the
// other unions executes statements in proportion to the square of the
// unions. The measurement limits of
// TestContentModelCompileWorkGrowsWithChargedSteps apply.
func TestUnionMemberSetWorkGrowsWithTheUnions(t *testing.T) {
	t.Parallel()

	driver := buildCompileWorkDriver(t, t.TempDir())
	const unions = 4000
	sizes := [3]int{unions, 2 * unions, 4 * unions}
	dir := t.TempDir()
	var samples [3]compileWorkSample
	var errs [3]error
	var wg sync.WaitGroup
	for i, size := range sizes {
		wg.Go(func() {
			samples[i], errs[i] = measureCompileWork(t.Context(), driver, filepath.Join(dir, fmt.Sprintf("unions-%d", size)), distinctUnionMemberSets(size), compiled)
		})
	}
	wg.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		t.Fatal(err)
	}
	added, addedTwice := samples[1].work-samples[0].work, samples[2].work-samples[1].work
	if added <= 0 {
		t.Fatalf("%d added unions measured work %d, want it positive", unions, added)
	}
	growth := float64(addedTwice) / float64(added)
	if !(growth <= unionMemberSetGrowthLimit) {
		t.Errorf("%d added unions: work %d; %d added unions: work %d; growth %.3f, want at most %.2f",
			unions, added, 2*unions, addedTwice, growth, unionMemberSetGrowthLimit)
	}
}
