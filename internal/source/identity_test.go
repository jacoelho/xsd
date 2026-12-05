package source

import (
	"fmt"
	"path/filepath"
	"strings"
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
		"http://h:abc/a.xsd", "file:///tmp/dir/root.xsd", "file:///tmp/root.xsd?q", "file:///tmp/x%2Fy/root.xsd", "urn:root", "x:%zz",
		"foo:/a/b", "foo://", "/tmp/dir/root.xsd", "dir/root.xsd",
	}
	references := []string{
		"", "a.xsd", "../a.xsd", "../../../a.xsd", "sub/", "sub/.", "..", "a/..", "/abs/a.xsd", "///abs/a.xsd", "//H2/a.xsd", "?q", "a.xsd?q",
		"a b.xsd", "é.xsd", "%41.xsd", "%2e%2e/a.xsd", ".//a.xsd", "./a:b", "urn:a", "http://X/%7e/../a.xsd", "http://U%7e!@H/a.xsd",
		"http://É/a.xsd", "file:///tmp/a.xsd", "file:/tmp/a/", "FILE://LOCALHOST/tmp/a.xsd", "file:///tmp/a%2Fb", "file://remote/a.xsd",
		"file:a", "file://localhost", "foo:/.//a.xsd", "foo:/a/..//b/", "file:///tmp/a%2Fb/../c.xsd", "file://localhost/tmp/%00/../c.xsd",
		"%2E%2E/c.xsd", "file:///tmp//a/../b/", "file:/.//tmp/a.xsd",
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

func TestAFileURINamesALocalFileByItsNormalForm(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, uri, want string }{
		{name: "escaped separator a parent segment removes", uri: "file:///tmp/a%2Fb/../c.xsd", want: "/tmp/c.xsd"},
		{name: "escaped NUL a parent segment removes", uri: "file://localhost/tmp/%00/../c.xsd", want: "/tmp/c.xsd"},
		{name: "escaped parent segment", uri: "FILE://LOCALHOST/tmp/x%2Fy/%2e%2E/c.xsd", want: "/tmp/c.xsd"},
		{name: "parent segment after an empty segment", uri: "file:///tmp//../c.xsd", want: "/tmp/c.xsd"},
		{name: "path that reads as an authority", uri: "file:/.//tmp/c.xsd", want: "/tmp/c.xsd"},
		{name: "escaped separator that stays", uri: "file:///tmp/a%2fb", want: "file:///tmp/a%2Fb"},
		{name: "host only Unicode case folding equates with localhost", uri: "file://localho\u017ft/tmp/c.xsd", want: "file://localho%C5%BFt/tmp/c.xsd"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			want := tt.want
			if isLocalName(want) {
				want = filepath.FromSlash(want)
			}
			if got := Key(tt.uri); got != want {
				t.Errorf("Key(%q) = %q, want %q", tt.uri, got, want)
			}
			resolution, err := Bytes("root.xsd", nil).ResolveFrom(Bytes("root.xsd", nil).ReferenceBase(), mustURIReference(t, tt.uri))
			if err != nil || resolution.Target() != want {
				t.Errorf("ResolveFrom(%q) = target %q, %v; want %q", tt.uri, resolution.Target(), err, want)
			}
		})
	}
}

