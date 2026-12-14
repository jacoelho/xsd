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
			if token.Kind == KindStart {
				name := token.Start.Name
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
	if want := []uint64{2, 3, 2, 0, 4, 5, xmlPrefixDeclaration}; !slices.Equal(got, want) {
		t.Fatalf("declarations of r, a:e, e, n, two a:s siblings and xml:x = %v, want %v", got, want)
	}
}

func TestStartNamespaceDeclarationIsZeroWhereNoDefaultNamespaceIsDeclared(t *testing.T) {
	t.Parallel()
	var reader Reader
	got := startNamespaceDeclarations(t, &reader, `<p:r xmlns:p="urn:p"><u/><p:v/><xml:w/></p:r>`)
	if want := []uint64{2, 0, 2, xmlPrefixDeclaration}; !slices.Equal(got, want) {
		t.Fatalf("declarations of p:r, u, p:v and xml:w = %v, want %v", got, want)
	}
}

func startNamespaceDeclarations(t *testing.T, reader *Reader, document string) []uint64 {
	t.Helper()
	if err := reader.Reset(strings.NewReader(document), Config{}); err != nil {
		t.Fatal(err)
	}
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
			got = append(got, reader.StartNamespaceDeclaration())
		case KindEnd:
			if after := reader.StartNamespaceDeclaration(); after != 0 {
				t.Fatalf("StartNamespaceDeclaration() after an end = %d, want 0", after)
			}
		case KindCharData, KindComment, KindPI:
		}
	}
}
