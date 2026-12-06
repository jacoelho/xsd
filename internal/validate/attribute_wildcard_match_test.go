package validate

import (
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
)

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
		id, ok := rt.LookupGlobalElement(resolveKnownNameForTest(t, rt, "urn:test", local))
		if !ok {
			t.Fatalf("missing element %s", local)
		}
		var start schema.TypeStart
		rt.ElementStart(id, &start)
		uses, isComplex := rt.AttributeUses(start.Type)
		if !isComplex {
			t.Fatalf("%s has a simple type", local)
		}
		return uses.Wildcard()
	}
	knownName, ok := rt.ResolveName("urn:test", "known").LookupQName()
	if !ok {
		t.Fatal("missing global attribute name")
	}
	knownID, found := rt.LookupGlobalAttribute(knownName)
	if !found {
		t.Fatal("global attribute is not declared")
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
