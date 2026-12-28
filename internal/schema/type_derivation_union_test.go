package schema

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/vocab"
)

func globalTypeID(t *testing.T, rt *Schema, local string) TypeID {
	t.Helper()
	namespace, local, builtin := "", local, strings.HasPrefix(local, "xs:")
	if builtin {
		namespace, local = vocab.XSDNamespaceURI, strings.TrimPrefix(local, "xs:")
	}
	name, ok := rt.ResolveName(namespace, local).LookupQName()
	if !ok {
		t.Fatalf("ResolveName(%q) is unknown", local)
	}
	typ, ok := rt.LookupGlobalType(name)
	if !ok {
		t.Fatalf("GlobalType(%q) is missing", local)
	}
	return typ
}

func TestTypeDerivationFromAUnionFollowsItsMembers(t *testing.T) {
	t.Parallel()

	rt := compileStartSchema(t, `
<xs:simpleType name="member"><xs:restriction base="xs:string"/></xs:simpleType>
<xs:simpleType name="memberOfMember"><xs:restriction base="member"><xs:maxLength value="8"/></xs:restriction></xs:simpleType>
<xs:simpleType name="restrictsNested"><xs:restriction base="memberOfMember"><xs:maxLength value="4"/></xs:restriction></xs:simpleType>
<xs:simpleType name="number"><xs:restriction base="xs:int"/></xs:simpleType>
<xs:simpleType name="restrictsNumber"><xs:restriction base="number"><xs:minInclusive value="0"/></xs:restriction></xs:simpleType>
<xs:simpleType name="inner"><xs:union memberTypes="xs:boolean xs:date"/></xs:simpleType>
<xs:simpleType name="pure"><xs:union memberTypes="xs:float xs:double"/></xs:simpleType>
<xs:simpleType name="constrained"><xs:restriction base="pure"><xs:pattern value="1.*"/></xs:restriction></xs:simpleType>
<xs:simpleType name="outside"><xs:restriction base="xs:token"/></xs:simpleType>
<xs:simpleType name="listOfMember"><xs:list itemType="member"/></xs:simpleType>
<xs:simpleType name="union"><xs:union memberTypes="number memberOfMember member inner constrained"/></xs:simpleType>
<xs:simpleType name="unionRestriction"><xs:restriction base="union"/></xs:simpleType>
<xs:element name="root" type="union"/>`)

	for _, base := range []string{"union", "unionRestriction"} {
		for _, test := range []struct {
			derived string
			want    bool
		}{
			{"number", true},
			{"member", true},
			{"memberOfMember", true},
			{"restrictsNumber", true},
			{"restrictsNested", true},
			{"xs:boolean", true},
			{"xs:date", true},
			{"constrained", true},
			{"xs:float", false},
			{"xs:double", false},
			{"outside", false},
			{"xs:string", false},
			{"xs:int", false},
			{"listOfMember", false},
			{"unionRestriction", true},
			{"union", base == "union"},
		} {
			mask, derived := rt.LookupTypeDerivation(globalTypeID(t, rt, test.derived), globalTypeID(t, rt, base))
			wantMask := DerivationRestriction
			if test.derived == base || !test.want {
				wantMask = 0
			}
			if derived != test.want || mask != wantMask {
				t.Errorf("TypeDerivation(%s, %s) = %02b, %v; want %02b, %v", test.derived, base, mask, derived, wantMask, test.want)
			}
		}
	}
	for _, member := range []string{"xs:float", "xs:double"} {
		if mask, derived := rt.LookupTypeDerivation(globalTypeID(t, rt, member), globalTypeID(t, rt, "constrained")); derived {
			t.Errorf("TypeDerivation(%s, constrained) = %02b, true; a union with facets passes no derivation to its members", member, mask)
		}
	}
}

