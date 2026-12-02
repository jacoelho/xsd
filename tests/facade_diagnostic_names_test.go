package tests_test

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

var exportedGoName = regexp.MustCompile(`\b[A-Z][A-Za-z0-9]*(?:\.[A-Z][A-Za-z0-9]*)?\b`)

func TestUnusableEngineAndSessionDiagnosticsNameOnlyDocumentedAPI(t *testing.T) {
	t.Parallel()
	document := func() *strings.Reader { return strings.NewReader("<root/>") }
	var (
		nilEngine  *xsd.Engine
		nilSession *xsd.Session
	)
	_, zeroEngineSession := new(xsd.Engine).NewSession(xsd.ValidateOptions{})
	for _, test := range []struct {
		name string
		err  error
	}{
		{"nil Engine validates", nilEngine.Validate(document())},
		{"zero Engine validates", new(xsd.Engine).Validate(document())},
		{"zero Engine creates a session", zeroEngineSession},
		{"nil Session validates", nilSession.Validate(document())},
		{"zero Session validates", new(xsd.Session).Validate(document())},
	} {
		diagnostic, ok := errors.AsType[*xsderrors.Error](test.err)
		if !ok || diagnostic.Code() != xsderrors.CodeValidationSession {
			t.Errorf("%s: error = %v, want %s", test.name, test.err, xsderrors.CodeValidationSession)
			continue
		}
		for _, name := range exportedGoName.FindAllString(diagnostic.Message(), -1) {
			if !slices.Contains(rootPublicAPI, name) {
				t.Errorf("%s: message %q names %s, which is not documented root API", test.name, diagnostic.Message(), name)
			}
		}
	}
}
