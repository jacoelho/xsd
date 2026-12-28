package schema_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestNamespaceOfASchemaLiteralCountsTowardMaxSchemaNames(t *testing.T) {
	t.Parallel()
	for _, literal := range []struct {
		name  string
		union bool
		body  func(value string) string
	}{
		{name: "enumeration", body: func(value string) string {
			return `<xs:simpleType name="colour"><xs:restriction base="xs:QName"><xs:enumeration value="` + value + `"/></xs:restriction></xs:simpleType>`
		}},
		{name: "union default", union: true, body: func(value string) string {
			return `<xs:attribute name="colour" default="` + value + `"><xs:simpleType><xs:union memberTypes="xs:QName xs:string"/></xs:simpleType></xs:attribute>`
		}},
		{name: "union enumeration", union: true, body: func(value string) string {
			return `<xs:simpleType name="colour"><xs:restriction><xs:simpleType><xs:union memberTypes="xs:QName xs:string"/></xs:simpleType><xs:enumeration value="` + value + `"/></xs:restriction></xs:simpleType>`
		}},
		{name: "default", body: func(value string) string {
			return `<xs:attribute name="colour" type="xs:QName" default="` + value + `"/>`
		}},
		{name: "fixed", body: func(value string) string {
			return `<xs:element name="colour" type="xs:QName" fixed="` + value + `"/>`
		}},
	} {
		t.Run(literal.name, func(t *testing.T) {
			t.Parallel()
			compile := func(value string, names int) error {
				text := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:t="urn:t" xmlns:o="urn:o" targetNamespace="urn:t">
  ` + literal.body(value) + `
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
			if literal.union {
				if err := compile("unbound:red", names); err != nil {
					t.Fatalf("unbound QName should fall through to string: %v", err)
				}
			}
			err := compile("o:red", names)
			if err == nil {
				t.Fatalf("a value in another namespace compiled under MaxSchemaNames %d, enough without it", names)
			}
			expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaLimit)
			if diagnostic, ok := errors.AsType[*xsderrors.Error](err); !ok || diagnostic.Path() != "schema.xsd" || diagnostic.Line() != 2 {
				t.Fatalf("Compile(MaxSchemaNames=%d) error = %v, want it located at the value on line 2 of schema.xsd", names, err)
			}
			if err := compile("o:red", names+1); err != nil {
				t.Fatalf("a value in another namespace under MaxSchemaNames %d: %v", names+1, err)
			}
		})
	}
}
