package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
)

// Unique Particle Attribution compares each pair of competing members once
// (Structures §3.8.6, Schema Component Constraint: Unique Particle
// Attribution), so doubling the members of a model at most quadruples the
// analysis steps it needs, and the required members of a sequence compete with
// none, so doubling them at most doubles the steps. Each limit lies between
// that growth and the growth one degree above it. The last two sequences are
// compiled to an automaton, whose rows hold one edge per pair, each at a
// bounded charge.
func TestSequenceAnalysisStepsGrowWithItsPairs(t *testing.T) {
	t.Parallel()
	const (
		members         = 200
		requiredElement = `<xs:element name="e%d"/>`
		optionalElement = `<xs:element name="e%d" minOccurs="0"/>`
	)
	for _, test := range []struct {
		name       string
		globals    string
		compositor string
		occurs     string
		first      string
		member     string
		last       string
		maxGrowth  float64
	}{
		{name: "optional sequence", compositor: "sequence", member: optionalElement, maxGrowth: 5},
		{name: "required sequence", compositor: "sequence", member: requiredElement, maxGrowth: 2.5},
		{name: "choice", compositor: "choice", member: requiredElement, maxGrowth: 5},
		{name: "all group", compositor: "all", member: optionalElement, maxGrowth: 5},
		{
			name:       "optional sequence ending in a wildcard",
			compositor: "sequence",
			member:     optionalElement,
			last:       `<xs:any namespace="##other" processContents="skip" minOccurs="0"/>`,
			maxGrowth:  5,
		},
		{
			name:       "optional sequence ending in a substitution head",
			globals:    `<xs:element name="head"/><xs:element name="substitute" substitutionGroup="head"/>`,
			compositor: "sequence",
			member:     optionalElement,
			last:       `<xs:element ref="head" minOccurs="0"/>`,
			maxGrowth:  5,
		},
		{
			name:       "sequence of optional wildcards",
			compositor: "sequence",
			member:     `<xs:any namespace="urn:n%d" processContents="skip" minOccurs="0"/>`,
			maxGrowth:  5,
		},
		{
			name:       "repeated optional sequence",
			compositor: "sequence",
			occurs:     ` maxOccurs="unbounded"`,
			first:      `<xs:element name="z"/>`,
			member:     optionalElement,
			maxGrowth:  5,
		},
		{
			name:       "optional sequence ending in an optional choice",
			compositor: "sequence",
			member:     optionalElement,
			last:       `<xs:choice minOccurs="0"><xs:element name="x"/><xs:element name="y"/></xs:choice>`,
			maxGrowth:  5,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			least := func(members int) int {
				var b strings.Builder
				fmt.Fprintf(&b, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">%s<xs:complexType name="T"><xs:%s%s>%s`, test.globals, test.compositor, test.occurs, test.first)
				for i := range members {
					fmt.Fprintf(&b, test.member, i)
				}
				fmt.Fprintf(&b, `%s</xs:%s></xs:complexType></xs:schema>`, test.last, test.compositor)
				return minimumCompileLimit(t, b.String(), func(steps int) schema.Options {
					return schema.Options{MaxContentModelAnalysisSteps: steps}
				})
			}
			base, doubled := least(members), least(2*members)
			if growth := float64(doubled) / float64(base); growth > test.maxGrowth {
				t.Fatalf("least MaxContentModelAnalysisSteps %d for %d members and %d for %d: growth %.2f, want at most %.2f", base, members, doubled, 2*members, growth, test.maxGrowth)
			}
		})
	}
}

// Each model is analysed on its own, so a second type with the content of the
// first at most doubles the steps: the element names an earlier model held
// cost a later one nothing.
func TestAnalysisStepsOfAModelDoNotGrowWithTheNamesOfAnEarlierModel(t *testing.T) {
	t.Parallel()
	const members, maxGrowth = 200, 2.5
	least := func(types int) int {
		var b strings.Builder
		b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
		for i := range types {
			fmt.Fprintf(&b, `<xs:complexType name="T%d"><xs:choice>`, i)
			for j := range members {
				fmt.Fprintf(&b, `<xs:element name="e%d"/>`, j)
			}
			b.WriteString(`</xs:choice></xs:complexType>`)
		}
		b.WriteString(`</xs:schema>`)
		return minimumCompileLimit(t, b.String(), func(steps int) schema.Options {
			return schema.Options{MaxContentModelAnalysisSteps: steps}
		})
	}
	one, two := least(1), least(2)
	if growth := float64(two) / float64(one); growth > maxGrowth {
		t.Fatalf("least MaxContentModelAnalysisSteps %d for one type and %d for two: growth %.2f, want at most %.2f", one, two, growth, maxGrowth)
	}
}
