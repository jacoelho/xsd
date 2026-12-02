package schema_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestRegexNodeLimitReportsLimitWithLocation(t *testing.T) {
	const prefix = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="TooMany"><xs:restriction base="xs:string"><xs:pattern value="`
	const suffix = `"/></xs:restriction></xs:simpleType>
</xs:schema>`
	xsdText := prefix + strings.Repeat("a", 100_001) + suffix

	_, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("regex-node-limit.xsd", []byte(xsdText))})
	diagnostic, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("Compile() error = %v, want schema diagnostic", err)
	}
	if diagnostic.Category() != xsderrors.CategorySchema || diagnostic.Code() != xsderrors.CodeSchemaLimit {
		t.Fatalf("Compile() diagnostic = %s/%s, want %s/%s", diagnostic.Category(), diagnostic.Code(), xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	}
	if diagnostic.Path() != "regex-node-limit.xsd" || diagnostic.Line() != 2 || diagnostic.Column() == 0 {
		t.Fatalf("Compile() location = %q:%d:%d, want regex-node-limit.xsd at line 2", diagnostic.Path(), diagnostic.Line(), diagnostic.Column())
	}
}