func TestTypeDerivationFromAWideUnionFindsEachMember(t *testing.T) {
	const members = 67
	var body strings.Builder
	memberTypes := make([]string, members)
	for i := range members {
		fmt.Fprintf(&body, `<xs:simpleType name="m%d"><xs:restriction base="xs:string"/></xs:simpleType>`, i)
		fmt.Fprintf(&body, `<xs:simpleType name="r%d"><xs:restriction base="m%d"><xs:maxLength value="4"/></xs:restriction></xs:simpleType>`, i, i)
		fmt.Fprintf(&body, `<xs:simpleType name="o%d"><xs:restriction base="xs:string"/></xs:simpleType>`, i)
		// Declaration order is not the order the index searches in.
		memberTypes[i] = fmt.Sprintf("m%d", (i*29)%members)
	}
	fmt.Fprintf(&body, `<xs:simpleType name="union"><xs:union memberTypes="%s"/></xs:simpleType><xs:element name="root" type="union"/>`, strings.Join(memberTypes, " "))
	rt := compileStartSchema(t, body.String())
	union := globalTypeID(t, rt, "union")
	checkUnionCapacity(t, rt, members)
	restriction := globalTypeID(t, rt, "r0")
	if allocs := testing.AllocsPerRun(100, func() { rt.LookupTypeDerivation(restriction, union) }); allocs != 0 {
		t.Errorf("TypeDerivation(r0, union) allocates %v times, want 0", allocs)
	}
	for i := range members {
		for _, test := range []struct {
			prefix string
			want   bool
		}{{"m", true}, {"r", true}, {"o", false}} {
			name := fmt.Sprintf("%s%d", test.prefix, i)
			if _, derived := rt.LookupTypeDerivation(globalTypeID(t, rt, name), union); derived != test.want {
				t.Errorf("TypeDerivation(%s, union) = %v, want %v", name, derived, test.want)
			}
		}
	}
}

func TestTypeDerivationFromUnionsOfSharedMembers(t *testing.T) {
	t.Parallel()

	var body strings.Builder
	for i := range 4 {
		fmt.Fprintf(&body, `<xs:simpleType name="m%d"><xs:restriction base="xs:string"/></xs:simpleType>`, i)
		fmt.Fprintf(&body, `<xs:simpleType name="r%d"><xs:restriction base="m%d"><xs:maxLength value="4"/></xs:restriction></xs:simpleType>`, i, i)
	}
	body.WriteString(`
<xs:simpleType name="abc"><xs:union memberTypes="m0 m1 m2"/></xs:simpleType>
<xs:simpleType name="cab"><xs:union memberTypes="m2 m0 m1"/></xs:simpleType>
<xs:simpleType name="ab"><xs:union memberTypes="m0 m1"/></xs:simpleType>
<xs:simpleType name="bcd"><xs:union memberTypes="m1 m2 m3"/></xs:simpleType>
<xs:simpleType name="nested"><xs:union memberTypes="ab m2"/></xs:simpleType>
<xs:simpleType name="restricted"><xs:restriction base="cab"/></xs:simpleType>
<xs:simpleType name="withRestriction"><xs:union memberTypes="r1 m0 m1"/></xs:simpleType>
<xs:element name="root" type="abc"/>`)
	rt := compileStartSchema(t, body.String())

	unions := []struct {
		name    string
		members string
		set     string
	}{
		{"abc", "012", "m0 m1 m2"},
		{"cab", "012", "m0 m1 m2"},
		{"ab", "01", "m0 m1"},
		{"bcd", "123", "m1 m2 m3"},
		{"nested", "012", "m0 m1 m2"},
		{"restricted", "012", "m0 m1 m2"},
		{"withRestriction", "01", "m0 m1 r1"},
	}
	for _, union := range unions {
		base := globalTypeID(t, rt, union.name)
		for i := range 4 {
			want := strings.Contains(union.members, fmt.Sprint(i))
			for _, derived := range []string{fmt.Sprintf("m%d", i), fmt.Sprintf("r%d", i)} {
				if _, got := rt.LookupTypeDerivation(globalTypeID(t, rt, derived), base); got != want {
					t.Errorf("TypeDerivation(%s, %s) = %v, want %v", derived, union.name, got, want)
				}
			}
		}
	}

	lists := rt.program.TypeDerivations.unionMembers
	distinct := map[string]int{}
	for _, union := range unions {
		distinct[union.set] = len(union.members)
	}
	want := 0
	raw := 0
	for set, ordered := range distinct {
		raw += 1 + strings.Count(set, " ")
		want += ordered
	}
	checkUnionCapacity(t, rt, raw)
	if got := len(lists) - 2*len(rt.program.TypeDerivations.simpleIn); got != want {
		t.Errorf("the index holds %d ordered members, want %d: each distinct member set once", got, want)
	}
}

func checkUnionCapacity(t *testing.T, rt *Schema, raw int) {
	t.Helper()
	index := rt.program.TypeDerivations
	if got := cap(index.unionMembers) - 2*len(index.simpleIn); got > raw {
		t.Errorf("ordered members retain %d words, want at most %d before pruning", got, raw)
	}
}
