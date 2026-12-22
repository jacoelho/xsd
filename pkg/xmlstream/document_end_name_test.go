package xmlstream

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func TestReaderEndNameSurvivesTrailingWhitespaceRefills(t *testing.T) {
	for _, name := range []string{"root", "π:名"} {
		start := "<" + name + ">"
		want := xml.Name{Local: "root"}
		if name == "π:名" {
			start = `<π:名 xmlns:π="urn:test">`
			want = xml.Name{Space: "π", Local: "名"}
		}
		input := start + "</" + name + strings.Repeat(" \r\n", xmlInputBufferSize) + ">"
		var reader Reader
		if err := reader.Reset(strings.NewReader(input), Config{}); err != nil {
			t.Fatal(err)
		}
		mustNextToken(t, &reader)
		token := mustNextToken(t, &reader)
		if token.Kind != KindEnd || token.end.name != want || token.StartOffset != int64(len(start)) || token.EndOffset != int64(len(input)) {
			t.Fatalf("end of %q = %+v", name, token)
		}
		if _, err := reader.Next(); !IsEOF(err) {
			t.Fatalf("document end = %v", err)
		}
		reader.Detach()
	}
}

func TestReaderSyntheticEndPreservesLexicalNameUntilInvalidation(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<p:r xmlns:p="urn:test"/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	mustNextToken(t, &reader)
	token := mustNextToken(t, &reader)
	if token.end.name != (xml.Name{Space: "p", Local: "r"}) {
		t.Fatalf("synthetic end = %+v", token)
	}
	if resetErr := reader.Reset(strings.NewReader(`<fresh/>`), Config{}); resetErr != nil {
		t.Fatal(resetErr)
	}
	if token.end.name != (xml.Name{}) {
		t.Fatalf("reset retained end token: %+v", token)
	}
	mustNextToken(t, &reader)
	token = mustNextToken(t, &reader)
	if token.end.name != (xml.Name{Local: "fresh"}) {
		t.Fatalf("reset emitted stale synthetic end: %+v", token)
	}
	reader.Detach()
	assertPublicationTokenZero(t, token)
}

func TestReaderEndNamesRequireLexicalEquality(t *testing.T) {
	for _, test := range []struct {
		input, message string
	}{
		{`<p:root xmlns:p="urn:test" xmlns:q="urn:test"></q:root>`, `end element "q:root" does not match start element "p:root"`},
		{`<root></missing:root>`, `unbound namespace prefix "missing"`},
		{`<root></longer>`, `end element "longer" does not match start element "root"`},
		{`<π:名 xmlns:π="urn:test"></π:別>`, `end element "π:別" does not match start element "π:名"`},
		{`<π:名 xmlns:π="urn:test"></σ:名>`, `unbound namespace prefix "σ"`},
	} {
		var reader Reader
		if err := reader.Reset(strings.NewReader(test.input), Config{}); err != nil {
			t.Fatal(err)
		}
		mustNextToken(t, &reader)
		_, err := reader.Next()
		boundary, ok := errors.AsType[*Error](err)
		if !ok || classOf(boundary) != failureDocument || !strings.Contains(err.Error(), test.message) {
			t.Fatalf("%q: match = %v", test.input, err)
		}
		reader.Detach()
	}
}

func TestReaderSyntheticEndDoesNotChargeNameAgain(t *testing.T) {
	for _, test := range []struct {
		input string
		limit int64
	}{
		{`<r/>`, 1},
		{`<r a="bc"/>`, 4},
	} {
		var reader Reader
		if err := reader.Reset(strings.NewReader(test.input), Config{Limits: Limits{MaxTokenBytes: test.limit}}); err != nil {
			t.Fatal(err)
		}
		mustNextToken(t, &reader)
		token := mustNextToken(t, &reader)
		if token.end.name != (xml.Name{Local: "r"}) || token.StartOffset != 0 || token.EndOffset != int64(len(test.input)) {
			t.Fatalf("synthetic end = %+v", token)
		}
		if _, err := reader.Next(); !IsEOF(err) {
			t.Fatalf("document end = %v", err)
		}
		reader.Detach()
	}
}

func TestReaderValidatesEndQNameBeforeTagTail(t *testing.T) {
	for _, end := range []string{"a:b:c", "π:1", "1a"} {
		var reader Reader
		if err := reader.Reset(strings.NewReader("<root></"+end+" ?"), Config{}); err != nil {
			t.Fatal(err)
		}
		mustNextToken(t, &reader)
		token, err := reader.Next()
		boundary, ok := errors.AsType[*Error](err)
		if token != nil || !ok || classOf(boundary) != failureDocument || boundary.Err.Error() != "invalid XML qualified name" {
			t.Fatalf("%q: token = %+v, error = %v", end, token, err)
		}
		reader.Detach()
	}
}

