package validate_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestValidateLocatesNoRootAfterAPrologOnTheLastLine(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`))
	for _, test := range []struct {
		name, doc string
		line      int64
	}{
		{"comment and spaces", "<!-- c -->\n  ", 2},
		{"processing instruction", "\n\n<?pi?>\n", 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			diagnostic, ok := errors.AsType[*xsderrors.Error](pool.Validate(strings.NewReader(test.doc), validate.Options{}))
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
	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`))
	diagnostic, ok := errors.AsType[*xsderrors.Error](pool.Validate(strings.NewReader("<r>\n</s>"), validate.Options{}))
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

func TestEndTagReaderFailureHasTheShapeOfEveryReaderFailure(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`))
	checks := []struct {
		name  string
		check func(doc string) error
	}{
		{"validation", func(doc string) error { return pool.Validate(strings.NewReader(doc), validate.Options{}) }},
		{"well-formedness check", func(doc string) error {
			return validate.CheckXMLWellFormed(strings.NewReader(doc), validate.Options{})
		}},
	}
	for _, test := range []struct{ name, doc, cause string }{
		{"start tag with an unbound prefix", "<r><p:x/></r>", `unbound namespace prefix "p"`},
		{"end tag with an unbound prefix", "<r></p:r>", `unbound namespace prefix "p"`},
		{"end tag naming another element", "<r></s>", `end element "s" does not match start element "r"`},
	} {
		for _, check := range checks {
			t.Run(test.name+"/"+check.name, func(t *testing.T) {
				diagnostic, ok := errors.AsType[*xsderrors.Error](check.check(test.doc))
				if !ok {
					t.Fatal("want structured error")
				}
				if diagnostic.Code() != xsderrors.CodeValidationXML {
					t.Errorf("code = %s, want %s", diagnostic.Code(), xsderrors.CodeValidationXML)
				}
				if diagnostic.Message() != "" {
					t.Errorf("Message() = %q, want the reader's text only as the cause", diagnostic.Message())
				}
				if cause := diagnostic.Cause(); cause == nil || cause.Error() != test.cause {
					t.Errorf("Cause() = %v, want %q", cause, test.cause)
				}
			})
		}
	}
}

func TestValidateStatesEndOfDocumentFailureOnce(t *testing.T) {
	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="r" type="xs:anyType"/></xs:schema>`))
	for _, test := range []struct{ name, doc, want string }{
		{"empty document", "", "validation.xml at 1:1 /: instance document has no root element"},
		{"unclosed element", "<r>\n  <a>\n", "validation.xml at 3:1 /r/a: unclosed element"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := pool.Validate(strings.NewReader(test.doc), validate.Options{})
			if err == nil || err.Error() != test.want {
				t.Fatalf("Validate() error = %v, want %q", err, test.want)
			}
		})
	}
}
