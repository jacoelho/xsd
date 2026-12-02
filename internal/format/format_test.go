package format

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jacoelho/xsd/internal/xmlstream"
)

type shortNilWriter struct{}

func (shortNilWriter) Write(p []byte) (int, error) {
	return len(p) - 1, nil
}

type formatWriterFunc func([]byte) (int, error)

func (f formatWriterFunc) Write(p []byte) (int, error) {
	return f(p)
}

type formatDualWriter struct {
	write       func([]byte) (int, error)
	writeString func(string) (int, error)
	writes      int
	strings     int
}

func (w *formatDualWriter) Write(p []byte) (int, error) {
	w.writes++
	return w.write(p)
}

func (w *formatDualWriter) WriteString(s string) (int, error) {
	w.strings++
	return w.writeString(s)
}

func TestMaxBytesWriterWriteAndWriteStringShareSemantics(t *testing.T) {
	t.Parallel()

	limitErr := errors.New("limit")
	writeErr := errors.New("write")
	tests := []struct {
		name      string
		max       int64
		input     string
		delegateN int
		delegate  error
		wantN     int
		wantErr   error
		wantCause error
		rejectErr error
		wantBytes int64
	}{
		{name: "exact", max: 3, input: "abc", delegateN: 3, wantN: 3, wantBytes: 3},
		{name: "crossed limit", max: 2, input: "€x", delegateN: 2, wantN: 2, wantErr: limitErr, wantBytes: 2},
		{name: "crossed limit with writer error", max: 2, input: "abc", delegateN: 2, delegate: writeErr, wantN: 2, wantErr: writeErr, rejectErr: limitErr, wantBytes: 2},
		{name: "negative count", max: 3, input: "abc", delegateN: -1, wantErr: io.ErrShortWrite},
		{name: "negative count with cause", max: 3, input: "abc", delegateN: -1, delegate: writeErr, wantErr: io.ErrShortWrite, wantCause: writeErr},
		{name: "oversized count", max: 3, input: "abc", delegateN: 4, wantErr: io.ErrShortWrite},
		{name: "oversized count with cause", max: 3, input: "abc", delegateN: 4, delegate: writeErr, wantErr: io.ErrShortWrite, wantCause: writeErr},
		{name: "short nil", max: 3, input: "abc", delegateN: 2, wantN: 2, wantErr: io.ErrShortWrite, wantBytes: 2},
		{name: "partial with cause", max: 3, input: "abc", delegateN: 2, delegate: writeErr, wantN: 2, wantErr: writeErr, wantBytes: 2},
		{name: "complete with cause", max: 3, input: "abc", delegateN: 3, delegate: writeErr, wantN: 3, wantErr: writeErr, wantBytes: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, method := range []string{"Write", "WriteString"} {
				t.Run(method, func(t *testing.T) {
					t.Parallel()
					var delegated string
					delegate := func(s string) (int, error) {
						delegated = s
						return tt.delegateN, tt.delegate
					}
					underlying := &formatDualWriter{
						write:       func(p []byte) (int, error) { return delegate(string(p)) },
						writeString: delegate,
					}
					bounded := newMaxBytesWriter(underlying, tt.max, limitErr)
					var n int
					var err error
					if method == "Write" {
						n, err = bounded.Write([]byte(tt.input))
						if underlying.writes != 1 || underlying.strings != 0 {
							t.Fatalf("delegate calls = Write %d, WriteString %d", underlying.writes, underlying.strings)
						}
					} else {
						n, err = bounded.WriteString(tt.input)
						if underlying.writes != 0 || underlying.strings != 1 {
							t.Fatalf("delegate calls = Write %d, WriteString %d", underlying.writes, underlying.strings)
						}
					}
					if n != tt.wantN || !errors.Is(err, tt.wantErr) || (tt.wantCause != nil && !errors.Is(err, tt.wantCause)) {
						t.Fatalf("result = %d, %v; want %d, %v with cause %v", n, err, tt.wantN, tt.wantErr, tt.wantCause)
					}
					if tt.rejectErr != nil && errors.Is(err, tt.rejectErr) {
						t.Fatalf("result error = %v, must not contain %v", err, tt.rejectErr)
					}
					wantDelegated := tt.input
					if int64(len(wantDelegated)) > tt.max {
						wantDelegated = wantDelegated[:tt.max]
					}
					if delegated != wantDelegated {
						t.Fatalf("delegated %q, want byte prefix %q", delegated, wantDelegated)
					}
					if bounded.n != tt.wantBytes {
						t.Fatalf("recorded bytes = %d, want %d", bounded.n, tt.wantBytes)
					}
				})
			}
		})
	}
}

func TestMaxBytesWriterExhaustionAndEmptyWrites(t *testing.T) {
	t.Parallel()

	limitErr := errors.New("limit")
	var out strings.Builder
	w := newMaxBytesWriter(&out, 1, limitErr)
	if n, err := w.WriteString("a"); n != 1 || err != nil {
		t.Fatalf("first WriteString() = %d, %v", n, err)
	}
	if n, err := w.WriteString("b"); n != 0 || !errors.Is(err, limitErr) {
		t.Fatalf("exhausted WriteString() = %d, %v", n, err)
	}
	if n, err := w.Write(nil); n != 0 || err != nil {
		t.Fatalf("empty Write() = %d, %v", n, err)
	}
	if n, err := w.WriteString(""); n != 0 || err != nil {
		t.Fatalf("empty WriteString() = %d, %v", n, err)
	}
	if out.String() != "a" || w.n != 1 {
		t.Fatalf("writer = %q, %d bytes; want a, 1", out.String(), w.n)
	}
}

