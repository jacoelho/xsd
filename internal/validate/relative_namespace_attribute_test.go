package validate

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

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
