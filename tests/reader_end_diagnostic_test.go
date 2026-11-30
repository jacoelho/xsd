package tests_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestValidateLocatesNoRootAfterAPrologOnTheLastLine(t *testing.T) {
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`
	engine, err := xsd.Compile(xsd.Bytes("s.xsd", []byte(schema)))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, doc string
		line      int
	}{
		{"comment and spaces", "<!-- c -->\n  ", 2},
		{"processing instruction", "\n\n<?pi?>\n", 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			diagnostic, ok := errors.AsType[*xsderrors.Error](engine.Validate(strings.NewReader(test.doc)))
			if !ok {
				t.Fatal("want structured error")
			}
			if diagnostic.Code() != xsderrors.CodeValidationXML || diagnostic.Line() != test.line {
				t.Errorf("diagnostic = %v, want %s on line %d", diagnostic, xsderrors.CodeValidationXML, test.line)
			}
			if !strings.Contains(diagnostic.Error(), "no root element") {
				t.Errorf("message = %q, want it to report the missing root", diagnostic.Error())
			}
		})
	}
}

func TestValidateKeepsMismatchedEndTagMessageAndPosition(t *testing.T) {
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`
	engine, err := xsd.Compile(xsd.Bytes("s.xsd", []byte(schema)))
	if err != nil {
		t.Fatal(err)
	}
	diagnostic, ok := errors.AsType[*xsderrors.Error](engine.Validate(strings.NewReader("<r>\n</s>")))
	if !ok {
		t.Fatal("want structured error")
	}
	if diagnostic.Code() != xsderrors.CodeValidationXML || diagnostic.Line() != 2 || diagnostic.Column() != 1 || diagnostic.Path() != "/r" {
		t.Errorf("diagnostic = %v at %d:%d path %q", diagnostic, diagnostic.Line(), diagnostic.Column(), diagnostic.Path())
	}
	if !strings.Contains(diagnostic.Error(), `end element "s" does not match start element "r"`) {
		t.Errorf("message = %q", diagnostic.Error())
	}
}

func TestValidateStatesEndOfDocumentFailureOnce(t *testing.T) {
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`
	engine, err := xsd.Compile(xsd.Bytes("s.xsd", []byte(schema)))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, doc, want string }{
		{"empty document", "", "validation.xml at 1:1 /: instance document has no root element"},
		{"unclosed element", "<r>\n  <a>\n", "validation.xml at 3:1 /r/a: unclosed element"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := engine.Validate(strings.NewReader(test.doc))
			if err == nil || err.Error() != test.want {
				t.Fatalf("Validate() error = %v, want %q", err, test.want)
			}
		})
	}
}
