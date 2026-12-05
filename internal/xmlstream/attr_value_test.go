package xmlstream

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

// TestReaderAttrValueMatrix pins the Reader.AttrValue contract across the
// reader configuration matrix. Expected values come from XML attribute-value
// decoding (reference expansion, line-end normalization), not from the parser.
func TestReaderAttrValueMatrix(t *testing.T) {
	t.Parallel()
	const doc = `<r xmlns="urn:d" xmlns:p="urn:p" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" ` +
		`plain="v" empty="" ref="x&amp;y&#65;" xml:space="preserve" xsi:type="p:t" split="abcdefghij"/>`
	reads := func(whole bool) []scriptedRead {
		if whole {
			return []scriptedRead{{data: []byte(doc)}}
		}
		// Split inside the attribute value and inside a character reference.
		cut := strings.Index(doc, "abcde") + 3
		ref := strings.Index(doc, "&amp;") + 2
		return []scriptedRead{{data: []byte(doc[:ref])}, {data: []byte(doc[ref:cut])}, {data: []byte(doc[cut:])}}
	}
	type want struct {
		name     xml.Name
		value    string
		ordinary bool
	}
	wants := []want{
		{xml.Name{Space: "xmlns", Local: "p"}, "urn:p", false},
		{xml.Name{Space: "xmlns", Local: "xsi"}, "http://www.w3.org/2001/XMLSchema-instance", false},
		{xml.Name{Local: "plain"}, "v", true},
		{xml.Name{Local: "empty"}, "", true},
		{xml.Name{Local: "ref"}, "x&yA", true},
		{xml.Name{Space: "xml", Local: "space"}, "preserve", false},
		{xml.Name{Space: "xsi", Local: "type"}, "p:t", true},
		{xml.Name{Local: "split"}, "abcdefghij", true},
	}
	for _, skip := range []bool{true, false} {
		for _, whole := range []bool{true, false} {
			name := map[bool]string{true: "skip", false: "noskip"}[skip] + "/" +
				map[bool]string{true: "whole", false: "split"}[whole]
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				var reader Reader
				t.Cleanup(reader.Detach)
				config := Config{SkipOrdinaryAttrValues: skip}
				if err := reader.Reset(&scriptedReader{reads: reads(whole)}, config); err != nil {
					t.Fatal(err)
				}
				token := mustNextToken(t, &reader)
				// Namespace declarations and xmlns attributes precede expansion;
				// compare by lexical name while the token is current.
				if len(token.Start.Attr) != len(wants)+1 {
					t.Fatalf("attribute count = %d, want %d", len(token.Start.Attr), len(wants)+1)
				}
				attrs := token.Start.Attr
				offset := 0
				for i := range attrs {
					// The default namespace declaration xmlns="urn:d" is first.
					if i == 0 {
						value, err := reader.AttrValue(&attrs[0])
						if err != nil || value != "urn:d" {
							t.Fatalf("xmlns AttrValue() = %q, %v", value, err)
						}
						offset = 1
						continue
					}
					w := wants[i-offset]
					if attrs[i].Name != w.name {
						t.Fatalf("attribute %d name = %+v, want %+v", i, attrs[i].Name, w.name)
					}
					value, err := reader.AttrValue(&attrs[i])
					if skip && w.ordinary {
						raw, retained := reader.AttrRawValue(&attrs[i])
						if !IsMisuse(err) || value != "" || retained || raw != nil {
							t.Fatalf("%v skipped AttrValue() = %q, %v; AttrRawValue() = %q, %v", w.name, value, err, raw, retained)
						}
						continue
					}
					if err != nil || value != w.value {
						t.Fatalf("%v AttrValue() = %q, %v, want %q", w.name, value, err, w.value)
					}
					again, err := reader.AttrValue(&attrs[i])
					if err != nil || again != value {
						t.Fatalf("%v repeated AttrValue() = %q, %v, want %q", w.name, again, err, value)
					}
				}
			})
		}
	}
}