func TestAReferenceBesideALocalFileNamesAFileByItsNormalForm(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, base, reference, want string }{
		{name: "escaped separator a parent segment removes", base: "/d/s/r.xsd", reference: "a%2Fb/../c.xsd", want: "/d/s/c.xsd"},
		{name: "escaped NUL a parent segment removes", base: "/d/s/r.xsd", reference: "%00/../c.xsd", want: "/d/s/c.xsd"},
		{name: "escaped separator the reference leaves through the base", base: "/d/s/r.xsd", reference: "%2Fx/../../c.xsd", want: "/d/c.xsd"},
		{name: "escaped separator in a directory reference", base: "/d/s/r.xsd", reference: "a%2Fb/../sub/", want: "/d/s/sub"},
		{name: "escaped separator that stays", base: "/d/s/r.xsd", reference: "a%2fb.xsd", want: ""},
		{name: "escaped separator after the parent segment", base: "/d/s/r.xsd", reference: "a/../b%2Fc.xsd", want: ""},
		{name: "parent segment after an empty segment", base: "/d/s/r.xsd", reference: "a//../c.xsd", want: "/d/s/a/c.xsd"},
		{name: "empty segment a parent segment removes before another", base: "/d/s/r.xsd", reference: "a/..//../c.xsd", want: "/d/s/c.xsd"},
		{name: "escaped parent segment", base: "/d/s/r.xsd", reference: "%2e%2E/c.xsd", want: "/d/c.xsd"},
		{name: "escaped parent segment a parent segment removes", base: "/d/s/r.xsd", reference: "a/%2e%2e/../c.xsd", want: "/d/s/a/c.xsd"},
		{name: "escaped parent segment after an empty segment", base: "/d/s/r.xsd", reference: "a//%2e%2e/c.xsd", want: "/d/s/a/c.xsd"},
		{name: "escaped dot segments in either case", base: "/d/s/r.xsd", reference: "sub/%2e%2e/%2E/c.xsd", want: "/d/s/c.xsd"},
		{name: "absolute path with an escaped separator a parent segment removes", base: "/d/s/r.xsd", reference: "/abs/a%2Fb/../c.xsd", want: "/abs/c.xsd"},
		{name: "absolute path with a parent segment after an empty segment", base: "/d/s/r.xsd", reference: "/abs//../c.xsd", want: "/abs/c.xsd"},
		{name: "local host", base: "/d/s/r.xsd", reference: "//LOCALHOST/abs/c.xsd", want: "/abs/c.xsd"},
		{name: "no host", base: "/d/s/r.xsd", reference: "///abs/c.xsd", want: "/abs/c.xsd"},
		{name: "another host", base: "/d/s/r.xsd", reference: "//remote/abs/c.xsd", want: ""},
		{name: "query", base: "/d/s/r.xsd", reference: "c.xsd?q", want: ""},
		{name: "relative base", base: "s/r.xsd", reference: "a%2Fb/../../../c.xsd", want: "../c.xsd"},
		{name: "base without a directory", base: "r.xsd", reference: "a/..//c.xsd", want: "c.xsd"},
		{name: "base without a directory under a directory reference", base: "r.xsd", reference: "a%2Fb/..", want: "."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			source := Bytes(filepath.FromSlash(tt.base), nil)
			resolution, err := source.ResolveFrom(source.ReferenceBase(), mustURIReference(t, tt.reference))
			if want := filepath.FromSlash(tt.want); err != nil || resolution.Target() != want {
				t.Errorf("ResolveFrom(%q) beside %q = target %q, %v; want %q", tt.reference, tt.base, resolution.Target(), err, want)
			}
		})
	}
}

