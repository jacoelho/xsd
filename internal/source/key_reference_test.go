package source

import (
	"testing"

	"github.com/jacoelho/xsd/internal/uriref"
)

func TestAReferenceSpelledAsASourceNameResolvesToItsKey(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"urn:doc:e",
		"urn:doc:é",
		"urn:doc:a{b}",
		"urn:doc:a b",
		"urn:doc:%c3%a9",
		"http://example.com/s.xsd?v={a}",
		"http://example.com/s.xsd?v=é",
		"http://example.com/é.xsd",
		"HTTP://Example.com/a/../s.xsd",
		"file:///schemas/a%20b.xsd",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reference, err := uriref.Parse(name)
			if err != nil {
				t.Fatalf("uriref.Parse: %v", err)
			}
			resolution, err := Bytes("root.xsd", nil).ResolveFrom(Bytes("root.xsd", nil).ReferenceBase(), reference)
			if err != nil {
				t.Fatalf("ResolveFrom: %v", err)
			}
			if got, want := resolution.Target(), Key(name); got != want {
				t.Fatalf("reference target = %q, Key(name) = %q", got, want)
			}
		})
	}
}

func TestABuiltinTargetIsItsOwnKey(t *testing.T) {
	t.Parallel()
	names := []string{
		"http://h/a/b.xsd", "HTTP://H/a/../b.xsd", "http://h", "http://h/a.xsd#fragment", "http://U%7e!@h/a/b", "http://[::1]/a/b",
		"http://h:abc/a.xsd", "file:///tmp/dir/root.xsd", "file:///tmp/root.xsd?q", "urn:root", "x:%zz", "foo:/a/b", "foo://",
		"/tmp/dir/root.xsd", "dir/root.xsd",
	}
	references := []string{
		"", "a.xsd", "../a.xsd", "../../../a.xsd", "sub/", "sub/.", "..", "a/..", "/abs/a.xsd", "///abs/a.xsd", "//H2/a.xsd", "?q", "a.xsd?q",
		"a b.xsd", "é.xsd", "%41.xsd", "%2e%2e/a.xsd", ".//a.xsd", "./a:b", "urn:a", "http://X/%7e/../a.xsd", "http://U%7e!@H/a.xsd",
		"http://É/a.xsd", "file:///tmp/a.xsd", "file:/tmp/a/", "FILE://LOCALHOST/tmp/a.xsd", "file:///tmp/a%2Fb", "file://remote/a.xsd",
		"file:a", "file://localhost", "foo:/.//a.xsd", "foo:/a/..//b/",
	}
	for _, name := range names {
		source := Bytes(name, nil)
		for _, xmlBase := range references {
			base, err := source.ReferenceBase().WithXMLBase(mustURIReference(t, xmlBase))
			if err != nil {
				t.Fatalf("WithXMLBase(%q) of %q error = %v", xmlBase, name, err)
			}
			for _, location := range references {
				resolution, err := source.ResolveFrom(base, mustURIReference(t, location))
				if err != nil {
					t.Fatalf("ResolveFrom(%q) under %q and xml:base %q error = %v", location, name, xmlBase, err)
				}
				if target := resolution.Target(); target != "" && Key(target) != target {
					t.Errorf("ResolveFrom(%q) under %q and xml:base %q = target %q, whose key is %q", location, name, xmlBase, target, Key(target))
				}
			}
		}
	}
}

func TestKeyOfANameEqualsKeyOfItsPercentEncodedSpelling(t *testing.T) {
	t.Parallel()
	shapes := []struct{ name, before, after string }{
		{name: "opaque", before: "urn:doc:a", after: "b"},
		{name: "path", before: "http://example.com/a", after: "b.xsd"},
		{name: "query", before: "http://example.com/s.xsd?v=a", after: "b"},
	}
	for _, tc := range []struct{ class, raw, encoded string }{
		{class: "control", raw: "\x01", encoded: "%01"},
		{class: "space", raw: " ", encoded: "%20"},
		{class: "delete", raw: "\x7f", encoded: "%7F"},
		{class: "less than", raw: "<", encoded: "%3C"},
		{class: "greater than", raw: ">", encoded: "%3E"},
		{class: "double quote", raw: `"`, encoded: "%22"},
		{class: "left brace", raw: "{", encoded: "%7B"},
		{class: "right brace", raw: "}", encoded: "%7D"},
		{class: "vertical bar", raw: "|", encoded: "%7C"},
		{class: "backslash", raw: `\`, encoded: "%5C"},
		{class: "caret", raw: "^", encoded: "%5E"},
		{class: "backquote", raw: "`", encoded: "%60"},
		{class: "non-ASCII", raw: "é", encoded: "%C3%A9"},
	} {
		for _, shape := range shapes {
			t.Run(tc.class+"/"+shape.name, func(t *testing.T) {
				t.Parallel()
				raw := shape.before + tc.raw + shape.after
				encoded := shape.before + tc.encoded + shape.after
				if got, want := Key(raw), Key(encoded); got != want {
					t.Fatalf("Key(%q) = %q, Key(%q) = %q, want one key", raw, got, encoded, want)
				}
			})
		}
	}
}
