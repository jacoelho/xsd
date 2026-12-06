package xmlstream

import (
	"encoding/xml"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

type publicationAttribute struct {
	Name  xml.Name
	Value string
}

type publicationSnapshot struct {
	Start       xml.Name
	End         xml.Name
	Attrs       []publicationAttribute
	AttrsNil    bool
	DataNil     bool
	Data        string
	StartOffset int
	EndOffset   int
	Line        int
	Column      int
	Kind        TokenKind
	TextKind    characterDataKind
}

func snapshotPublicationToken(token *Token) publicationSnapshot {
	result := publicationSnapshot{
		Start: token.Start.name, End: token.end.name,
		AttrsNil: token.Start.Attr == nil, DataNil: token.Data == nil,
		Data:        string(token.Data),
		StartOffset: token.StartOffset, EndOffset: token.EndOffset,
		Line: token.Line, Column: token.Column, Kind: token.Kind, TextKind: token.textKind,
	}
	for _, attr := range token.Start.Attr {
		result.Attrs = append(result.Attrs, publicationAttribute{Name: attr.Name, Value: attr.value})
	}
	return result
}

func assertPublicationSnapshot(t *testing.T, token *Token, want publicationSnapshot) {
	t.Helper()
	if got := snapshotPublicationToken(token); !reflect.DeepEqual(got, want) {
		t.Fatalf("pending token changed: got %+v, want %+v", got, want)
	}
}

func assertPublicationTokenZero(t *testing.T, token *Token) {
	t.Helper()
	if token.Start.name != (xml.Name{}) || token.Start.Attr != nil || token.end.name != (xml.Name{}) ||
		token.Data != nil || token.StartOffset != 0 || token.EndOffset != 0 ||
		token.Line != 0 || token.Column != 0 || token.Kind != KindStart || token.textKind != characterDataInvalid {
		t.Fatalf("invalidated token is not zero: %+v", token)
	}
}

func assertPublicationInactive(t *testing.T, token *Token) {
	t.Helper()
	if token.Kind != KindStart && (token.Start.name != (xml.Name{}) || token.Start.Attr != nil) {
		t.Fatalf("inactive start payload: %+v", token.Start)
	}
	if token.Kind != KindEnd && token.end.name != (xml.Name{}) {
		t.Fatalf("inactive end payload: %+v", token.end)
	}
	if token.Kind != KindCharData && token.Data != nil {
		t.Fatalf("inactive data payload: %q", token.Data)
	}
	if token.Kind != KindCharData && token.textKind != characterDataInvalid {
		t.Fatalf("inactive text origin: %v", token.textKind)
	}
}

func TestReaderTokenPublicationRetiresPriorPayload(t *testing.T) {
	t.Parallel()
	const input = `<?pre p?><p:r xmlns:p="urn:p" a="v"><p:c b="w"/>text<?target body?><?empty?><!--note--><![CDATA[cdata]]>ref&amp;<empty/></p:r>`
	type event struct {
		name  xml.Name
		attrs []publicationAttribute
		data  string
		start int
		end   int
		kind  TokenKind
		text  characterDataKind
	}
	want := []event{
		{kind: KindPI, start: 0, end: 9},
		{kind: KindStart, name: xml.Name{Space: "p", Local: "r"}, attrs: []publicationAttribute{{Name: xml.Name{Space: "xmlns", Local: "p"}, Value: "urn:p"}, {Name: xml.Name{Local: "a"}, Value: "v"}}, start: 9, end: 36},
		{kind: KindStart, name: xml.Name{Space: "p", Local: "c"}, attrs: []publicationAttribute{{Name: xml.Name{Local: "b"}, Value: "w"}}, start: 36, end: 48},
		{kind: KindEnd, name: xml.Name{Space: "p", Local: "c"}, start: 36, end: 48},
		{kind: KindCharData, data: "text", text: characterDataText, start: 48, end: 52},
		{kind: KindPI, start: 52, end: 67},
		{kind: KindPI, start: 67, end: 76},
		{kind: KindComment, start: 76, end: 87},
		{kind: KindCharData, data: "cdata", text: characterDataCDATA, start: 87, end: 104},
		{kind: KindCharData, data: "ref&", text: characterDataReference, start: 104, end: 112},
		{kind: KindStart, name: xml.Name{Local: "empty"}, start: 112, end: 120},
		{kind: KindEnd, name: xml.Name{Local: "empty"}, start: 112, end: 120},
		{kind: KindEnd, name: xml.Name{Space: "p", Local: "r"}, start: 120, end: 126},
	}
	for _, mode := range []struct {
		name   string
		config Config
	}{{name: "emit", config: Config{EmitCommentPI: true}}, {name: "skip", config: Config{}}} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(input), mode.config); err != nil {
				t.Fatal(err)
			}
			var held *Token
			var handles []Handle
			for index, expected := range want {
				if mode.name == "skip" && (expected.kind == KindPI || expected.kind == KindComment) {
					continue
				}
				token := mustNextToken(t, &reader)
				if held != nil && token != held {
					t.Fatal("Reader replaced its borrowed token storage")
				}
				held = token
				assertPublicationInactive(t, token)
				if token.Kind != expected.kind || string(token.Data) != expected.data || token.textKind != expected.text || token.StartOffset != expected.start || token.EndOffset != expected.end {
					t.Fatalf("event %d = %+v, want %+v", index, token, expected)
				}
				if got, want := token.IsCDATA(), expected.data == "cdata"; got != want {
					t.Fatalf("event %d IsCDATA() = %t, want %t", index, got, want)
				}
				switch expected.kind {
				case KindStart:
					if token.Start.name != expected.name || len(token.Start.Attr) != len(expected.attrs) {
						t.Fatalf("start event %d = %+v, want %+v", index, token.Start, expected)
					}
					for i, attr := range expected.attrs {
						value, err := reader.AttrValue(&token.Start.Attr[i])
						if err != nil || token.Start.Attr[i].Name != attr.Name || value != attr.Value {
							t.Fatalf("event %d attribute %d = %+v/%q, want %+v", index, i, token.Start.Attr[i], value, attr)
						}
					}
					handle, expanded, err := reader.Start()
					if err != nil {
						t.Fatal(err)
					}
					wantExpanded := expected.name
					if expected.name.Space == "p" {
						wantExpanded.Space = "urn:p"
					}
					if expanded != wantExpanded {
						t.Fatalf("expanded name = %+v, want %+v", expanded, wantExpanded)
					}
					if index == 1 && token.Start.Attr[0].Name != (xml.Name{Space: "http://www.w3.org/2000/xmlns/", Local: "p"}) {
						t.Fatalf("expanded namespace attribute = %+v", token.Start.Attr[0])
					}
					handles = append(handles, handle)
				case KindEnd:
					if token.end.name != expected.name || len(handles) == 0 {
						t.Fatalf("end event %d = %+v, want %+v", index, token.end, expected.name)
					}
					if err := reader.endForTest(handles[len(handles)-1]); err != nil {
						t.Fatal(err)
					}
					handles = handles[:len(handles)-1]
				case KindCharData, KindPI, KindComment:
				}
			}
			if token, err := reader.Next(); token != nil || !errors.Is(err, io.EOF) {
				t.Fatalf("document end = %+v, %v", token, err)
			}
			assertPublicationTokenZero(t, held)
			if err := reader.Complete(); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("raw DOCTYPE after PI", func(t *testing.T) {
		t.Parallel()
		var reader Reader
		defer reader.Detach()
		if err := reader.resetParser(strings.NewReader(`<?p body?><!DOCTYPE r>`), Config{EmitCommentPI: true}); err != nil {
			t.Fatal(err)
		}
		reader.parser.region = regionProlog
		var token Token
		if err := reader.parser.next(&token); err != nil {
			t.Fatal(err)
		}
		if token.Kind != KindPI {
			t.Fatalf("PI = %+v", token)
		}
		err := reader.parser.next(&token)
		boundary, ok := errors.AsType[*boundaryError](err)
		if !ok || classOf(boundary) != failureUnsupported || !errors.Is(err, errUnsupportedDTD) {
			t.Fatalf("DOCTYPE after PI = %v, want the unsupported DTD error", err)
		}
		if line, column := reader.ErrorPos(err); line != 1 || column != 11 {
			t.Fatalf("DOCTYPE position = %d:%d, want 1:11", line, column)
		}
		if token.Kind != KindPI {
			t.Fatalf("held token kind after the failed DOCTYPE = %v, want the PI", token.Kind)
		}
	})
}