func TestAnXMLBaseThatIsNoLocalFileIsTheBaseOfAReferenceWithAPath(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, base, xmlBase, reference, want string }{
		{name: "query", base: "/d/s/r.xsd", xmlBase: "?q", reference: "c.xsd", want: "/d/s/c.xsd"},
		{name: "query is no document", base: "/d/s/r.xsd", xmlBase: "?q", reference: "", want: ""},
		{name: "query after a directory", base: "/d/s/r.xsd", xmlBase: "sub/?q", reference: "c.xsd", want: "/d/s/sub/c.xsd"},
		{name: "query after a document", base: "/d/s/r.xsd", xmlBase: "sub/doc.xsd?q", reference: "c.xsd", want: "/d/s/sub/c.xsd"},
		{name: "query after an empty segment a parent segment removes", base: "/d/s/r.xsd", xmlBase: "a//../?q", reference: "c.xsd", want: "/d/s/a/c.xsd"},
		{name: "query after an empty segment the reference removes", base: "/d/s/r.xsd", xmlBase: "a//?q", reference: "../c.xsd", want: "/d/s/a/c.xsd"},
		{name: "query after an escaped parent segment", base: "/d/s/r.xsd", xmlBase: "%2e%2e/?q", reference: "c.xsd", want: "/d/c.xsd"},
		{name: "query after an absolute path", base: "/d/s/r.xsd", xmlBase: "/abs/sub/?q", reference: "../c.xsd", want: "/abs/c.xsd"},
		{name: "query under a base without a directory", base: "r.xsd", xmlBase: "sub/?q", reference: "c.xsd", want: "sub/c.xsd"},
		{name: "escaped separator the reference stays under", base: "/d/s/r.xsd", xmlBase: "x%2Fy/", reference: "c.xsd", want: ""},
		{name: "escaped separator the reference leaves", base: "/d/s/r.xsd", xmlBase: "x%2Fy/", reference: "../c.xsd", want: "/d/s/c.xsd"},
		{name: "escaped separator in the last segment", base: "/d/s/r.xsd", xmlBase: "sub/x%2Fy", reference: "c.xsd", want: "/d/s/sub/c.xsd"},
		{name: "escaped NUL the reference leaves", base: "/d/s/r.xsd", xmlBase: "%00/", reference: "../c.xsd", want: "/d/s/c.xsd"},
		{name: "escaped separator above the directory of the base", base: "s/r.xsd", xmlBase: "../../x%2Fy/", reference: "../c.xsd", want: "../c.xsd"},
		{name: "escaped separator after an absolute path", base: "/d/s/r.xsd", xmlBase: "/abs/x%2Fy/", reference: "../c.xsd", want: "/abs/c.xsd"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			source := Bytes(filepath.FromSlash(tt.base), nil)
			base, err := source.ReferenceBase().WithXMLBase(mustURIReference(t, tt.xmlBase))
			if err != nil {
				t.Fatalf("WithXMLBase(%q) error = %v", tt.xmlBase, err)
			}
			resolution, err := source.ResolveFrom(base, mustURIReference(t, tt.reference))
			if want := filepath.FromSlash(tt.want); err != nil || resolution.Target() != want {
				t.Errorf("ResolveFrom(%q) under xml:base %q beside %q = target %q, %v; want %q", tt.reference, tt.xmlBase, tt.base, resolution.Target(), err, want)
			}
		})
	}
}

func TestAReferenceBesideALocalFileNamesWhatItNamesBesideTheFileURI(t *testing.T) {
	t.Parallel()
	references := []string{
		"", "c.xsd", "../c.xsd", "../../../c.xsd", "sub/", "sub/.", "..", ".", "a/..", "/abs/c.xsd", "///abs/c.xsd", "//localhost/abs/c.xsd",
		"//remote/c.xsd", "//", "//h:abc/c.xsd", "?q", "c.xsd?q", "a b.xsd", "é.xsd", "%41.xsd", "a%25b.xsd", "./a:b", ".//c.xsd",
		"a%2Fb", "a%2Fb/../c.xsd", "a%2Fb/..", "%00/../c.xsd", "%2Fx/../../c.xsd", "a//../c.xsd", "a/..//../c.xsd", "a/..//..//c",
		"%2e%2e/c.xsd", "a/%2e%2e/../c.xsd", "../%2E%2e/c.xsd", "x/../%2e%2e/..", "/abs/a%2Fb/../c.xsd", "/abs//../c.xsd", "/..", "a/%2e/b",
		"a//%2e%2e/c.xsd", "../../c.xsd", "..//../c.xsd", "%2E%2E",
	}
	xmlBases := []string{
		"", "sub/", "sub/doc.xsd", "a//../", "%2e%2e/", "x%2Fy/../sub/", "?q", "sub/?q", "sub/doc.xsd?q", "a//../?q", "%2e%2e/?q", "a%20b/?q",
		"x%2Fy/", "x%2Fy/?q", "x%2Fy", "ok/x%2Fy/", "x%2Fy//", "x%2Fy/sub/", "%00/", "../x%2Fy/", "/abs/sub/?q", "/abs/x%2Fy/", "/abs//x%2Fy/",
		"//localhost/abs/sub/?q", "///abs/x%2Fy/doc.xsd", "#f", "file:///e/sub/?q", "http://h/sub/", "a//.?q", "a//.",
	}
	for _, outer := range xmlBases {
		for _, inner := range xmlBases {
			for _, reference := range references {
				if err := localAndFileURITargetsDiffer(mustURIReference(t, reference), mustURIReference(t, outer), mustURIReference(t, inner)); err != nil {
					t.Error(err)
				}
			}
		}
	}
}

