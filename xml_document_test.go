package xsd_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestOuterReferenceOverridesSemanticErrorAndSessionRecovers(t *testing.T) {
	t.Parallel()
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:int"/></xs:schema>`
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(schema)))
	if err != nil {
		t.Fatal(err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{MaxErrors: 1})
	if err != nil {
		t.Fatal(err)
	}
	err = session.Validate(strings.NewReader(`<root>bad</root>&#32;`))
	expectCategoryCode(t, err, xsderrors.CategoryValidation, xsderrors.CodeValidationXML)
	if err := session.Validate(strings.NewReader(`<root>7</root>`)); err != nil {
		t.Fatalf("Session.Validate() after syntax-only failure = %v", err)
	}
}
