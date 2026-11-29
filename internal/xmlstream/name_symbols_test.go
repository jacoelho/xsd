package xmlstream

import (
	"encoding/xml"
	"fmt"
	"strings"
	"testing"
)

// spellingSymbols gives each namespace name an even symbol and each local
// name an odd one, numbered from first, in order of first request.
type spellingSymbols struct {
	namespaces    map[string]uint32
	locals        map[string]uint32
	nextNamespace uint32
	nextLocal     uint32
}

func newSpellingSymbols(first uint32) *spellingSymbols {
	return &spellingSymbols{namespaces: map[string]uint32{}, locals: map[string]uint32{}, nextNamespace: first, nextLocal: first}
}

func (s *spellingSymbols) NamespaceSymbol(uri string) uint32 {
	symbol, ok := s.namespaces[uri]
	if !ok {
		symbol = 2 * s.nextNamespace
		s.nextNamespace++
		s.namespaces[uri] = symbol
	}
	return symbol
}

func (s *spellingSymbols) LocalSymbol(local string) uint32 {
	symbol, ok := s.locals[local]
	if !ok {
		symbol = 2*s.nextLocal + 1
		s.nextLocal++
		s.locals[local] = symbol
	}
	return symbol
}

type readSymbol struct {
	name             xml.Name
	namespace, local uint32
	attribute        bool
}

func (r readSymbol) String() string {
	kind := "element"
	if r.attribute {
		kind = "attribute"
	}
	return fmt.Sprintf("%s {%s}%s", kind, r.name.Space, r.name.Local)
}

// wantAttributeSymbols returns the symbols a reader with symbols attached
// holds for an attribute whose local name its cache owns.
func wantAttributeSymbols(symbols *spellingSymbols, name xml.Name) (namespace, local uint32) {
	if name.Space == "" {
		namespace = symbols.NamespaceSymbol("")
	}
	return namespace, symbols.LocalSymbol(name.Local)
}

func elementsOf(read []readSymbol) []readSymbol {
	var elements []readSymbol
	for _, r := range read {
		if !r.attribute {
			elements = append(elements, r)
		}
	}
	return elements
}

func attributesOf(read []readSymbol) map[xml.Name]readSymbol {
	attributes := map[xml.Name]readSymbol{}
	for _, r := range read {
		if r.attribute {
			attributes[r.name] = r
		}
	}
	return attributes
}

// readSymbols reads document and returns, in document order, the expanded
// name and symbols of every element, each followed by those of its
// attributes.
func readSymbols(t *testing.T, reader *Reader, document string) []readSymbol {
	t.Helper()
	return readSymbolsAfter(t, reader, document, func() {})
}

// readSymbolsAfter is readSymbols with afterStart called once each start is
// admitted, before its symbols are read.
func readSymbolsAfter(t *testing.T, reader *Reader, document string, afterStart func()) []readSymbol {
	t.Helper()
	if err := reader.Reset(strings.NewReader(document), Config{}); err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	var read []readSymbol
	var handles []Handle
	for {
		tok, err := reader.Next()
		if IsEOF(err) {
			if completeErr := reader.Complete(); completeErr != nil {
				t.Fatalf("Complete() error = %v", completeErr)
			}
			return read
		}
		if err != nil {
			t.Fatalf("Next() error = %v", err)
		}
		switch tok.Kind {
		case KindStart:
			handle, name, err := reader.Start()
			if err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			handles = append(handles, handle)
			afterStart()
			namespace, local := reader.StartSymbols()
			read = append(read, readSymbol{name: name, namespace: namespace, local: local})
			for i := range tok.Start.Attr {
				attr := &tok.Start.Attr[i]
				namespace, local := reader.AttrSymbols(attr)
				read = append(read, readSymbol{name: attr.Name, namespace: namespace, local: local, attribute: true})
			}
		case KindEnd:
			if err := reader.endForTest(handles[len(handles)-1]); err != nil {
				t.Fatalf("end error = %v", err)
			}
			handles = handles[:len(handles)-1]
		case KindCharData, KindComment, KindPI:
		}
	}
}

