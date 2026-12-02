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
