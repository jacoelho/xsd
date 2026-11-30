package xsd_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestRejectedWildcardIDDoesNotPublishIdentity(t *testing.T) {
	t.Parallel()

	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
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
	engine, err := xsd.Compile(xsd.Bytes("wildcard-id-recovery.xsd", []byte(schema)))
	if err != nil {
		t.Fatal(err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{MaxErrors: 10})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		err = session.Validate(strings.NewReader(`<root><bad b="B"/><good b="B"/><ref to="B"/></root>`))
		diagnostics := xsderrors.Flatten(err)
		if len(diagnostics) != 1 {
			t.Fatalf("Validate() diagnostics = %v, want only the wildcard ID conflict", diagnostics)
		}
		var diagnostic *xsderrors.Error
		if !errors.As(diagnostics[0], &diagnostic) || diagnostic.Code() != xsderrors.CodeValidationAttribute {
			t.Fatalf("Validate() = %v, want validation.attribute without leaked ID or unique-field registration", err)
		}
		if err := session.Validate(strings.NewReader(`<root><bad/><good b="B"/><ref to="B"/></root>`)); err != nil {
			t.Fatalf("valid document after wildcard rejection: %v", err)
		}
	}
}
