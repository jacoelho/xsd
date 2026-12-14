package xmlstream

import (
	"strings"
	"testing"
)

func TestMarkupDelimitersAcrossInputWindows(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		markup    string
		kind      TokenKind
		endColumn int
	}{
		{"<!--a-\r\n-漢-b-->", KindComment, 10},
		{"<?p a?\r\n>漢???>", KindPI, 9},
	} {
		doc := "<r>" + test.markup + "</r>"
		end := len(doc) - len("</r>")
		for split := 1; split < len(doc); split++ {
			input := newChunkedReader(strings.NewReader(doc), split, len(doc))
			tokens, err := recordReader(input, Config{EmitCommentPI: true}, 0)
			if err != nil || len(tokens) != 3 {
				t.Fatalf("%q split %d: tokens %v, error %v", doc, split, tokens, err)
			}
			if m := tokens[1]; m.kind != test.kind || m.startOffset != 3 || m.endOffset != end {
				t.Errorf("%q split %d: markup %+v", doc, split, m)
			}
			if next := tokens[2]; next.kind != KindEnd || next.line != 2 || next.column != test.endColumn {
				t.Errorf("%q split %d: following token %+v", doc, split, next)
			}
		}
	}
}

func TestMarkupContentAdmitsXMLCharactersInEveryMode(t *testing.T) {
	t.Parallel()
	for _, content := range []struct {
		name, text string
		valid      bool
		lines      int
	}{
		{name: "space", text: " ", valid: true},
		{name: "tab", text: "\t", valid: true},
		{name: "tilde", text: "~", valid: true},
		{name: "delete", text: "\x7f", valid: true},
		{name: "two-byte", text: "\xc3\xa9", valid: true},
		{name: "replacement character", text: "\xef\xbf\xbd", valid: true},
		{name: "supplementary", text: "\xf0\x90\x80\x80", valid: true},
		{name: "line feed", text: "a\nb", valid: true, lines: 1},
		{name: "carriage return", text: "a\rb", valid: true, lines: 1},
		{name: "carriage return line feed", text: "a\r\nb", valid: true, lines: 1},
		{name: "two line feeds", text: "a\n\nb", valid: true, lines: 2},
		{name: "null", text: "\x00"},
		{name: "backspace", text: "\x08"},
		{name: "vertical tab", text: "\x0b"},
		{name: "unit separator", text: "\x1f"},
		{name: "lone continuation byte", text: "\x80"},
		{name: "truncated sequence", text: "\xc3"},
		{name: "noncharacter FFFE", text: "\xef\xbf\xbe"},
		{name: "noncharacter FFFF", text: "\xef\xbf\xbf"},
		{name: "surrogate", text: "\xed\xa0\x80"},
	} {
		for _, markup := range []struct{ name, open, close string }{
			{name: "comment", open: "<!--", close: "-->"},
			{name: "processing instruction", open: "<?p ", close: "?>"},
		} {
			for _, mode := range []struct {
				name string
				emit bool
			}{{"discard", false}, {"emit", true}} {
				t.Run(content.name+"/"+markup.name+"/"+mode.name, func(t *testing.T) {
					t.Parallel()
					var reader Reader
					defer reader.Detach()
					input := "<r>" + markup.open + "x" + content.text + "y" + markup.close + "</r>"
					if err := reader.Reset(strings.NewReader(input), Config{EmitCommentPI: mode.emit}); err != nil {
						t.Fatal(err)
					}
					_ = mustNextToken(t, &reader)
					if _, _, err := reader.Start(); err != nil {
						t.Fatal(err)
					}
					token, err := reader.Next()
					if err == nil && mode.emit {
						token, err = reader.Next()
					}
					if !content.valid {
						if _, ok := DocumentFailureOf(err); err == nil || ok || IsMisuse(err) {
							t.Fatalf("Next = %v, want a well-formedness error", err)
						}
						return
					}
					if err != nil {
						t.Fatalf("Next = %v, want the end of r", err)
					}
					if token.Kind != KindEnd || token.Line != 1+content.lines {
						t.Fatalf("token after the markup = kind %d on line %d, want the end of r on line %d", token.Kind, token.Line, 1+content.lines)
					}
				})
			}
		}
	}
}
