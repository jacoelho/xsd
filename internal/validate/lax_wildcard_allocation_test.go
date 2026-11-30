package validate

import (
	"strings"
	"testing"
)

func TestLaxWildcardValidationAllocationsMatchKnownName(t *testing.T) {
	rt := compileRuntimeForTest(t, `
<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:s" xmlns:s="urn:s" elementFormDefault="qualified">
  <xs:element name="known" type="xs:anyType"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence><xs:any processContents="lax" maxOccurs="unbounded"/></xs:sequence></xs:complexType>
  </xs:element>
</xs:schema>`)
	pool := NewSessionPool(rt)
	known, err := pool.NewSession(Options{})
	if err != nil {
		t.Fatal(err)
	}
	lax, err := pool.NewSession(Options{})
	if err != nil {
		t.Fatal(err)
	}
	knownDoc := `<s:root xmlns:s="urn:s"><k:known xmlns:k="urn:s"/></s:root>`
	laxDoc := `<s:root xmlns:s="urn:s"><o:unknown xmlns:o="urn:o"/></s:root>`
	for range 10 {
		if err := known.Validate(strings.NewReader(knownDoc)); err != nil {
			t.Fatal(err)
		}
		if err := lax.Validate(strings.NewReader(laxDoc)); err != nil {
			t.Fatal(err)
		}
	}
	knownAllocs := testing.AllocsPerRun(100, func() {
		if err := known.Validate(strings.NewReader(knownDoc)); err != nil {
			panic(err)
		}
	})
	laxAllocs := testing.AllocsPerRun(100, func() {
		if err := lax.Validate(strings.NewReader(laxDoc)); err != nil {
			panic(err)
		}
	})
	if laxAllocs != knownAllocs {
		t.Fatalf("lax wildcard allocations = %.0f, known name = %.0f", laxAllocs, knownAllocs)
	}
}
