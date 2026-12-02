package schema_test

import (
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestEnumerationNamespaceCountsTowardMaxSchemaNames(t *testing.T) {
	t.Parallel()
	compile := func(value string, names int) error {
		text := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" xmlns:o="urn:o" targetNamespace="urn:t">
  <xs:simpleType name="colour"><xs:restriction base="xs:QName"><xs:enumeration value="` + value + `"/></xs:restriction></xs:simpleType>
</xs:schema>`
		_, err := schema.Compile(schema.Options{MaxSchemaNames: names}, []source.Source{source.Bytes("schema.xsd", []byte(text))})
		return err
	}
	names := 1
	for compile("t:red", names) != nil {
		if names++; names > 10_000 {
			t.Fatal("the schema fails to compile at every MaxSchemaNames up to 10000")
		}
	}
	if err := compile("o:red", names); err == nil {
		t.Fatalf("an enumeration value in another namespace compiled under MaxSchemaNames %d, enough without it", names)
	} else {
		expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
	}
	if err := compile("o:red", names+1); err != nil {
		t.Fatalf("an enumeration value in another namespace under MaxSchemaNames %d: %v", names+1, err)
	}
}
