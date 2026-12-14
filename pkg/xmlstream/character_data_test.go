package xmlstream

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestParserCoalescesLFRunAndPreservesFollowingToken(t *testing.T) {
	var parser parserTestHarness
	if err := parser.reset(strings.NewReader("<r>a\n\nb</r>"), Config{}); err != nil {
		t.Fatal(err)
	}
	defer parser.detach()

	start, err := parser.next()
	if err != nil || start.Kind != KindStart {
		t.Fatalf("root token = %+v, %v", start, err)
	}
	text, err := parser.next()
	if err != nil {
		t.Fatal(err)
	}
	if text.Kind != KindCharData || text.textKind != characterDataText || string(text.Data) != "a\n\nb" {
		t.Fatalf("text token = kind %v origin %v data %q, want text/text %q", text.Kind, text.textKind, text.Data, "a\n\nb")
	}
	end, err := parser.next()
	if err != nil {
		t.Fatal(err)
	}
	if end.Kind != KindEnd || end.end.name.Local != "r" {
		t.Fatalf("end token = %+v, want </r>", end)
	}
}

func TestParserASCIITextPreservesOriginAndSpan(t *testing.T) {
	var parser parserTestHarness
	if err := parser.reset(strings.NewReader("<r>text</r>"), Config{}); err != nil {
		t.Fatal(err)
	}
	defer parser.detach()

	if _, err := parser.next(); err != nil {
		t.Fatal(err)
	}
	text, err := parser.next()
	if err != nil {
		t.Fatal(err)
	}
	if text.Kind != KindCharData || text.textKind != characterDataText || string(text.Data) != "text" {
		t.Fatalf("text token = kind %v origin %v data %q, want text/text %q", text.Kind, text.textKind, text.Data, "text")
	}
	if text.StartOffset != 3 || text.EndOffset != 7 {
		t.Fatalf("text span = [%d,%d], want [3,7]", text.StartOffset, text.EndOffset)
	}
	end, err := parser.next()
	if err != nil {
		t.Fatal(err)
	}
	if end.StartOffset != 7 || end.EndOffset != 11 {
		t.Fatalf("end span = [%d,%d], want [7,11]", end.StartOffset, end.EndOffset)
	}
}

func TestParserASCIITextDefersReaderErrorAfterDelimiter(t *testing.T) {
	readErr := errors.New("text source failed after bytes")
	source := &scriptedReader{reads: []scriptedRead{{data: []byte("<r>text</r>"), err: readErr}}}
	var parser parserTestHarness
	if err := parser.reset(source, Config{}); err != nil {
		t.Fatal(err)
	}
	defer parser.detach()

	if _, err := parser.next(); err != nil {
		t.Fatal(err)
	}
	text, err := parser.next()
	if err != nil || string(text.Data) != "text" {
		t.Fatalf("text token = %+v, %v; want text before deferred reader error", text, err)
	}
	if _, err := parser.next(); err != nil {
		t.Fatalf("end token = %v", err)
	}
	if _, err := parser.next(); !errors.Is(err, readErr) {
		t.Fatalf("terminal parser error = %v, want non-EOF reader cause", err)
	}
}

func TestParserASCIITextReturnsBeforeTerminalEOF(t *testing.T) {
	source := &scriptedReader{reads: []scriptedRead{{data: []byte("<r>text"), err: io.EOF}}}
	var parser parserTestHarness
	if err := parser.reset(source, Config{}); err != nil {
		t.Fatal(err)
	}
	defer parser.detach()

	if _, err := parser.next(); err != nil {
		t.Fatal(err)
	}
	text, err := parser.next()
	if err != nil || string(text.Data) != "text" {
		t.Fatalf("text token = %+v, %v; want text before terminal EOF", text, err)
	}
	if text.StartOffset != 3 || text.EndOffset != 7 {
		t.Fatalf("text span = [%d,%d], want [3,7]", text.StartOffset, text.EndOffset)
	}
	if _, err := parser.next(); !errors.Is(err, io.EOF) {
		t.Fatalf("terminal parser error = %v, want EOF", err)
	}
}

func TestParserASCIITextAcrossRefillPreservesSpan(t *testing.T) {
	input := "<r>" + strings.Repeat("a", xmlInputBufferSize) + "</r>"
	var parser parserTestHarness
	if err := parser.reset(strings.NewReader(input), Config{}); err != nil {
		t.Fatal(err)
	}
	defer parser.detach()

	if _, err := parser.next(); err != nil {
		t.Fatal(err)
	}
	text, err := parser.next()
	if err != nil {
		t.Fatal(err)
	}
	if text.Kind != KindCharData || len(text.Data) != xmlInputBufferSize || string(text.Data[:4]) != "aaaa" {
		t.Fatalf("refilled text token = kind %v length %d prefix %q, want text/%d/aaaa", text.Kind, len(text.Data), text.Data[:min(len(text.Data), 4)], xmlInputBufferSize)
	}
	if text.StartOffset != 3 || text.EndOffset != 3+xmlInputBufferSize {
		t.Fatalf("refilled text span = [%d,%d], want [%d,%d]", text.StartOffset, text.EndOffset, 3, 3+xmlInputBufferSize)
	}
}

func TestParserASCIITextLimitChargesBorrowedBytes(t *testing.T) {
	var parser parserTestHarness
	if err := parser.reset(strings.NewReader("<r>text</r>"), Config{Limits: Limits{MaxTokenBytes: 3}}); err != nil {
		t.Fatal(err)
	}
	defer parser.detach()

	if _, err := parser.next(); err != nil {
		t.Fatal(err)
	}
	if _, err := parser.next(); !isLimit(err, LimitTokenBytes) {
		t.Fatalf("text token error = %v, want token limit", err)
	}
}

func TestCharacterDataAtEveryByteSplit(t *testing.T) {
	for _, tt := range []struct {
		text    string
		failure error
	}{
		{"abcdefghi]]€>𐀀", nil},
		{"abcdefghi]]>", errCDATAEndInCharData},
		{"abcdefghi\xff", errInvalidUTF8},
		{"abcdefghi\uffff", errInvalidXMLChar},
	} {
		doc := "<r>" + tt.text + "</r>"
		for n := 1; n <= len(doc); n++ {
			got, err := recordReader(newChunkedReader(strings.NewReader(doc), n, len(doc)), Config{}, 0)
			if !errors.Is(err, tt.failure) {
				t.Errorf("%q split %d: %v, want %v", doc, n, err, tt.failure)
				continue
			}
			if err == nil && (len(got) != 3 || got[1].kind != KindCharData || got[1].data != tt.text || got[1].startOffset != 3 || got[1].endOffset != int64(3+len(tt.text))) {
				t.Errorf("%q split %d: %v", doc, n, got)
			}
		}
	}
}