func TestMaxBytesWriterWritesStringsToAWriterWithoutWriteString(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	w := newMaxBytesWriter(formatWriterFunc(out.Write), 3, errors.New("limit"))
	if n, err := w.WriteString("abc"); n != 3 || err != nil {
		t.Fatalf("WriteString() = %d, %v", n, err)
	}
	if out.String() != "abc" {
		t.Fatalf("output = %q, want abc", out.String())
	}
}

func TestMaxBytesWriterAccountsActualBytesBeforeNextLimit(t *testing.T) {
	t.Parallel()

	limitErr := errors.New("limit")
	calls := 0
	writer := formatWriterFunc(func(p []byte) (int, error) {
		calls++
		if calls == 1 {
			return 1, errors.New("first write")
		}
		return len(p), nil
	})
	w := newMaxBytesWriter(writer, 2, limitErr)
	if n, err := w.Write([]byte("ab")); n != 1 || err == nil {
		t.Fatalf("first Write() = %d, %v", n, err)
	}
	if n, err := io.WriteString(w, "cd"); n != 1 || !errors.Is(err, limitErr) {
		t.Fatalf("second io.WriteString() = %d, %v", n, err)
	}
	if w.n != 2 {
		t.Fatalf("recorded bytes = %d, want 2", w.n)
	}
}

func TestFormatXMLIndentsElements(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root><item id="1"><name>A &amp; B</name></item><empty/></root>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}

	const want = `<root>
  <item id="1">
    <name>A &amp; B</name>
  </item>
  <empty></empty>
</root>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLPreservesWhitespaceOnlyText(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root><v> </v></root>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}

	const want = `<root>
  <v> </v>
</root>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLReportsUnsupportedFeaturesWithTheReaderText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		feature xmlstream.UnsupportedFeature
	}{
		{name: "XML 1.1", input: `<?xml version="1.1"?><root/>`, feature: xmlstream.UnsupportedXMLVersion},
		{name: "declared latin1", input: `<?xml version="1.0" encoding="ISO-8859-1"?><root/>`, feature: xmlstream.UnsupportedNonUTF8},
		{name: "utf16 bom", input: "\xFE\xFF<root/>", feature: xmlstream.UnsupportedNonUTF8},
		{name: "doctype first", input: `<!DOCTYPE root><root/>`, feature: xmlstream.UnsupportedDTD},
		{name: "doctype after comment", input: "<!-- c -->\n<!DOCTYPE root><root/>", feature: xmlstream.UnsupportedDTD},
		{name: "text entity", input: "<root>\n&x;</root>", feature: xmlstream.UnsupportedEntityReference},
		{name: "attribute entity", input: "<root\na=\"&x;\"/>", feature: xmlstream.UnsupportedEntityReference},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out strings.Builder
			err := XMLWithOptions(&out, tt.input, Options{})
			requireReaderText(t, err, tt.input)
			if feature, ok := xmlstream.UnsupportedFeatureOf(err); !ok || feature != tt.feature {
				t.Fatalf("XMLWithOptions() error = %v, unsupported feature = %v, %v; want %v", err, feature, ok, tt.feature)
			}
			if out.Len() != 0 {
				t.Fatalf("XMLWithOptions() wrote %q before rejecting the input", out.String())
			}
		})
	}
}

func TestFormatXMLKeepsLineBreakOnlyLeafTextInline(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	if err := XMLWithOptions(&out, "<root><v>\n</v></root>", Options{}); err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	const want = "<root>\n  <v>&#xA;</v>\n</root>"
	if out.String() != want {
		t.Fatalf("XMLWithOptions() = %q, want %q", out.String(), want)
	}
}