func TestAttrValueDoesNotAllocateAfterMaterialization(t *testing.T) {
	var reader Reader
	t.Cleanup(reader.Detach)
	if err := reader.Reset(strings.NewReader(`<r a="value"/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	token := mustNextToken(t, &reader)
	attr := &token.Start.Attr[0]
	if _, err := reader.AttrValue(attr); err != nil {
		t.Fatal(err)
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if _, err := reader.AttrValue(attr); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Fatalf("AttrValue() allocations = %g, want 0", allocs)
	}
}

func TestReaderMaterializesBorrowedAttributeBeforeAdvance(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r a="value"/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	tok := mustNextToken(t, &reader)
	if len(tok.Start.Attr) != 1 {
		t.Fatalf("attribute count = %d, want 1", len(tok.Start.Attr))
	}
	value, err := reader.AttrValue(&tok.Start.Attr[0])
	if err != nil || value != "value" {
		t.Fatalf("AttrValue() = %q, %v", value, err)
	}
	if _, _, err := reader.Start(); err != nil {
		t.Fatal(err)
	}
}

func TestReaderSkipsOrdinaryAttributeValuesWhileRetainingNamespaceValues(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name string
		skip bool
	}{{"retained", false}, {"skipped", true}} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			input := &scriptedReader{reads: []scriptedRead{
				{data: []byte("<r xmlns:p=\"urn:p\" a='x&am")},
				{data: []byte("p;\r")},
				{data: []byte("\n\xc3")},
				{data: []byte("\xa9' xmlns=\"\" xml:space=\"preserve\" b=\"\"><p:c/></r>")},
			}}
			var reader Reader
			t.Cleanup(reader.Detach)
			if err := reader.Reset(input, Config{SkipOrdinaryAttrValues: mode.skip}); err != nil {
				t.Fatal(err)
			}
			token := mustNextToken(t, &reader)
			if token.Kind != KindStart || len(token.Start.Attr) != 5 {
				t.Fatalf("root token = %+v, want start with five attributes", token)
			}
			for i, want := range [5]string{"urn:p", "x& é", "", "preserve", ""} {
				raw, retained := reader.AttrRawValue(&token.Start.Attr[i])
				if mode.skip && (i == 1 || i == 4) {
					if retained || raw != nil {
						t.Fatalf("ordinary attribute %d = %q, %v, want omitted", i, raw, retained)
					}
					continue
				}
				if want == "" {
					text, err := reader.AttrValue(&token.Start.Attr[i])
					if retained || raw != nil || err != nil || text != "" {
						t.Fatalf("empty attribute %d = %q/%v, %q/%v", i, raw, retained, text, err)
					}
					continue
				}
				if !retained || string(raw) != want {
					t.Fatalf("attribute %d = %q, %v, want retained %q", i, raw, retained, want)
				}
			}
			root, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			child, element, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			if element != (xml.Name{Space: "urn:p", Local: "c"}) {
				t.Fatalf("child = %+v, want {urn:p}c", element)
			}
			for _, handle := range [2]Handle{child, root} {
				if token := mustNextToken(t, &reader); token.Kind != KindEnd {
					t.Fatalf("token = %+v, want end", token)
				}
				if err := reader.endForTest(handle); err != nil {
					t.Fatal(err)
				}
			}
			if token, err := reader.Next(); token != nil || !errors.Is(err, io.EOF) {
				t.Fatalf("after root = %v, %v, want EOF", token, err)
			}
			if err := reader.Complete(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReaderSkipOrdinaryAttributeValuesStillValidatesLexicalContent(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r value="&unknown;"/>`), Config{
		SkipOrdinaryAttrValues: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); !unsupportedFeatureIs(err, UnsupportedEntityReference) {
		t.Fatalf("Next() = %v, want unsupported entity reference", err)
	}
}

func TestReaderSkipOrdinaryAttributeValuesStillEnforcesTokenLimit(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name string
		skip bool
	}{{"retained", false}, {"skipped", true}} {
		for _, test := range []struct {
			name  string
			limit int64
			valid bool
		}{{"exact", 5, true}, {"below", 4, false}} {
			t.Run(mode.name+"/"+test.name, func(t *testing.T) {
				t.Parallel()
				var reader Reader
				t.Cleanup(reader.Detach)
				config := Config{SkipOrdinaryAttrValues: mode.skip, Limits: Limits{MaxTokenBytes: test.limit}}
				if err := reader.Reset(strings.NewReader(`<r a="abc"/>`), config); err != nil {
					t.Fatal(err)
				}
				token, err := reader.Next()
				if test.valid {
					if err != nil || token == nil || token.Kind != KindStart {
						t.Fatalf("exact admission = %v, %v, want start", token, err)
					}
				} else {
					boundary, ok := errors.AsType[*boundaryError](err)
					if token != nil || !ok || classOf(boundary) != failureLimit || !isLimit(err, LimitTokenBytes) || boundary.line != 1 || boundary.column != 6 {
						t.Fatalf("below admission = %v, %#v, want token limit at 1:6", token, boundary)
					}
				}
				assertAttributeReaderReset(t, &reader, config)
			})
		}
	}
}

