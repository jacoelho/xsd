package xmlstream

import (
	"encoding/xml"
	"testing"
)

func TestNamespaceEndRestoresShadowedBinding(t *testing.T) {
	var namespaceStack stack
	var values cache

	rootStart := StartElement{
		Name: xml.Name{Space: "p", Local: "root"},
		Attr: []Attr{{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:root"}},
	}
	root, err := namespaceStack.startStream(&rootStart, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if root != (xml.Name{Space: "urn:root", Local: "root"}) {
		t.Fatalf("root expanded name = %+v", root)
	}

	childStart := StartElement{
		Name: xml.Name{Space: "p", Local: "child"},
		Attr: []Attr{{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:child"}},
	}
	child, err := namespaceStack.startStream(&childStart, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if child != (xml.Name{Space: "urn:child", Local: "child"}) {
		t.Fatalf("child expanded name = %+v", child)
	}
	if err := namespaceStack.endForTest(lexicalOf(childStart.Name)); err != nil {
		t.Fatal(err)
	}
	if uri, ok := namespaceStack.lookup("p"); !ok || uri != "urn:root" {
		t.Fatalf("restored p binding = %q, %v", uri, ok)
	}
	if err := namespaceStack.endForTest(lexicalOf(rootStart.Name)); err != nil {
		t.Fatal(err)
	}
}

func TestNamespaceEndRetryAfterMismatch(t *testing.T) {
	var namespaceStack stack
	var values cache
	start := StartElement{Name: xml.Name{Local: "root"}}
	_, err := namespaceStack.startStream(&start, &values, nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := namespaceStack.matchClosingName(lexicalName{local: "wrong"}); err == nil {
		t.Fatal("matchClosingName accepted a mismatched lexical name")
	}
	if namespaceStack.depth() != 1 {
		t.Fatalf("depth after failed matchClosingName = %d, want 1", namespaceStack.depth())
	}
	if err := namespaceStack.endForTest(lexicalOf(start.Name)); err != nil {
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
		Name: xml.Name{Local: "root"},
		Attr: []Attr{{Name: xml.Name{Local: "xmlns"}, value: "urn:root"}},
	}
	root, err := namespaceStack.startStream(&rootStart, &values, nil)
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
		Name: xml.Name{Local: "child"},
		Attr: []Attr{{Name: xml.Name{Local: "xmlns"}, value: "urn:child"}},
	}
	child, err := namespaceStack.startStream(&childStart, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if child != (xml.Name{Space: "urn:child", Local: "child"}) {
		t.Fatalf("child expanded name = %+v", child)
	}
	if uri, ok := namespaceStack.lookup(""); !ok || uri != "urn:child" {
		t.Fatalf("child default namespace = %q, %v", uri, ok)
	}
	if err := namespaceStack.matchClosingName(lexicalName{local: "wrong"}); err == nil {
		t.Fatal("matchClosingName accepted a mismatched default-namespaced element")
	}
	if uri, ok := namespaceStack.lookup(""); !ok || uri != "urn:child" {
		t.Fatalf("default namespace after failed end match = %q, %v", uri, ok)
	}
	if err := namespaceStack.endForTest(lexicalOf(childStart.Name)); err != nil {
		t.Fatal(err)
	}
	if uri, ok := namespaceStack.lookup(""); !ok || uri != "urn:root" {
		t.Fatalf("restored default namespace = %q, %v", uri, ok)
	}

	if err := namespaceStack.endForTest(lexicalOf(rootStart.Name)); err != nil {
		t.Fatal(err)
	}
}
