package format

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xmlstream"
)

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
			err := XML(&out, tt.input, Options{})
			requireReaderText(t, err, tt.input)
			if feature, ok := xmlstream.UnsupportedFeatureOf(err); !ok || feature != tt.feature {
				t.Fatalf("XML() error = %v, unsupported feature = %v, %v; want %v", err, feature, ok, tt.feature)
			}
			if out.Len() != 0 {
				t.Fatalf("XML() wrote %q before rejecting the input", out.String())
			}
		})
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
			err := XML(&out, tt.input, Options{})
			if err == nil {
				t.Fatal("XML() succeeded")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("XML() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestFormatXMLRejectsDuplicateAttributes(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root a="1" a="2"/>`, Options{})
	if err == nil {
		t.Fatal("XML() succeeded")
	}
	if !strings.Contains(err.Error(), "duplicate attribute") {
		t.Fatalf("XML() error = %v", err)
	}
}

func TestFormatXMLRejectsExpandedDuplicateAttributes(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root xmlns:a="urn:x" xmlns:b="urn:x" a:id="1" b:id="2"/>`, Options{})
	if err == nil {
		t.Fatal("XML() succeeded")
	}
	if !strings.Contains(err.Error(), `duplicate attribute "{urn:x}id"`) {
		t.Fatalf("XML() error = %v", err)
	}
}

func TestFormatXMLRejectsDuplicateNamespaceDeclarations(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root xmlns:a="urn:x" xmlns:a="urn:y"/>`, Options{})
	if err == nil {
		t.Fatal("XML() succeeded")
	}
	if !strings.Contains(err.Error(), "duplicate attribute") {
		t.Fatalf("XML() error = %v", err)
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
	err := XML(&out, input.String(), Options{})
	if err == nil {
		t.Fatal("XML() succeeded")
	}
	if !strings.Contains(err.Error(), `duplicate attribute "a39"`) {
		t.Fatalf("XML() error = %v", err)
	}
}

func TestFormatXMLRejectsUnboundAttributePrefix(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<root p:id="1"/>`, Options{})
	if err == nil {
		t.Fatal("XML() succeeded")
	}
	if !strings.Contains(err.Error(), `unbound namespace prefix "p"`) {
		t.Fatalf("XML() error = %v", err)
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
			requireDocumentFailure(t, XML(&out, input, Options{}), input, xmlstream.DocumentCDATAOutsideRoot)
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
			err := XML(&out, tt.input, Options{})
			if err == nil {
				t.Fatal("XML() succeeded")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("XML() error = %v, want %q", err, tt.want)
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
			requireDocumentFailure(t, XML(&out, tt.input, Options{}), tt.input, tt.failure)
		})
	}
}

// requireReaderText fails unless err carries the text an xmlstream reader
// reports for input, with no word of the formatter's.
func requireReaderText(t *testing.T, err error, input string) {
	t.Helper()
	want := readerFailure(t, input)
	if err == nil || err.Error() != want.Error() {
		t.Fatalf("XML() error = %v, want the reader's text %q", err, want)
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
		t.Fatalf("XML() error = %v, document failure = %v, %v; want %v", err, failure, ok, want)
	}
}

func TestFormatXMLRejectsTruncatedTrailingMarkup(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{`</`, `</root `, `<next `} {
		t.Run(suffix, func(t *testing.T) {
			t.Parallel()
			var out strings.Builder
			if err := XML(&out, `<root/>`+suffix, Options{}); err == nil {
				t.Fatal("XML() accepted truncated markup after the root")
			}
			if out.Len() != 0 {
				t.Fatalf("XML() wrote %q before rejecting input", out.String())
			}
		})
	}
}

func TestFormatXMLRejectsEmptyInput(t *testing.T) {
	var out strings.Builder
	if err := XML(&out, "", Options{}); err == nil {
		t.Fatal("XML() accepted empty input")
	}
}

func TestFormatXMLRejectsReferencesOutsideRoot(t *testing.T) {
	for _, input := range []string{`&#32;<root/>`, `<root/>&#x20;`, " \t&#9;\n<root/>"} {
		var out strings.Builder
		err := XML(&out, input, Options{})
		requireDocumentFailure(t, err, input, xmlstream.DocumentReferenceOutsideRoot)
		if out.Len() != 0 {
			t.Fatalf("XML(%q) wrote %q before rejecting a reference outside the root", input, out.String())
		}
	}
}

func TestFormatXMLRejectsEmptyEntityReferenceWithoutOutput(t *testing.T) {
	var out strings.Builder
	err := XML(&out, `<r>&;</r>`, Options{})
	if err == nil {
		t.Fatal("XML() accepted empty entity reference")
	}
	if out.Len() != 0 {
		t.Fatalf("XML() wrote %q before rejecting malformed entity", out.String())
	}
}

func TestReaderErrorReportsReaderMisuseAsMisuse(t *testing.T) {
	var reader xmlstream.Reader
	misuse := reader.Complete()
	err := readerError(misuse, defaultLimits())
	if err == nil || !strings.HasPrefix(err.Error(), "xml reader lifecycle misuse: ") || !errors.Is(err, misuse) {
		t.Fatalf("error = %v, want reader lifecycle misuse wrapping %v", err, misuse)
	}
}
