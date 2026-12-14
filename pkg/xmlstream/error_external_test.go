package xmlstream_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/pkg/xmlstream"
)

func firstFailure(reader *xmlstream.Reader, input io.Reader, config xmlstream.Config) error {
	if err := reader.Reset(input, config); err != nil {
		return err
	}
	for {
		if _, err := reader.Next(); err != nil {
			return err
		}
	}
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestErrorCarriesThePositionOfTheFailure(t *testing.T) {
	errRead := errors.New("read failed")
	tests := []struct {
		name   string
		input  io.Reader
		config xmlstream.Config
		line   int64
		column int64
	}{
		{name: "empty document", input: strings.NewReader(""), line: 1, column: 1},
		{name: "nil reader", input: nil, line: 1, column: 1},
		{name: "reader failure before the first byte", input: failingReader{errRead}, line: 1, column: 1},
		{name: "reader failure at a line start", input: io.MultiReader(strings.NewReader("<r>\n"), failingReader{errRead}), line: 2, column: 1},
		{name: "unclosed element at a line start", input: strings.NewReader("<r>\n"), line: 2, column: 1},
		{name: "unbound prefix", input: strings.NewReader("<r>\n  <p:c/></r>"), line: 2, column: 3},
		{name: "DTD", input: strings.NewReader("\n <!DOCTYPE r><r/>"), line: 2, column: 2},
		{name: "depth limit", input: strings.NewReader("<r>\n<c/></r>"), config: xmlstream.Config{Limits: xmlstream.Limits{MaxDepth: 1}}, line: 2, column: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var reader xmlstream.Reader
			err := firstFailure(&reader, test.input, test.config)
			failure, ok := errors.AsType[*xmlstream.Error](fmt.Errorf("wrapped: %w", err))
			if !ok {
				t.Fatalf("error %T = %v, want an *Error", err, err)
			}
			if failure.Line != test.line || failure.Column != test.column {
				t.Errorf("position of %v = %d:%d, want %d:%d", err, failure.Line, failure.Column, test.line, test.column)
			}
			if line, column := reader.ErrorPos(err); line != test.line || column != test.column {
				t.Errorf("ErrorPos(%v) = %d:%d, want %d:%d", err, line, column, test.line, test.column)
			}
		})
	}
}

func TestErrorOfAReaderOverAnotherReaderIsItsOwn(t *testing.T) {
	var inner xmlstream.Reader
	innerErr := firstFailure(&inner, strings.NewReader("<!DOCTYPE r><r/>"), xmlstream.Config{})

	var outer xmlstream.Reader
	err := firstFailure(&outer, io.MultiReader(strings.NewReader("<r>\n\nab"), failingReader{innerErr}), xmlstream.Config{})
	failure, ok := errors.AsType[*xmlstream.Error](err)
	if !ok || failure.Line != 3 || failure.Column != 2 {
		t.Fatalf("outer failure = %+v, want an *Error at 3:2", failure)
	}
	if !xmlstream.IsInputFailure(err) || !errors.Is(err, innerErr) {
		t.Errorf("outer failure %v is not an input failure that wraps the inner one", err)
	}
	if feature, ok := xmlstream.UnsupportedFeatureOf(err); ok {
		t.Errorf("outer failure has the inner reader's class %v", feature)
	}
}

func TestMisuseErrorWithoutATokenHasNoPosition(t *testing.T) {
	var reader xmlstream.Reader
	_, err := reader.Next()
	failure, ok := errors.AsType[*xmlstream.Error](err)
	if !ok || !xmlstream.IsMisuse(err) || failure.Line != 0 || failure.Column != 0 {
		t.Fatalf("Next() before Reset = %+v, want a misuse *Error at 0:0", failure)
	}
}

func TestMisuseErrorIsNotSharedBetweenCalls(t *testing.T) {
	var reader xmlstream.Reader
	if err := reader.Reset(strings.NewReader(`<r a="v"/>`), xmlstream.Config{SkipOrdinaryAttrValues: true}); err != nil {
		t.Fatal(err)
	}
	token, err := reader.Next()
	if err != nil {
		t.Fatal(err)
	}
	_, first := reader.AttrValue(&token.Start.Attr[0])
	failure, ok := errors.AsType[*xmlstream.Error](first)
	if !ok || !xmlstream.IsMisuse(first) {
		t.Fatalf("AttrValue of a skipped value = %v, want a misuse *Error", first)
	}
	failure.Line = 99
	_, second := reader.AttrValue(&token.Start.Attr[0])
	if failure, ok := errors.AsType[*xmlstream.Error](second); !ok || failure.Line != 0 {
		t.Fatalf("second failure = %+v, want one the caller's change of the first did not reach", failure)
	}
}