func TestReaderTokenPublicationFailureClearsHeldToken(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		input string
		kind  failureClass
	}{{name: "syntax", input: `<?p body?><r a="`, kind: failureDocument}, {name: "unsupported", input: `<?p body?><!DOCTYPE r>`, kind: failureUnsupported}} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var reader Reader
			defer reader.Detach()
			if err := reader.Reset(strings.NewReader(test.input), Config{EmitCommentPI: true}); err != nil {
				t.Fatal(err)
			}
			held := mustNextToken(t, &reader)
			if held.Kind != KindPI {
				t.Fatalf("populated PI = %+v", held)
			}
			token, err := reader.Next()
			boundary, ok := errors.AsType[*boundaryError](err)
			if token != nil || !ok || classOf(boundary) != test.kind {
				t.Fatalf("failure = %+v, %v, want kind %v", token, err, test.kind)
			}
			assertPublicationTokenZero(t, held)
		})
	}
}

func TestReaderOwnsAndInvalidatesBorrowedToken(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r/>`), Config{}); err != nil {
		t.Fatal(err)
	}

	start := mustNextToken(t, &reader)
	frame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	end := mustNextToken(t, &reader)
	if start != end {
		t.Fatal("Reader.Next returned separate token storage")
	}
	if end.Kind != KindEnd {
		t.Fatalf("current token kind = %v, want end", end.Kind)
	}
	if err := reader.endForTest(frame); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next after document = %v, want EOF", err)
	}

	assertPublicationTokenZero(t, end)

	if err := reader.Reset(strings.NewReader(`<fresh/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	old := mustNextToken(t, &reader)
	if err := reader.Reset(strings.NewReader(`<new/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	assertPublicationTokenZero(t, old)
}
