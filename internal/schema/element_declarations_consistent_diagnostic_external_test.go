package schema_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestElementDeclarationsConsistentDiagnosticNamesTheConflictingElement(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="urn:edc" elementFormDefault="qualified">
  <xs:complexType name="t">
    <xs:sequence>
      <xs:element name="first" type="xs:string"/>
      <xs:element name="item" type="xs:string"/>
      <xs:element name="item" type="xs:int"/>
    </xs:sequence>
  </xs:complexType>
</xs:schema>`
	const want = `element declarations with the same name must have the same type: "{urn:edc}item"`
	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
	d, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || d.Code() != xsderrors.CodeSchemaContentModel || d.Message() != want {
		t.Fatalf("Compile() error = %v, want %s %q", err, xsderrors.CodeSchemaContentModel, want)
	}
}
