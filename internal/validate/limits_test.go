package validate

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestInstanceTextLimitCountsTheTextAnElementKeeps(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="simple" type="xs:string"/>
  <xs:element name="mixedFixed" fixed="12345"><xs:complexType mixed="true"/></xs:element>
  <xs:element name="mixed"><xs:complexType mixed="true"/></xs:element>
</xs:schema>`)
	tests := []struct {
		name     string
		instance string
		wantCol  int64
	}{
		{name: "simple content at the limit", instance: `<simple>12345</simple>`},
		{name: "simple content over the limit", instance: `<simple>123456</simple>`, wantCol: 9},
		{name: "simple content over the limit at its second token", instance: `<simple>123<!--c-->456</simple>`, wantCol: 20},
		{name: "mixed content with a fixed value at the limit", instance: `<mixedFixed>12345</mixedFixed>`},
		{name: "mixed content with a fixed value over the limit", instance: `<mixedFixed>123456</mixedFixed>`, wantCol: 13},
		{name: "mixed content without a fixed value keeps no text", instance: `<mixed>123456</mixed>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			session, err := newSessionForTest(rt, Options{MaxInstanceTextBytes: 5})
			if err != nil {
				t.Fatal(err)
			}
			err = session.Validate(strings.NewReader(tt.instance))
			if tt.wantCol == 0 {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			requireCode(t, err, xsderrors.CodeValidationLimit)
			if !strings.Contains(err.Error(), "6 exceeds MaxInstanceTextBytes=5") {
				t.Fatalf("Validate() error = %v", err)
			}
			element := tt.instance[1:strings.IndexByte(tt.instance, '>')]
			expectXSDLocation(t, err, "/"+element, 1, tt.wantCol)
		})
	}
}
