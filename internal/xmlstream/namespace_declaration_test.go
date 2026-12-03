package xmlstream

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/vocab"
)

func TestNamespaceDeclarationNumbersEachDeclarationOnceForADocument(t *testing.T) {
	t.Parallel()
	const document = `<r xmlns:a="urn:1" xmlns="urn:d" xmlns:b="urn:1">` +
		`<e xmlns:a="urn:2"><f/></e>` +
		`<g xmlns:a="urn:1"/>` +
		`<h xmlns=""><i xmlns="urn:d"/><j/></h>` +
		`<k/>` +
		`</r>`
	type declaration struct{ element, prefix string }
	names := map[declaration]string{
		{"r", "a"}: "urn:1", {"r", ""}: "urn:d", {"r", "b"}: "urn:1",
		{"e", "a"}: "urn:2", {"g", "a"}: "urn:1", {"i", ""}: "urn:d",
	}
	declarer := map[string]map[string]string{
		"r": {"a": "r", "b": "r", "": "r"},
		"e": {"a": "e", "b": "r", "": "r"},
		"f": {"a": "e", "b": "r", "": "r"},
		"g": {"a": "g", "b": "r", "": "r"},
		"h": {"a": "r", "b": "r"},
		"i": {"a": "r", "b": "r", "": "i"},
		"j": {"a": "r", "b": "r"},
		"k": {"a": "r", "b": "r", "": "r"},
	}
	root := map[string]uint64{"a": 2, "": 3, "b": 4}
	read := func(t *testing.T, reader *Reader, asking string) {
		t.Helper()
		if err := reader.Reset(strings.NewReader(document), Config{Limits: Limits{MaxDepth: 8}}); err != nil {
			t.Fatal(err)
		}
		var open []Handle
		numbers := map[declaration]uint64{}
		for prefix, position := range root {
			numbers[declaration{"r", prefix}] = position
		}
		for {
			token, err := reader.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			switch token.Kind {
			case KindStart:
				frame, name, err := reader.Start()
				if err != nil {
					t.Fatal(err)
				}
				open = append(open, frame)
				if !strings.Contains(asking, name.Local) {
					continue
				}
				for _, prefix := range []string{"", "a", "b"} {
					bound, declared := declarer[name.Local][prefix]
					uri, number, ok := reader.NamespaceDeclaration(prefix)
					if !declared {
						if uri != "" || number != 0 || !ok {
							t.Fatalf("in %s, NamespaceDeclaration(%q) = %q, %d, %t; want no namespace", name.Local, prefix, uri, number, ok)
						}
						continue
					}
					key := declaration{bound, prefix}
					want, numbered := numbers[key]
					if !numbered {
						want = uint64(2 + len(numbers))
						numbers[key] = want
					}
					if uri != names[key] || number != want || !ok {
						t.Fatalf("in %s, NamespaceDeclaration(%q) = %q, %d, %t; want %q, %d, true: the declaration on %s, numbered %t",
							name.Local, prefix, uri, number, ok, names[key], want, bound, numbered)
					}
				}
				if uri, number, ok := reader.NamespaceDeclaration(vocab.XMLPrefix); uri != vocab.XMLNamespaceURI || number != 1 || !ok {
					t.Fatalf("in %s, NamespaceDeclaration(xml) = %q, %d, %t; want %q, 1, true", name.Local, uri, number, ok, vocab.XMLNamespaceURI)
				}
				if uri, number, ok := reader.NamespaceDeclaration("unbound"); uri != "" || number != 0 || ok {
					t.Fatalf("in %s, NamespaceDeclaration of an unbound prefix = %q, %d, %t; want none", name.Local, uri, number, ok)
				}
			case KindEnd:
				frame := open[len(open)-1]
				open = slices.Delete(open, len(open)-1, len(open))
				if err := reader.MatchEnd(frame); err != nil {
					t.Fatal(err)
				}
				if err := reader.CommitEnd(frame); err != nil {
					t.Fatal(err)
				}
			case KindCharData, KindComment, KindPI:
			}
		}
	}
	for _, asking := range []string{"refghijk", "efgk", "eg", "fgijk", "rk", "hik", "k"} {
		t.Run("asked in "+asking, func(t *testing.T) {
			t.Parallel()
			var reader Reader
			for range 2 {
				read(t, &reader, asking)
			}
		})
	}
}