// readEndNames returns the end-tag names read before the first error.
func readEndNames(source io.Reader, limits Limits) ([]xml.Name, error) {
	var reader Reader
	if err := reader.Reset(source, Config{Limits: limits}); err != nil {
		return nil, err
	}
	defer reader.Detach()
	var names []xml.Name
	for {
		token, err := reader.Next()
		if IsEOF(err) {
			return names, nil
		}
		if err != nil {
			return names, err
		}
		if token.Kind == KindEnd {
			names = append(names, token.end.name)
		}
	}
}

func TestReaderEndTagsMatchOnlyTheOpenElementName(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		limits  Limits
		want    []xml.Name
		wantErr string
	}{
		{name: "same name", input: `<ab></ab>`, want: []xml.Name{{Local: "ab"}}},
		{name: "same name then space", input: "<ab></ab \n>", want: []xml.Name{{Local: "ab"}}},
		{name: "one-byte name", input: `<a><b></b></a>`, want: []xml.Name{{Local: "b"}, {Local: "a"}}},
		{name: "longer end name", input: `<ab></abc>`, wantErr: "does not match"},
		{name: "shorter end name", input: `<abc></ab>`, wantErr: "does not match"},
		{name: "same length other name", input: `<ab></ac>`, wantErr: "does not match"},
		{name: "prefixed", input: `<p:a xmlns:p="urn:p"></p:a>`, want: []xml.Name{{Space: "p", Local: "a"}}},
		{name: "prefixed longer local", input: `<p:a xmlns:p="urn:p"></p:ab>`, wantErr: "does not match"},
		{name: "unprefixed end of prefixed start", input: `<p:a xmlns:p="urn:p"></a>`, wantErr: "does not match"},
		{name: "prefix spelled as local", input: `<p:a xmlns:p="urn:p"></p>`, wantErr: "does not match"},
		{name: "unbound end prefix", input: `<p:a xmlns:p="urn:p"></q:a>`, wantErr: "unbound namespace prefix"},
		{name: "non-ASCII", input: `<π:名 xmlns:π="urn:p"></π:名>`, want: []xml.Name{{Space: "π", Local: "名"}}},
		{name: "self-closing slash in end tag", input: `<ab></ab/>`, wantErr: "expected > after end element name"},
		{name: "invalid end name after matching prefix", input: `<ab></ab:>`, wantErr: "invalid XML qualified name"},
		{name: "end name at token limit", input: `<abcd></abcd>`, limits: Limits{MaxTokenBytes: 4}, want: []xml.Name{{Local: "abcd"}}},
		{name: "longer end name over token limit", input: `<abcd></abcde>`, limits: Limits{MaxTokenBytes: 4}, wantErr: "token byte limit"},
	}
	for _, tt := range tests {
		sources := map[string]io.Reader{
			"whole":    strings.NewReader(tt.input),
			"one byte": iotest.OneByteReader(strings.NewReader(tt.input)),
		}
		for delivery, source := range sources {
			got, err := readEndNames(source, tt.limits)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("%s (%s): error = %v, want %q", tt.name, delivery, err, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s (%s): end names = %v, want %v", tt.name, delivery, got, tt.want)
			}
		}
	}
}

func TestReaderClosingTagMustRepeatEveryByteOfTheOpenName(t *testing.T) {
	const spelling = "abcdefghijklmnopqrstuvwxyz"
	for _, prefix := range []string{"", "p:", "prefix789:"} {
		for length := 1; length <= 20; length++ {
			name := prefix + spelling[:length]
			if err := readDocument(closedBy(name, name)); err != nil {
				t.Errorf("<%s> closed by itself: %v", name, err)
			}
			for i := range name {
				if name[i] == ':' {
					continue
				}
				closing := name[:i] + "X" + name[i+1:]
				if err := readDocument(closedBy(name, closing)); err == nil {
					t.Errorf("<%s> closed by </%s>: no error", name, closing)
				}
			}
			for _, closing := range []string{name + "X", name[:len(name)-1]} {
				if err := readDocument(closedBy(name, closing)); err == nil {
					t.Errorf("<%s> closed by </%s>: no error", name, closing)
				}
			}
		}
	}
}

// closedBy returns a document whose inner element name is closed by closing.
// Both prefixes the test uses are bound, and a well-formed end follows, so
// only the inner closing tag can be at fault.
func closedBy(name, closing string) string {
	return `<r xmlns:p="urn:a" xmlns:prefix789="urn:a"><` + name + "></" + closing + "></r>"
}
