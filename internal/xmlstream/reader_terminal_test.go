package xmlstream

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestCompleteBeforeEndOfInputIsMisuse(t *testing.T) {
	for _, test := range []struct {
		advance     func(*testing.T, *Reader)
		name, input string
	}{
		{name: "before the first token", input: `<r/>`, advance: func(*testing.T, *Reader) {}},
		{name: "start not admitted", input: `<r/>`, advance: func(t *testing.T, reader *Reader) {
			t.Helper()
			_ = mustNextToken(t, reader)
		}},
		{name: "root open", input: `<r></r>`, advance: func(t *testing.T, reader *Reader) {
			t.Helper()
			_ = mustNextToken(t, reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "root closed with input unread", input: `<r/>junk`, advance: func(t *testing.T, reader *Reader) {
			t.Helper()
			_ = mustNextToken(t, reader)
			frame, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, reader)
			if err := reader.endForTest(frame); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{}); err != nil {
				t.Fatal(err)
			}
			test.advance(t, &reader)
			if err := reader.Complete(); !IsMisuse(err) {
				t.Fatalf("Complete before the end of input = %v, want misuse", err)
			}
		})
	}
}

func TestEndedReaderRepeatsEOFAndCompletes(t *testing.T) {
	var reader Reader
	defer reader.Detach()
	if err := reader.Reset(strings.NewReader(`<r/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	frame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	if err := reader.endForTest(frame); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if token, err := reader.Next(); token != nil || !errors.Is(err, io.EOF) {
			t.Fatalf("Next at the end of input = %v, %v, want io.EOF", token, err)
		}
		if err := reader.Complete(); err != nil {
			t.Fatalf("Complete after io.EOF = %v", err)
		}
	}
	if _, _, err := reader.Start(); !IsMisuse(err) {
		t.Fatalf("Start after io.EOF = %v, want misuse", err)
	}
}

func TestReaderIsTerminalAfterADocumentError(t *testing.T) {
	for _, test := range []struct {
		name, input string
		fail        func(*testing.T, *Reader) error
	}{
		{name: "malformed token", input: `<a><b c></b></a>`, fail: func(t *testing.T, reader *Reader) error {
			t.Helper()
			_ = mustNextToken(t, reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			_, err := reader.Next()
			return err
		}},
		{name: "unbound prefix at start", input: `<a><p:b/></a>`, fail: func(t *testing.T, reader *Reader) error {
			t.Helper()
			_ = mustNextToken(t, reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, reader)
			_, _, err := reader.Start()
			return err
		}},
		{name: "mismatched end", input: `<a></b>`, fail: func(t *testing.T, reader *Reader) error {
			t.Helper()
			_ = mustNextToken(t, reader)
			frame, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, reader)
			return reader.MatchEnd(frame)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{}); err != nil {
				t.Fatal(err)
			}
			if err := test.fail(t, &reader); err == nil || IsMisuse(err) {
				t.Fatalf("document error = %v, want an error that is not misuse", err)
			}
			if token, err := reader.Next(); token != nil || !IsMisuse(err) {
				t.Fatalf("Next after a document error = %v, %v, want misuse", token, err)
			}
			if _, _, err := reader.Start(); !IsMisuse(err) {
				t.Fatalf("Start after a document error = %v, want misuse", err)
			}
			if err := reader.Complete(); !IsMisuse(err) {
				t.Fatalf("Complete after a document error = %v, want misuse", err)
			}
			if err := reader.Reset(strings.NewReader(`<fresh/>`), Config{}); err != nil {
				t.Fatal(err)
			}
			if token := mustNextToken(t, &reader); token.Kind != KindStart || token.Start.name.Local != "fresh" {
				t.Fatalf("token after Reset = %+v, want the start of fresh", token)
			}
		})
	}
}

func TestFailedReaderAnswersOnlyItsPosition(t *testing.T) {
	for _, test := range []struct {
		prepare      func(*testing.T, *Reader) (*Token, func() error)
		name, input  string
		line, column int
	}{
		{name: "Next", input: "<a xmlns:p=\"urn:p\">\n<b c></b></a>", line: 2, column: 5, prepare: func(t *testing.T, reader *Reader) (*Token, func() error) {
			t.Helper()
			_ = mustNextToken(t, reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, reader)
			return nil, func() error {
				_, err := reader.Next()
				return err
			}
		}},
		{name: "Start", input: "<a>\n<b xmlns:p=\"urn:p\" q:x=\"1\"/></a>", line: 2, column: 1, prepare: func(t *testing.T, reader *Reader) (*Token, func() error) {
			t.Helper()
			_ = mustNextToken(t, reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, reader)
			return mustNextToken(t, reader), func() error {
				_, _, err := reader.Start()
				return err
			}
		}},
		{name: "MatchEnd", input: "<a xmlns:p=\"urn:p\">\n</b>", line: 2, column: 1, prepare: func(t *testing.T, reader *Reader) (*Token, func() error) {
			t.Helper()
			_ = mustNextToken(t, reader)
			frame, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, reader)
			return mustNextToken(t, reader), func() error { return reader.MatchEnd(frame) }
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{}); err != nil {
				t.Fatal(err)
			}
			token, fail := test.prepare(t, &reader)
			err := fail()
			if err == nil || IsMisuse(err) {
				t.Fatalf("document error = %v, want an error that is not misuse", err)
			}
			if uri, ok := reader.Lookup("p"); uri != "" || ok {
				t.Errorf("Lookup(p) after a document error = %q, %v, want no binding", uri, ok)
			}
			if namespace, local := reader.StartSymbols(); namespace != 0 || local != 0 {
				t.Errorf("StartSymbols after a document error = %d, %d, want none", namespace, local)
			}
			if token != nil {
				var none xml.Name
				if token.Start.name != none || len(token.Start.Attr) != 0 || token.end.name != none || token.Line != 0 || token.Column != 0 {
					t.Errorf("token after a document error = %+v, want the zero token", *token)
				}
			}
			if line, column := reader.ErrorPos(err); line != test.line || column != test.column {
				t.Errorf("ErrorPos = %d:%d, want %d:%d", line, column, test.line, test.column)
			}
		})
	}
}
