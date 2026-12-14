package xmlstream

import (
	"errors"
	"strings"
	"testing"
)

const longestScannedRun = 24

var scannedRunReaders = []readerCase{wholeInput, oneByteInput, chunkedInput(7), scratchInput}

func TestScannedRunsStopAtEveryOffset(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, open, close, stop, want string }{
		{"attribute_reference", `<r a="`, `"/>`, "&amp;", "&"},
		{"attribute_character_reference", `<r a="`, `"/>`, "&#x10FFFF;", "\U0010FFFF"},
		{"attribute_padded_reference", `<r a="`, `"/>`, "&#x0000000041;", "A"},
		{"attribute_other_quote", `<r a="`, `"/>`, "'", "'"},
		{"attribute_tab", `<r a="`, `"/>`, "\t", " "},
		{"attribute_line_break", `<r a='`, `'/>`, "\r\n", " "},
		{"attribute_multibyte", `<r a="`, `"/>`, "é数", "é数"},
		{"cdata_bracket", "<r><![CDATA[", "]]></r>", "]", "]"},
		{"cdata_brackets", "<r><![CDATA[", "]]></r>", "]]", "]]"},
		{"cdata_markup", "<r><![CDATA[", "]]></r>", "<&>", "<&>"},
		{"cdata_line_break", "<r><![CDATA[", "]]></r>", "\r\n", "\n"},
		{"cdata_multibyte", "<r><![CDATA[", "]]></r>", "é数", "é数"},
		{"text_bracket", "<r>", "</r>", "]]", "]]"},
		{"text_tab", "<r>", "</r>", "\t", "\t"},
		{"text_line_break", "<r>", "</r>", "\r\n", "\n"},
		{"text_multibyte", "<r>", "</r>", "é数", "é数"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			for n := range longestScannedRun {
				run := strings.Repeat("x", n)
				document := test.open + run + test.stop + run + test.close
				want := run + test.want + run
				for _, rc := range scannedRunReaders {
					if got := readScannedRun(t, rc, document); got != want {
						t.Fatalf("%s: %q reads as %q, want %q", rc.name, document, got, want)
					}
				}
			}
		})
	}
}

func readScannedRun(t *testing.T, rc readerCase, document string) string {
	t.Helper()
	var reader Reader
	defer reader.Detach()
	if err := reader.Reset(rc.open(document), Config{}); err != nil {
		t.Fatal(err)
	}
	var read strings.Builder
	for {
		token, err := reader.Next()
		if IsEOF(err) {
			return read.String()
		}
		if err != nil {
			t.Fatalf("%s: %q: %v", rc.name, document, err)
		}
		read.Write(token.Data)
		for i := range token.Start.Attr {
			value, err := reader.AttrValue(&token.Start.Attr[i])
			if err != nil {
				t.Fatal(err)
			}
			read.WriteString(value)
		}
	}
}

func TestSkippedMarkupEndsAtItsFirstDelimiterAtEveryOffset(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, open, interior, close string }{
		{"comment", "<!--", "", "-->"},
		{"comment_dash", "<!--", "- -é-数", "-->"},
		{"comment_line_break", "<!--", "-\r\nx", "-->"},
		{"processing_instruction", "<?p ", "", "?>"},
		{"processing_instruction_question", "<?p ", "??é?数>?x", "?>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			for n := range longestScannedRun {
				run := strings.Repeat("x", n)
				markup := test.open + run + test.interior + run + test.close
				document := "<r>" + markup + "<e/></r>"
				for _, rc := range scannedRunReaders {
					tokens, err := recordReader(rc.open(document), Config{}, 0)
					if err != nil {
						t.Fatalf("%s: %q: %v", rc.name, document, err)
					}
					if want := int64(len("<r>") + len(markup)); len(tokens) != 4 || tokens[1].startOffset != want {
						t.Fatalf("%s: %q reads as %v, want <e> at offset %d", rc.name, document, tokens, want)
					}
				}
			}
		})
	}
}

func TestScannedRunsFailAtTheOffendingByte(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, open, bad string
		failsAfter      string
		want            error
	}{
		{name: "attribute_control", open: `<r a="`, bad: "\x01", want: errInvalidXMLChar},
		{name: "cdata_control", open: "<r><![CDATA[", bad: "\x01", want: errInvalidXMLChar},
		{name: "comment_control", open: "<r><!--", bad: "\x01", want: errInvalidXMLChar},
		{name: "instruction_control", open: "<r><?p ", bad: "\x01", want: errInvalidXMLChar},
		{name: "text_control", open: "<r>", bad: "\x01", want: errInvalidXMLChar},
		{name: "attribute_nul_reference", open: `<r a="`, bad: "&\x00gt;", failsAfter: "&", want: errInvalidCharacterEntity},
		{name: "text_nul_reference", open: "<r>", bad: "&\x00lt;", failsAfter: "&", want: errInvalidCharacterEntity},
		{name: "text_nuls_reference", open: "<r>", bad: "&\x00\x00lt;", failsAfter: "&", want: errInvalidCharacterEntity},
		{name: "text_nul_long_reference", open: "<r>", bad: "&\x00amp;", failsAfter: "&", want: errInvalidCharacterEntity},
		{name: "text_reference", open: "<r>&amp;", bad: "&#x;", failsAfter: "&#x", want: errInvalidCharacterEntity},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			for n := range longestScannedRun {
				document := test.open + strings.Repeat("x", n) + test.bad + "yyyyyyyyyyyyyyyy"
				column := int64(len(test.open) + n + len(test.failsAfter) + 1)
				for _, rc := range scannedRunReaders {
					requireFailureOnFirstLine(t, rc, document, Config{}, test.want, column)
				}
			}
		})
	}
}

func TestCDATATokenLimitFailsAtTheFirstByteOverIt(t *testing.T) {
	t.Parallel()
	const open = "<r><![CDATA["
	document := open + strings.Repeat("x", 2*longestScannedRun) + "]]></r>"
	for limit := int64(1); limit < longestScannedRun; limit++ {
		config := Config{Limits: Limits{MaxTokenBytes: limit}}
		for _, rc := range scannedRunReaders {
			requireFailureOnFirstLine(t, rc, document, config, errXMLTokenLimit, int64(len(open))+limit+1)
		}
	}
}

func requireFailureOnFirstLine(t *testing.T, rc readerCase, document string, config Config, want error, column int64) {
	t.Helper()
	_, err := recordReader(rc.open(document), config, 0)
	failure, ok := errors.AsType[*Error](err)
	if !ok || !errors.Is(err, want) {
		t.Fatalf("%s: %q: %v, want %v", rc.name, document, err, want)
	}
	if failure.Line != 1 || failure.Column != column {
		t.Fatalf("%s: %q fails at %d:%d, want 1:%d", rc.name, document, failure.Line, failure.Column, column)
	}
}
