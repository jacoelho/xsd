package validate

import (
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestStartFailureIsLocatedAtTheReaderErrorPosition(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		opts Options
		code xsderrors.Code
	}{
		{
			name: "undeclared element prefix",
			doc:  "<root>\n  <p:child\n    a=\"1\"/></root>",
			code: xsderrors.CodeValidationXML,
		},
		{
			name: "duplicate expanded attribute",
			doc:  "<root xmlns:p=\"urn:a\" xmlns:q=\"urn:a\">\n  <child\n    p:id=\"1\"\n    q:id=\"2\"/></root>",
			code: xsderrors.CodeValidationXML,
		},
		{
			name: "instance depth limit",
			doc:  "<root>\n  <child>\n    <grandchild/></child></root>",
			opts: Options{MaxInstanceDepth: 2},
			code: xsderrors.CodeValidationLimit,
		},
		{
			name: "start after the error limit",
			doc:  "<undeclared>\n  <p:child\n    a=\"1\"/></undeclared>",
			opts: Options{MaxErrors: 1},
			code: xsderrors.CodeValidationXML,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			limits, err := NormalizeOptions(tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			wantLine, wantColumn := readerFailurePosition(t, tt.doc, limits.readerConfig())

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
				if diagnostic.Line() != wantLine || diagnostic.Column() != wantColumn {
					t.Errorf("%s(%q) located at %d:%d, want the reader error position %d:%d",
						check.entry, tt.doc, diagnostic.Line(), diagnostic.Column(), wantLine, wantColumn)
				}
			}
		})
	}
}

func readerFailurePosition(t *testing.T, doc string, config xmlstream.Config) (line, column int) {
	t.Helper()
	var reader xmlstream.Reader
	if err := reader.Reset(strings.NewReader(doc), config); err != nil {
		t.Fatalf("Reset(%q) = %v, want a start-tag failure", doc, err)
	}
	var open []xmlstream.Handle
	for {
		tok, err := reader.Next()
		if err != nil {
			t.Fatalf("Next(%q) = %v, want a start-tag failure", doc, err)
		}
		switch tok.Kind {
		case xmlstream.KindStart:
			handle, _, err := reader.Start()
			if err != nil {
				return reader.ErrorPos(err)
			}
			open = append(open, handle)
		case xmlstream.KindEnd:
			handle := open[len(open)-1]
			if err := errors.Join(reader.MatchEnd(handle), reader.CommitEnd(handle)); err != nil {
				t.Fatalf("end of %q = %v, want a start-tag failure", doc, err)
			}
			open = open[:len(open)-1]
		case xmlstream.KindCharData, xmlstream.KindComment, xmlstream.KindPI:
		}
	}
}
