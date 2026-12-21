package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// unionRestrictionSchema declares a union of the given number of members and
// complex types that each restrict an attribute of that union type to the end
// of a restriction chain, whose first type restricts the member at matching.
func unionRestrictionSchema(members, restrictions, chain, matching int) string {
	var b strings.Builder
	b.WriteString(`<xs:schema ` + xsNS + `>`)
	names := make([]string, members)
	for i := range names {
		names[i] = fmt.Sprintf("m%d", i)
		fmt.Fprintf(&b, `<xs:simpleType name="%s"><xs:restriction base="xs:string"/></xs:simpleType>`, names[i])
	}
	fmt.Fprintf(&b, `<xs:simpleType name="U"><xs:union memberTypes="%s"/></xs:simpleType>`, strings.Join(names, " "))
	base := names[matching]
	for i := range chain {
		fmt.Fprintf(&b, `<xs:simpleType name="c%d"><xs:restriction base="%s"/></xs:simpleType>`, i, base)
		base = fmt.Sprintf("c%d", i)
	}
	b.WriteString(`<xs:complexType name="base"><xs:attribute name="a" type="U"/></xs:complexType>`)
	for i := range restrictions {
		fmt.Fprintf(&b, `<xs:complexType name="r%d"><xs:complexContent><xs:restriction base="base"><xs:attribute name="a" type="%s"/></xs:restriction></xs:complexContent></xs:complexType>`, i, base)
	}
	b.WriteString(`<xs:element name="root" type="r0"/></xs:schema>`)
	return b.String()
}

func TestDerivationsFromAUnionCompileAtDefaultLimits(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ members, restrictions, chain int }{
		{members: 2, restrictions: 1500, chain: 1},
		{members: 250, restrictions: 200, chain: 20},
		{members: 1000, restrictions: 800, chain: 20},
		{members: 1000, restrictions: 400, chain: 40},
		{members: 2000, restrictions: 100, chain: 5},
		{members: 3000, restrictions: 50, chain: 10},
		{members: 5000, restrictions: 100, chain: 3},
	} {
		for _, matching := range []struct {
			name   string
			member int
		}{{"first", 0}, {"last", test.members - 1}} {
			t.Run(fmt.Sprintf("%d members/%d restrictions/chain of %d/%s member", test.members, test.restrictions, test.chain, matching.name), func(t *testing.T) {
				t.Parallel()
				mustCompile(t, unionRestrictionSchema(test.members, test.restrictions, test.chain, matching.member))
			})
		}
	}
}

func TestElementsSubstitutingForAUnionTypedHeadCompileAtDefaultLimits(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString(`<xs:schema ` + xsNS + `><xs:simpleType name="U"><xs:union memberTypes="xs:int xs:date"/></xs:simpleType><xs:element name="h" type="U"/>`)
	for i := range 1500 {
		fmt.Fprintf(&b, `<xs:element name="m%d" type="xs:date" substitutionGroup="h"/>`, i)
	}
	b.WriteString(`</xs:schema>`)
	mustCompile(t, b.String())
}

func TestSearchingALargeUnionForEachDerivationIsChargedToTheDependencyBudget(t *testing.T) {
	t.Parallel()
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("u.xsd", []byte(unionRestrictionSchema(20_000, 1000, 4, 19_999)))})
	expectDependencyLimit(t, err)
}
