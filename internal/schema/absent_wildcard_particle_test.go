package schema

import (
	"fmt"
	"testing"
)

// A wildcard particle with maxOccurs 0 corresponds to no component
// (Structures §3.8.2), so it interns no namespace and retains no wildcard:
// a schema compiles under the same least limits with and without it.
func TestAbsentWildcardParticleCostsNothing(t *testing.T) {
	t.Parallel()

	const schemaText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:t">
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="a" type="xs:string"/>
    %s
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`
	const absentAny = `<xs:any minOccurs="0" maxOccurs="0" namespace="urn:absent:1 urn:absent:2 urn:absent:3"/>`
	for _, placement := range []struct {
		name     string
		particle string
	}{
		{name: "in a sequence", particle: "%s"},
		{name: "in a zero-count sequence", particle: `<xs:sequence minOccurs="0" maxOccurs="0">%s</xs:sequence>`},
	} {
		t.Run(placement.name, func(t *testing.T) {
			t.Parallel()
			with := fmt.Sprintf(schemaText, fmt.Sprintf(placement.particle, absentAny))
			without := fmt.Sprintf(schemaText, fmt.Sprintf(placement.particle, ""))
			for _, limit := range []struct {
				name string
				set  func(*Options, int)
			}{
				{name: "MaxSchemaNames", set: func(o *Options, v int) { o.MaxSchemaNames = v }},
				{name: "MaxSchemaDependencySteps", set: func(o *Options, v int) { o.MaxSchemaDependencySteps = v }},
			} {
				want := minimalPassingLimit(t, without, limit.set)
				if got := minimalPassingLimit(t, with, limit.set); got != want {
					t.Errorf("%s: least limit = %d, want %d as without the absent wildcard", limit.name, got, want)
				}
			}
			if got, want := len(compiledTestBuild(t, with).Wildcards), len(compiledTestBuild(t, without).Wildcards); got != want {
				t.Errorf("wildcards = %d, want %d as without the absent wildcard", got, want)
			}
		})
	}
}
