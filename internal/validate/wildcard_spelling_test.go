package validate

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/source"
)

// A wildcard's namespace constraint is a set (Structures §3.10.1), so two
// spellings of one set compile alike and reject an instance with one message.
func TestSpellingsOfOneWildcardNamespaceSetBehaveAlike(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		target    string
		spellings [2]string
	}{
		{name: "the target namespace", target: ` targetNamespace="urn:t" xmlns="urn:t"`, spellings: [2]string{"##targetNamespace", "urn:t"}},
		{name: "the absent namespace", spellings: [2]string{"##local", "##targetNamespace"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var messages, repeated [2]string
			for i, spelling := range tt.spellings {
				schema := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"` + tt.target + ` elementFormDefault="qualified">
<xs:element name="root"><xs:complexType><xs:sequence><xs:any namespace="` + spelling + `" processContents="skip"/></xs:sequence></xs:complexType></xs:element>
</xs:schema>`
				rt, err := compileSources([]source.Source{source.Bytes("schema.xsd", []byte(schema))})
				if err != nil {
					t.Fatalf("namespace=%q: compile error = %v", spelling, err)
				}
				session, err := newSessionForTest(rt, Options{})
				if err != nil {
					t.Fatal(err)
				}
				document := `<root` + strings.Replace(tt.target, ` targetNamespace="urn:t"`, "", 1) + `><other xmlns="urn:other"/></root>`
				err = session.Validate(strings.NewReader(document))
				if err == nil {
					t.Fatalf("namespace=%q: instance with an element outside the set is valid", spelling)
				}
				messages[i] = err.Error()

				ambiguous := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"` + tt.target + `>
<xs:complexType name="c"><xs:sequence maxOccurs="2"><xs:any namespace="` + spelling + `" maxOccurs="2"/><xs:any namespace="` + tt.spellings[1-i] + `"/></xs:sequence></xs:complexType>
</xs:schema>`
				_, err = compileSources([]source.Source{source.Bytes("schema.xsd", []byte(ambiguous))})
				if err == nil {
					t.Fatalf("namespace=%q then %q: ambiguous model compiled", spelling, tt.spellings[1-i])
				}
				repeated[i] = err.Error()
			}
			if messages[0] != messages[1] {
				t.Fatalf("instance diagnostics differ by spelling:\n%s\n%s", messages[0], messages[1])
			}
			if repeated[0] != repeated[1] {
				t.Fatalf("schema diagnostics differ by spelling:\n%s\n%s", repeated[0], repeated[1])
			}
		})
	}
}
