package validate_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
)

const rejectedChildSchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="seq">
    <xs:complexType><xs:sequence>
      <xs:element name="a" type="xs:string"/>
      <xs:element name="b" type="xs:string"/>
    </xs:sequence></xs:complexType>
  </xs:element>
  <xs:element name="counted">
    <xs:complexType><xs:sequence>
      <xs:element name="a" type="xs:string" minOccurs="2" maxOccurs="2"/>
      <xs:element name="b" type="xs:string"/>
    </xs:sequence></xs:complexType>
  </xs:element>
  <xs:element name="all">
    <xs:complexType><xs:all>
      <xs:element name="a" type="xs:string"/>
      <xs:element name="b" type="xs:string"/>
    </xs:all></xs:complexType>
  </xs:element>
</xs:schema>`

func TestRejectedChildLeavesParentContentWhereItWas(t *testing.T) {
	t.Parallel()
	pool := validate.NewSessionPool(compileSchema(t, rejectedChildSchema))
	for _, test := range []struct {
		name, doc string
		want      []string
	}{
		{
			name: "sequence before its first particle",
			doc:  `<seq><zz/><a>1</a><b>1</b></seq>`,
			want: []string{"validation.element@/seq"},
		},
		{
			name: "sequence between its particles",
			doc:  `<seq><a>1</a><zz/><b>1</b></seq>`,
			want: []string{"validation.element@/seq"},
		},
		{
			name: "sequence twice in a row",
			doc:  `<seq><a>1</a><zz/><zz/><b>1</b></seq>`,
			want: []string{"validation.element@/seq", "validation.element@/seq"},
		},
		{
			name: "occurrence count in progress",
			doc:  `<counted><a>1</a><zz/><a>1</a><b>1</b></counted>`,
			want: []string{"validation.element@/counted"},
		},
		{
			name: "all group before any term",
			doc:  `<all><zz/><b>1</b><a>1</a></all>`,
			want: []string{"validation.element@/all"},
		},
		{
			name: "all group term repeated",
			doc:  `<all><a>1</a><a>1</a><b>1</b></all>`,
			want: []string{"validation.element@/all"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := pool.Validate(strings.NewReader(test.doc), validate.Options{MaxErrors: 10})
			if got := codePaths(t, err); !slices.Equal(got, test.want) {
				t.Fatalf("diagnostics = %v, want %v", got, test.want)
			}
		})
	}
}