func TestReaderSkipOrdinaryAttrValuesValidatesReferencesAndUTF8(t *testing.T) {
	tests := []struct {
		name  string
		input []byte
		valid bool
	}{
		{name: "decoded references", input: []byte(`<r value="a&amp;b&#xA;"/>`), valid: true},
		{name: "invalid character reference", input: []byte(`<r value="&#x0;"/>`)},
		{name: "invalid XML character", input: []byte("<r value=\"\x01\"/>")},
		{name: "invalid UTF-8", input: []byte("<r value=\"\xff\"/>")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader Reader
			if err := reader.Reset(bytes.NewReader(tt.input), Config{
				SkipOrdinaryAttrValues: true,
			}); err != nil {
				t.Fatal(err)
			}
			tok, err := reader.Next()
			if !tt.valid {
				if err == nil {
					t.Fatal("Next() accepted invalid skipped attribute value")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if raw, ok := reader.AttrRawValue(&tok.Start.Attr[0]); ok || raw != nil {
				t.Fatalf("ordinary attribute AttrRawValue() = %q, %v; want no retained value", raw, ok)
			}
			handle, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			if err := reader.endForTest(handle); err != nil {
				t.Fatal(err)
			}
			if _, err := reader.Next(); !errors.Is(err, io.EOF) {
				t.Fatalf("Next() after root = %v, want EOF", err)
			}
			if err := reader.Complete(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReaderSkipOrdinaryAttrValuesRetainsNamespaceInputs(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r xmlns:p="urn:&amp;test" xml:space="preserve" value="&#x41;"><p:c/></r>`), Config{
		SkipOrdinaryAttrValues: true,
	}); err != nil {
		t.Fatal(err)
	}
	root := mustNextToken(t, &reader)
	if raw, ok := reader.AttrRawValue(&root.Start.Attr[2]); ok || raw != nil {
		t.Fatalf("ordinary attribute AttrRawValue() = %q, %v; want no retained value", raw, ok)
	}
	if raw, ok := reader.AttrRawValue(&root.Start.Attr[1]); !ok || string(raw) != "preserve" {
		t.Fatalf("xml:space AttrRawValue() = %q, %v; want preserve", raw, ok)
	}
	rootHandle, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if uri, ok := reader.Lookup("p"); !ok || uri != "urn:&test" {
		t.Fatalf("Lookup(p) = %q, %v; want decoded namespace URI", uri, ok)
	}
	_ = mustNextToken(t, &reader)
	childHandle, childElement, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if childElement != (xml.Name{Space: "urn:&test", Local: "c"}) {
		t.Fatalf("child expanded name = %+v", childElement)
	}
	_ = mustNextToken(t, &reader)
	if err := reader.endForTest(childHandle); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	if err := reader.endForTest(rootHandle); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next() after root = %v, want EOF", err)
	}
	if err := reader.Complete(); err != nil {
		t.Fatal(err)
	}
}