func TestStartNamespaceDeclarationIsTheDeclarationOfTheAdmittedElement(t *testing.T) {
	t.Parallel()
	var reader Reader
	if got := reader.StartNamespaceDeclaration(); got != 0 {
		t.Fatalf("StartNamespaceDeclaration() before a start = %d, want 0", got)
	}
	got := startNamespaceDeclarations(t, &reader, `<r xmlns="urn:d" xmlns:a="urn:1">`+
		`<a:e/><e/>`+
		`<n xmlns=""/>`+
		`<a:s xmlns:a="urn:1"/><a:s xmlns:a="urn:1"/>`+
		`<xml:x/>`+
		`</r>`)
	r, prefixed, unprefixed, none, first, second, xmlPrefixed := got[0], got[1], got[2], got[3], got[4], got[5], got[6]
	if unprefixed != r || prefixed == r || r == 0 || prefixed == 0 {
		t.Fatalf("declarations of r, a:e and e = %d, %d, %d, want one for r and e and another for a:e", r, prefixed, unprefixed)
	}
	if none != 0 {
		t.Fatalf("declaration of an element in no namespace = %d, want 0", none)
	}
	if first == 0 || second == 0 || first == second || first == prefixed || second == prefixed {
		t.Fatalf("declarations of two siblings that each declare the prefix of a:e again = %d, %d, want two that differ from each other and from %d", first, second, prefixed)
	}
	if xmlPrefixed != xmlPrefixDeclaration {
		t.Fatalf("declaration of xml:x = %d, want %d", xmlPrefixed, xmlPrefixDeclaration)
	}
}

func TestStartNamespaceDeclarationIsZeroWhereNoDefaultNamespaceIsDeclared(t *testing.T) {
	t.Parallel()
	var reader Reader
	got := startNamespaceDeclarations(t, &reader, `<p:r xmlns:p="urn:p"><u/><p:v/><xml:w/></p:r>`)
	if want := []uint64{got[0], 0, got[0], xmlPrefixDeclaration}; got[0] == 0 || !slices.Equal(got, want) {
		t.Fatalf("declarations of p:r, u, p:v and xml:w = %v, want %v with a nonzero first", got, want)
	}
}

// startNamespaceDeclarations reads document and returns what
// StartNamespaceDeclaration gives each element, failing the test where that
// differs from NamespaceDeclaration of the element's prefix or is not zero
// after an end.
func startNamespaceDeclarations(t *testing.T, reader *Reader, document string) []uint64 {
	t.Helper()
	if err := reader.Reset(strings.NewReader(document), Config{}); err != nil {
		t.Fatal(err)
	}
	var open []Handle
	var got []uint64
	for {
		token, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return got
		}
		if err != nil {
			t.Fatal(err)
		}
		switch token.Kind {
		case KindStart:
			prefix := token.Start.name.Space
			frame, _, err := reader.Start()
			if err != nil {
				t.Fatal(err)
			}
			open = append(open, frame)
			declaration := reader.StartNamespaceDeclaration()
			if _, want, _ := reader.NamespaceDeclaration(prefix); declaration != want {
				t.Fatalf("StartNamespaceDeclaration() = %d for an element with prefix %q, want %d, the declaration of the prefix", declaration, prefix, want)
			}
			got = append(got, declaration)
		case KindEnd:
			if err := reader.endForTest(open[len(open)-1]); err != nil {
				t.Fatal(err)
			}
			open = open[:len(open)-1]
			if after := reader.StartNamespaceDeclaration(); after != 0 {
				t.Fatalf("StartNamespaceDeclaration() after an end = %d, want 0", after)
			}
		case KindCharData, KindComment, KindPI:
		}
	}
}
