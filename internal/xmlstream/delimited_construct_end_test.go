package xmlstream

import (
	"strings"
	"testing"
)

// Every construct the reader reads up to a closing delimiter ends at the first
// byte it cannot hold. With that delimiter missing and more than a token limit
// of filler after it, the reader reports a syntax error at that byte instead of
// reading on into the filler and reporting the limit.
func TestDelimitedConstructsFailAtTheirFirstImpossibleByte(t *testing.T) {
	t.Parallel()
	filler := strings.Repeat("a", 4096)
	for _, test := range []struct {
		construct string
		input     string
		column    int
	}{
		{construct: "start-tag name", input: "<r><a\"" + filler, column: 6},
		{construct: "start-tag name first byte", input: "<r>< " + filler, column: 5},
		{construct: "end-tag name", input: "<r></r\"" + filler, column: 7},
		{construct: "end tag after its name", input: "<r></r " + filler, column: 8},
		{construct: "empty-element tag", input: "<r/" + filler, column: 4},
		{construct: "attribute name", input: "<r a\"" + filler, column: 5},
		{construct: "attribute value", input: "<r a='v<" + filler, column: 8},
		{construct: "reference in text", input: "<r>&amp<" + filler, column: 8},
		{construct: "reference in attribute value", input: "<r a='&amp<" + filler, column: 11},
		{construct: "character reference", input: "<r>&#65<" + filler, column: 8},
		{construct: "comment opening", input: "<r><!-" + filler, column: 7},
		{construct: "CDATA section keyword", input: "<r><![CDATA" + filler, column: 12},
		{construct: "markup declaration keyword", input: "<!X" + filler, column: 3},
		{construct: "DOCTYPE keyword", input: "<!DOCX" + filler, column: 6},
		{construct: "processing instruction target", input: "<r><?p<" + filler, column: 7},
		{construct: "XML declaration end delimiter", input: "<?xml version=\"1.0\"?" + filler, column: 21},
		{construct: "XML declaration end delimiter in a value", input: "<?xml version=\"1.0?" + filler, column: 19},
		{construct: "XML declaration", input: "<?xml version=\"1.0\"><r>" + filler, column: 20},
	} {
		t.Run(test.construct, func(t *testing.T) {
			t.Parallel()
			line, column, err := readWithTokenLimit(t, test.input)
			if err == nil {
				t.Fatal("reader accepted a construct without its closing delimiter")
			}
			if limit, ok := LimitOf(err); ok {
				t.Errorf("LimitOf(%v) = %v; want a syntax error", err, limit)
			}
			if feature, ok := UnsupportedFeatureOf(err); ok {
				t.Errorf("UnsupportedFeatureOf(%v) = %v; want a syntax error", err, feature)
			}
			if IsInputFailure(err) {
				t.Errorf("IsInputFailure(%v) = true; want a syntax error", err)
			}
			if line != 1 || column != test.column {
				t.Errorf("ErrorPos(%v) = %d:%d, want 1:%d", err, line, column, test.column)
			}
		})
	}
}

// These constructs hold any XML character up to their closing delimiter, so
// filler after a missing delimiter is their content: the reader reads it all,
// failing on a token limit or at the end of input. A byte that is no XML
// character ends them where it is, as the character tests check.
func TestContentConstructsHoldFillerUpToTheirDelimiter(t *testing.T) {
	t.Parallel()
	filler := strings.Repeat("a", 4096)
	for _, test := range []struct {
		construct string
		input     string
	}{
		{construct: "comment", input: "<r><!--" + filler},
		{construct: "CDATA section", input: "<r><![CDATA[" + filler},
		{construct: "processing instruction content", input: "<r><?p " + filler},
		{construct: "character data", input: "<r>" + filler},
	} {
		t.Run(test.construct, func(t *testing.T) {
			t.Parallel()
			line, column, err := readWithTokenLimit(t, test.input)
			if err == nil {
				t.Fatal("reader accepted a construct without its closing delimiter")
			}
			if _, ok := LimitOf(err); ok {
				return
			}
			if line != 1 || column < len(test.input) {
				t.Errorf("ErrorPos(%v) = %d:%d, want the end of input at column %d", err, line, column, len(test.input))
			}
		})
	}
}

// readWithTokenLimit reads input to its first failure under a 1024-byte token
// limit and returns that failure with its position.
func readWithTokenLimit(t *testing.T, input string) (line, column int, err error) {
	t.Helper()
	var reader Reader
	defer reader.Detach()
	err = reader.Reset(strings.NewReader(input), Config{Limits: Limits{MaxTokenBytes: 1024}})
	if err == nil {
		err = drainReader(&reader)
	}
	if err == nil {
		return 0, 0, nil
	}
	line, column = reader.ErrorPos(err)
	return line, column, err
}
