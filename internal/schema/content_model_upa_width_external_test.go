package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
)

// Two element particles of one name compete for the same item in a choice, in
// an all group and among the optional members of a sequence, and a wildcard
// competes with the elements whose namespace it admits (Structures §3.8.6,
// Schema Component Constraint: Unique Particle Attribution), however many
// particles stand between or beside them.
func TestUPAViolationIsFoundAtEveryWidth(t *testing.T) {
	t.Parallel()
	const elementOccurs = ` minOccurs="0"`
	elements := func(count int) []string {
		members := make([]string, count)
		for i := range members {
			members[i] = fmt.Sprintf(`<xs:element name="e%d" type="xs:string"%s/>`, i, elementOccurs)
		}
		return members
	}
	compile := func(compositor string, members []string) error {
		text := upaSchema(`<xs:complexType name="T"><xs:` + compositor + `>` + strings.Join(members, "") + `</xs:` + compositor + `></xs:complexType>`)
		_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("width.xsd", []byte(text))})
		return err
	}
	for _, compositor := range []string{"choice", "all", "sequence"} {
		for _, width := range []int{2, 3, 16, 17, 18, 64} {
			t.Run(fmt.Sprintf("%s of %d", compositor, width), func(t *testing.T) {
				t.Parallel()
				if err := compile(compositor, elements(width)); err != nil {
					t.Fatalf("distinct names: Compile() error = %v", err)
				}
				for _, repeated := range []int{0, width - 2} {
					members := append(elements(width-1), fmt.Sprintf(`<xs:element name="e%d" type="xs:string"%s/>`, repeated, elementOccurs))
					want := fmt.Sprintf(`element "{urn:t}e%d" and element "{urn:t}e%d" overlap`, repeated, repeated)
					if err := compile(compositor, members); err == nil || !strings.Contains(err.Error(), want) {
						t.Fatalf("e%d repeated as the last member: Compile() error = %v, want a UPA violation holding %q", repeated, err, want)
					}
				}
				if compositor == "all" {
					return
				}
				other := append(elements(width-1), `<xs:any namespace="##other" processContents="skip" minOccurs="0"/>`)
				if err := compile(compositor, other); err != nil {
					t.Fatalf("wildcard of other namespaces: Compile() error = %v", err)
				}
				target := append(elements(width-1), `<xs:any namespace="##targetNamespace" processContents="skip" minOccurs="0"/>`)
				if err := compile(compositor, target); err == nil || !strings.Contains(err.Error(), "UPA violation") {
					t.Fatalf("wildcard of the target namespace: Compile() error = %v, want a UPA violation", err)
				}
			})
		}
	}
}
