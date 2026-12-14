package xmlstream

import (
	"strings"
	"testing"
)

func TestEndedReaderRepeatsEOFAndKeepsPosition(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader("<r/>\n  "), Config{}); err != nil {
		t.Fatal(err)
	}
	if err := drainReader(&reader); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if token, err := reader.Next(); token != nil || !IsEOF(err) {
			t.Fatalf("Next at the end of input = %v, %v, want io.EOF", token, err)
		}
		if line, col := reader.DiagnosticPos(); line != 2 || col != 2 {
			t.Errorf("DiagnosticPos = %d:%d, want 2:2", line, col)
		}
	}
}

func TestReaderDocumentFailureReplacesEOF(t *testing.T) {
	for _, test := range []struct {
		input     string
		want      DocumentFailure
		line, col int64
	}{
		{"\n  ", DocumentNoRoot, 2, 2},
		{"<r xmlns:p='urn:p'>\n  <p:e/>", DocumentUnclosedElements, 2, 8},
	} {
		var reader Reader
		if err := reader.Reset(strings.NewReader(test.input), Config{}); err != nil {
			t.Fatal(err)
		}
		err := drainReader(&reader)
		if got, ok := DocumentFailureOf(err); !ok || got != test.want {
			t.Fatalf("%q: error = %v, want document failure %v", test.input, err, test.want)
		}
		if line, col := reader.ErrorPos(err); line != test.line || col != test.col {
			t.Errorf("%q: ErrorPos = %d:%d, want %d:%d", test.input, line, col, test.line, test.col)
		}
		if _, ok := reader.Lookup("p"); ok {
			t.Fatal("binding survived failure")
		}
		if token, err := reader.Next(); token != nil || !IsMisuse(err) {
			t.Fatalf("Next after failure = %v, %v, want misuse", token, err)
		}
	}
}

func TestReaderIsTerminalAfterADocumentError(t *testing.T) {
	for _, test := range []struct {
		name, input string
		column      int64
	}{
		{"syntax", "<a xmlns:p=\"urn:p\">\n<b c></b></a>", 5},
		{"namespace", "<a>\n<b xmlns:p=\"urn:p\" q:x=\"1\"/></a>", 1},
		{"end mismatch", "<a xmlns:p=\"urn:p\">\n</b>", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{}); err != nil {
				t.Fatal(err)
			}
			mustNextToken(t, &reader)
			held := mustNextToken(t, &reader)
			token, err := reader.Next()
			if token != nil || err == nil || IsEOF(err) || classOf(err) != failureDocument {
				t.Fatalf("Next() = %+v, %v, want document error without a token", token, err)
			}
			assertPublicationTokenZero(t, held)
			if uri, ok := reader.Lookup("p"); uri != "" || ok {
				t.Errorf("Lookup(p) after a document error = %q, %v, want no binding", uri, ok)
			}
			if namespace, local := reader.StartSymbols(); namespace != 0 || local != 0 {
				t.Errorf("StartSymbols after a document error = %d, %d, want none", namespace, local)
			}
			if line, column := reader.ErrorPos(err); line != 2 || column != test.column {
				t.Errorf("ErrorPos = %d:%d, want 2:%d", line, column, test.column)
			}
			if token, err := reader.Next(); token != nil || !IsMisuse(err) {
				t.Fatalf("Next after a document error = %v, %v, want misuse", token, err)
			}
			if err := reader.Reset(strings.NewReader(`<fresh/>`), Config{}); err != nil {
				t.Fatal(err)
			}
			if token := mustNextToken(t, &reader); token.Kind != KindStart || token.Start.Name.Local != "fresh" {
				t.Fatalf("token after Reset = %+v, want the start of fresh", token)
			}
		})
	}
}
