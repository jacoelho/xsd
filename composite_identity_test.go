package xsd_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestSessionValidatesAfterUnresolvedCompositeIDREF(t *testing.T) {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="value"><xs:list><xs:simpleType><xs:union memberTypes="xs:int xs:IDREF"/></xs:simpleType></xs:list></xs:simpleType><xs:element name="root"><xs:complexType><xs:sequence><xs:element name="item" type="value" maxOccurs="unbounded"/></xs:sequence><xs:attribute name="known" type="xs:ID"/></xs:complexType></xs:element></xs:schema>`)))
	if err != nil {
		t.Fatal(err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	const valid = `<root known="target"><item>7 target 8</item></root>`
	if validateErr := session.Validate(strings.NewReader(valid)); validateErr != nil {
		t.Fatalf("valid composite identity value: %v", validateErr)
	}
	err = session.Validate(strings.NewReader(`<root><item>missing 7</item></root>`))
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationType)
	if validateErr := session.Validate(strings.NewReader(valid)); validateErr != nil {
		t.Fatalf("reuse after identity failure: %v", validateErr)
	}
}
