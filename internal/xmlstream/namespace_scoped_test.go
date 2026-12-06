package xmlstream

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestScopedNamespaceNumbersTheNamespacesInScopeByName(t *testing.T) {
	t.Parallel()
	const document = `<r xmlns:a="urn:1" xmlns:b="urn:2" xmlns:c="urn:1">` +
		`<e xmlns:a="urn:3" xmlns:d="urn:2" xmlns="urn:1"><f/></e>` +
		`<g xmlns:h="urn:4" xmlns:i="urn:3"/>` +
		`</r>`
	bound := map[string]map[string]string{
		"r": {"a": "urn:1", "b": "urn:2", "c": "urn:1"},
		"e": {"": "urn:1", "a": "urn:3", "b": "urn:2", "c": "urn:1", "d": "urn:2"},
		"f": {"": "urn:1", "a": "urn:3", "b": "urn:2", "c": "urn:1", "d": "urn:2"},
		"g": {"a": "urn:1", "b": "urn:2", "c": "urn:1", "h": "urn:4", "i": "urn:3"},
	}
	var reader Reader
	if err := reader.Reset(strings.NewReader(document), Config{Limits: Limits{MaxDepth: 8}}); err != nil {
		t.Fatal(err)
	}
	var (
		open     []Handle
		elements []string
	)
	held := map[string]uint32{}
	forgetOutOfScope := func() {
		inScope := map[string]bool{}
		if len(elements) != 0 {
			for _, namespace := range bound[elements[len(elements)-1]] {
				inScope[namespace] = true
			}
		}
		for namespace := range held {
			if !inScope[namespace] {
				delete(held, namespace)
			}
		}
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
			elements = append(elements, name.Local)
			forgetOutOfScope()
			numbers := map[uint32]string{}
			for prefix, namespace := range bound[name.Local] {
				number := reader.ScopedNamespace(prefix)
				if number == 0 {
					t.Fatalf("in %s, ScopedNamespace(%q) = 0, want a number for %s", name.Local, prefix, namespace)
				}
				if other, taken := numbers[number]; taken && other != namespace {
					t.Fatalf("in %s, %s and %s share number %d", name.Local, other, namespace, number)
				}
				numbers[number] = namespace
				if earlier, numbered := held[namespace]; numbered && earlier != number {
					t.Fatalf("in %s, %s has number %d and had %d while in scope", name.Local, namespace, number, earlier)
				}
				held[namespace] = number
			}
			for _, prefix := range []string{"xml", "unbound"} {
				if number := reader.ScopedNamespace(prefix); number != 0 {
					t.Fatalf("in %s, ScopedNamespace(%q) = %d, want 0", name.Local, prefix, number)
				}
			}
			if _, declared := bound[name.Local][""]; !declared {
				if number := reader.ScopedNamespace(""); number != 0 {
					t.Fatalf("in %s, ScopedNamespace of no default namespace = %d, want 0", name.Local, number)
				}
			}
		case KindEnd:
			frame := open[len(open)-1]
			open = open[:len(open)-1]
			if err := reader.MatchEnd(frame); err != nil {
				t.Fatal(err)
			}
			if err := reader.CommitEnd(frame); err != nil {
				t.Fatal(err)
			}
			elements = elements[:len(elements)-1]
			forgetOutOfScope()
		case KindCharData, KindComment, KindPI:
		}
	}
}

func TestXMLPrefixResolvesWithoutABindingWhenDeclared(t *testing.T) {
	t.Parallel()
	for _, document := range []string{
		`<xml:r xml:a="1"/>`,
		`<xml:r xmlns:xml="http://www.w3.org/XML/1998/namespace" xml:a="1"/>`,
	} {
		var reader Reader
		if err := reader.Reset(strings.NewReader(document), Config{}); err != nil {
			t.Fatal(err)
		}
		token, err := reader.Next()
		if err != nil {
			t.Fatal(err)
		}
		_, element, err := reader.Start()
		if err != nil {
			t.Fatal(err)
		}
		if want := (xml.Name{Space: "http://www.w3.org/XML/1998/namespace", Local: "r"}); element != want {
			t.Errorf("%s: element = %v, want %v", document, element, want)
		}
		attr := token.Start.Attr[len(token.Start.Attr)-1].Name
		if want := (xml.Name{Space: "http://www.w3.org/XML/1998/namespace", Local: "a"}); attr != want {
			t.Errorf("%s: attribute = %v, want %v", document, attr, want)
		}
		if declaration := reader.StartNamespaceDeclaration(); declaration != xmlPrefixDeclaration {
			t.Errorf("%s: StartNamespaceDeclaration() = %d, want %d", document, declaration, xmlPrefixDeclaration)
		}
		if number := reader.ScopedNamespace("xml"); number != 0 {
			t.Errorf("%s: ScopedNamespace(xml) = %d, want 0", document, number)
		}
		if uri, declaration, ok := reader.NamespaceDeclaration("xml"); uri != "http://www.w3.org/XML/1998/namespace" || declaration != 1 || !ok {
			t.Errorf("%s: NamespaceDeclaration(xml) = %q, %d, %v, want the xml namespace, 1, true", document, uri, declaration, ok)
		}
		if uri, symbol, ok := reader.LookupNamespace("xml"); uri != "http://www.w3.org/XML/1998/namespace" || symbol != 0 || !ok {
			t.Errorf("%s: LookupNamespace(xml) = %q, %d, %v, want the xml namespace, 0, true", document, uri, symbol, ok)
		}
	}
}
