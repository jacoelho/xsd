package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/timeratio"
)

// boundChains declares the given number of chains of depth restrictions of
// base, each narrowing both bounds of the step before it, and leaves
// restrictions of the last step of each chain that declare no facet.
func boundChains(base string, chains, depth, leaves int, bounds func(step int) (lower, upper string)) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for chain := range chains {
		stepBase := base
		for step := range depth {
			lower, upper := bounds(step)
			fmt.Fprintf(&b, `<xs:simpleType name="t%d_%d"><xs:restriction base="%s"><xs:minInclusive value="%s"/><xs:maxInclusive value="%s"/></xs:restriction></xs:simpleType>`, chain, step, stepBase, lower, upper)
			stepBase = fmt.Sprintf("t%d_%d", chain, step)
		}
		for leaf := range leaves {
			fmt.Fprintf(&b, `<xs:simpleType name="leaf%d_%d"><xs:restriction base="%s"/></xs:simpleType>`, chain, leaf, stepBase)
		}
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func clockTime(second int) string {
	return fmt.Sprintf("%02d:%02d:%02dZ", second/3600, second/60%60, second%60)
}

func TestCompileTimeDoesNotGrowWithInheritedBounds(t *testing.T) {
	const (
		depth, leaves = 500, 50
		controlChains = 5
	)
	tests := []struct {
		base   string
		bounds func(step int) (lower, upper string)
	}{
		{"xs:decimal", func(step int) (string, string) { return fmt.Sprint(step), fmt.Sprint(2*depth - step) }},
		{"xs:time", func(step int) (string, string) { return clockTime(step), clockTime(2*depth - step) }},
	}
	for _, test := range tests {
		t.Run(test.base, func(t *testing.T) {
			compilingChains := func(chains, depth, leaves int) func() {
				return compiling(t, []source.Source{source.Bytes("s.xsd", []byte(boundChains(test.base, chains, depth, leaves, test.bounds)))})
			}
			// The control declares as many types and bounds in five chains
			// of a fifth of the depth. Proving every lower bound of a
			// type's ancestry against every upper bound, for each type,
			// takes over twenty times as long in the one chain as in the five.
			timeratio.WithinControls(t,
				compilingChains(1, depth, leaves),
				compilingChains(controlChains, depth/controlChains, leaves/controlChains))
		})
	}
}
