package xmlstream

import (
	"encoding/xml"
	"strconv"
	"testing"
)

func TestNamespaceAdmissionAcrossAttributeFreeChildren(t *testing.T) {
	var ns stack
	var values cache
	root := StartElement{
		Name: xml.Name{Local: "root"},
		Attr: []Attr{
			{Name: xml.Name{Local: "xmlns"}, value: "urn:default"},
			{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:prefix"},
		},
	}
	for i := range 20 {
		root.Attr = append(root.Attr, Attr{Name: xml.Name{Space: "p", Local: "a" + strconv.Itoa(i)}, value: "root"})
	}
	rootFrame, _, err := ns.StartStream(&root, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 8 {
		child := StartElement{Name: xml.Name{Space: "p", Local: "child"}}
		childFrame, element, childErr := ns.StartStream(&child, &values, nil)
		if childErr != nil {
			t.Fatal(childErr)
		}
		if element != (xml.Name{Space: "urn:prefix", Local: "child"}) {
			t.Fatalf("attribute-free child name = %+v", element)
		}
		if endErr := ns.endForTest(childFrame, lexicalOf(child.Name)); endErr != nil {
			t.Fatal(endErr)
		}
	}
	for _, width := range []int{16, 17, 0, 1, 17} {
		sibling := StartElement{Name: xml.Name{Local: "sibling"}}
		for i := range width {
			sibling.Attr = append(sibling.Attr, Attr{Name: xml.Name{Space: "p", Local: "a" + strconv.Itoa(i)}, value: "sibling"})
		}
		siblingFrame, element, err := ns.StartStream(&sibling, &values, nil)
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
		if endErr := ns.endForTest(siblingFrame, lexicalOf(sibling.Name)); endErr != nil {
			t.Fatal(endErr)
		}
	}
	if endErr := ns.endForTest(rootFrame, lexicalOf(root.Name)); endErr != nil {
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
			root := StartElement{Name: xml.Name{Local: "root"}, Attr: []Attr{
				{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:parent"},
				{Name: xml.Name{Space: "xmlns", Local: "q"}, value: "urn:parent"},
			}}
			if _, _, err := ns.StartStream(&root, &values, nil); err != nil {
				t.Fatal(err)
			}
			failed := StartElement{Name: xml.Name{Space: "p", Local: "failed"}, Attr: []Attr{
				{Name: xml.Name{Space: "xmlns", Local: "p"}, value: "urn:shadow"},
				{Name: xml.Name{Space: "xmlns", Local: "q"}, value: "urn:shadow"},
			}}
			for i := range 17 {
				failed.Attr = append(failed.Attr, Attr{Name: xml.Name{Space: "p", Local: "a" + strconv.Itoa(i)}, value: "partial"})
			}
			failed.Attr = append(failed.Attr, test.tail...)
			if _, _, err := ns.StartStream(&failed, &values, nil); err == nil || err.Error() != test.wantError {
				t.Fatalf("admission error = %v, want %q", err, test.wantError)
			}
			ns.Reset()
			for _, prefix := range []string{"p", "q"} {
				if uri, ok := ns.Lookup(prefix); ok {
					t.Fatalf("Reset kept the binding %s = %q", prefix, uri)
				}
			}
			fresh := StartElement{Name: xml.Name{Local: "fresh"}, Attr: []Attr{{Name: xml.Name{Local: "dup"}, value: "only"}}}
			if _, element, err := ns.StartStream(&fresh, &values, nil); err != nil || element != (xml.Name{Local: "fresh"}) {
				t.Fatalf("admission after Reset = %+v, %v", element, err)
			}
		})
	}
}

func TestNarrowStartIgnoresNamesLeftInTheWideAttributeSet(t *testing.T) {
	var ns stack
	var values cache
	wide := StartElement{Name: xml.Name{Local: "wide"}}
	for i := range 17 {
		wide.Attr = append(wide.Attr, Attr{Name: xml.Name{Local: "a" + strconv.Itoa(i)}, value: "wide"})
	}
	wideFrame, _, err := ns.StartStream(&wide, &values, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ns.endForTest(wideFrame, lexicalOf(wide.Name)); err != nil {
		t.Fatal(err)
	}
	ns.wideNames[xml.Name{Local: "a0"}] = struct{}{}
	narrow := StartElement{Name: xml.Name{Local: "narrow"}, Attr: []Attr{
		{Name: xml.Name{Local: "a0"}, value: "narrow"},
		{Name: xml.Name{Local: "a1"}, value: "narrow"},
	}}
	if _, _, err := ns.StartStream(&narrow, &values, nil); err != nil {
		t.Fatalf("narrow start after a wide one = %v, want admission", err)
	}
}

func TestNamespaceAdmissionRetentionAfterEmptyStarts(t *testing.T) {
	for _, peak := range []int{maxRetainedSliceCap, maxRetainedSliceCap + 1} {
		t.Run(strconv.Itoa(peak), func(t *testing.T) {
			var ns stack
			var values cache
			for _, width := range []int{peak, 0, 1} {
				start := StartElement{Name: xml.Name{Local: "e"}}
				for i := range width {
					start.Attr = append(start.Attr, Attr{Name: xml.Name{Local: "a" + strconv.Itoa(i)}, value: "before"})
				}
				admitted, _, err := ns.StartStream(&start, &values, nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := ns.endForTest(admitted, lexicalOf(start.Name)); err != nil {
					t.Fatal(err)
				}
			}
			ns.Reset()
			if released := ns.wideNames == nil; released != (peak > maxRetainedSliceCap) {
				t.Fatalf("wide duplicate map released = %t after a peak of %d attributes", released, peak)
			}
			start := StartElement{Name: xml.Name{Local: "e"}}
			for i := range 17 {
				start.Attr = append(start.Attr, Attr{Name: xml.Name{Local: "a" + strconv.Itoa(i)}, value: "after"})
			}
			reuseFrame, element, err := ns.StartStream(&start, &values, nil)
			if err != nil || element != (xml.Name{Local: "e"}) {
				t.Fatalf("valid admission after retention reset = %+v / %v", element, err)
			}
			for i, attr := range start.Attr {
				if attr.Name != (xml.Name{Local: "a" + strconv.Itoa(i)}) || attr.value != "after" {
					t.Fatalf("published attribute after Reset %d = %+v", i, attr)
				}
			}
			if err := ns.endForTest(reuseFrame, lexicalOf(start.Name)); err != nil {
				t.Fatal(err)
			}
			duplicate := StartElement{Name: xml.Name{Local: "e"}, Attr: []Attr{
				{Name: xml.Name{Local: "a0"}, value: "first"},
				{Name: xml.Name{Local: "a0"}, value: "second"},
			}}
			if _, _, err := ns.StartStream(&duplicate, &values, nil); err == nil || err.Error() != `duplicate attribute "a0"` {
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
