package schema_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestNotationTypeUseRequiresEffectiveEnumeration(t *testing.T) {
	for _, consumer := range []struct{ name, body string }{
		{"global attribute", `<xs:attribute name="a" type="T"/>`},
		{"local attribute in unused type", `<xs:complexType name="C"><xs:attribute name="a" type="T"/></xs:complexType>`},
		{"simple content in unused type", `<xs:complexType name="C"><xs:simpleContent><xs:extension base="T"/></xs:simpleContent></xs:complexType>`},
	} {
		for _, enumerated := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/enumerated=%t", consumer.name, enumerated), func(t *testing.T) {
				base := "Alias"
				declarations := `<xs:simpleType name="Alias"><xs:restriction base="xs:NOTATION"/></xs:simpleType>`
				if enumerated {
					declarations += `<xs:simpleType name="E"><xs:restriction base="Alias"><xs:enumeration value="n"/></xs:restriction></xs:simpleType>`
					base = "E"
				}
				declarations += `<xs:simpleType name="T"><xs:restriction base="` + base + `"/></xs:simpleType>`
				text := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:notation name="n" public="urn:n"/>` + declarations + consumer.body + `</xs:schema>`
				compiled, err := schema.Compile(schema.Options{}, []source.Source{source.Bytes("notation-use.xsd", []byte(text))})
				if enumerated {
					if err != nil || compiled == nil {
						t.Fatalf("Compile() = %v, %v; want enumerated inherited use admitted", compiled, err)
					}
					return
				}
				expectCategoryCode(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaFacet)
				if compiled != nil {
					t.Fatal("Compile() published a bare NOTATION use")
				}
				diagnostic, ok := errors.AsType[*xsderrors.Error](err)
				if !ok || diagnostic.Path() != "notation-use.xsd" || diagnostic.Line() == 0 {
					t.Fatalf("Compile() error = %v; want source path and line", err)
				}
			})
		}
	}
}