func TestReaderSymbolsNameTheNamespaceInScopeAndTheLocalName(t *testing.T) {
	tests := []struct {
		name     string
		document string
	}{
		{name: "no namespace", document: `<r><a/><b/></r>`},
		{name: "default namespace", document: `<r xmlns="urn:a"><a/><b/></r>`},
		{name: "prefixed", document: `<p:r xmlns:p="urn:a"><p:a/><q:b xmlns:q="urn:b"/></p:r>`},
		{name: "prefix rebound in a child and restored after it", document: `<p:r xmlns:p="urn:a"><p:a xmlns:p="urn:b"><p:b/></p:a><p:c/></p:r>`},
		{name: "default namespace replaced and removed", document: `<r xmlns="urn:a"><a xmlns="urn:b"><b xmlns=""><c/></b><d/></a><e/></r>`},
		{name: "one spelling as prefix, element and attribute", document: `<a:a xmlns:a="urn:a" a="1"><a xmlns="urn:b" a="2"/><b:a xmlns:b="urn:b" b:a="3"/></a:a>`},
		{name: "two prefixes for one namespace", document: `<p:r xmlns:p="urn:a" xmlns:q="urn:a"><q:r/><p:r/></p:r>`},
	}
	check := func(t *testing.T, document string, publishContext bool) {
		t.Helper()
		symbols := newSpellingSymbols(1)
		var reader Reader
		reader.SetNameSymbols(symbols)
		afterStart := func() {}
		if publishContext {
			afterStart = func() { _ = reader.Context() }
		}
		for _, read := range elementsOf(readSymbolsAfter(t, &reader, document, afterStart)) {
			if want := symbols.NamespaceSymbol(read.name.Space); read.namespace != want {
				t.Errorf("%s: namespace symbol = %d, want %d", read, read.namespace, want)
			}
			if want := symbols.LocalSymbol(read.name.Local); read.local != want {
				t.Errorf("%s: local symbol = %d, want %d", read, read.local, want)
			}
		}
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			check(t, test.document, false)
		})
		t.Run(test.name+" with a context published at every start", func(t *testing.T) {
			check(t, test.document, true)
		})
	}
}

func TestReaderAttributeSymbols(t *testing.T) {
	const (
		document = `<r xmlns="urn:a" xmlns:p="urn:b" a="1" r="2" p:a="3" xml:lang="en"><c a="4" c="5"/></r>`
		xmlNS    = "http://www.w3.org/XML/1998/namespace"
		xmlnsNS  = "http://www.w3.org/2000/xmlns/"
	)
	check := func(t *testing.T, publishContext bool) {
		t.Helper()
		symbols := newSpellingSymbols(1)
		var reader Reader
		reader.SetNameSymbols(symbols)
		afterStart := func() {}
		if publishContext {
			afterStart = func() { _ = reader.Context() }
		}
		got := attributesOf(readSymbolsAfter(t, &reader, document, afterStart))

		none := symbols.NamespaceSymbol("")
		want := map[xml.Name][2]uint32{
			{Local: "a"}:                     {none, symbols.LocalSymbol("a")},
			{Local: "r"}:                     {none, symbols.LocalSymbol("r")},
			{Local: "c"}:                     {none, symbols.LocalSymbol("c")},
			{Space: "urn:b", Local: "a"}:     {0, symbols.LocalSymbol("a")},
			{Space: xmlNS, Local: "lang"}:    {0, symbols.LocalSymbol("lang")},
			{Space: xmlnsNS, Local: "xmlns"}: {0, symbols.LocalSymbol("xmlns")},
			{Space: xmlnsNS, Local: "p"}:     {0, symbols.LocalSymbol("p")},
		}
		for name, pair := range want {
			read, ok := got[name]
			if !ok {
				t.Errorf("attribute {%s}%s was not read", name.Space, name.Local)
				continue
			}
			if symbols := [2]uint32{read.namespace, read.local}; symbols != pair {
				t.Errorf("%s: symbols = %v, want %v", read, symbols, pair)
			}
		}
		if len(got) != len(want) {
			t.Errorf("attributes read = %d, want %d", len(got), len(want))
		}
	}
	t.Run("plain", func(t *testing.T) { check(t, false) })
	t.Run("with a context published at every start", func(t *testing.T) { check(t, true) })
}

