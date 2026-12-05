package validate

import (
	"encoding/xml"
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

func checkHintForTest(t *testing.T, local, value string) error {
	t.Helper()
	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	return xsiEvaluationForTest(identityTestContext("", 0, 0), rt, xml.Name{Space: vocab.XSINamespaceURI, Local: local}, nil, testEval()).checkSchemaLocationHint(value)
}

func TestSchemaLocationHintsAcceptWellFormedHints(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ local, value string }{
		{vocab.XSIAttrSchemaLocation, "urn:a a.xsd\turn:b b.xsd"},
		// xsi:schemaLocation is a list of anyURI: any item count is valid.
		{vocab.XSIAttrSchemaLocation, "urn:a"},
		{vocab.XSIAttrSchemaLocation, "urn:a a.xsd urn:b"},
		{vocab.XSIAttrSchemaLocation, ""},
		// The anyURI lexical rule (internal/uriref) accepts non-ASCII UTF-8,
		// and NBSP is not XML whitespace, so this is one valid item.
		{vocab.XSIAttrSchemaLocation, "urn:t\u00a0hinted.xsd"},
		{vocab.XSIAttrNoNamespaceSchemaLocation, "\tno-ns.xsd\n"},
		{vocab.XSIAttrNoNamespaceSchemaLocation, ""},
		{vocab.XSIAttrNoNamespaceSchemaLocation, " \t\n\r"},
	} {
		if err := checkHintForTest(t, tc.local, tc.value); err != nil {
			t.Fatalf("%s=%q: %v", tc.local, tc.value, err)
		}
	}
}

func TestSchemaLocationHintsRejectMalformedHints(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		local   string
		value   string
		message string
	}{
		{
			name:    "schemaLocation invalid URI",
			local:   vocab.XSIAttrSchemaLocation,
			value:   "urn:t %zz",
			message: "invalid xsi:schemaLocation URI \"%zz\"",
		},
		{
			name:    "schemaLocation invalid first item",
			local:   vocab.XSIAttrSchemaLocation,
			value:   "%zz urn:t",
			message: "invalid xsi:schemaLocation URI \"%zz\"",
		},
		{
			name:    "noNamespace invalid URI",
			local:   vocab.XSIAttrNoNamespaceSchemaLocation,
			value:   "%zz",
			message: "invalid xsi:noNamespaceSchemaLocation URI \"%zz\"",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := checkHintForTest(t, tc.local, tc.value)
			expectXSDCode(t, err, xsderrors.CodeValidationAttribute)
			expectXSDMessage(t, err, tc.message)
			if diagnostic, ok := errors.AsType[*xsderrors.Error](err); ok && diagnostic.Cause() != nil {
				t.Fatalf("hint diagnostic has cause %v, want none", diagnostic.Cause())
			}
		})
	}
}

func TestSchemaLocationHintIsReportedExactlyWhenTheAttributeHasNoIdentityKey(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	values := []string{"", " ", "a", " a ", "a  b", "\ta\nb\r", "%zz", "a %zz", "%zz a", " %zz ", "a\u00a0b", "http://[bad]/", "a http://[bad]/ b", "%"}
	for _, local := range []string{vocab.XSIAttrSchemaLocation, vocab.XSIAttrNoNamespaceSchemaLocation} {
		name := xml.Name{Space: vocab.XSINamespaceURI, Local: local}
		for _, value := range values {
			hintErr := xsiEvaluationForTest(identityTestContext("", 0, 0), rt, name, nil, testEval()).checkSchemaLocationHint(value)
			identity, identityErr := xsiEvaluationForTest(identityTestContext("", 0, 0), rt, name, nil, testEval()).identityKey(value)
			if identityErr != nil || identity.invalid != (hintErr != nil) {
				t.Errorf("%s=%q: hint error = %v, identity value invalid = %v, identity error = %v; want the value invalid exactly when the hint is reported, and no identity error", local, value, hintErr, identity.invalid, identityErr)
			}
		}
	}
}

func TestSchemaLocationHintItemsEachGetTheValueWorkBudget(t *testing.T) {
	t.Parallel()

	rt := compileRuntimeForTest(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`)
	name := xml.Name{Space: vocab.XSINamespaceURI, Local: vocab.XSIAttrSchemaLocation}
	eval := validationLimits{InstanceValueWork: 2, InstancePatternWork: defaultMaxInstancePatternWork}.evaluation(testPatternTotal())
	if err := xsiEvaluationForTest(identityTestContext("", 0, 0), rt, name, nil, eval).checkSchemaLocationHint("a b c"); err != nil {
		t.Fatalf("three one-byte items under a two-unit budget: %v", err)
	}
	expectXSDCode(t, xsiEvaluationForTest(identityTestContext("", 0, 0), rt, name, nil, eval).checkSchemaLocationHint("a bc"), xsderrors.CodeValidationLimit)
}

func expectXSDMessage(t *testing.T, err error, message string) {
	t.Helper()
	var x *xsderrors.Error
	if !errors.As(err, &x) {
		t.Fatalf("error = %v, want *xsderrors.Error", err)
	}
	if x.Message() != message {
		t.Fatalf("error message = %q, want %q", x.Message(), message)
	}
}
