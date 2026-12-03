package format

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xmlstream"
)

// FuzzFormatRoundTrip formats an arbitrary document that follows a comment of
// lead bytes, which moves the document across the reader's input window. The
// formatter fails exactly when a reader does, with the reader's text and no
// output. Its output reads as the input does, apart from layout text, and
// formats to itself.
func FuzzFormatRoundTrip(f *testing.F) {
	seeds := []string{
		`<root><item id="1"><name>A &amp; B</name></item><empty/></root>`,
		`<?xml version="1.0"?><?style a?><r><?pi  data?><!-- c --><v>1</v></r><?tail?><!--end-->`,
		`<p><b>bold</b> <i>it</i>tail</p>`,
		`<root> <a></a> </root>`,
		"<r>\n<a></a>\r\n<b> </b>\r<c>\n</c>&#10;<d>&#13;\t&#9;</d>\n</r>",
		`<r><x xml:space="preserve"><a xml:space="default">` + "\n<b/>\n" + `</a></x><y xml:space="default"><b/></y></r>`,
		`<x:r xmlns:x="urn:a" xmlns="urn:b" x:a='1 " 2' b="a&#x9;b&lt;&gt;&apos;&quot;&#x1F642;"><c xmlns=""/></x:r>`,
		"<r a='a\r\nb\nc\td&#10;&#13;&#9;e'><![CDATA[a\r\nb]]><![CDATA[]]>\n<![CDATA[\n]]></r>",
		"<r><!--a\rb--><?p\r\na\r\nb?><?q?><v><!--c--> </v></r>",
		"\xef\xbb\xbf<r>a\rb&#xD;\n&amp;&lt;&gt;'\"</r> \n",
		`<r a="1" a="2"/>`,
		`<r><a></r>`,
		`<r>&x;</r>`,
		`<!DOCTYPE r><r/>`,
		`<r/>text`,
	}
	for _, seed := range seeds {
		f.Add(seed, uint16(0))
		for _, split := range []int{1, len(seed) / 2, len(seed) - 1} {
			f.Add(seed, leadToSplitAt(split))
		}
	}
	for split := range len(seeds[0]) {
		f.Add(seeds[0], leadToSplitAt(split))
	}
	f.Fuzz(func(t *testing.T, document string, lead uint16) {
		if len(document) > 4096 {
			t.Skip()
		}
		input := document
		if lead != 0 {
			input = leadOpen + strings.Repeat("x", int(lead)) + leadClose + document
		}
		want, readErr := readDocument(input)
		var out strings.Builder
		err := XMLWithOptions(&out, input, Options{})
		if readErr != nil {
			if err == nil || err.Error() != readErr.Error() {
				t.Fatalf("XMLWithOptions() error = %v, want the reader's %q", err, readErr)
			}
			if out.Len() != 0 {
				t.Fatalf("XMLWithOptions() wrote %q before rejecting the input", out.String())
			}
			return
		}
		if err != nil {
			t.Fatalf("XMLWithOptions() error = %v for input a reader accepts", err)
		}
		got, err := readDocument(out.String())
		if err != nil {
			t.Fatalf("formatted output does not read: %v\noutput %q", err, tail(out.String(), int(lead)))
		}
		if i, j, ok := sameApartFromLayout(want, got); !ok {
			t.Fatalf("input item %d of %d and output item %d of %d differ\ninput  %s\noutput %s\noutput %q",
				i, len(want), j, len(got), describeItem(want, i), describeItem(got, j), tail(out.String(), int(lead)))
		}
		var again strings.Builder
		if err := XMLWithOptions(&again, out.String(), Options{}); err != nil || again.String() != out.String() {
			t.Fatalf("formatting the output = %v, %q\nwant the output %q", err, tail(again.String(), int(lead)), tail(out.String(), int(lead)))
		}
	})
}

const (
	leadOpen    = "<!--"
	leadClose   = "-->"
	inputWindow = 64 << 10
)

// leadToSplitAt returns the lead that puts the first byte past the reader's
// first input window at offset split of the document.
func leadToSplitAt(split int) uint16 {
	return uint16(inputWindow - len(leadOpen) - len(leadClose) - split) //nolint:gosec // The seeds are shorter than the window.
}

