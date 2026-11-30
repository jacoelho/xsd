package validate_test

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestOuterReferenceOverridesSemanticErrorAndSessionRecovers(t *testing.T) {
	t.Parallel()
	const xsdText = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:int"/></xs:schema>`
	pool := validate.NewSessionPool(compileSchema(t, xsdText))
	session, err := pool.NewSession(validate.Options{MaxErrors: 1})
	if err != nil {
		t.Fatal(err)
	}
	err = session.Validate(strings.NewReader(`<root>bad</root>&#32;`))
	expectValidationCode(t, err, xsderrors.CodeValidationXML)
	if err := session.Validate(strings.NewReader(`<root>7</root>`)); err != nil {
		t.Fatalf("Session.Validate() after syntax-only failure = %v", err)
	}
}
