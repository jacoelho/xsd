package validate

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestRejectedValueKeepsItsIDsReferenceable(t *testing.T) {
	const (
		twoIDAttributes = "an element must not have more than one attribute of type xs:ID"
		declaredID      = "wildcard ID attribute conflicts with a declared ID attribute use"
		textLimit       = "identity tuple byte limit exceeded: 5000 exceeds MaxIdentityTupleBytes=4096"
		entryLimit      = "identity entry limit exceeded: 4 exceeds MaxIdentityEntries=3"
	)
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:t" xmlns:t="urn:t">
  <xs:attribute name="p" type="xs:ID"/>
  <xs:attribute name="q" type="xs:ID"/>
  <xs:element name="ids"><xs:simpleType><xs:list itemType="xs:ID"/></xs:simpleType></xs:element>
  <xs:element name="ref" type="xs:IDREF"/>
  <xs:element name="open"><xs:complexType><xs:anyAttribute namespace="##targetNamespace"/></xs:complexType></xs:element>
  <xs:element name="owner"><xs:complexType><xs:attribute name="id" type="xs:ID"/><xs:anyAttribute namespace="##targetNamespace"/></xs:complexType></xs:element>
  <xs:element name="r"><xs:complexType><xs:choice minOccurs="0" maxOccurs="unbounded">
    <xs:element ref="t:ids"/><xs:element ref="t:ref"/><xs:element ref="t:open"/><xs:element ref="t:owner"/>
  </xs:choice></xs:complexType></xs:element>
</xs:schema>`)
	for _, test := range []struct {
		name, content string
		entries       int
		want          []string
	}{
		{name: "duplicate before the referenced ID", content: "<ids>a</ids><ids>a b</ids><ref>b</ref>", want: []string{`duplicate ID "a"; first seen at /r/ids`}},
		{name: "duplicate after the referenced ID", content: "<ids>a</ids><ids>b a</ids><ref>b</ref>", want: []string{`duplicate ID "a"; first seen at /r/ids`}},
		{name: "reference before the duplicate", content: "<ref>b</ref><ids>a</ids><ids>a b</ids>", want: []string{`duplicate ID "a"; first seen at /r/ids`}},
		{name: "ID repeated in one value", content: "<ids>a b a c</ids><ref>c</ref>", want: []string{`duplicate ID "a"; first seen at /r/ids`}},
		{name: "two duplicates in one value", content: "<ids>a b</ids><ids>b a</ids>", want: []string{`duplicate ID "b"; first seen at /r/ids`}},
		{name: "reference to no ID", content: "<ids>a</ids><ids>a b</ids><ref>z</ref>", want: []string{`duplicate ID "a"; first seen at /r/ids`, `IDREF "z" does not match any xs:ID value in the document`}},
		{name: "second wildcard ID attribute", content: `<open t:p="a" t:q="b"/><ref>b</ref>`, want: []string{twoIDAttributes}},
		{name: "wildcard ID attribute after the declared one", content: `<owner id="a" t:p="b"/><ref>b</ref>`, want: []string{declaredID}},
		{name: "wildcard ID attribute before the declared one", content: `<owner t:p="b" id="a"/><ref>b</ref>`, want: []string{declaredID}},
		{name: "conflicting wildcard attribute repeats an ID", content: `<ids>b</ids><owner t:p="b"/>`, want: []string{declaredID}},
		{name: "conflicting wildcard attribute holds no ID", content: `<owner t:p="1"/>`, want: []string{declaredID}},
		{name: "text limit in a rejected attribute", content: `<open t:p="a" t:q="` + strings.Repeat("q", 5000) + `"/>`, want: []string{textLimit}},
		{name: "entry limit after a duplicate in its value", content: "<ids>a</ids><ids>a b c d</ids>", entries: 3, want: []string{entryLimit}},
		{name: "entry limit after a duplicate in another value", content: "<ids>a</ids><ids>a</ids><ids>b c d</ids>", entries: 3, want: []string{entryLimit}},
	} {
		t.Run(test.name, func(t *testing.T) {
			session, err := newSessionForTest(rt, Options{MaxIdentityEntries: test.entries})
			if err != nil {
				t.Fatal(err)
			}
			content := strings.NewReplacer("<ids", "<t:ids", "</ids", "</t:ids", "<ref", "<t:ref", "</ref", "</t:ref", "<open", "<t:open", "<owner", "<t:owner").Replace(test.content)
			var got []string
			for _, diagnostic := range xsderrors.Flatten(session.Validate(strings.NewReader(`<t:r xmlns:t="urn:t">` + content + "</t:r>"))) {
				message, ok := errors.AsType[*xsderrors.Error](diagnostic)
				if !ok {
					t.Fatalf("diagnostic %v is no *xsderrors.Error", diagnostic)
				}
				got = append(got, message.Message())
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("%s\ndiagnostics = %q\nwant        = %q", test.content, got, test.want)
			}
		})
	}
}
