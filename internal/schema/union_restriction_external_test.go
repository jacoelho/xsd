package schema_test

import (
	"fmt"
	"strings"
	"testing"
)

// unionRestrictionChain declares a union of the given number of anonymous
// member types and depth restrictions of it, each restricting the step before
// it with the given facet children.
func unionRestrictionChain(members, depth int, facets string) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="u"><xs:union>`)
	b.WriteString(strings.Repeat(`<xs:simpleType><xs:restriction base="xs:int"/></xs:simpleType>`, members))
	b.WriteString(`</xs:union></xs:simpleType>`)
	base := "u"
	for step := range depth {
		name := fmt.Sprintf("r%d", step)
		fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:restriction base="%s">%s</xs:restriction></xs:simpleType>`, name, base, facets)
		base = name
	}
	return b.String() + `</xs:schema>`
}

// unionNamingRestrictions declares the union u of the given number of
// anonymous member types, the restrictions r0 to r(count-1) without facets,
// and a union that names every restriction. base returns the name of the
// type a restriction restricts: u, or a restriction before it.
func unionNamingRestrictions(members, count int, base func(restriction int) string) string {
	var b strings.Builder
	b.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="u"><xs:union>`)
	b.WriteString(strings.Repeat(`<xs:simpleType><xs:restriction base="xs:int"/></xs:simpleType>`, members))
	b.WriteString(`</xs:union></xs:simpleType>`)
	names := make([]string, count)
	for step := range count {
		names[step] = fmt.Sprintf("r%d", step)
		fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:restriction base="%s"/></xs:simpleType>`, names[step], base(step))
	}
	fmt.Fprintf(&b, `<xs:simpleType name="v"><xs:union memberTypes="%s"/></xs:simpleType></xs:schema>`, strings.Join(names, " "))
	return b.String()
}

func TestRestrictionOfAUnionAllocatesIndependentlyOfItsMembers(t *testing.T) {
	const (
		members = 12000
		depth   = 512
		// A restriction allocates about 4 KiB. One that copies the member IDs
		// of its base allocates 47 KiB more for each copy.
		perRestriction = 16 << 10
	)
	for _, facets := range []string{"", `<xs:pattern value="1"/>`} {
		union := compileAllocatedBytes(t, unionRestrictionChain(members, 0, facets))
		restricted := compileAllocatedBytes(t, unionRestrictionChain(members, depth, facets))
		if restricted > union+depth*perRestriction {
			t.Errorf("%d restrictions holding %q of a union of %d members allocated %d bytes each, want at most %d", depth, facets, members, (restricted-union)/depth, perRestriction)
		}
	}
}

func TestUnionSpendsADependencyStepForEachRestrictionBetweenAMemberAndItsUnion(t *testing.T) {
	t.Parallel()

	schemaFor := func(facets, member string) string {
		return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:simpleType name="u"><xs:union memberTypes="xs:int xs:date"/></xs:simpleType>
<xs:simpleType name="r1"><xs:restriction base="u">` + facets + `</xs:restriction></xs:simpleType>
<xs:simpleType name="r2"><xs:restriction base="r1"/></xs:simpleType>
<xs:simpleType name="r3"><xs:restriction base="r2"/></xs:simpleType>
<xs:simpleType name="v"><xs:union memberTypes="` + member + ` xs:boolean"/></xs:simpleType>
</xs:schema>`
	}
	tests := []struct {
		name, facets string
		steps        map[string]int
	}{
		{"restrictions without facets share the union's members", "", map[string]int{"r1": 1, "r2": 2, "r3": 3}},
		{"restrictions with a facet are members themselves", `<xs:pattern value="1"/>`, map[string]int{"r1": 0, "r2": 0, "r3": 0}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			union := leastDependencySteps(t, schemaFor(test.facets, "u"))
			for member, want := range test.steps {
				if got := leastDependencySteps(t, schemaFor(test.facets, member)) - union; got != want {
					t.Errorf("a union that names %s spends %d more dependency steps than one that names u, want %d", member, got, want)
				}
			}
		})
	}
}