func TestReaderHoldsNoSymbolForNamesItDoesNotCacheOrBind(t *testing.T) {
	symbols := newSpellingSymbols(1)
	var reader Reader
	reader.SetNameSymbols(symbols)
	long := strings.Repeat("n", maxByteStringCacheLen+1)
	read := readSymbols(t, &reader, `<p:r xmlns:p="urn:a" a="1" `+long+`="2" b="3"><p:`+long+`/><xml:a/><c `+long+`="4"/></p:r>`)

	elements := elementsOf(read)
	if got, want := [2]uint32{elements[1].namespace, elements[1].local}, [2]uint32{symbols.NamespaceSymbol("urn:a"), 0}; got != want {
		t.Errorf("%s, longer than the cache keeps: symbols = %v, want %v", elements[1], got, want)
	}
	if got, want := [2]uint32{elements[2].namespace, elements[2].local}, [2]uint32{0, symbols.LocalSymbol("a")}; got != want {
		t.Errorf("%s, in the xml namespace: symbols = %v, want %v", elements[2], got, want)
	}

	none := symbols.NamespaceSymbol("")
	var longAttributes int
	for _, r := range read {
		if !r.attribute || r.name.Local != long {
			continue
		}
		longAttributes++
		if got, want := [2]uint32{r.namespace, r.local}, [2]uint32{none, 0}; got != want {
			t.Errorf("attribute longer than the cache keeps: symbols = %v, want %v", got, want)
		}
	}
	if longAttributes != 2 {
		t.Errorf("long attributes read = %d, want 2", longAttributes)
	}
	if b := attributesOf(read)[xml.Name{Local: "b"}]; b.local != symbols.LocalSymbol("b") {
		t.Errorf("%s, read after the long attribute: local symbol = %d, want %d", b, b.local, symbols.LocalSymbol("b"))
	}
}

func TestReaderWithoutNameSymbolsReturnsZero(t *testing.T) {
	var reader Reader
	for _, read := range readSymbols(t, &reader, `<p:r xmlns:p="urn:a" a="1"><b/></p:r>`) {
		if read.namespace != 0 || read.local != 0 {
			t.Errorf("%s: symbols = (%d, %d), want (0, 0)", read, read.namespace, read.local)
		}
	}
}

// vocabularyDocument cycles through names element names, each with its own
// attribute, rounds times. Its spellings first appear in the order r, e0, a0,
// e1, a1 and so on.
func vocabularyDocument(names, rounds int) string {
	var document strings.Builder
	document.WriteString("<r>")
	for i := range names * rounds {
		fmt.Fprintf(&document, `<e%d a%d="v"/>`, i%names, i%names)
	}
	document.WriteString("</r>")
	return document.String()
}

func TestReaderSymbolsFollowSpellingsThroughTheNameCache(t *testing.T) {
	tests := []struct {
		name   string
		names  int
		rounds int
		// cached is how many spellings, in order of first appearance, the
		// cache owns and so must keep a symbol for.
		cached int
	}{
		{name: "within the ring", names: 3, rounds: 4, cached: 7},
		{name: "wider than the ring", names: 9, rounds: 8, cached: 19},
		{name: "promoted with the ring's spellings still in use", names: 9, rounds: 80, cached: 19},
		{name: "promoted to the table", names: 100, rounds: 12, cached: 201},
		{name: "wider than the table", names: 200, rounds: 6, cached: 401},
		{name: "more spellings than the cache owns", names: 400, rounds: 4, cached: maxByteStringCacheEntries},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			symbols := newSpellingSymbols(1)
			var reader Reader
			reader.SetNameSymbols(symbols)
			none := symbols.NamespaceSymbol("")
			order := map[string]int{}
			for _, read := range readSymbols(t, &reader, vocabularyDocument(test.names, test.rounds)) {
				if _, seen := order[read.name.Local]; !seen {
					order[read.name.Local] = len(order)
				}
				if read.namespace != none {
					t.Fatalf("%s: namespace symbol = %d, want %d", read, read.namespace, none)
				}
				want := symbols.LocalSymbol(read.name.Local)
				if read.local == want {
					continue
				}
				if read.local != 0 || order[read.name.Local] < test.cached {
					t.Fatalf("%s, spelling %d: local symbol = %d, want %d", read, order[read.name.Local], read.local, want)
				}
			}
		})
	}
}