func TestFormatXMLDoesNotIndentMixedContent(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<p><b>bold</b>tail</p>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != `<p><b>bold</b>tail</p>` {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLPreservesInlineWhitespaceBetweenElements(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<p><b>bold</b> <i>it</i></p>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != `<p><b>bold</b> <i>it</i></p>` {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLReindentsLineBreakWhitespaceBetweenElements(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, "<root>\n<a></a>\n<b></b>\n</root>", Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}

	const want = `<root>
  <a></a>
  <b></b>
</root>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLPreservesSpaceWhitespaceBetweenElements(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root> <a></a> </root>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}

	const want = `<root> <a></a> </root>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLPreservesXMLSpace(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root xml:space="preserve"> <a> x </a> </root>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != `<root xml:space="preserve"> <a> x </a> </root>` {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLKeepsAPreservedSubtreeWhateverXMLSpaceItsDescendantsSay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "default on a descendant",
			input: `<r><x xml:space="preserve"><a xml:space="default"><b/><c/></a></x><y><b/></y></r>`,
			want: "<r>\n" +
				"  <x xml:space=\"preserve\"><a xml:space=\"default\"><b></b><c></c></a></x>\n" +
				"  <y>\n" +
				"    <b></b>\n" +
				"  </y>\n" +
				"</r>",
		},
		{
			name:  "line breaks under default on a descendant",
			input: "<r><x xml:space=\"preserve\"><a xml:space=\"default\">\n<b/>\n<c/>\n</a></x><y><b/></y></r>",
			want: "<r>\n" +
				"  <x xml:space=\"preserve\"><a xml:space=\"default\">&#xA;<b></b>&#xA;<c></c>&#xA;</a></x>\n" +
				"  <y>\n" +
				"    <b></b>\n" +
				"  </y>\n" +
				"</r>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out strings.Builder
			if err := XMLWithOptions(&out, tt.input, Options{}); err != nil {
				t.Fatalf("XMLWithOptions() error = %v", err)
			}
			if out.String() != tt.want {
				t.Fatalf("XMLWithOptions() = %q, want %q", out.String(), tt.want)
			}
		})
	}
}

func TestFormatXMLUsesLexicalXMLSpaceBeforeNamespaceAdmission(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, "<root xml:space=\"preserve\">\n  <a/>\n</root>", Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	const want = "<root xml:space=\"preserve\">&#xA;  <a></a>&#xA;</root>"
	if out.String() != want {
		t.Fatalf("XMLWithOptions() = %q, want %q", out.String(), want)
	}
}

func TestFormatXMLEscapesAttributeWhitespace(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root a="x&#10;y&#13;z&#9;w"/>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != `<root a="x&#10;y&#13;z&#9;w"></root>` {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLEscapesAttributePredefinedEntities(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root a="&amp;&lt;&quot;"/>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != `<root a="&amp;&lt;&quot;"></root>` {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLNormalizesAttributeSourceSpans(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "literal quote in single-quoted attribute",
			input: `<root a='before " after'/>`,
			want:  `<root a="before &quot; after"></root>`,
		},
		{
			name:  "canonical escapes",
			input: `<root a="left&amp;&#10;&quot;right"/>`,
			want:  `<root a="left&amp;&#10;&quot;right"></root>`,
		},
		{
			name:  "rewrites between canonical spans",
			input: `<root a='a&amp;&#x22;b&quot;&#x9;c&#9;&lt;&#x3C;&gt;&apos;&#x1F642;'/>`,
			want:  `<root a="a&amp;&quot;b&quot;&#9;c&#9;&lt;&lt;>'🙂"></root>`,
		},
		{
			name:  "literal and referenced whitespace",
			input: "<root a='a\r\nb\nc\td&#10;&#13;&#9;e'/>",
			want:  `<root a="a b c d&#10;&#13;&#9;e"></root>`,
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			if err := XMLWithOptions(&out, tt.input, Options{}); err != nil {
				t.Fatalf("XMLWithOptions() error = %v", err)
			}
			if out.String() != tt.want {
				t.Fatalf("XMLWithOptions() = %q, want %q", out.String(), tt.want)
			}
		})
	}
}

func TestFormatXMLPreservesNamespaceDeclarations(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<?xml version="1.0"?>
<x:books xmlns:x="urn:books"><book id="bk001"/></x:books>`, Options{})

	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}

	const want = `<x:books xmlns:x="urn:books">
  <book id="bk001"></book>
</x:books>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLStripsUTF8BOM(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, "\xef\xbb\xbf<root/>", Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != `<root></root>` {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLHandlesBareCRText(t *testing.T) {
	done := make(chan struct{})
	var out strings.Builder
	var err error
	go func() {
		err = XMLWithOptions(&out, "<root>a\rb</root>", Options{})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("XMLWithOptions() timed out")
	}
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != `<root>a&#xA;b</root>` {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLNormalizesCRLFTextWithoutDuplicatingCR(t *testing.T) {
	var out strings.Builder
	if err := XMLWithOptions(&out, "<root>a\r\nb</root>", Options{}); err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	const want = "<root>a&#xA;b</root>"
	if out.String() != want {
		t.Fatalf("XMLWithOptions() = %q, want %q", out.String(), want)
	}
	var decoded struct {
		Text string `xml:",chardata"`
	}
	if err := xml.Unmarshal([]byte(out.String()), &decoded); err != nil {
		t.Fatalf("formatted XML decode error = %v", err)
	}
	if decoded.Text != "a\nb" {
		t.Fatalf("decoded text = %q, want %q", decoded.Text, "a\nb")
	}
}

func TestFormatXMLEscapesTextCharactersWrittenLiterallyAndByReference(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
		data string
	}{
		{name: "ampersand reference", text: "a&amp;b", want: "a&amp;b", data: "a&b"},
		{name: "less-than reference", text: "a&lt;b", want: "a&lt;b", data: "a<b"},
		{name: "greater-than", text: "a>b", want: "a&gt;b", data: "a>b"},
		{name: "greater-than reference", text: "a&gt;b", want: "a&gt;b", data: "a>b"},
		{name: "apostrophe", text: "a'b", want: "a&#39;b", data: "a'b"},
		{name: "apostrophe reference", text: "a&apos;b", want: "a&#39;b", data: "a'b"},
		{name: "quotation mark", text: `a"b`, want: "a&#34;b", data: `a"b`},
		{name: "quotation mark reference", text: "a&quot;b", want: "a&#34;b", data: `a"b`},
		{name: "tab", text: "a\tb", want: "a&#x9;b", data: "a\tb"},
		{name: "tab reference", text: "a&#9;b", want: "a&#x9;b", data: "a\tb"},
		{name: "line feed", text: "a\nb", want: "a&#xA;b", data: "a\nb"},
		{name: "line feed reference", text: "a&#10;b", want: "a&#xA;b", data: "a\nb"},
		{name: "carriage return is a line end", text: "a\rb", want: "a&#xA;b", data: "a\nb"},
		{name: "carriage return and line feed are one line end", text: "a\r\nb", want: "a&#xA;b", data: "a\nb"},
		{name: "carriage return reference is data", text: "a&#13;b", want: "a&#xD;b", data: "a\rb"},
		{name: "carriage return reference before a line feed", text: "a&#13;\nb", want: "a&#xD;&#xA;b", data: "a\r\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			if err := XMLWithOptions(&out, "<root>"+tt.text+"</root>", Options{}); err != nil {
				t.Fatalf("XMLWithOptions() error = %v", err)
			}
			if want := "<root>" + tt.want + "</root>"; out.String() != want {
				t.Fatalf("XMLWithOptions() = %q, want %q", out.String(), want)
			}
			var decoded struct {
				Text string `xml:",chardata"`
			}
			if err := xml.Unmarshal([]byte(out.String()), &decoded); err != nil {
				t.Fatalf("xml.Unmarshal(%q) error = %v", out.String(), err)
			}
			if decoded.Text != tt.data {
				t.Fatalf("formatted text reads as %q, want %q", decoded.Text, tt.data)
			}
		})
	}
}

func TestFormatXMLKeepsCDATASectionsAndNormalizesTheirLineEndings(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "bare CR", content: "a\rb", want: "a\nb"},
		{name: "CRLF", content: "a\r\nb", want: "a\nb"},
		{name: "CR before the end marker", content: "a\r", want: "a\n"},
		{name: "empty section", content: "", want: ""},
		{name: "start marker inside the content", content: "a<![CDATA[b", want: "a<![CDATA[b"},
		{
			name:    "CRLF pairs across reader chunks",
			content: strings.Repeat("\r\n", 100_000),
			want:    strings.Repeat("\n", 100_000),
		},
		{
			name:    "CRLF pairs across reader chunks at the other parity",
			content: "x" + strings.Repeat("\r\n", 100_000),
			want:    "x" + strings.Repeat("\n", 100_000),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			err := XMLWithOptions(&out, "<root><![CDATA["+tt.content+"]]></root>", Options{})
			if err != nil {
				t.Fatalf("XMLWithOptions() error = %v", err)
			}
			if want := "<root><![CDATA[" + tt.want + "]]></root>"; out.String() != want {
				t.Fatalf("XMLWithOptions() wrote %d bytes, want %d; head %.40q", out.Len(), len(want), out.String())
			}
		})
	}
}

func TestFormatXMLPreservesLargeCDATASourceSpans(t *testing.T) {
	content := strings.Repeat("x", 64*1024+17)
	input := "<root><![CDATA[" + content + "]]></root>"
	var out strings.Builder
	if err := XMLWithOptions(&out, input, Options{}); err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	want := "<root><![CDATA[" + content + "]]></root>"
	if out.String() != want {
		t.Fatalf("XMLWithOptions() length = %d, want %d", out.Len(), len(want))
	}
}

func TestFormatXMLDecodesEntityAtInputBufferBoundary(t *testing.T) {
	value := strings.Repeat("x", 64*1024-32) + "&amp;y"
	input := `<root value="` + value + `"/>`
	var out strings.Builder
	if err := XMLWithOptions(&out, input, Options{}); err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	want := `<root value="` + strings.Repeat("x", 64*1024-32) + `&amp;y"></root>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() output mismatch at entity boundary")
	}
}

func TestFormatXMLNormalizesCommentAndProcessingInstructionLineEndings(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, "<root><!--a\rb--><?p a\r\nb?></root>", Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != "<root><!--a\nb--><?p a\nb?></root>" {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLPreservesProcessingInstructions(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<?xml version="1.0"?><?xml-stylesheet type="text/xsl" href="style.xsl"?><root><?pi data?><v>1</v></root><?tail?>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}

	const want = `<?xml-stylesheet type="text/xsl" href="style.xsl"?>
<root>
  <?pi data?>
  <v>1</v>
</root>
<?tail?>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLRejectsMalformedProcessingInstructions(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "xml declaration without content", input: `<?xml?><root/>`, want: "invalid XML declaration"},
		{name: "xml target after start", input: `<root><?xml version="1.0"?></root>`, want: "xml processing instruction target is reserved"},
		{name: "question before target end", input: `<?pi? data?><root/>`, want: "processing instruction target must be followed by whitespace or ?>"},
		{name: "eof in target", input: `<?pi`, want: "unexpected EOF in processing instruction"},
		{name: "eof in content", input: `<?pi data`, want: "unexpected EOF"},
		{name: "invalid utf8 content", input: "<?pi \xff?><root/>", want: "invalid UTF-8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			err := XMLWithOptions(&out, tt.input, Options{})
			if err == nil {
				t.Fatal("XMLWithOptions() succeeded")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("XMLWithOptions() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestFormatXMLRejectsDuplicateAttributes(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root a="1" a="2"/>`, Options{})
	if err == nil {
		t.Fatal("XMLWithOptions() succeeded")
	}
	if !strings.Contains(err.Error(), "duplicate attribute") {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
}

func TestFormatXMLRejectsExpandedDuplicateAttributes(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root xmlns:a="urn:x" xmlns:b="urn:x" a:id="1" b:id="2"/>`, Options{})
	if err == nil {
		t.Fatal("XMLWithOptions() succeeded")
	}
	if !strings.Contains(err.Error(), `duplicate attribute "{urn:x}id"`) {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
}

func TestFormatXMLKeepsRelativeNamespaceAttributeDistinctFromDeclaration(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root xmlns:p="xmlns" p:value="v"/>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	const want = `<root xmlns:p="xmlns" p:value="v"></root>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() = %q, want %q", out.String(), want)
	}
}

func TestFormatXMLRejectsDuplicateNamespaceDeclarations(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root xmlns:a="urn:x" xmlns:a="urn:y"/>`, Options{})
	if err == nil {
		t.Fatal("XMLWithOptions() succeeded")
	}
	if !strings.Contains(err.Error(), "duplicate attribute") {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
}

func TestFormatXMLRejectsLargeDuplicateAttributes(t *testing.T) {
	var input strings.Builder
	input.WriteString("<root")
	for i := range 40 {
		input.WriteString(` a`)
		input.WriteString(strconv.Itoa(i))
		input.WriteString(`="`)
		input.WriteString(strconv.Itoa(i))
		input.WriteByte('"')
	}
	input.WriteString(` a39="dup"/>`)
	var out strings.Builder
	err := XMLWithOptions(&out, input.String(), Options{})
	if err == nil {
		t.Fatal("XMLWithOptions() succeeded")
	}
	if !strings.Contains(err.Error(), `duplicate attribute "a39"`) {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
}

func TestFormatXMLRejectsUnboundAttributePrefix(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root p:id="1"/>`, Options{})
	if err == nil {
		t.Fatal("XMLWithOptions() succeeded")
	}
	if !strings.Contains(err.Error(), `unbound namespace prefix "p"`) {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
}

func TestFormatXMLRejectsCDATAOutsideRoot(t *testing.T) {
	for _, input := range []string{
		`<![CDATA[ ]]><root/>`,
		`<root/><![CDATA[
]]>`,
	} {
		t.Run(input, func(t *testing.T) {
			var out strings.Builder
			requireDocumentFailure(t, XMLWithOptions(&out, input, Options{}), input, xmlstream.DocumentCDATAOutsideRoot)
		})
	}
}

func TestFormatXMLRejectsMalformedComments(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "double hyphen", input: `<root><!-- bad -- comment --></root>`, want: "invalid XML comment"},
		{name: "eof after dash", input: `<root><!-- bad -`, want: "unexpected EOF in comment"},
		{name: "eof after double dash", input: `<root><!-- bad --`, want: "unexpected EOF in comment"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			err := XMLWithOptions(&out, tt.input, Options{})
			if err == nil {
				t.Fatal("XMLWithOptions() succeeded")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("XMLWithOptions() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestFormatXMLReportsDocumentFailuresWithTheReaderError(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		failure xmlstream.DocumentFailure
	}{
		{name: "empty", input: "", failure: xmlstream.DocumentNoRoot},
		{name: "unclosed", input: "<root>", failure: xmlstream.DocumentUnclosedElements},
		{name: "text after the root", input: `<root/>text`, failure: xmlstream.DocumentTextOutsideRoot},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			requireDocumentFailure(t, XMLWithOptions(&out, tt.input, Options{}), tt.input, tt.failure)
		})
	}
}

// requireReaderText fails unless err carries the text an xmlstream reader
// reports for input, with no word of the formatter's.
func requireReaderText(t *testing.T, err error, input string) {
	t.Helper()
	want := readerFailure(t, input)
	if err == nil || err.Error() != want.Error() {
		t.Fatalf("XMLWithOptions() error = %v, want the reader's text %q", err, want)
	}
}

func readerFailure(t *testing.T, input string) error {
	t.Helper()
	var reader xmlstream.Reader
	defer reader.Detach()
	if err := reader.Reset(strings.NewReader(input), xmlstream.Config{}); err != nil {
		return err
	}
	var open []xmlstream.Handle
	for {
		tok, err := reader.Next()
		if xmlstream.IsEOF(err) {
			err = reader.Complete()
			if err == nil {
				t.Fatalf("the reader accepts %q", input)
			}
			return err
		}
		if err != nil {
			return err
		}
		switch tok.Kind {
		case xmlstream.KindStart:
			handle, _, startErr := reader.Start()
			if startErr != nil {
				return startErr
			}
			open = append(open, handle)
		case xmlstream.KindEnd:
			handle := open[len(open)-1]
			open = open[:len(open)-1]
			if matchErr := reader.MatchEnd(handle); matchErr != nil {
				return matchErr
			}
			if commitErr := reader.CommitEnd(handle); commitErr != nil {
				t.Fatalf("CommitEnd() after a matched end tag = %v", commitErr)
			}
		case xmlstream.KindCharData, xmlstream.KindComment, xmlstream.KindPI:
		}
	}
}

func requireDocumentFailure(t *testing.T, err error, input string, want xmlstream.DocumentFailure) {
	t.Helper()
	requireReaderText(t, err, input)
	if failure, ok := xmlstream.DocumentFailureOf(err); !ok || failure != want {
		t.Fatalf("XMLWithOptions() error = %v, document failure = %v, %v; want %v", err, failure, ok, want)
	}
}

func TestFormatXMLRejectsTruncatedTrailingMarkup(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{`</`, `</root `, `<next `} {
		t.Run(suffix, func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			if err := XMLWithOptions(&out, `<root/>`+suffix, Options{}); err == nil {
				t.Fatal("XMLWithOptions() accepted truncated markup after the root")
			}
			if out.Len() != 0 {
				t.Fatalf("XMLWithOptions() wrote %q before rejecting input", out.String())
			}
		})
	}
}

func TestFormatXMLWithOptionsLimitsNodes(t *testing.T) {
	t.Parallel()
	const input = `<?p?><r><!--c-->x<a/></r>`
	t.Run("at limit", func(t *testing.T) {
		t.Parallel()
		var out strings.Builder
		if err := XMLWithOptions(&out, input, Options{maxNodes: 5}); err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), "<?p?>\n<r><!--c-->x<a></a></r>"; got != want {
			t.Fatalf("formatted XML = %q, want %q", got, want)
		}
	})
	t.Run("one below", func(t *testing.T) {
		t.Parallel()
		var out strings.Builder
		err := XMLWithOptions(&out, input, Options{maxNodes: 4})
		if want := "MaxNodes=4 exceeded: XML node limit exceeded"; err == nil || err.Error() != want {
			t.Fatalf("error = %v, want %q", err, want)
		}
		if out.Len() != 0 {
			t.Fatalf("wrote %q before admitting the complete tape", out.String())
		}
	})
}

func TestFormatXMLWithOptionsAllowsTokenAtLimit(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<r>abcde</r>`, Options{maxTokenBytes: 5})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != "<r>abcde</r>" {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLWithOptionsAllowsInputBytesAtLimit(t *testing.T) {
	var out strings.Builder
	input := `<r/>`
	err := XMLWithOptions(&out, input, Options{maxInputBytes: int64(len(input))})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != "<r></r>" {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLWithOptionsRejectsOutputBytesAfterPartialWrite(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root><item/></root>`, Options{MaxOutputBytes: 8})
	if err == nil {
		t.Fatal("XMLWithOptions() succeeded")
	}
	if !errors.Is(err, errFormatOutputLimit) {
		t.Fatalf("XMLWithOptions() error = %v, want %v", err, errFormatOutputLimit)
	}
	if out.Len() > 8 {
		t.Fatalf("output len = %d, want <= 8", out.Len())
	}
}

func TestFormatXMLReportsTheOutputLimitWhereverOutputIsCut(t *testing.T) {
	t.Parallel()

	const input = "<?pi data?>\n<root a=\"x &amp; y\">\n  <item>text &#x263A;</item>\n  <!-- c -->\n</root>"
	var full strings.Builder
	if err := XMLWithOptions(&full, input, Options{}); err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	for limit := int64(1); limit < int64(full.Len()); limit++ {
		var out strings.Builder
		want := fmt.Sprintf("MaxOutputBytes=%d exceeded: XML formatted output byte limit exceeded", limit)
		if err := XMLWithOptions(&out, input, Options{MaxOutputBytes: limit}); err == nil || err.Error() != want {
			t.Fatalf("MaxOutputBytes=%d: error = %v, want %q", limit, err, want)
		}
	}
}

func TestFormatRenderRejectsAnUnreadableTape(t *testing.T) {
	t.Parallel()

	const input = "<r><!-- c --></r>"
	tests := []struct {
		name  string
		event formatEvent
	}{
		{name: "comment without terminator", event: formatEvent{start: 3, end: 10, kind: xmlstream.KindComment}},
		{name: "content in block element", event: formatEvent{start: 8, end: 9, kind: xmlstream.KindCharData}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out strings.Builder
			f := xmlFormatter{
				w:     &out,
				input: input,
				tape:  []formatEvent{{start: 0, end: 3, kind: xmlstream.KindStart}, tt.event},
			}
			if err := f.format(); err == nil || !strings.HasPrefix(err.Error(), "format") {
				t.Fatalf("format() error = %v, want a report of the unreadable tape", err)
			}
		})
	}
}

func TestFormatXMLRejectsShortWriteWithoutWriterError(t *testing.T) {
	err := XMLWithOptions(shortNilWriter{}, `<root/>`, Options{})
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("XMLWithOptions() error = %v, want %v", err, io.ErrShortWrite)
	}
}

func TestFormatXMLRejectsInvalidWriterCounts(t *testing.T) {
	writeErr := errors.New("write failed")
	tests := []struct {
		name      string
		write     formatWriterFunc
		wantCause bool
	}{
		{
			name:  "negative",
			write: func([]byte) (int, error) { return -1, nil },
		},
		{
			name:  "oversized",
			write: func(p []byte) (int, error) { return len(p) + 1, nil },
		},
		{
			name:      "negative with error",
			write:     func([]byte) (int, error) { return -1, writeErr },
			wantCause: true,
		},
		{
			name:      "oversized with error",
			write:     func(p []byte) (int, error) { return len(p) + 1, writeErr },
			wantCause: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := XMLWithOptions(test.write, `<root/>`, Options{})
			if !errors.Is(err, io.ErrShortWrite) {
				t.Fatalf("XMLWithOptions() error = %v, want %v", err, io.ErrShortWrite)
			}
			if errors.Is(err, writeErr) != test.wantCause {
				t.Fatalf("XMLWithOptions() error = %v, write cause present = %t, want %t", err, errors.Is(err, writeErr), test.wantCause)
			}
		})
	}
}

type failAtWriter struct {
	failAt int
	calls  int
	err    error
}

func (w *failAtWriter) accept(n int) (int, error) {
	w.calls++
	if w.calls == w.failAt {
		return 0, w.err
	}
	return n, nil
}

func (w *failAtWriter) Write(p []byte) (int, error) {
	return w.accept(len(p))
}

type failAtStringWriter struct {
	failAtWriter
}

func (w *failAtStringWriter) WriteString(s string) (int, error) {
	return w.accept(len(s))
}

func TestFormatXMLReturnsEveryWriterFailureUnchanged(t *testing.T) {
	t.Parallel()

	const input = "<?pi data?>\n<!-- head -->\n" +
		"<root a=\"x &amp; y\" b='a&#x41;b'>\n" +
		"  <item>text &lt; more &#x263A;</item>\n" +
		"  <data><![CDATA[a\nb]]></data>\n" +
		"  <empty/>\n" +
		"  <!-- inner -->\n" +
		"  <?inner pi?>\n" +
		"</root>\n<!-- tail -->"
	writeErr := errors.New("write failed")
	shapes := []struct {
		name   string
		writer func(failAt int) (io.Writer, *failAtWriter)
	}{
		{name: "Write only", writer: func(failAt int) (io.Writer, *failAtWriter) {
			w := &failAtWriter{failAt: failAt, err: writeErr}
			return w, w
		}},
		{name: "WriteString", writer: func(failAt int) (io.Writer, *failAtWriter) {
			w := &failAtStringWriter{failAtWriter{failAt: failAt, err: writeErr}}
			return w, &w.failAtWriter
		}},
	}
	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()

			w, counter := shape.writer(0)
			if err := XMLWithOptions(w, input, Options{}); err != nil {
				t.Fatalf("XMLWithOptions() error = %v", err)
			}
			for n := 1; n <= counter.calls; n++ {
				w, _ := shape.writer(n)
				err := XMLWithOptions(w, input, Options{})
				if err != writeErr { //nolint:errorlint // The contract is the writer's error itself, not a wrapper of it.
					t.Fatalf("XMLWithOptions() failing write %d of %d: error = %v, want %v itself", n, counter.calls, err, writeErr)
				}
			}
		})
	}
}

func TestFormatXMLWithOptionsRejectsInputBytesAfterSniff(t *testing.T) {
	var out strings.Builder
	input := `<r/>`
	err := XMLWithOptions(&out, input+"X", Options{maxInputBytes: int64(len(input))})
	if err == nil {
		t.Fatal("XMLWithOptions() succeeded")
	}
	if limit, ok := xmlstream.LimitOf(err); !ok || limit != xmlstream.LimitInputBytes {
		t.Fatalf("XMLWithOptions() error = %v, want input limit", err)
	}
}

func TestFormatBoundsTheAttributesOfOneStartTagByTheTokenLimit(t *testing.T) {
	var out strings.Builder
	input := "<a" + strings.Repeat(` x=""`, 100_000) + "/>"
	err := XMLWithOptions(&out, input, Options{})
	if limit, ok := xmlstream.LimitOf(err); !ok || limit != xmlstream.LimitTokenBytes {
		t.Fatalf("XMLWithOptions() error = %v, want the token limit", err)
	}
	if !strings.Contains(err.Error(), "MaxTokenBytes") {
		t.Fatalf("XMLWithOptions() error = %v, want it to name MaxTokenBytes", err)
	}
}

func TestFormatReaderLimitsNameOptions(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		opts   Options
		option string
	}{
		{name: "depth", input: `<a><b><c/></b></a>`, opts: Options{maxDepth: 2}, option: "MaxDepth=2 exceeded"},
		{name: "input", input: `<a>xx</a>`, opts: Options{maxInputBytes: 4}, option: "MaxInputBytes=4 exceeded"},
		{name: "token", input: `<a>` + strings.Repeat("x", 17) + `</a>`, opts: Options{maxTokenBytes: 16}, option: "MaxTokenBytes=16 exceeded"},
		{name: "token default", input: `<a>` + strings.Repeat("x", int(defaultMaxFormatTokenBytes)+1) + `</a>`, opts: Options{}, option: "MaxTokenBytes=" + strconv.FormatInt(defaultMaxFormatTokenBytes, 10) + " exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := XMLWithOptions(io.Discard, tt.input, tt.opts)
			if err == nil || !strings.Contains(err.Error(), tt.option) {
				t.Fatalf("error %q does not name %s", err, tt.option)
			}
		})
	}
}

func TestFormatXMLWithOptionsRejectsANegativeOutputLimit(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root/>`, Options{MaxOutputBytes: -1})
	if err == nil || err.Error() != "MaxOutputBytes cannot be negative" {
		t.Fatalf("XMLWithOptions() error = %v, want %q", err, "MaxOutputBytes cannot be negative")
	}
	if out.Len() != 0 {
		t.Fatalf("XMLWithOptions() wrote %q under a rejected option", out.String())
	}
}

func TestZeroOptionsSelectAPositiveBoundForEveryLimit(t *testing.T) {
	t.Parallel()
	got, err := normalizeFormatOptions(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got.maxDepth <= 0 || got.maxNodes <= 0 || got.maxInputBytes <= 0 || got.MaxOutputBytes <= 0 || got.maxTokenBytes <= 0 {
		t.Fatalf("normalizeFormatOptions(Options{}) = %+v, want every limit positive", got)
	}
}

func TestFormatXMLRejectsEmptyInput(t *testing.T) {
	var out strings.Builder
	if err := XMLWithOptions(&out, "", Options{}); err == nil {
		t.Fatal("XMLWithOptions() accepted empty input")
	}
}

func TestFormatXMLRejectsExcessiveDepth(t *testing.T) {
	var input strings.Builder
	for range maxFormatDepth + 1 {
		input.WriteString("<a>")
	}
	for range maxFormatDepth + 1 {
		input.WriteString("</a>")
	}

	var out strings.Builder
	err := XMLWithOptions(&out, input.String(), Options{})
	if err == nil {
		t.Fatal("XMLWithOptions() succeeded")
	}
	if !strings.Contains(err.Error(), "MaxDepth") {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
}

func TestFormatXMLPreservesText(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root>  keep  </root>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}
	if out.String() != `<root>  keep  </root>` {
		t.Fatalf("XMLWithOptions() = %q", out.String())
	}
}

func TestFormatXMLPreservesComments(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<root><!-- note --><v>1</v></root>`, Options{})
	if err != nil {
		t.Fatalf("XMLWithOptions() error = %v", err)
	}

	const want = `<root>
  <!-- note -->
  <v>1</v>
</root>`
	if out.String() != want {
		t.Fatalf("XMLWithOptions() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLKeepsCommentOnlyContentInline(t *testing.T) {
	for _, input := range []string{
		`<v><!--c--></v>`,
		`<v><!--c--> </v>`,
		`<v> <!--c--> </v>`,
		`<v><?pi?> </v>`,
	} {
		t.Run(input, func(t *testing.T) {
			var out strings.Builder
			err := XMLWithOptions(&out, input, Options{})
			if err != nil {
				t.Fatalf("XMLWithOptions() error = %v", err)
			}
			if out.String() != input {
				t.Fatalf("XMLWithOptions() = %q, want %q", out.String(), input)
			}
		})
	}
}

func TestFormatXMLRejectsReferencesOutsideRoot(t *testing.T) {
	for _, input := range []string{`&#32;<root/>`, `<root/>&#x20;`, " \t&#9;\n<root/>"} {
		var out strings.Builder
		err := XMLWithOptions(&out, input, Options{})
		requireDocumentFailure(t, err, input, xmlstream.DocumentReferenceOutsideRoot)
		if out.Len() != 0 {
			t.Fatalf("XML(%q) wrote %q before rejecting a reference outside the root", input, out.String())
		}
	}
}

func TestFormatXMLPreservesInnerReferences(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, " \r\n<root>&#32;x&amp;y<![CDATA[&#32;]]></root>\t", Options{})
	const want = `<root> x&amp;y<![CDATA[&#32;]]></root>`
	if err != nil || out.String() != want {
		t.Fatalf("XMLWithOptions() = %v, output %q; want %q", err, out.String(), want)
	}
}

func TestFormatXMLRejectsEmptyEntityReferenceWithoutOutput(t *testing.T) {
	var out strings.Builder
	err := XMLWithOptions(&out, `<r>&;</r>`, Options{})
	if err == nil {
		t.Fatal("XMLWithOptions() accepted empty entity reference")
	}
	if out.Len() != 0 {
		t.Fatalf("XMLWithOptions() wrote %q before rejecting malformed entity", out.String())
	}
}

func TestFormatReportsAnAttributeLimitAsItsOwnDefectAndKeepsTheReaderError(t *testing.T) {
	t.Parallel()

	cause := errors.New("reader error")
	err := formatReaderLimitErr(xmlstream.LimitAttrs, cause, Options{})
	if err == nil || err.Error() != "format reader has no attribute limit: reader error" || !errors.Is(err, cause) {
		t.Errorf("error = %v, want the missing attribute limit named and the reader error wrapped", err)
	}
}

func TestReaderErrorReportsReaderMisuseAsMisuse(t *testing.T) {
	var reader xmlstream.Reader
	misuse := reader.Complete()
	err := readerError(misuse, Options{})
	if err == nil || !strings.HasPrefix(err.Error(), "xml reader lifecycle misuse: ") || !errors.Is(err, misuse) {
		t.Fatalf("error = %v, want reader lifecycle misuse wrapping %v", err, misuse)
	}
}