// localAndFileURITargetsDiffer returns an error when reference, unless it
// has a scheme, names one document beside a local file and another beside
// the file URI of that file, under the xml:base values applied to both in
// order: beside the URI its target is a local path or no local file at all,
// unless an xml:base with a scheme gave both one base. An xml:base whose
// authority names another host, or no path, is not compared: the built-in
// backends keep no base under it beside a local file.
func localAndFileURITargetsDiffer(reference uriref.Reference, xmlBases ...uriref.Reference) error {
	if reference.Parts().HasScheme {
		return nil
	}
	var targets [2]string
	sameBase := false
	for i, name := range []string{filepath.FromSlash("/d/s/r.xsd"), "file:///d/s/r.xsd"} {
		source := Bytes(name, nil)
		base := source.ReferenceBase()
		for _, xmlBase := range xmlBases {
			parts := xmlBase.Parts()
			if !parts.HasScheme && parts.HasAuthority && (parts.Path == "" || parts.Authority != "" && !strings.EqualFold(parts.Authority, "localhost")) {
				return nil
			}
			sameBase = sameBase || parts.HasScheme
			var err error
			if base, err = base.WithXMLBase(xmlBase); err != nil {
				return fmt.Errorf("WithXMLBase(%q) beside %s error = %w", xmlBase.Raw(), name, err)
			}
		}
		resolution, err := source.ResolveFrom(base, reference)
		if err != nil {
			return fmt.Errorf("ResolveFrom(%q) beside %s error = %w", reference.Raw(), name, err)
		}
		targets[i] = resolution.Target()
	}
	want := targets[1]
	if !sameBase && !isLocalName(want) {
		want = ""
	}
	if targets[0] != want {
		spelled := make([]string, len(xmlBases))
		for i, xmlBase := range xmlBases {
			spelled[i] = xmlBase.Raw()
		}
		return fmt.Errorf("ResolveFrom(%q) under xml:base %q = target %q beside /d/s/r.xsd and %q beside file:///d/s/r.xsd", reference.Raw(), spelled, targets[0], targets[1])
	}
	return nil
}

