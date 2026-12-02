package schema_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// boundChain declares depth restrictions of base, each narrowing both bounds
// of the step before it, then leaves restrictions of the last step that
// declare no facet.
func boundChain(base string, depth, leaves int, bounds func(step int) (lower, upper string)) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	for step := range depth {
		lower, upper := bounds(step)
		fmt.Fprintf(&b, `<xs:simpleType name="t%d"><xs:restriction base="%s"><xs:minInclusive value="%s"/><xs:maxInclusive value="%s"/></xs:restriction></xs:simpleType>`, step, base, lower, upper)
		base = fmt.Sprintf("t%d", step)
	}
	for leaf := range leaves {
		fmt.Fprintf(&b, `<xs:simpleType name="leaf%d"><xs:restriction base="%s"/></xs:simpleType>`, leaf, base)
	}
	b.WriteString(`</xs:schema>`)
	return b.String()
}

func clockTime(second int) string {
	return fmt.Sprintf("%02d:%02d:%02dZ", second/3600, second/60%60, second%60)
}

func TestCompileTimeDoesNotGrowWithInheritedBounds(t *testing.T) {
	t.Parallel()
	const (
		depth, leaves = 1000, 100
		// Proving every lower bound of a type's ancestry against every upper
		// bound, for each type, takes over twenty seconds; proving the pairs a
		// step adds takes a fraction of a second.
		bound = 5 * time.Second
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
			t.Parallel()
			document := boundChain(test.base, depth, leaves, test.bounds)
			start := time.Now()
			if _, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("s.xsd", []byte(document))}); err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if elapsed := time.Since(start); elapsed > bound {
				t.Fatalf("Compile took %v for a chain of %d steps declaring both bounds and %d restrictions of its end, want under %v", elapsed, depth, leaves, bound)
			}
		})
	}
}
