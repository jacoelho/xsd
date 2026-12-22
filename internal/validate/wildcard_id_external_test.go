package validate_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestRejectedWildcardIDIsBoundAndLeavesItsUniqueFieldOut(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:attribute name="b" type="xs:ID"/>
  <xs:element name="root">
    <xs:complexType><xs:sequence>
      <xs:element name="bad"><xs:complexType><xs:attribute name="a" type="xs:ID"/><xs:anyAttribute processContents="strict"/></xs:complexType></xs:element>
      <xs:element name="good"><xs:complexType><xs:attribute name="b" type="xs:ID" use="required"/></xs:complexType></xs:element>
      <xs:element name="ref"><xs:complexType><xs:attribute name="to" type="xs:IDREF" use="required"/></xs:complexType></xs:element>
    </xs:sequence></xs:complexType>
    <xs:unique name="ids"><xs:selector xpath="bad | good"/><xs:field xpath="@b"/></xs:unique>
  </xs:element>
</xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	session, err := pool.NewSession(validate.Options{MaxErrors: 10})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		err = session.Validate(strings.NewReader(`<root><bad b="B"/><good b="B"/><ref to="B"/></root>`))
		var codes []xsderrors.Code
		for _, diagnostic := range pathDiagnostics(t, err) {
			codes = append(codes, diagnostic.Code())
		}
		if want := []xsderrors.Code{xsderrors.CodeValidationAttribute, xsderrors.CodeValidationType}; !slices.Equal(codes, want) {
			t.Fatalf("Validate() = %v, want the wildcard ID conflict and the duplicate ID, no unique violation", err)
		}
		if err := session.Validate(strings.NewReader(`<root><bad/><good b="B"/><ref to="B"/></root>`)); err != nil {
			t.Fatalf("valid document after wildcard rejection: %v", err)
		}
	}
}