func TestAReferenceInItsNormalFormIsItsIdentityWithoutAnAllocation(t *testing.T) {
	source := Bytes("root.xsd", nil)
	base := source.ReferenceBase()
	deep := "/" + strings.Repeat("schemas/", 400) + "types.xsd"
	for _, tt := range []struct{ reference, want string }{
		{reference: "http://example.test/schemas/types.xsd", want: "http://example.test/schemas/types.xsd"},
		{reference: "file:///tmp/schemas/types.xsd", want: filepath.FromSlash("/tmp/schemas/types.xsd")},
		{reference: "file://localhost/tmp/schemas/", want: filepath.FromSlash("/tmp/schemas")},
		{reference: "file://" + deep, want: filepath.FromSlash(deep)},
		{reference: "types.xsd", want: "types.xsd"},
		{reference: "../schemas/types.xsd", want: filepath.FromSlash("../schemas/types.xsd")},
		{reference: "../../", want: filepath.FromSlash("../..")},
	} {
		reference := mustURIReference(t, tt.reference)
		var resolution Resolution
		allocations := testing.AllocsPerRun(10, func() {
			var err error
			if resolution, err = source.ResolveFrom(base, reference); err != nil {
				t.Fatalf("ResolveFrom(%q) error = %v", tt.reference, err)
			}
		})
		if resolution.Target() != tt.want || allocations != 0 {
			t.Errorf("ResolveFrom(%q) = target %q with %v allocations, want %q with none", tt.reference, resolution.Target(), allocations, tt.want)
		}
		if allocations := testing.AllocsPerRun(10, func() { _ = Key(tt.reference) }); allocations != 0 {
			t.Errorf("Key(%q) made %v allocations, want none", tt.reference, allocations)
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

func TestKeyCanonicalizesLoadedSourceNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "relative path", in: "schemas/../types.xsd", want: filepath.Clean("types.xsd")},
		{name: "explicit local path resembling opaque URI", in: "./urn:types", want: "." + string(filepath.Separator) + "urn:types"},
		{name: "file uri", in: "file:///tmp/../tmp/types.xsd", want: filepath.Clean("/tmp/types.xsd")},
		{name: "opaque uri", in: "urn:types", want: "urn:types"},
		{name: "empty authority", in: "foo://", want: "foo://"},
		{name: "empty authority query", in: "foo://?q", want: "foo://?q"},
		{name: "empty authority path", in: "foo:///schema.xsd", want: "foo:///schema.xsd"},
		{name: "hierarchical uri", in: "https://example.test/schemas/../types.xsd", want: "https://example.test/types.xsd"},
		{name: "URL case and unreserved escape", in: "HTTPS://EXAMPLE.test/%74ypes.xsd", want: "https://example.test/types.xsd"},
		{name: "IPv6 address case", in: "HTTP://[FE80::ABCD]:8080/types.xsd", want: "http://[fe80::abcd]:8080/types.xsd"},
		{name: "name that is no URI reference", in: "HTTP://[FE80::ABCD%25Eth0]:8080/types.xsd", want: "HTTP://[FE80::ABCD%25Eth0]:8080/types.xsd"},
		{name: "user information keeps its case and reserved characters", in: "http://U%7e!%3a@EXAMPLE.test/types.xsd", want: "http://U~!%3A@example.test/types.xsd"},
		{name: "host outside ASCII keeps its case", in: "http://É%c3%a9.TEST/types.xsd", want: "http://%C3%89%C3%A9.test/types.xsd"},
		{name: "empty port", in: "http://EXAMPLE.test:/types.xsd", want: "http://example.test:/types.xsd"},
		{name: "path that would read as an authority", in: "foo:/a/..//b.xsd", want: "foo:/.//b.xsd"},
		{name: "opaque path keeps dot segments", in: "urn:a/../b/./c", want: "urn:a/../b/./c"},
		{name: "port that is not a number", in: "HTTP://h:abc/types.xsd", want: "HTTP://h:abc/types.xsd"},
		{name: "escaped ASCII in host", in: "HTTP://a%41b/types.xsd", want: "HTTP://a%41b/types.xsd"},
		{name: "escaped percent sign in host", in: "HTTP://a%25b/types.xsd", want: "HTTP://a%25b/types.xsd"},
		{name: "character XLink escaping encodes in host", in: "HTTP://a b/types.xsd", want: "HTTP://a b/types.xsd"},
		{name: "colon in host", in: "FOO://a:b:80/types.xsd", want: "FOO://a:b:80/types.xsd"},
		{name: "URL query unreserved escape", in: "https://example.test/types.xsd?q=%7e", want: "https://example.test/types.xsd?q=~"},
		{name: "opaque unreserved escape", in: "urn:item%7e", want: "urn:item~"},
		{name: "fragment unreserved escape", in: "https://example.test/types.xsd#%7e", want: "https://example.test/types.xsd#~"},
		{name: "empty fragment remains explicit", in: "https://example.test/types.xsd#", want: "https://example.test/types.xsd#"},
		{name: "URL reserved escape", in: "https://EXAMPLE.test/a%3fb.xsd", want: "https://example.test/a%3Fb.xsd"},
		{name: "URL query reserved escape", in: "https://example.test/types.xsd?q=%2f", want: "https://example.test/types.xsd?q=%2F"},
		{name: "URL empty path segments", in: "https://example.test/a//b.xsd", want: "https://example.test/a//b.xsd"},
		{name: "URL terminal parent preserves empty segments", in: "https://example.test/a///..", want: "https://example.test/a//"},
		{name: "file URI empty query remains URI", in: "file:///tmp/schema.xsd?", want: "file:///tmp/schema.xsd?"},
		{name: "file URI empty fragment remains URI", in: "file:///tmp/schema.xsd#", want: "file:///tmp/schema.xsd#"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Key(tt.in); got != tt.want {
				t.Fatalf("Key(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestKeyPreservesURIComponentBoundaries(t *testing.T) {
	t.Parallel()
	equal := [][2]string{
		{"https://example.test/schema.xsd?q=~", "https://example.test/schema.xsd?q=%7e"},
		{"urn:item~", "urn:item%7E"},
		{"https://example.test/schema.xsd#~", "https://example.test/schema.xsd#%7e"},
	}
	for _, pair := range equal {
		if left, right := Key(pair[0]), Key(pair[1]); left != right {
			t.Errorf("Key(%q) = %q, Key(%q) = %q; want equal", pair[0], left, pair[1], right)
		}
	}
	distinct := [][2]string{
		{"https://example.test/schema.xsd", "https://example.test/schema.xsd?"},
		{"https://example.test/schema.xsd", "https://example.test/schema.xsd#"},
		{"https://example.test/schema.xsd?q=/", "https://example.test/schema.xsd?q=%2F"},
		{"urn:item/", "urn:item%2F"},
		{"https://example.test/schema.xsd#/", "https://example.test/schema.xsd#%2F"},
		{"file:///tmp/schema.xsd", "file:///tmp/schema.xsd#"},
		{"foo:", "foo://"},
		{"file:", "file://"},
		{"http://[fe80::1%25ZoneA]/schema.xsd", "http://[fe80::1%25zonea]/schema.xsd"},
	}
	for _, pair := range distinct {
		if left, right := Key(pair[0]), Key(pair[1]); left == right {
			t.Errorf("Key(%q) and Key(%q) both = %q; want distinct", pair[0], pair[1], left)
		}
	}
}

func TestKeyCanonicalizesLongDotSegmentPath(t *testing.T) {
	t.Parallel()
	const segments = 10_000
	name := "https://example.test/" + strings.Repeat("a/", segments) + strings.Repeat("../", segments) + "schema.xsd"
	if got, want := Key(name), "https://example.test/schema.xsd"; got != want {
		t.Fatalf("Key(long dot path) = %q, want %q", got, want)
	}
}

func TestKeyPreservesLocalMarkerForSchemeShapedInvalidURI(t *testing.T) {
	t.Parallel()
	local := "." + string(filepath.Separator) + "x:%zz"
	if got := Key("./x:%zz"); got != local {
		t.Fatalf("Key(explicit local) = %q, want %q", got, local)
	}
	if got := Key("x:%zz"); got != "x:%zz" {
		t.Fatalf("Key(invalid scheme-bearing URI) = %q, want unchanged identity", got)
	}
	if Key("./x:%zz") == Key("x:%zz") {
		t.Fatal("explicit local and scheme-bearing identities collided")
	}
}

func TestACanonicalReferenceIsItsOwnIdentityWithoutACopy(t *testing.T) {
	source := Bytes("root.xsd", nil)
	base := source.ReferenceBase()
	reference := mustURIReference(t, "http://example.test/"+strings.Repeat("a/", 2<<10)+"types.xsd")
	var resolution Resolution
	allocations := testing.AllocsPerRun(10, func() {
		var err error
		if resolution, err = source.ResolveFrom(base, reference); err != nil {
			t.Fatalf("ResolveFrom() error = %v", err)
		}
	})
	if resolution.Target() != reference.Raw() {
		t.Fatalf("ResolveFrom() = target %q, want the reference itself", resolution.Target())
	}
	if allocations > 1 {
		t.Fatalf("ResolveFrom() made %v allocations, want at most the one it canonicalizes in", allocations)
	}
}

func TestRemoveURLDotSegmentsPreservesEmptySegments(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"/a///..":  "/a//",
		"/a//..":   "/a/",
		"/a/..":    "/",
		"/a//.":    "/a//",
		"/a//b/..": "/a//",
		"///..":    "//",
	} {
		if got, above := removeURLDotSegments([]byte(in)); string(got) != want || above != 0 {
			t.Errorf("removeURLDotSegments(%q) = %q above %d parent segments, want %q above none", in, got, above, want)
		}
	}
}

// segmentListURLDotSegmentRemoval is the rule removeURLDotSegments implements,
// stated over the list of segments.
func segmentListURLDotSegmentRemoval(escaped string) (path string, above int) {
	segments := strings.Split(escaped, "/")
	var kept []string
	for _, segment := range segments {
		switch segment {
		case ".":
		case "..":
			if len(kept) > 1 || len(kept) == 1 && kept[0] != "" {
				kept = kept[:len(kept)-1]
			} else {
				above++
			}
		default:
			kept = append(kept, segment)
		}
	}
	if last := segments[len(segments)-1]; last == "." || last == ".." {
		kept = append(kept, "")
	}
	return strings.Join(kept, "/"), above
}

// absoluteSegmentPaths returns every absolute path of one to maxSegments
// segments drawn from alphabet.
func absoluteSegmentPaths(alphabet []string, maxSegments int) []string {
	var paths []string
	longest := []string{""}
	for range maxSegments {
		var extended []string
		for _, path := range longest {
			for _, segment := range alphabet {
				extended = append(extended, path+"/"+segment)
			}
		}
		paths = append(paths, extended...)
		longest = extended
	}
	return paths
}

func TestRemoveURLDotSegmentsAgreesWithTheSegmentListRule(t *testing.T) {
	t.Parallel()
	for _, absolute := range absoluteSegmentPaths([]string{"", ".", "..", "a", "..."}, 7) {
		for _, path := range []string{absolute, absolute[1:]} {
			got, above := removeURLDotSegments([]byte(path))
			if want, wantAbove := segmentListURLDotSegmentRemoval(path); string(got) != want || above != wantAbove {
				t.Fatalf("removeURLDotSegments(%q) = %q above %d parent segments, want %q above %d", path, got, above, want, wantAbove)
			}
		}
	}
}

func TestOnlyAFileURIOfThisHostWithoutQueryOrFragmentNamesALocalFile(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"file://remotehost/tmp/schema.xsd",
		"file://user@localhost/tmp/schema.xsd",
		"file://localhost:80/tmp/schema.xsd",
		"file:///tmp/schema.xsd?",
		"file:///tmp/schema.xsd?v=1",
		"file:///tmp/schema.xsd#",
		"file:///tmp/schema.xsd#fragment",
		"file:tmp/schema.xsd",
		"file://localhost",
		"https://example.test/schema.xsd",
	} {
		if got := Key(raw); got != raw {
			t.Errorf("Key(%q) = %q, want the URI itself", raw, got)
		}
	}
	if got, want := Key("file:///tmp/a%2520schema.xsd"), filepath.FromSlash("/tmp/a%20schema.xsd"); got != want {
		t.Errorf("Key(literal percent) = %q, want %q", got, want)
	}
}

func TestFileURIQueriesHaveDistinctKeys(t *testing.T) {
	t.Parallel()
	first := Key("file:///tmp/schema.xsd?v=1")
	second := Key("file:///tmp/schema.xsd?v=2")
	if first == second {
		t.Fatalf("file URI query keys collapsed to %q", first)
	}
}

func TestFileURIUserinfoDoesNotAliasLocalPath(t *testing.T) {
	t.Parallel()
	uri := Key("file://user@localhost/tmp/schema.xsd")
	local := Key(filepath.Clean("/tmp/schema.xsd"))
	if uri == local {
		t.Fatalf("file URI userinfo and local path collapsed to %q", uri)
	}
}

func TestKeySeparatesURISchemesFromLocalPaths(t *testing.T) {
	t.Parallel()
	for _, scheme := range []string{"az", "za", "Az", "Za", "aZ", "zA", "a+b", "a-b", "a.b", "a0", "a9"} {
		in := scheme + ":item%7e"
		want := strings.ToLower(scheme) + ":item~"
		if got := Key(in); got != want {
			t.Errorf("Key(%q) = %q, want URI key %q", in, got, want)
		}
	}
	for _, prefix := range []string{"1a", "`a", "{a", "@a", "[a", "a`", "a{", "a@", "a[", "a_b", "a~b"} {
		in := prefix + ":x/../y.xsd"
		if got, want := Key(in), "y.xsd"; got != want {
			t.Errorf("Key(%q) = %q, want local path %q", in, got, want)
		}
	}
	if got, want := Key("dir//a:b.xsd"), filepath.FromSlash("dir/a:b.xsd"); got != want {
		t.Errorf("Key(colon after a separator) = %q, want local path %q", got, want)
	}
}