func TestReaderSetNameSymbolsDiscardsCachedSpellings(t *testing.T) {
	const document = `<p:r xmlns:p="urn:a" a="1"><p:b/><c xmlns="urn:b"/></p:r>`
	var reader Reader
	first := newSpellingSymbols(1)
	reader.SetNameSymbols(first)
	readSymbols(t, &reader, document)

	second := newSpellingSymbols(1000)
	reader.SetNameSymbols(second)
	for _, read := range readSymbols(t, &reader, document) {
		namespace, local := second.NamespaceSymbol(read.name.Space), second.LocalSymbol(read.name.Local)
		if read.attribute {
			namespace, local = wantAttributeSymbols(second, read.name)
		}
		if read.namespace != namespace || read.local != local {
			t.Errorf("%s after replacing the symbols: symbols = (%d, %d), want (%d, %d)", read, read.namespace, read.local, namespace, local)
		}
	}

	reader.SetNameSymbols(nil)
	for _, read := range readSymbols(t, &reader, document) {
		if read.namespace != 0 || read.local != 0 {
			t.Errorf("%s after removing the symbols: symbols = (%d, %d), want (0, 0)", read, read.namespace, read.local)
		}
	}
}

func TestReaderSetNameSymbolsStopsTheCurrentInput(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r><a/></r>`), Config{}); err != nil {
		t.Fatalf("Reset() error = %v", err)
	}
	if _, err := reader.Next(); err != nil {
		t.Fatalf("Next() error = %v", err)
	}
	if _, _, err := reader.Start(); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	reader.SetNameSymbols(newSpellingSymbols(1))
	if _, err := reader.Next(); err == nil {
		t.Fatal("Next() after SetNameSymbols succeeded, want the input stopped")
	}
}

func TestReaderHoldsNoStartSymbolsOutsideAnAdmittedStart(t *testing.T) {
	const document = `<p:r xmlns:p="urn:a"><p:b/></p:r>`
	next := func(t *testing.T, reader *Reader) {
		t.Helper()
		if _, err := reader.Next(); err != nil {
			t.Fatalf("Next() error = %v", err)
		}
	}
	admit := func(t *testing.T, reader *Reader) Handle {
		t.Helper()
		next(t, reader)
		handle, _, err := reader.Start()
		if err != nil {
			t.Fatalf("Start() error = %v", err)
		}
		return handle
	}
	failStart := func(t *testing.T, reader *Reader) {
		t.Helper()
		next(t, reader)
		if _, _, err := reader.Start(); err == nil {
			t.Fatal("Start() succeeded, want an unbound prefix")
		}
	}
	tests := []struct {
		name     string
		document string
		leave    func(t *testing.T, reader *Reader)
	}{
		{name: "before the first start", document: document, leave: func(*testing.T, *Reader) {}},
		{name: "after the next token", document: document, leave: func(t *testing.T, reader *Reader) {
			t.Helper()
			admit(t, reader)
			next(t, reader)
		}},
		{name: "after the start is aborted", document: document, leave: func(t *testing.T, reader *Reader) {
			t.Helper()
			if err := reader.AbortStart(admit(t, reader)); err != nil {
				t.Fatalf("AbortStart() error = %v", err)
			}
		}},
		{name: "after a start that fails with its own binding", document: `<r xmlns="urn:a" p:a="1"/>`, leave: failStart},
		{name: "after a start that fails under its parent's binding", document: `<p:r xmlns:p="urn:a"><p:b q:a="1"/></p:r>`, leave: func(t *testing.T, reader *Reader) {
			t.Helper()
			admit(t, reader)
			failStart(t, reader)
		}},
		{name: "after Reset once a context was published", document: document, leave: func(t *testing.T, reader *Reader) {
			t.Helper()
			admit(t, reader)
			_ = reader.Context()
			if err := reader.Reset(strings.NewReader(document), Config{}); err != nil {
				t.Fatalf("Reset() error = %v", err)
			}
		}},
		{name: "after Detach", document: document, leave: func(t *testing.T, reader *Reader) {
			t.Helper()
			admit(t, reader)
			reader.Detach()
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var reader Reader
			reader.SetNameSymbols(newSpellingSymbols(1))
			if err := reader.Reset(strings.NewReader(test.document), Config{}); err != nil {
				t.Fatalf("Reset() error = %v", err)
			}
			test.leave(t, &reader)
			if namespace, local := reader.StartSymbols(); namespace != 0 || local != 0 {
				t.Errorf("StartSymbols() = (%d, %d), want (0, 0)", namespace, local)
			}
		})
	}
}
