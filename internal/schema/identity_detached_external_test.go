package schema_test

import (
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestDetachedIdentityConstraintPublishesNoSelectorBranch(t *testing.T) {
	t.Parallel()
	rt := mustCompile(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:t" targetNamespace="urn:t" elementFormDefault="qualified">
<xs:element name="root"><xs:complexType><xs:sequence>
  <xs:element name="gone" minOccurs="0" maxOccurs="0">
    <xs:complexType><xs:sequence><xs:element name="k" type="xs:string"/></xs:sequence></xs:complexType>
    <xs:key name="detached"><xs:selector xpath="p:k"/><xs:field xpath="."/></xs:key>
  </xs:element>
  <xs:element name="k" type="xs:string" maxOccurs="unbounded"/>
</xs:sequence></xs:complexType>
<xs:key name="owned"><xs:selector xpath="p:k"/><xs:field xpath="."/></xs:key>
</xs:element></xs:schema>`)
	dispatch := rt.IdentityDispatch()
	_, err := rt.DiagnosticIdentityName(2)
	expectCode(t, err, xsderrors.CodeInternalInvariant)
	ids := map[string]schema.IdentityConstraintID{}
	for _, id := range []schema.IdentityConstraintID{0, 1} {
		name, err := rt.DiagnosticIdentityName(id)
		if err != nil {
			t.Fatalf("DiagnosticIdentityName(%d): %v", id, err)
		}
		ids[name.Local] = id
	}
	owned := ids["owned"]
	if len(ids) != 2 {
		t.Fatalf("published identity constraints = %v, want detached and owned", ids)
	}
	k, ok := rt.ResolveName("urn:t", "k").LookupQName()
	if !ok {
		t.Fatal("LookupQName(k) failed")
	}
	branches := slices.Collect(dispatch.SelectorExact(k).All())
	if len(branches) != 1 {
		t.Fatalf("SelectorExact(k) = %d branches, want only the owned constraint's", len(branches))
	}
	if branches[0].Constraint() != owned {
		t.Fatalf("SelectorExact(k) branch constraint = %d, want owned %d", branches[0].Constraint(), owned)
	}
}

func TestSchemaWithOnlyDetachedIdentityConstraintsHasNoneToEvaluate(t *testing.T) {
	t.Parallel()
	rt := mustCompile(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xs:element name="root"><xs:complexType><xs:sequence>
  <xs:element name="gone" minOccurs="0" maxOccurs="0">
    <xs:complexType><xs:attribute name="a"/></xs:complexType>
    <xs:key name="detached"><xs:selector xpath="."/><xs:field xpath="@a"/></xs:key>
  </xs:element>
</xs:sequence></xs:complexType></xs:element></xs:schema>`)
	if rt.HasIdentityConstraints() {
		t.Fatal("HasIdentityConstraints() = true for a schema whose only constraint is detached")
	}
	if name, err := rt.DiagnosticIdentityName(0); err != nil || name.Local != "detached" {
		t.Fatalf("DiagnosticIdentityName(0) = %+v, %v; want the detached constraint published", name, err)
	}
	_, err := rt.DiagnosticIdentityName(1)
	expectCode(t, err, xsderrors.CodeInternalInvariant)
}

func TestKeyNoInstanceReachesLeavesNoConstraintToEvaluate(t *testing.T) {
	t.Parallel()
	const keyed = `<xs:element name="inner"><xs:complexType><xs:sequence><xs:element name="k" type="xs:string" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
  <xs:key name="hidden"><xs:selector xpath="k"/><xs:field xpath="."/></xs:key></xs:element>`
	for _, test := range []struct {
		name   string
		group  string
		holder string
	}{
		{name: "two levels inside a zero-count element", holder: `<xs:element name="gone" minOccurs="0" maxOccurs="0"><xs:complexType><xs:sequence>
  <xs:element name="mid"><xs:complexType><xs:sequence>` + keyed + `</xs:sequence></xs:complexType></xs:element>
</xs:sequence></xs:complexType></xs:element>`},
		{name: "under a zero-count sequence", holder: `<xs:sequence minOccurs="0" maxOccurs="0">` + keyed + `</xs:sequence>`},
		{name: "in a group referenced only under a zero-count element", group: `<xs:group name="G"><xs:sequence>` + keyed + `</xs:sequence></xs:group>`, holder: `<xs:element name="gone" minOccurs="0" maxOccurs="0"><xs:complexType><xs:group ref="G"/></xs:complexType></xs:element>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			rt := mustCompile(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`+test.group+`
<xs:element name="root"><xs:complexType><xs:sequence>`+test.holder+`<xs:element name="live" type="xs:string"/></xs:sequence></xs:complexType></xs:element>
</xs:schema>`)
			if rt.HasIdentityConstraints() {
				t.Error("HasIdentityConstraints() = true, want false for a key no instance element reaches")
			}
			if name, err := rt.DiagnosticIdentityName(0); err != nil || name.Local != "hidden" {
				t.Fatalf("DiagnosticIdentityName(0) = %+v, %v; want the declared key", name, err)
			}
			_, err := rt.DiagnosticIdentityName(1)
			expectCode(t, err, xsderrors.CodeInternalInvariant)
		})
	}
}
