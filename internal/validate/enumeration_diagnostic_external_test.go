package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestImportedEnumerationDiagnostics(t *testing.T) {
	const dependency = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"
  targetNamespace="http://www.w3.org/1999/xlink" xmlns:xlink="http://www.w3.org/1999/xlink">
  <xs:attribute name="actuate" type="xlink:actuateType"/>
  <xs:simpleType name="actuateType">
    <xs:restriction base="xs:token">
      <xs:enumeration value="onLoad"/>
      <xs:enumeration value="onRequest"/>
    </xs:restriction>
  </xs:simpleType>
</xs:schema>`
	const root = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xlink="http://www.w3.org/1999/xlink"
  targetNamespace="urn:t" xmlns="urn:t" elementFormDefault="qualified">
  <xs:import namespace="http://www.w3.org/1999/xlink" schemaLocation="xlink.xsd"/>
  <xs:element name="P"><xs:complexType><xs:attribute ref="xlink:actuate"/></xs:complexType></xs:element>
  <xs:element name="E" type="xlink:actuateType"/>
</xs:schema>`
	resolver := source.Resolver(func(_, location string) (source.Source, error) {
		if location != "xlink.xsd" {
			return source.Source{}, xsderrors.ErrSchemaNotFound
		}
		return source.Bytes("xlink.xsd", []byte(dependency)), nil
	})
	pool := validate.NewSessionPool(compileSources(t, schema.Options{}, source.Bytes("main.xsd", []byte(root)).WithResolver(resolver)))
	for _, test := range []struct {
		name, document, message, path string
		column                        int64
	}{
		{name: "attribute", document: `<P xmlns="urn:t" xmlns:xlink="http://www.w3.org/1999/xlink" xlink:actuate="bogus"/>`, message: `invalid attribute "{http://www.w3.org/1999/xlink}actuate": value "bogus" is not one of ["onLoad", "onRequest"]`, path: "/P", column: 1},
		{name: "escaped attribute", document: `<P xmlns="urn:t" xmlns:xlink="http://www.w3.org/1999/xlink" xlink:actuate="b&#111;gus"/>`, message: `invalid attribute "{http://www.w3.org/1999/xlink}actuate": value "bogus" is not one of ["onLoad", "onRequest"]`, path: "/P", column: 1},
		{name: "element", document: `<E xmlns="urn:t">bogus</E>`, message: `invalid simple content: value "bogus" is not one of ["onLoad", "onRequest"]`, path: "/E", column: 23},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := pool.Validate(strings.NewReader(test.document), validate.Options{})
			expectValidationCode(t, err, xsderrors.CodeValidationFacet)
			assertStartDiagnostics(t, err, []startDiagnostic{{code: xsderrors.CodeValidationFacet, path: test.path, line: 1, column: test.column}})
			if got := err.Error(); !strings.HasSuffix(got, test.message) {
				t.Fatalf("diagnostic = %q, want suffix %q", got, test.message)
			}
		})
	}
}

func TestLargeEnumerationDiagnostics(t *testing.T) {
	var xsdText strings.Builder
	xsdText.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="code"><xs:restriction base="xs:token">`)
	for i := 12; i >= 1; i-- {
		fmt.Fprintf(&xsdText, `<xs:enumeration value="c%02d"/>`, i)
	}
	xsdText.WriteString(`</xs:restriction></xs:simpleType>
  <xs:simpleType name="narrow"><xs:restriction base="code">`)
	for i := 9; i >= 1; i-- {
		fmt.Fprintf(&xsdText, `<xs:enumeration value="c%02d"/>`, i)
	}
	xsdText.WriteString(`</xs:restriction></xs:simpleType>
  <xs:element name="E" type="code"/>
  <xs:element name="N" type="narrow"/>
  <xs:element name="P"><xs:complexType><xs:attribute name="a" type="code"/></xs:complexType></xs:element>
</xs:schema>`)
	pool := validate.NewSessionPool(compileSchema(t, xsdText.String()))
	const code = `["c12", "c11", "c10", "c09", "c08", "c07", "c06", "c05", ...]`
	const narrow = `["c09", "c08", "c07", "c06", "c05", "c04", "c03", "c02", ...]`
	for _, test := range []struct {
		name, document, message, path string
		column                        int64
	}{
		{name: "near miss", document: `<E>c13</E>`, message: `invalid simple content: value "c13" is not one of ` + code, path: "/E", column: 7},
		{name: "case", document: `<E>C12</E>`, message: `invalid simple content: value "C12" is not one of ` + code, path: "/E", column: 7},
		{name: "attribute near miss", document: `<P a="c00"/>`, message: `invalid attribute "a": value "c00" is not one of ` + code, path: "/P", column: 1},
		{name: "outside derived group", document: `<N>c10</N>`, message: `invalid simple content: value "c10" is not one of ` + narrow, path: "/N", column: 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := pool.Validate(strings.NewReader(test.document), validate.Options{})
			assertStartDiagnostics(t, err, []startDiagnostic{{code: xsderrors.CodeValidationFacet, path: test.path, line: 1, column: test.column}})
			if got := err.Error(); !strings.HasSuffix(got, test.message) {
				t.Fatalf("diagnostic = %q, want suffix %q", got, test.message)
			}
		})
	}
}
