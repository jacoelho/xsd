package xmlstream

import (
	"errors"
	"strings"
	"testing"
)

func TestDOCTYPERejectedAtDeclarationStart(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name         string
		input        string
		line, column int64
	}{
		{name: "first", input: "<!DOCTYPE r><r/>", line: 1, column: 1},
		{name: "after a PI", input: "\n<?p x?><!DOCTYPE r><r/>", line: 2, column: 8},
		{name: "after the XML declaration and a comment", input: "<?xml version=\"1.0\"?><!--c--><!DOCTYPE r><r/>", line: 1, column: 30},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{EmitCommentPI: true}); err != nil {
				t.Fatal(err)
			}
			err := drainReader(&reader)
			if feature, ok := UnsupportedFeatureOf(err); !ok || feature != UnsupportedDTD {
				t.Fatalf("UnsupportedFeatureOf(%v) = %v, %t; want UnsupportedDTD", err, feature, ok)
			}
			if !errors.Is(err, errUnsupportedDTD) {
				t.Errorf("error %v does not wrap errUnsupportedDTD", err)
			}
			if line, column := reader.ErrorPos(err); line != test.line || column != test.column {
				t.Errorf("ErrorPos = %d:%d, want %d:%d", line, column, test.line, test.column)
			}
		})
	}
}

func TestDOCTYPERejectionReturnsNoToken(t *testing.T) {
	t.Parallel()
	var reader Reader
	defer reader.Detach()
	if err := reader.Reset(strings.NewReader("\n<?p x?><!DOCTYPE r><r/>"), Config{EmitCommentPI: true}); err != nil {
		t.Fatal(err)
	}
	for tok := mustNextToken(t, &reader); tok.Kind != KindPI; tok = mustNextToken(t, &reader) {
		if tok.Kind != KindCharData {
			t.Fatalf("token kind = %v before the PI", tok.Kind)
		}
	}
	tok, err := reader.Next()
	if tok != nil || err == nil {
		t.Fatalf("Next() = %v, %v; want no token and an error", tok, err)
	}
}

func TestDOCTYPEIsUnsupportedWhateverTheTokenLimit(t *testing.T) {
	t.Parallel()
	var reader Reader
	defer reader.Detach()
	if err := reader.Reset(strings.NewReader("<!DOCTYPE r><r/>"), Config{Limits: Limits{MaxTokenBytes: 1}}); err != nil {
		t.Fatal(err)
	}
	err := drainReader(&reader)
	if feature, ok := UnsupportedFeatureOf(err); !ok || feature != UnsupportedDTD {
		t.Fatalf("UnsupportedFeatureOf(%v) = %v, %t; want UnsupportedDTD", err, feature, ok)
	}
}

func TestDOCTYPEOutsideThePrologIsInvalidMarkupAtTheKeyword(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, input  string
		line, column int64
	}{
		{name: "inside content", input: "<r>\n  <!DOCTYPE r></r>", line: 2, column: 5},
		{name: "after the root", input: "<r/><!DOCTYPE r>", line: 1, column: 7},
		{name: "after the root and a comment", input: "<r/>\n<!--c--><!DOCTYPE r>", line: 2, column: 11},
		{name: "unknown declaration inside content", input: "<r>\n  <!FOO r></r>", line: 2, column: 5},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{EmitCommentPI: true}); err != nil {
				t.Fatal(err)
			}
			err := drainReader(&reader)
			if feature, ok := UnsupportedFeatureOf(err); ok {
				t.Fatalf("UnsupportedFeatureOf(%v) = %v, want no unsupported feature", err, feature)
			}
			if !errors.Is(err, errInvalidMarkupDeclaration) {
				t.Fatalf("error = %v, want an invalid markup declaration", err)
			}
			if line, column := reader.ErrorPos(err); line != test.line || column != test.column {
				t.Errorf("ErrorPos = %d:%d, want %d:%d", line, column, test.line, test.column)
			}
		})
	}
}

func TestMarkupDeclarationEndsAtFirstByteNoDOCTYPEHolds(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, input  string
		line, column int64
	}{
		{name: "first byte", input: "<r/><!X", line: 1, column: 7},
		{name: "inside the keyword", input: "<!DOCX r><r/>", line: 1, column: 6},
		{name: "after the keyword", input: "<!DOCTYPEr><r/>", line: 1, column: 10},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{}); err != nil {
				t.Fatal(err)
			}
			err := drainReader(&reader)
			if !errors.Is(err, errInvalidMarkupDeclaration) {
				t.Fatalf("error = %v, want an invalid markup declaration", err)
			}
			if line, column := reader.ErrorPos(err); line != test.line || column != test.column {
				t.Errorf("ErrorPos = %d:%d, want %d:%d", line, column, test.line, test.column)
			}
		})
	}
}
