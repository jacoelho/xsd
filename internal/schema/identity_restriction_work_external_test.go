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

// identityRestrictionGrowthLimit lies above the measured growth of 1.00 and
// below the 2.00 that a search of the base constraints for each derived one
// measures.
const identityRestrictionGrowthLimit = 1.4

// identityRestrictionSchema returns a group whose one local element declares
// the given number of unique constraints, a base type holding the group and
// the given number of restrictions of the base holding it too, so each
// restriction compares the element declaration with itself.
func identityRestrictionSchema(restrictions, constraints int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" targetNamespace="urn:t" elementFormDefault="qualified">`)
	b.WriteString(`<xs:group name="G"><xs:sequence><xs:element name="e"><xs:complexType><xs:attribute name="a" type="xs:string"/></xs:complexType>`)
	for i := range constraints {
		fmt.Fprintf(&b, `<xs:unique name="u%d"><xs:selector xpath="."/><xs:field xpath="@a"/></xs:unique>`, i)
	}
	b.WriteString(`</xs:element></xs:sequence></xs:group>`)
	b.WriteString(`<xs:complexType name="B"><xs:sequence><xs:group ref="t:G"/><xs:element name="x" minOccurs="0"/></xs:sequence></xs:complexType>`)
	for r := range restrictions {
		fmt.Fprintf(&b, `<xs:complexType name="R%d"><xs:complexContent><xs:restriction base="t:B"><xs:sequence><xs:group ref="t:G"/></xs:sequence></xs:restriction></xs:complexContent></xs:complexType>`, r)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

// TestIdentityConstraintRestrictionDoesWorkInProportionToChargedSteps pins
// the comparison of the identity constraints of a restricted element
// declaration to constant work: the statements of internal/schema per charged
// step that each added restriction costs may grow by at most
// identityRestrictionGrowthLimit when the element's unique constraints grow
// from 64 to 4096. A subset test that searches the base constraints for each
// derived one executes at least a statement for each derived constraint, and
// the search itself, inside package slices, is not counted. The measurement
// limits of TestContentModelCompileWorkGrowsWithChargedSteps apply.
func TestIdentityConstraintRestrictionDoesWorkInProportionToChargedSteps(t *testing.T) {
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
			schema := identityRestrictionSchema(size[0], size[1])
			samples[i], errs[i] = measureCompileWork(t.Context(), driver, filepath.Join(dir, fmt.Sprintf("identity-%d-%d", size[0], size[1])), schema, compiled)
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
			t.Fatalf("two added restrictions measured work %d and steps %d, want both positive", added.work, added.steps)
		}
	}
	growth := addedLarge.perStep() / addedSmall.perStep()
	if !(growth <= identityRestrictionGrowthLimit) {
		t.Errorf("two added restrictions: %d constraints: work %d / steps %d = %.2f; %d constraints: work %d / steps %d = %.2f; growth %.3f, want at most %.2f",
			small, addedSmall.work, addedSmall.steps, addedSmall.perStep(), large, addedLarge.work, addedLarge.steps, addedLarge.perStep(), growth, identityRestrictionGrowthLimit)
	}
}
