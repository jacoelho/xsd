package validate

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestAttributeSeenTracksBitsetAndSliceSlots(t *testing.T) {
	t.Parallel()

	var scratch []bool
	bitset := newAttributeSeenWithScratch(2, &scratch)
	if scratch != nil {
		t.Fatalf("inline attribute presence allocated scratch: %v", scratch)
	}
	if !bitset.mark(1) {
		t.Fatal("first bitset mark failed")
	}
	if bitset.mark(1) {
		t.Fatal("duplicate bitset mark succeeded")
	}
	if !bitset.has(1) || bitset.has(0) {
		t.Fatalf("bitset has states = slot0:%v slot1:%v", bitset.has(0), bitset.has(1))
	}

	const slot = 65
	slice := newAttributeSeenWithScratch(70, &scratch)
	if !slice.mark(slot) {
		t.Fatal("first slice mark failed")
	}
	if slice.mark(slot) {
		t.Fatal("duplicate slice mark succeeded")
	}
	if !slice.has(slot) || slice.has(1) {
		t.Fatalf("slice has states = slot1:%v slot%d:%v", slice.has(1), slot, slice.has(slot))
	}
}

func TestAttributeSeenScratchIsClearedBeforeReuse(t *testing.T) {
	var scratch []bool
	seen := newAttributeSeenWithScratch(70, &scratch)
	if !seen.mark(69) {
		t.Fatal("first mark failed")
	}
	retained := &scratch[0]

	seen = newAttributeSeenWithScratch(70, &scratch)
	if &scratch[0] != retained {
		t.Fatal("attribute presence scratch was not reused")
	}
	if !seen.mark(69) {
		t.Fatal("reused attribute presence scratch retained a mark")
	}

	retained = &scratch[0]
	seen = newAttributeSeenWithScratch(maxRetainedSliceCap+1, &scratch)
	if &scratch[0] != retained {
		t.Fatal("oversized attribute presence replaced retained scratch")
	}
	if !seen.mark(maxRetainedSliceCap) || !seen.has(maxRetainedSliceCap) {
		t.Fatal("oversized attribute presence did not track final slot")
	}
}

func TestMatchAttributeWildcard(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:test" targetNamespace="urn:test">
  <xs:attribute name="known" type="xs:string"/>
  <xs:element name="strict"><xs:complexType><xs:anyAttribute processContents="strict"/></xs:complexType></xs:element>
  <xs:element name="lax"><xs:complexType><xs:anyAttribute processContents="lax"/></xs:complexType></xs:element>
  <xs:element name="skip"><xs:complexType><xs:anyAttribute processContents="skip"/></xs:complexType></xs:element>
  <xs:element name="local"><xs:complexType><xs:anyAttribute namespace="##local" processContents="strict"/></xs:complexType></xs:element>
</xs:schema>`)
	wildcard := func(local string) schema.WildcardID {
		id, ok := rt.GlobalElement(resolveKnownNameForTest(t, rt, "urn:test", local))
		if !ok {
			t.Fatalf("missing element %s", local)
		}
		var start schema.TypeStart
		declaration, ok := rt.ElementStart(id, &start)
		if !ok {
			t.Fatalf("missing declaration %s", local)
		}
		uses, has, valid := rt.AttributeUseSetForType(declaration.Type)
		if !has || !valid {
			t.Fatalf("attribute uses for %s = has %v, valid %v", local, has, valid)
		}
		return uses.Wildcard()
	}
	knownName, ok := rt.LookupQName("urn:test", "known")
	if !ok {
		t.Fatal("missing global attribute name")
	}
	knownID, found, valid := rt.GlobalAttribute(knownName)
	if !found || !valid {
		t.Fatalf("global attribute = found %v, valid %v", found, valid)
	}
	missingName := resolveKnownNameForTest(t, rt, "urn:test", "strict")
	tests := []struct {
		name     string
		wildcard schema.WildcardID
		rn       schema.RuntimeName
		want     attributeWildcardMatch
		valid    bool
	}{
		{
			name:     "no wildcard",
			wildcard: schema.NoWildcard,
			valid:    true,
		},
		{
			name:     "invalid wildcard",
			wildcard: schema.WildcardID(999),
		},
		{
			name:     "namespace not allowed",
			wildcard: wildcard("local"),
			rn:       rt.ResolveName("urn:not-local", "x"),
			valid:    true,
		},
		{
			name:     "skip",
			wildcard: wildcard("skip"),
			rn:       rt.ResolveName("urn:any", "x"),
			want:     attributeWildcardMatch{disposition: attributeWildcardSkip},
			valid:    true,
		},
		{
			name:     "lax missing",
			wildcard: wildcard("lax"),
			rn:       rt.ResolveName("urn:any", "x"),
			want:     attributeWildcardMatch{disposition: attributeWildcardLaxMissing},
			valid:    true,
		},
		{
			name:     "lax known missing global",
			wildcard: wildcard("lax"),
			rn:       missingName,
			want:     attributeWildcardMatch{disposition: attributeWildcardLaxMissing},
			valid:    true,
		},
		{
			name:     "strict missing",
			wildcard: wildcard("strict"),
			rn:       rt.ResolveName("urn:any", "x"),
			want:     attributeWildcardMatch{disposition: attributeWildcardStrictMissing},
			valid:    true,
		},
		{
			name:     "known global",
			wildcard: wildcard("strict"),
			rn:       rt.ResolveName("urn:test", "known"),
			want:     attributeWildcardMatch{attribute: knownID, disposition: attributeWildcardDeclared},
			valid:    true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, valid := matchAttributeWildcard(rt, tc.wildcard, tc.rn)
			if valid != tc.valid || got != tc.want {
				t.Fatalf("matchAttributeWildcard() = %+v/%v, want %+v/%v", got, valid, tc.want, tc.valid)
			}
		})
	}
}

func TestRelativeNamespaceAttributeIsNotReservedOrDropped(t *testing.T) {
	t.Parallel()

	// A strict wildcard over the "xmlns" namespace makes a dropped attribute
	// observable: keeping p:value requires a global declaration it lacks.
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root">
    <xs:complexType><xs:anyAttribute namespace="xmlns" processContents="strict"/></xs:complexType>
  </xs:element>
</xs:schema>`
	rt := compileRuntimeForTest(t, xsdText)
	integrationSession, err := newSessionForTest(rt, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := integrationSession.Validate(strings.NewReader(`<root xmlns:p="xmlns" p:value="v"/>`)); err == nil {
		t.Fatal("Validate() dropped an ordinary relative-namespace attribute")
	} else {
		expectXSDCode(t, err, xsderrors.CodeValidationAttribute)
	}
	if err := integrationSession.Validate(strings.NewReader(`<root xmlns:p="xmlns"/>`)); err != nil {
		t.Fatalf("Validate() rejected a bare relative-namespace declaration: %v", err)
	}
}