// tail replaces the lead filler in a report of formatted text with its
// length, so a failure report shows the text past the filler.
func tail(text string, lead int) string {
	if lead == 0 || len(text) < len(leadOpen)+lead {
		return text
	}
	return leadOpen + "x*" + strconv.Itoa(lead) + text[len(leadOpen)+lead:]
}

// documentItem is what a document says at one token, without how it is
// written. text is decoded character data, the content of a comment, or the
// target and data of a processing instruction. layout marks character data the
// formatter may drop or add: whitespace with a line break, outside a CDATA
// section and outside every element that says xml:space="preserve".
type documentItem struct {
	name   xml.Name
	attrs  string
	text   string
	kind   xmlstream.TokenKind
	cdata  bool
	layout bool
}

func describeItem(items []documentItem, i int) string {
	if i >= len(items) {
		return "none"
	}
	item := items[i]
	const maxShown = 256
	if len(item.text) > maxShown {
		item.text = item.text[:maxShown] + "..."
	}
	return fmt.Sprintf("%+v", item)
}

type openElement struct {
	handle    xmlstream.Handle
	preserved bool
}

var sourceLineEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n")

const xmlWhitespace = " \t\r\n"

func readDocument(input string) ([]documentItem, error) {
	var reader xmlstream.Reader
	defer reader.Detach()
	if err := reader.Reset(strings.NewReader(input), xmlstream.Config{EmitCommentPI: true}); err != nil {
		return nil, err
	}
	var items []documentItem
	var open []openElement
	for {
		tok, err := reader.Next()
		if xmlstream.IsEOF(err) {
			return items, reader.Complete()
		}
		if err != nil {
			return nil, err
		}
		item := documentItem{kind: tok.Kind}
		switch tok.Kind {
		case xmlstream.KindStart:
			handle, name, err := reader.Start()
			if err != nil {
				return nil, err
			}
			item.name = name
			preserved := len(open) != 0 && open[len(open)-1].preserved
			var attrs strings.Builder
			for i := range tok.Start.Attr {
				attr := &tok.Start.Attr[i]
				value, err := reader.AttrValue(attr)
				if err != nil {
					return nil, err
				}
				attrs.WriteString(strconv.Quote(attr.Name.Space) + strconv.Quote(attr.Name.Local) + strconv.Quote(value))
				if attr.Name.Space == "http://www.w3.org/XML/1998/namespace" && attr.Name.Local == "space" && value == "preserve" {
					preserved = true
				}
			}
			item.attrs = attrs.String()
			open = append(open, openElement{handle: handle, preserved: preserved})
		case xmlstream.KindEnd:
			handle := open[len(open)-1].handle
			open = open[:len(open)-1]
			if err := reader.MatchEnd(handle); err != nil {
				return nil, err
			}
			if err := reader.CommitEnd(handle); err != nil {
				return nil, err
			}
		case xmlstream.KindCharData:
			if len(open) == 0 {
				continue
			}
			item.text = string(tok.Data)
			item.cdata = tok.IsCDATA()
			item.layout = !item.cdata && !open[len(open)-1].preserved &&
				strings.Trim(item.text, xmlWhitespace) == "" && strings.ContainsAny(item.text, "\r\n")
		case xmlstream.KindComment:
			item.text = sourceLineEnds.Replace(input[tok.StartOffset+len("<!--") : tok.EndOffset-len("-->")])
		case xmlstream.KindPI:
			body := input[tok.StartOffset+len("<?") : tok.EndOffset-len("?>")]
			target, data := body, ""
			if i := strings.IndexAny(body, xmlWhitespace); i >= 0 {
				target, data = body[:i], strings.TrimLeft(body[i:], xmlWhitespace)
			}
			item.text = target + " " + sourceLineEnds.Replace(data)
		}
		items = append(items, item)
	}
}

// sameApartFromLayout reports whether want and got hold the same items in
// order once layout items present on one side only are set aside, and
// otherwise the first pair that differs.
func sameApartFromLayout(want, got []documentItem) (i, j int, ok bool) {
	for i < len(want) || j < len(got) {
		switch {
		case i < len(want) && j < len(got) && want[i] == got[j]:
			i++
			j++
		case i < len(want) && want[i].layout:
			i++
		case j < len(got) && got[j].layout:
			j++
		default:
			return i, j, false
		}
	}
	return i, j, true
}
