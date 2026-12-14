package validate

import (
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestStartFailureIsLocatedAtTheReaderErrorPosition(t *testing.T) {
	tests := []struct {
		name         string
		doc          string
		opts         Options
		code         xsderrors.Code
		line, column int64
	}{
		{
			name:   "undeclared element prefix",
			doc:    "<root>\n  <p:child\n    a=\"1\"/></root>",
			code:   xsderrors.CodeValidationXML,
			line:   2,
			column: 3,
		},
		{
			name:   "duplicate expanded attribute",
			doc:    "<root xmlns:p=\"urn:a\" xmlns:q=\"urn:a\">\n  <child\n    p:id=\"1\"\n    q:id=\"2\"/></root>",
			code:   xsderrors.CodeValidationXML,
			line:   2,
			column: 3,
		},
		{
			name:   "instance depth limit",
			doc:    "<root>\n  <child>\n    <grandchild/></child></root>",
			opts:   Options{MaxInstanceDepth: 2},
			code:   xsderrors.CodeValidationLimit,
			line:   3,
			column: 5,
		},
		{
			name:   "start after the error limit",
			doc:    "<undeclared>\n  <p:child\n    a=\"1\"/></undeclared>",
			opts:   Options{MaxErrors: 1},
			code:   xsderrors.CodeValidationXML,
			line:   2,
			column: 3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewSessionPool(compileRuntimeForTest(t, anyRootSchema))
			checks := []struct {
				entry string
				err   error
			}{
				{entry: "Validate", err: p.Validate(strings.NewReader(tt.doc), tt.opts)},
				{entry: "CheckXMLWellFormed", err: CheckXMLWellFormed(strings.NewReader(tt.doc), tt.opts)},
			}
			for _, check := range checks {
				diagnostic := requireDiagnostic(t, check.err, tt.code)
				if diagnostic.Line() != tt.line || diagnostic.Column() != tt.column {
					t.Errorf("%s(%q) located at %d:%d, want the reader error position %d:%d",
						check.entry, tt.doc, diagnostic.Line(), diagnostic.Column(), tt.line, tt.column)
				}
			}
		})
	}
}
