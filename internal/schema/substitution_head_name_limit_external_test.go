package schema_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestNameLimitBreachOnASubstitutionGroupHeadNameIsLocatedAtTheMember(t *testing.T) {
	t.Parallel()

	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="member" substitutionGroup="undeclaredHead"/>
</xs:schema>`
	least, err := schema.BuiltinNameCountForTest()
	if err != nil {
		t.Fatal(err)
	}
	var last *xsderrors.Error
	for limit := least; ; limit++ {
		_, err := schema.Compile(schema.Options{MaxSchemaNames: limit}, []source.Source{source.Bytes("schema.xsd", []byte(xsdText))})
		if err == nil {
			break
		}
		if limit > least+100 {
			t.Fatalf("Compile(MaxSchemaNames: %d) error = %v, want success within 100 names of the built-in ones", limit, err)
		}
		d, ok := errors.AsType[*xsderrors.Error](err)
		if !ok || d.Code() != xsderrors.CodeSchemaLimit {
			t.Fatalf("Compile(MaxSchemaNames: %d) error = %v, want schema.limit", limit, err)
		}
		last = d
	}
	if last == nil {
		t.Fatal("no MaxSchemaNames below the names the schema needs was breached")
	}
	if last.Path() != "schema.xsd" || last.Line() != 2 || last.Column() != 3 {
		t.Fatalf("breach interning the head name = %v at %s:%d:%d, want it at the member declaration schema.xsd:2:3", last, last.Path(), last.Line(), last.Column())
	}
}
