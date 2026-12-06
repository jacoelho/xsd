package xmlstream

import (
	"encoding/xml"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/vocab"
)

func TestNamespaceAdmissionAcrossAttributeFreeChildren(t *testing.T) {
	var ns stack
	var values cache
	root := StartElement{
		name: xml.Name{Local: "root"},
		Attr: []Attr{
			{Name: xml.Name{Local: "xmlns"}, value: "urn:default"},
			{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:prefix"},
		},
	}
	for i := range 20 {
		root.Attr = append(root.Attr, Attr{Name: xml.Name{Space: "p", Local: "a" + strconv.Itoa(i)}, value: "root"})
	}
	rootFrame, _, err := ns.startStream(&root, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 8 {
		child := StartElement{name: xml.Name{Space: "p", Local: "child"}}
		childFrame, element, childErr := ns.startStream(&child, &values, nil)
		if childErr != nil {
			t.Fatal(childErr)
		}
		if element != (xml.Name{Space: "urn:prefix", Local: "child"}) {
			t.Fatalf("attribute-free child name = %+v", element)
		}
		if endErr := ns.endForTest(childFrame, lexicalOf(child.name)); endErr != nil {
			t.Fatal(endErr)
		}
	}
	for _, width := range []int{16, 17, 0, 1, 17} {
		sibling := StartElement{name: xml.Name{Local: "sibling"}}
		for i := range width {
			sibling.Attr = append(sibling.Attr, Attr{Name: xml.Name{Space: "p", Local: "a" + strconv.Itoa(i)}, value: "sibling"})
		}
		siblingFrame, element, err := ns.startStream(&sibling, &values, nil)
		if err != nil {
			t.Fatalf("reusing %d expanded names: %v", width, err)
		}
		if element != (xml.Name{Space: "urn:default", Local: "sibling"}) {
			t.Fatalf("sibling name = %+v", element)
		}
		for i, attr := range sibling.Attr {
			if attr.Name != (xml.Name{Space: "urn:prefix", Local: "a" + strconv.Itoa(i)}) || attr.value != "sibling" {
				t.Fatalf("published sibling attribute %d = %+v", i, attr)
			}
		}
		if endErr := ns.endForTest(siblingFrame, lexicalOf(sibling.name)); endErr != nil {
			t.Fatal(endErr)
		}
	}
	if endErr := ns.endForTest(rootFrame, lexicalOf(root.name)); endErr != nil {
		t.Fatal(endErr)
	}
}

func TestResetClearsTheBindingsOfAFailedWideAdmission(t *testing.T) {
	for _, test := range []struct {
		label, wantError string
		tail             []Attr
	}{
		{"aliased duplicate", `duplicate attribute "{urn:shadow}dup"`, []Attr{
			{Name: xml.Name{Space: "p", Local: "dup"}, value: "first"},
			{Name: xml.Name{Space: "q", Local: "dup"}, value: "second"},
		}},
		{"unbound attribute", `unbound namespace prefix "missing"`, []Attr{
			{Name: xml.Name{Space: "missing", Local: "value"}, value: "last"},
		}},
	} {
		t.Run(test.label, func(t *testing.T) {
			var ns stack
			var values cache
			root := StartElement{name: xml.Name{Local: "root"}, Attr: []Attr{
				{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:parent"},
				{Name: xml.Name{Space: "xmlns", Local: "q"}, value: "urn:parent"},
			}}
			if _, _, err := ns.startStream(&root, &values, nil); err != nil {
				t.Fatal(err)
			}
			failed := StartElement{name: xml.Name{Space: "p", Local: "failed"}, Attr: []Attr{
				{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:shadow"},
				{Name: xml.Name{Space: "xmlns", Local: "q"}, value: "urn:shadow"},
			}}
			for i := range 17 {
				failed.Attr = append(failed.Attr, Attr{Name: xml.Name{Space: "p", Local: "a" + strconv.Itoa(i)}, value: "partial"})
			}
			failed.Attr = append(failed.Attr, test.tail...)
			if _, _, err := ns.startStream(&failed, &values, nil); err == nil || err.Error() != test.wantError {
				t.Fatalf("admission error = %v, want %q", err, test.wantError)
			}
			ns.reset()
			for _, prefix := range []string{"p", "q"} {
				if uri, ok := ns.lookup(prefix); ok {
					t.Fatalf("Reset kept the binding %s = %q", prefix, uri)
				}
			}
			fresh := StartElement{name: xml.Name{Local: "fresh"}, Attr: []Attr{{Name: xml.Name{Local: "dup"}, value: "only"}}}
			if _, element, err := ns.startStream(&fresh, &values, nil); err != nil || element != (xml.Name{Local: "fresh"}) {
				t.Fatalf("admission after Reset = %+v, %v", element, err)
			}
		})
	}
}

func TestNamespaceAdmissionRetentionAfterEmptyStarts(t *testing.T) {
	for _, peak := range []int{maxRetainedSliceCap, maxRetainedSliceCap + 1} {
		t.Run(strconv.Itoa(peak), func(t *testing.T) {
			var ns stack
			var values cache
			for _, width := range []int{peak, 0, 1} {
				start := StartElement{name: xml.Name{Local: "e"}}
				for i := range width {
					start.Attr = append(start.Attr, Attr{Name: xml.Name{Local: "a" + strconv.Itoa(i)}, value: "before"})
				}
				admitted, _, err := ns.startStream(&start, &values, nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := ns.endForTest(admitted, lexicalOf(start.name)); err != nil {
					t.Fatal(err)
				}
			}
			ns.reset()
			if released := ns.wideNames == nil; released != (peak > maxRetainedSliceCap) {
				t.Fatalf("wide duplicate map released = %t after a peak of %d attributes", released, peak)
			}
			start := StartElement{name: xml.Name{Local: "e"}}
			for i := range 17 {
				start.Attr = append(start.Attr, Attr{Name: xml.Name{Local: "a" + strconv.Itoa(i)}, value: "after"})
			}
			reuseFrame, element, err := ns.startStream(&start, &values, nil)
			if err != nil || element != (xml.Name{Local: "e"}) {
				t.Fatalf("valid admission after retention reset = %+v / %v", element, err)
			}
			for i, attr := range start.Attr {
				if attr.Name != (xml.Name{Local: "a" + strconv.Itoa(i)}) || attr.value != "after" {
					t.Fatalf("published attribute after Reset %d = %+v", i, attr)
				}
			}
			if err := ns.endForTest(reuseFrame, lexicalOf(start.name)); err != nil {
				t.Fatal(err)
			}
			duplicate := StartElement{name: xml.Name{Local: "e"}, Attr: []Attr{
				{Name: xml.Name{Local: "a0"}, value: "first"},
				{Name: xml.Name{Local: "a0"}, value: "second"},
			}}
			if _, _, err := ns.startStream(&duplicate, &values, nil); err == nil || err.Error() != `duplicate attribute "a0"` {
				t.Fatalf("duplicate after Reset = %v", err)
			}
		})
	}
}

func (s *stack) matchEndForTest(f frame, end lexicalName) error {
	current, err := s.ownedTop(f)
	if err != nil {
		return err
	}
	return s.matchClosingName(current, end)
}

func (s *stack) endForTest(f frame, end lexicalName) error {
	if err := s.matchEndForTest(f, end); err != nil {
		return err
	}
	s.pop()
	return nil
}

func TestReaderAdmitsNamespacesAndCompletesDocument(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r xmlns:p="urn:test"><p:child p:id="v"/></r>`), Config{Limits: Limits{MaxDepth: 8}}); err != nil {
		t.Fatal(err)
	}

	rootToken := mustNextToken(t, &reader)
	rootFrame, root, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if root != (xml.Name{Local: "r"}) {
		t.Fatalf("root expanded name = %+v", root)
	}
	if uri, ok := reader.Lookup("p"); !ok || uri != "urn:test" {
		t.Fatalf("Lookup(p) = %q, %v", uri, ok)
	}
	if got := rootToken.Start.Attr[0].Name; got != (xml.Name{Space: vocab.XMLNSNamespaceURI, Local: "p"}) {
		t.Fatalf("namespace attribute = %+v", got)
	}

	childToken := mustNextToken(t, &reader)
	childFrame, child, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if child != (xml.Name{Space: "urn:test", Local: "child"}) {
		t.Fatalf("child expanded name = %+v", child)
	}
	if got := childToken.Start.Attr[0].Name; got != (xml.Name{Space: "urn:test", Local: "id"}) {
		t.Fatalf("expanded attribute = %+v", got)
	}
	if got, ok := reader.Lookup("p"); !ok || got != "urn:test" {
		t.Fatalf("Lookup(p) under the child = %q, %v", got, ok)
	}
	_ = mustNextToken(t, &reader)
	if err := reader.MatchEnd(childFrame); err != nil {
		t.Fatal(err)
	}
	if err := reader.CommitEnd(childFrame); err != nil {
		t.Fatal(err)
	}
	if reader.ns.depth() != 1 {
		t.Fatalf("Depth after child = %d, want 1", reader.ns.depth())
	}
	_ = mustNextToken(t, &reader)
	if err := reader.MatchEnd(rootFrame); err != nil {
		t.Fatal(err)
	}
	if err := reader.CommitEnd(rootFrame); err != nil {
		t.Fatal(err)
	}
	if reader.ns.depth() != 0 {
		t.Fatalf("Depth after root = %d, want 0", reader.ns.depth())
	}
	if _, err := reader.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next after document = %v, want EOF", err)
	}
	if err := reader.Complete(); err != nil {
		t.Fatal(err)
	}
}

func TestReaderDefaultNamespaceShadowRestoresAfterChild(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<root xmlns="urn:root"><child xmlns="urn:child"/><sibling/></root>`), Config{}); err != nil {
		t.Fatal(err)
	}

	rootToken := mustNextToken(t, &reader)
	if rootToken.Start.name.Local != "root" {
		t.Fatalf("root lexical name = %+v", rootToken.Start.name)
	}
	rootFrame, root, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if root != (xml.Name{Space: "urn:root", Local: "root"}) {
		t.Fatalf("root expanded name = %+v", root)
	}

	childToken := mustNextToken(t, &reader)
	if childToken.Start.name.Local != "child" {
		t.Fatalf("child lexical name = %+v", childToken.Start.name)
	}
	childFrame, child, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if child != (xml.Name{Space: "urn:child", Local: "child"}) {
		t.Fatalf("child expanded name = %+v", child)
	}
	_ = mustNextToken(t, &reader)
	err = reader.endForTest(childFrame)
	if err != nil {
		t.Fatal(err)
	}

	siblingToken := mustNextToken(t, &reader)
	if siblingToken.Start.name.Local != "sibling" {
		t.Fatalf("sibling lexical name = %+v", siblingToken.Start.name)
	}
	siblingFrame, sibling, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if sibling != (xml.Name{Space: "urn:root", Local: "sibling"}) {
		t.Fatalf("sibling expanded name = %+v", sibling)
	}
	_ = mustNextToken(t, &reader)
	err = reader.endForTest(siblingFrame)
	if err != nil {
		t.Fatal(err)
	}

	_ = mustNextToken(t, &reader)
	if err := reader.endForTest(rootFrame); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next() after root = %v, want EOF", err)
	}
}

func TestReaderNamespaceDeclarationIdentityDoesNotCollideWithRelativeAttribute(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r xmlns="xmlns" xmlns:p="xmlns" p:value="v"/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	tok := mustNextToken(t, &reader)
	frame, element, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if element != (xml.Name{Space: "xmlns", Local: "r"}) {
		t.Fatalf("relative default element namespace = %+v", element)
	}
	want := []xml.Name{
		{Space: vocab.XMLNSNamespaceURI, Local: vocab.XMLNSPrefix},
		{Space: vocab.XMLNSNamespaceURI, Local: "p"},
		{Space: "xmlns", Local: "value"},
	}
	if len(tok.Start.Attr) != len(want) {
		t.Fatalf("expanded attribute count = %d, want %d", len(tok.Start.Attr), len(want))
	}
	for i, attr := range tok.Start.Attr {
		if attr.Name != want[i] {
			t.Fatalf("expanded attribute %d = %+v, want %+v", i, attr.Name, want[i])
		}
	}
	_ = mustNextToken(t, &reader)
	if err := reader.endForTest(frame); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("Next after document = %v, want EOF", err)
	}
	if err := reader.Complete(); err != nil {
		t.Fatal(err)
	}
}

func TestReaderRejectsReservedXMLNSNamespaceBindings(t *testing.T) {
	for _, input := range []string{
		`<r xmlns:p="` + vocab.XMLNSNamespaceURI + `"/>`,
		`<r xmlns="` + vocab.XMLNSNamespaceURI + `"/>`,
	} {
		t.Run(input, func(t *testing.T) {
			var reader Reader
			if err := reader.Reset(strings.NewReader(input), Config{}); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			if _, _, err := reader.Start(); err == nil {
				t.Fatal("Start() accepted the reserved XMLNS namespace URI")
			} else {
				var boundaryErr *boundaryError
				if !errors.As(err, &boundaryErr) || classOf(boundaryErr) != failureDocument {
					t.Fatalf("Start() error = %T %v, want namespace boundary error", err, err)
				}
			}
			if reader.ns.depth() != 0 {
				t.Fatalf("Depth after rejected binding = %d, want 0", reader.ns.depth())
			}
		})
	}
}

func TestReaderRejectsDuplicateNamespaceDeclarationAndExpandedAlias(t *testing.T) {
	for _, input := range []string{
		`<r xmlns:p="urn:one" xmlns:p="urn:two"/>`,
		`<r xmlns:p="xmlns" xmlns:q="xmlns" p:value="one" q:value="two"/>`,
	} {
		t.Run(input, func(t *testing.T) {
			var reader Reader
			if err := reader.Reset(strings.NewReader(input), Config{}); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			if _, _, err := reader.Start(); err == nil {
				t.Fatal("Start() accepted duplicate expanded names")
			} else {
				var boundaryErr *boundaryError
				if !errors.As(err, &boundaryErr) || classOf(boundaryErr) != failureDocument {
					t.Fatalf("Start() error = %T %v, want namespace boundary error", err, err)
				}
			}
			if reader.ns.depth() != 0 {
				t.Fatalf("Depth after duplicate = %d, want 0", reader.ns.depth())
			}
		})
	}
}
