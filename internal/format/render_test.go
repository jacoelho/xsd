package format

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/pkg/xmlstream"
)

func TestFormatXMLIndentsElements(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root><item id="1"><name>A &amp; B</name></item><empty/></root>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}

	const want = `<root>
  <item id="1">
    <name>A &amp; B</name>
  </item>
  <empty/>
</root>`
	if out.String() != want {
		t.Fatalf("XML() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLPreservesWhitespaceOnlyText(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root><v> </v></root>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}

	const want = `<root>
  <v> </v>
</root>`
	if out.String() != want {
		t.Fatalf("XML() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLKeepsLineBreakOnlyLeafTextInline(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	if err := XML(&out, "<root><v>\n</v></root>", Options{}); err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	const want = "<root>\n  <v>\n</v>\n</root>"
	if out.String() != want {
		t.Fatalf("XML() = %q, want %q", out.String(), want)
	}
}

func TestFormatXMLDoesNotIndentMixedContent(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<p><b>bold</b>tail</p>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != `<p><b>bold</b>tail</p>` {
		t.Fatalf("XML() = %q", out.String())
	}
}

func TestFormatXMLPreservesInlineWhitespaceBetweenElements(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<p><b>bold</b> <i>it</i></p>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != `<p><b>bold</b> <i>it</i></p>` {
		t.Fatalf("XML() = %q", out.String())
	}
}

func TestFormatXMLReindentsLineBreakWhitespaceBetweenElements(t *testing.T) {
	var out strings.Builder
	err := XML(&out, "<root>\n<a></a>\n<b></b>\n</root>", Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}

	const want = `<root>
  <a></a>
  <b></b>
</root>`
	if out.String() != want {
		t.Fatalf("XML() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLPreservesSpaceWhitespaceBetweenElements(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root> <a></a> </root>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}

	const want = `<root> <a></a> </root>`
	if out.String() != want {
		t.Fatalf("XML() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLPreservesXMLSpace(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root xml:space="preserve"> <a> x </a> </root>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != `<root xml:space="preserve"> <a> x </a> </root>` {
		t.Fatalf("XML() = %q", out.String())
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
				"  <x xml:space=\"preserve\"><a xml:space=\"default\"><b/><c/></a></x>\n" +
				"  <y>\n" +
				"    <b/>\n" +
				"  </y>\n" +
				"</r>",
		},
		{
			name:  "line breaks under default on a descendant",
			input: "<r><x xml:space=\"preserve\"><a xml:space=\"default\">\n<b/>\n<c/>\n</a></x><y><b/></y></r>",
			want: "<r>\n" +
				"  <x xml:space=\"preserve\"><a xml:space=\"default\">\n<b/>\n<c/>\n</a></x>\n" +
				"  <y>\n" +
				"    <b/>\n" +
				"  </y>\n" +
				"</r>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var out strings.Builder
			if err := XML(&out, tt.input, Options{}); err != nil {
				t.Fatalf("XML() error = %v", err)
			}
			if out.String() != tt.want {
				t.Fatalf("XML() = %q, want %q", out.String(), tt.want)
			}
		})
	}
}

func TestFormatXMLPreservesLineBreaksWithXMLSpace(t *testing.T) {
	var out strings.Builder
	err := XML(&out, "<root xml:space=\"preserve\">\n  <a/>\n</root>", Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	const want = "<root xml:space=\"preserve\">\n  <a/>\n</root>"
	if out.String() != want {
		t.Fatalf("XML() = %q, want %q", out.String(), want)
	}
}

func TestFormatXMLKeepsAttributeWhitespaceReferences(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root a="x&#10;y&#13;z&#9;w"/>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != `<root a="x&#10;y&#13;z&#9;w"/>` {
		t.Fatalf("XML() = %q", out.String())
	}
}

func TestFormatXMLKeepsAttributePredefinedEntities(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root a="&amp;&lt;&quot;"/>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != `<root a="&amp;&lt;&quot;"/>` {
		t.Fatalf("XML() = %q", out.String())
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
			name:  "spaced assignments and delimiters in values",
			input: "<root a \t=\n 'a=b > c' b = \"/>\" />",
			want:  `<root a='a=b > c' b="/>"/>`,
		},
		{
			name:  "literal quote in single-quoted attribute",
			input: `<root a='before " after'/>`,
			want:  `<root a='before " after'/>`,
		},
		{
			name:  "whitespace before the end of a start tag",
			input: "<root a=\"1\"\r\n></root\t>",
			want:  `<root a="1"></root>`,
		},
		{
			name:  "references as written",
			input: `<root a='a&amp;&#x22;b&quot;&#x9;c&#9;&lt;&#x3C;&gt;&apos;&#x1F642;'/>`,
			want:  `<root a='a&amp;&#x22;b&quot;&#x9;c&#9;&lt;&#x3C;&gt;&apos;&#x1F642;'/>`,
		},
		{
			name:  "literal and referenced whitespace",
			input: "<root a='a\r\nb\nc\td&#10;&#13;&#9;e'/>",
			want:  "<root a='a\nb\nc\td&#10;&#13;&#9;e'/>",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			if err := XML(&out, tt.input, Options{}); err != nil {
				t.Fatalf("XML() error = %v", err)
			}
			if out.String() != tt.want {
				t.Fatalf("XML() = %q, want %q", out.String(), tt.want)
			}
		})
	}
}

func TestFormatXMLPreservesNamespaceDeclarations(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<?xml version="1.0"?>
<x:books xmlns:x="urn:books"><book id="bk001"/></x:books>`, Options{})

	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}

	const want = `<?xml version="1.0"?>
<x:books xmlns:x="urn:books">
  <book id="bk001"/>
</x:books>`
	if out.String() != want {
		t.Fatalf("XML() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLStripsUTF8BOM(t *testing.T) {
	var out strings.Builder
	err := XML(&out, "\xef\xbb\xbf<root/>", Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != `<root/>` {
		t.Fatalf("XML() = %q", out.String())
	}
}

func TestFormatXMLKeepsTextAsWrittenApartFromLineEnds(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
		data string
	}{
		{name: "ampersand reference", text: "a&amp;b", want: "a&amp;b", data: "a&b"},
		{name: "less-than reference", text: "a&lt;b", want: "a&lt;b", data: "a<b"},
		{name: "greater-than", text: "a>b", want: "a>b", data: "a>b"},
		{name: "greater-than reference", text: "a&gt;b", want: "a&gt;b", data: "a>b"},
		{name: "apostrophe", text: "a'b", want: "a'b", data: "a'b"},
		{name: "apostrophe reference", text: "a&apos;b", want: "a&apos;b", data: "a'b"},
		{name: "quotation mark", text: `a"b`, want: `a"b`, data: `a"b`},
		{name: "quotation mark reference", text: "a&quot;b", want: "a&quot;b", data: `a"b`},
		{name: "tab", text: "a\tb", want: "a\tb", data: "a\tb"},
		{name: "tab reference", text: "a&#9;b", want: "a&#9;b", data: "a\tb"},
		{name: "line feed", text: "a\nb", want: "a\nb", data: "a\nb"},
		{name: "line feed reference", text: "a&#10;b", want: "a&#10;b", data: "a\nb"},
		{name: "carriage return is a line end", text: "a\rb", want: "a\nb", data: "a\nb"},
		{name: "carriage return and line feed are one line end", text: "a\r\nb", want: "a\nb", data: "a\nb"},
		{name: "carriage return reference is data", text: "a&#13;b", want: "a&#13;b", data: "a\rb"},
		{name: "carriage return reference before a line feed", text: "a&#13;\nb", want: "a&#13;\nb", data: "a\r\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out strings.Builder
			if err := XML(&out, "<root>"+tt.text+"</root>", Options{}); err != nil {
				t.Fatalf("XML() error = %v", err)
			}
			if want := "<root>" + tt.want + "</root>"; out.String() != want {
				t.Fatalf("XML() = %q, want %q", out.String(), want)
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
			err := XML(&out, "<root><![CDATA["+tt.content+"]]></root>", Options{})
			if err != nil {
				t.Fatalf("XML() error = %v", err)
			}
			if want := "<root><![CDATA[" + tt.want + "]]></root>"; out.String() != want {
				t.Fatalf("XML() wrote %d bytes, want %d; head %.40q", out.Len(), len(want), out.String())
			}
		})
	}
}

func TestFormatXMLPreservesLargeCDATASourceSpans(t *testing.T) {
	content := strings.Repeat("x", 64*1024+17)
	input := "<root><![CDATA[" + content + "]]></root>"
	var out strings.Builder
	if err := XML(&out, input, Options{}); err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	want := "<root><![CDATA[" + content + "]]></root>"
	if out.String() != want {
		t.Fatalf("XML() length = %d, want %d", out.Len(), len(want))
	}
}

func TestFormatXMLKeepsEntityAtInputBufferBoundary(t *testing.T) {
	value := strings.Repeat("x", 64*1024-32) + "&amp;y"
	input := `<root value="` + value + `"/>`
	var out strings.Builder
	if err := XML(&out, input, Options{}); err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	want := `<root value="` + strings.Repeat("x", 64*1024-32) + `&amp;y"/>`
	if out.String() != want {
		t.Fatalf("XML() output mismatch at entity boundary")
	}
}

func TestFormatXMLNormalizesCommentAndProcessingInstructionLineEndings(t *testing.T) {
	var out strings.Builder
	err := XML(&out, "<root><!--a\rb--><?p a\r\nb?></root>", Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != "<root><!--a\nb--><?p a\nb?></root>" {
		t.Fatalf("XML() = %q", out.String())
	}
}

func TestFormatXMLPreservesProcessingInstructions(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<?xml version="1.0"?><?xml-stylesheet type="text/xsl" href="style.xsl"?><root><?pi data?><v>1</v></root><?tail?>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}

	const want = `<?xml version="1.0"?>
<?xml-stylesheet type="text/xsl" href="style.xsl"?>
<root>
  <?pi data?>
  <v>1</v>
</root>
<?tail?>`
	if out.String() != want {
		t.Fatalf("XML() =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestFormatXMLKeepsRelativeNamespaceAttributeDistinctFromDeclaration(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root xmlns:p="xmlns" p:value="v"/>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	const want = `<root xmlns:p="xmlns" p:value="v"/>`
	if out.String() != want {
		t.Fatalf("XML() = %q, want %q", out.String(), want)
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

func TestFormatXMLPreservesText(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root>  keep  </root>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != `<root>  keep  </root>` {
		t.Fatalf("XML() = %q", out.String())
	}
}

func TestFormatXMLPreservesComments(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root><!-- note --><v>1</v></root>`, Options{})
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}

	const want = `<root>
  <!-- note -->
  <v>1</v>
</root>`
	if out.String() != want {
		t.Fatalf("XML() =\n%s\nwant\n%s", out.String(), want)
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
			err := XML(&out, input, Options{})
			if err != nil {
				t.Fatalf("XML() error = %v", err)
			}
			if out.String() != input {
				t.Fatalf("XML() = %q, want %q", out.String(), input)
			}
		})
	}
}

func TestFormatXMLPreservesInnerReferences(t *testing.T) {
	var out strings.Builder
	err := XML(&out, " \r\n<root>&#32;x&amp;y<![CDATA[&#32;]]></root>\t", Options{})
	const want = `<root>&#32;x&amp;y<![CDATA[&#32;]]></root>`
	if err != nil || out.String() != want {
		t.Fatalf("XML() = %v, output %q; want %q", err, out.String(), want)
	}
}

func TestFormatXMLKeepsReferencedWhitespaceBetweenElements(t *testing.T) {
	t.Parallel()

	for _, reference := range []string{"&#13;", "&#10;", "&#9;\n", "\n&#x20;"} {
		t.Run(reference, func(t *testing.T) {
			t.Parallel()

			input := "<r><a/>" + reference + "<b/></r>"
			var out strings.Builder
			if err := XML(&out, input, Options{}); err != nil {
				t.Fatalf("XML() error = %v", err)
			}
			if out.String() != input {
				t.Fatalf("XML() = %q, want %q", out.String(), input)
			}
		})
	}
}

func TestFormatXMLKeepsTheDeclarationOnItsOwnLine(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	if err := XML(&out, "\xef\xbb\xbf<?xml version='1.0'\r\nencoding=\"UTF-8\" standalone='yes' ?><r/>", Options{}); err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	const want = "<?xml version='1.0'\nencoding=\"UTF-8\" standalone='yes' ?>\n<r/>"
	if out.String() != want {
		t.Fatalf("XML() = %q, want %q", out.String(), want)
	}
}
