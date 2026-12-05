package xmlstream

import (
	"encoding/xml"
	"testing"
)

func TestNamespaceMatchEndRestoresShadowedBinding(t *testing.T) {
	var namespaceStack stack
	var values cache

	rootStart := StartElement{
		name: xml.Name{Space: "p", Local: "root"},
		Attr: []Attr{{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:root"}},
	}
	rootFrame, root, err := namespaceStack.startStream(&rootStart, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if root != (xml.Name{Space: "urn:root", Local: "root"}) {
		t.Fatalf("root expanded name = %+v", root)
	}

	childStart := StartElement{
		name: xml.Name{Space: "p", Local: "child"},
		Attr: []Attr{{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:child"}},
	}
	childFrame, child, err := namespaceStack.startStream(&childStart, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if child != (xml.Name{Space: "urn:child", Local: "child"}) {
		t.Fatalf("child expanded name = %+v", child)
	}
	if err := namespaceStack.endForTest(childFrame, lexicalOf(childStart.name)); err != nil {
		t.Fatal(err)
	}
	if uri, ok := namespaceStack.lookup("p"); !ok || uri != "urn:root" {
		t.Fatalf("restored p binding = %q, %v", uri, ok)
	}
	if err := namespaceStack.endForTest(rootFrame, lexicalOf(rootStart.name)); err != nil {
		t.Fatal(err)
	}
}

func TestNamespaceMatchEndRetryAfterMismatch(t *testing.T) {
	var namespaceStack stack
	var values cache
	start := StartElement{name: xml.Name{Local: "root"}}
	frame, _, err := namespaceStack.startStream(&start, &values, nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := namespaceStack.matchEndForTest(frame, lexicalName{local: "wrong"}); err == nil {
		t.Fatal("MatchEnd accepted a mismatched lexical name")
	}
	if namespaceStack.depth() != 1 {
		t.Fatalf("depth after failed MatchEnd = %d, want 1", namespaceStack.depth())
	}
	if err := namespaceStack.endForTest(frame, lexicalOf(start.name)); err != nil {
		t.Fatal(err)
	}
	if namespaceStack.depth() != 0 {
		t.Fatalf("depth after retry = %d, want 0", namespaceStack.depth())
	}
}

func TestNamespaceDefaultLookupUsesShadowAndRollback(t *testing.T) {
	var namespaceStack stack
	var values cache

	rootStart := StartElement{
		name: xml.Name{Local: "root"},
		Attr: []Attr{{Name: xml.Name{Local: "xmlns"}, value: "urn:root"}},
	}
	rootFrame, root, err := namespaceStack.startStream(&rootStart, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if root != (xml.Name{Space: "urn:root", Local: "root"}) {
		t.Fatalf("root expanded name = %+v", root)
	}
	if uri, ok := namespaceStack.lookup(""); !ok || uri != "urn:root" {
		t.Fatalf("root default namespace = %q, %v", uri, ok)
	}

	childStart := StartElement{
		name: xml.Name{Local: "child"},
		Attr: []Attr{{Name: xml.Name{Local: "xmlns"}, value: "urn:child"}},
	}
	childFrame, child, err := namespaceStack.startStream(&childStart, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if child != (xml.Name{Space: "urn:child", Local: "child"}) {
		t.Fatalf("child expanded name = %+v", child)
	}
	if uri, ok := namespaceStack.lookup(""); !ok || uri != "urn:child" {
		t.Fatalf("child default namespace = %q, %v", uri, ok)
	}
	if err := namespaceStack.matchEndForTest(childFrame, lexicalName{local: "wrong"}); err == nil {
		t.Fatal("MatchEnd accepted a mismatched default-namespaced element")
	}
	if uri, ok := namespaceStack.lookup(""); !ok || uri != "urn:child" {
		t.Fatalf("default namespace after failed end match = %q, %v", uri, ok)
	}
	if err := namespaceStack.endForTest(childFrame, lexicalOf(childStart.name)); err != nil {
		t.Fatal(err)
	}
	if uri, ok := namespaceStack.lookup(""); !ok || uri != "urn:root" {
		t.Fatalf("restored default namespace = %q, %v", uri, ok)
	}

	if err := namespaceStack.endForTest(rootFrame, lexicalOf(rootStart.name)); err != nil {
		t.Fatal(err)
	}
}
