package xmlstream

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestStartRejectsExactlyTheAttributesWithOneExpandedName(t *testing.T) {
	tests := []struct {
		name      string
		open      string
		attrs     string
		duplicate string
	}{
		{name: "two prefixes of one namespace", attrs: `xmlns:a="urn:x" xmlns:b="urn:x" a:x="1" b:x="2"`, duplicate: `"{urn:x}x"`},
		{name: "two prefixes of two namespaces", attrs: `xmlns:a="urn:x" xmlns:b="urn:y" a:x="1" b:x="2"`},
		{name: "two namespace names of one length", attrs: `xmlns:a="urn:xa" xmlns:b="urn:xb" a:x="1" b:x="2"`},
		{name: "one prefix twice", attrs: `xmlns:a="urn:x" a:x="1" a:x="2"`, duplicate: `"{urn:x}x"`},
		{name: "a prefixed and an unprefixed name", attrs: `xmlns:a="urn:x" a:x="1" x="2"`},
		{name: "an unprefixed name twice", attrs: `x="1" x="2"`, duplicate: `"x"`},
		{name: "a default namespace does not apply to an unprefixed attribute", attrs: `xmlns="urn:x" xmlns:b="urn:x" x="1" b:x="2"`},
		{name: "a declaration, an attribute and a prefixed attribute of one local name", attrs: `xmlns:a="urn:x" a="1" a:a="2"`},
		{name: "one prefix declared twice", attrs: `xmlns:a="urn:x" xmlns:a="urn:y"`, duplicate: `"{http://www.w3.org/2000/xmlns/}a"`},
		{name: "the default namespace declared twice", attrs: `xmlns="urn:x" xmlns="urn:y"`, duplicate: `"{http://www.w3.org/2000/xmlns/}xmlns"`},
		{name: "the xml prefix and no prefix", attrs: `xml:x="1" x="2"`},
		{name: "the xml prefix and a bound prefix", attrs: `xmlns:a="urn:x" xml:x="1" a:x="2"`},
		{name: "the xml prefix twice", attrs: `xml:x="1" xml:x="2"`, duplicate: `"{http://www.w3.org/XML/1998/namespace}x"`},
		{name: "the declared xml prefix twice", attrs: `xmlns:xml="http://www.w3.org/XML/1998/namespace" xml:x="1" xml:x="2"`, duplicate: `"{http://www.w3.org/XML/1998/namespace}x"`},
		{name: "the declared xml prefix and no prefix", attrs: `xmlns:xml="http://www.w3.org/XML/1998/namespace" xml:x="1" x="2"`},
		{name: "a binding of an ancestor and one of the element", open: `<o xmlns:a="urn:x">`, attrs: `xmlns:b="urn:x" a:x="1" b:x="2"`, duplicate: `"{urn:x}x"`},
		{name: "a prefix a sibling bound to the namespace of the other", open: `<o xmlns:a="urn:x"><s xmlns:b="urn:x" a:x="1"/>`, attrs: `xmlns:b="urn:y" a:x="1" b:x="2"`},
		{name: "a prefix a sibling bound to another namespace", open: `<o xmlns:a="urn:x"><s xmlns:b="urn:y" a:x="1" b:x="2"/>`, attrs: `xmlns:b="urn:x" a:x="1" b:x="2"`, duplicate: `"{urn:x}x"`},
	}
	for _, test := range tests {
		for _, padding := range []int{0, linearDuplicateLimit + 1} {
			t.Run(fmt.Sprintf("%s with %d more attributes", test.name, padding), func(t *testing.T) {
				var input strings.Builder
				input.WriteString(test.open + "<r")
				for i := range padding {
					fmt.Fprintf(&input, ` pad%d="p"`, i)
				}
				input.WriteString(" " + test.attrs + "/>")
				if test.open != "" {
					input.WriteString("</o>")
				}
				var reader Reader
				if err := reader.Reset(strings.NewReader(input.String()), Config{}); err != nil {
					t.Fatal(err)
				}
				err := drainReader(&reader)
				if test.duplicate == "" {
					if err != nil {
						t.Fatalf("reading %s: %v, want no duplicate", input.String(), err)
					}
					return
				}
				if want := "duplicate attribute " + test.duplicate; err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("reading %s: error = %v, want %s", input.String(), err, want)
				}
			})
		}
	}
}

func TestReaderRejectsDuplicateExpandedAttributes(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r xmlns:a="urn" xmlns:b="urn" a:x="1" b:x="2"/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	if _, _, err := reader.Start(); err == nil {
		t.Fatal("Start() accepted duplicate expanded attributes")
	} else {
		var boundaryErr *boundaryError
		if !errors.As(err, &boundaryErr) || classOf(boundaryErr) != failureDocument {
			t.Fatalf("Start() error = %T %v, want namespace boundary error", err, err)
		}
	}
}

func TestReaderSkipOrdinaryAttrValuesStillChecksExpandedDuplicates(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r xmlns:p="urn" p:value="one" p:value="two"/>`), Config{
		SkipOrdinaryAttrValues: true,
	}); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	if _, _, err := reader.Start(); err == nil {
		t.Fatal("Start() accepted duplicate expanded attributes")
	} else {
		var boundaryErr *boundaryError
		if !errors.As(err, &boundaryErr) || classOf(boundaryErr) != failureDocument {
			t.Fatalf("Start() error = %T %v, want namespace boundary error", err, err)
		}
	}
}
