package source

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

func finishSource(t *testing.T, s Source, maxBytes int64) ReadResult {
	t.Helper()
	input, result := s.OpenInput(maxBytes)
	if input != nil {
		result = input.Finish()
	}
	return result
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

func TestCompositionBytesCountBothSpellingsOfTheBaseAndTheReference(t *testing.T) {
	t.Parallel()

	const name = "schemas/root.xsd"
	base := Bytes(name, nil).ReferenceBase()
	composed, err := base.WithXMLBase(mustURIReference(t, "//cdn.example/schemas/"))
	if err != nil {
		t.Fatalf("WithXMLBase() error = %v", err)
	}
	uncomposable, err := Bytes("urn:root", nil).ReferenceBase().WithXMLBase(mustURIReference(t, "sub/"))
	if err != nil {
		t.Fatalf("WithXMLBase() error = %v", err)
	}
	queried, err := base.WithXMLBase(mustURIReference(t, "?q"))
	if err != nil {
		t.Fatalf("WithXMLBase() error = %v", err)
	}
	for _, tt := range []struct {
		name      string
		base      ReferenceBase
		reference string
		spellings []string
	}{
		{name: "source name", base: base, reference: "a.xsd", spellings: []string{name, "a.xsd", name, "a.xsd"}},
		{name: "reference XLink escaping lengthens", base: base, reference: "é^.xsd", spellings: []string{name, "é^.xsd", name, "%C3%A9%5E.xsd"}},
		{
			name: "source name XLink escaping lengthens", base: Bytes("http://h/é/root.xsd", nil).ReferenceBase(), reference: "a.xsd",
			spellings: []string{"http://h/é/root.xsd", "a.xsd", "http://h/%C3%A9/root.xsd", "a.xsd"},
		},
		{name: "source name that is no URI reference", base: Bytes("x:%zz", nil).ReferenceBase(), reference: "a.xsd", spellings: []string{"x:%zz", "a.xsd", "x:%zz", "a.xsd"}},
		{name: "base only a resolver can use", base: composed, reference: "", spellings: []string{"//cdn.example/schemas/"}},
		{name: "uncomposable base", base: uncomposable, reference: "a.xsd", spellings: []string{"a.xsd", "a.xsd"}},
		{name: "source name under a reference with a scheme", base: base, reference: "urn:a", spellings: []string{name, "urn:a", "urn:a"}},
		{name: "local base with a query", base: queried, reference: "a.xsd", spellings: []string{name + "?q", "a.xsd", name + "?", "a.xsd"}},
		{name: "local base with a query under a reference without a path", base: queried, reference: "?r", spellings: []string{name + "?q", "?r", name + "?", "?r"}},
		{name: "local base with a query itself", base: queried, reference: "", spellings: []string{name + "?q", name + "?"}},
	} {
		var want uint64
		for _, spelling := range tt.spellings {
			want += uint64(len(spelling))
		}
		if got := tt.base.CompositionBytes(mustURIReference(t, tt.reference)); got != want {
			t.Errorf("CompositionBytes(%q) of a %s = %d, want %d, the bytes of %q", tt.reference, tt.name, got, want, tt.spellings)
		}
	}
}

func TestReferenceBaseWithXMLBaseStripsFragment(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		base      string
		reference string
		want      string
	}{
		{name: "fragment only", base: "https://example.test/schemas/root.xsd", reference: "#fragment", want: "https://example.test/schemas/root.xsd"},
		{name: "fragment only preserves hierarchical spelling", base: "HTTPS://EXAMPLE.test/%74.xsd#old", reference: "#new", want: "HTTPS://EXAMPLE.test/%74.xsd"},
		{name: "empty preserves hierarchical spelling", base: "HTTPS://EXAMPLE.test/%74.xsd#old", reference: "", want: "HTTPS://EXAMPLE.test/%74.xsd"},
		{name: "fragment only preserves opaque spelling", base: "URN:root%7e?x=%7e#old", reference: "#new", want: "URN:root%7e?x=%7e"},
		{name: "fragment only preserves empty authority spelling", base: "foo://?x=%7e#old", reference: "#new", want: "foo://?x=%7e"},
		{name: "fragment only preserves file URI spelling", base: "file:///tmp/%74.xsd#old", reference: "#new", want: "file:///tmp/%74.xsd"},
		{name: "relative", base: "https://example.test/schemas/root.xsd", reference: "sub/child.xsd#fragment", want: "https://example.test/schemas/sub/child.xsd"},
		{name: "absolute", base: "https://example.test/schemas/root.xsd", reference: "https://cdn.example.test/root.xsd#fragment", want: "https://cdn.example.test/root.xsd"},
		{name: "local fragment only", base: filepath.Join("schemas", "root.xsd"), reference: "#fragment", want: filepath.Clean(filepath.Join("schemas", "root.xsd"))},
		{name: "local hash remains a path character", base: filepath.Join("schemas", "root#old.xsd"), reference: "#new", want: filepath.Join("schemas", "root#old.xsd")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := Bytes(test.base, nil).ReferenceBase().WithXMLBase(mustURIReference(t, test.reference))
			if err != nil {
				t.Fatalf("WithXMLBase() error = %v", err)
			}
			if resolver, target := resolverBaseOf(t, got), builtinTargetOf(t, got); resolver != test.want || target != Key(test.want) {
				t.Fatalf("WithXMLBase() = resolver %q built-in target %q, want %q and its key %q", resolver, target, test.want, Key(test.want))
			}
		})
	}
	if _, err := uriref.Parse("#%zz"); err == nil {
		t.Fatal("Parse() accepted malformed fragment escape")
	}
}

func TestQueryOnlyXMLBaseKeepsThePathOfItsBase(t *testing.T) {
	t.Parallel()

	local := filepath.Join("schemas", "root.xsd")
	for _, tc := range []struct {
		name, source, resolver, target string
	}{
		{name: "URI base", source: "http://a/b/c/d;p?q", resolver: "http://a/b/c/d;p?y", target: "http://a/b/c/d;p?y"},
		{name: "URI base without a path", source: "http://a", resolver: "http://a?y", target: "http://a?y"},
		{name: "opaque base", source: "urn:root?q", resolver: "urn:root?y", target: "urn:root?y"},
		{name: "local base", source: local, resolver: local + "?y"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base, err := Bytes(tc.source, nil).ReferenceBase().WithXMLBase(mustURIReference(t, "?y"))
			if err != nil {
				t.Fatal(err)
			}
			if resolver, target := resolverBaseOf(t, base), builtinTargetOf(t, base); resolver != tc.resolver || target != tc.target {
				t.Fatalf("WithXMLBase(?y) = resolver %q built-in target %q, want %q and %q", resolver, target, tc.resolver, tc.target)
			}
		})
	}
}

func TestEmptyAuthorityIsAURIBase(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, base, xmlBase, want string
	}{
		{name: "source name", base: "foo://", want: "foo:///a.xsd"},
		{name: "xml:base under a URI base", base: "http://example.test/schemas/", xmlBase: "//", want: "http:///a.xsd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			base := Bytes(tc.base, nil).ReferenceBase()
			if tc.xmlBase != "" {
				var err error
				if base, err = base.WithXMLBase(mustURIReference(t, tc.xmlBase)); err != nil {
					t.Fatalf("WithXMLBase(%q) error = %v", tc.xmlBase, err)
				}
			}
			child, err := base.WithXMLBase(mustURIReference(t, "a.xsd"))
			if err != nil {
				t.Fatalf("WithXMLBase(a.xsd) error = %v", err)
			}
			if resolver, target := resolverBaseOf(t, child), builtinTargetOf(t, child); resolver != tc.want || target != tc.want {
				t.Fatalf("resolving a.xsd = resolver %q built-in target %q, want %q", resolver, target, tc.want)
			}
			resolution, err := Bytes(tc.base, nil).ResolveFrom(base, mustURIReference(t, "a.xsd"))
			if err != nil || resolution.Target() != tc.want {
				t.Fatalf("ResolveFrom(a.xsd) target = %q, error %v; want %q", resolution.Target(), err, tc.want)
			}
		})
	}
}

func TestReferenceBasePreservesFallbackBackendSemantics(t *testing.T) {
	t.Parallel()

	t.Run("invalid arbitrary source identity", func(t *testing.T) {
		t.Parallel()

		base, err := Bytes("x:%zz", nil).ReferenceBase().WithXMLBase(mustURIReference(t, "sub/"))
		if err != nil {
			t.Fatal(err)
		}
		if resolver, target := resolverBaseOf(t, base), builtinTargetOf(t, base); resolver != "" || target != "" {
			t.Fatalf("WithXMLBase() = resolver %q built-in target %q, want both empty", resolver, target)
		}
	})

	t.Run("local query replaced by path", func(t *testing.T) {
		t.Parallel()

		root := filepath.Join("schemas", "root.xsd")
		base, err := Bytes(root, nil).ReferenceBase().WithXMLBase(mustURIReference(t, "?version=1"))
		if err != nil {
			t.Fatal(err)
		}
		if target := builtinTargetOf(t, base); target != "" {
			t.Fatalf("query-bearing local built-in target = %q, want unavailable", target)
		}
		base, err = base.WithXMLBase(mustURIReference(t, "child.xsd"))
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join("schemas", "child.xsd")
		if resolver, target := resolverBaseOf(t, base), builtinTargetOf(t, base); resolver != want || target != want {
			t.Fatalf("path replacement = resolver %q built-in target %q, want %q", resolver, target, want)
		}
	})

	t.Run("network authority does not recover local path", func(t *testing.T) {
		t.Parallel()

		root := filepath.Join(string(filepath.Separator), "tmp", "root.xsd")
		base, err := Bytes(root, nil).ReferenceBase().WithXMLBase(mustURIReference(t, "//cdn.example/schemas/"))
		if err != nil {
			t.Fatal(err)
		}
		base, err = base.WithXMLBase(mustURIReference(t, "/tmp/child.xsd"))
		if err != nil {
			t.Fatal(err)
		}
		if resolver, target := resolverBaseOf(t, base), builtinTargetOf(t, base); resolver != "//cdn.example/tmp/child.xsd" || target != "" {
			t.Fatalf("network path = resolver %q built-in target %q, want no built-in target", resolver, target)
		}
	})
}

func TestReferenceBaseKeepsLocalReservedCharactersAcrossNestedBases(t *testing.T) {
	t.Parallel()
	name := filepath.Join("schemas#archive", "root?old.xsd")
	base, err := Bytes(name, nil).ReferenceBase().WithXMLBase(mustURIReference(t, "?version=1"))
	if err != nil {
		t.Fatal(err)
	}
	base, err = base.WithXMLBase(mustURIReference(t, "#fragment"))
	if err != nil {
		t.Fatal(err)
	}
	if got := resolverBaseOf(t, base); got != name+"?version=1" {
		t.Fatalf("fragment base = %q, want %q", got, name+"?version=1")
	}
	base, err = base.WithXMLBase(mustURIReference(t, "child.xsd"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("schemas#archive", "child.xsd")
	if got := resolverBaseOf(t, base); got != want {
		t.Fatalf("relative base = %q, want %q", got, want)
	}
}

func TestResolveFromPreservesExtendedResolverInputs(t *testing.T) {
	t.Parallel()
	base, err := Bytes("schemas/root.xsd", nil).ReferenceBase().WithXMLBase(mustURIReference(t, "sub/\x7f/"))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	s := Bytes("schemas/root.xsd", nil).WithResolver(func(gotBase, gotLocation string) (Source, error) {
		called = true
		if gotBase != "schemas/sub/\x7f/" || gotLocation != "child^name.xsd" {
			return Source{}, fmt.Errorf("resolver inputs = %q, %q", gotBase, gotLocation)
		}
		return Bytes("child.xsd", nil), nil
	})
	resolution, err := s.ResolveFrom(base, mustURIReference(t, "child^name.xsd"))
	if err != nil || !called {
		t.Fatalf("ResolveFrom() = %+v, %v; called %v", resolution, err, called)
	}
}

func TestFileResolverUsesEscapedProjectionAfterCustomBoundary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := filepath.Join(dir, "root.xsd")
	childName := "child^\x7f.xsd"
	child := filepath.Join(dir, childName)
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	resolution, err := File(root).ResolveFrom(Bytes(root, nil).ReferenceBase(), mustURIReference(t, childName))
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	resolved, ok := resolution.Source()
	if !ok || resolved.Name() != child {
		t.Fatalf("Resolve() source = %q/%v, want %q/true", resolved.Name(), ok, child)
	}
}

func resolverBaseOf(t *testing.T, base ReferenceBase) string {
	t.Helper()
	var bases []string
	s := Bytes("root.xsd", nil).WithResolver(func(resolverBase, _ string) (Source, error) {
		bases = append(bases, resolverBase)
		return Source{}, xsderrors.ErrSchemaNotFound
	})
	if _, err := s.ResolveFrom(base, mustURIReference(t, "probe.xsd")); err != nil {
		t.Fatalf("ResolveFrom() error = %v", err)
	}
	if len(bases) != 1 {
		t.Fatalf("resolver calls = %d, want 1", len(bases))
	}
	return bases[0]
}

// builtinTargetOf returns the identity the built-in backends give base itself,
// the target of an empty reference, which is empty when they cannot represent
// base.
func builtinTargetOf(t *testing.T, base ReferenceBase) string {
	t.Helper()
	resolution, err := Bytes("root.xsd", nil).ResolveFrom(base, mustURIReference(t, ""))
	if err != nil {
		t.Fatalf("ResolveFrom() error = %v", err)
	}
	if _, supplied := resolution.Source(); supplied {
		t.Fatal("ResolveFrom() without a resolver or a file backend supplied a source")
	}
	return resolution.Target()
}

func mustURIReference(tb testing.TB, raw string) uriref.Reference {
	tb.Helper()
	reference, err := uriref.Parse(raw)
	if err != nil {
		tb.Fatalf("Parse(%q) error = %v", raw, err)
	}
	return reference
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

func TestBytesNilIsEmptySource(t *testing.T) {
	t.Parallel()
	input, opened := Bytes("empty.xsd", nil).OpenInput(1)
	if input == nil {
		t.Fatalf("Bytes(nil).OpenInput() = nil, %+v", opened)
	}
	result := input.Finish()
	if result.Err != nil {
		t.Fatalf("Bytes(nil).Finish() error = %v", result.Err)
	}
	if result.Bytes != 0 || result.Digest != sha256.Sum256(nil) {
		t.Fatalf("Bytes(nil).Finish() = %+v, want empty digest", result)
	}
}

func TestBytesCopiesInput(t *testing.T) {
	t.Parallel()
	input := []byte("schema")
	s := Bytes("schema.xsd", input)
	input[0] = 'X'
	result := finishSource(t, s, 100)
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	if result.Bytes != 6 || result.Digest != sha256.Sum256([]byte("schema")) {
		t.Fatalf("source result = %+v, want immutable six-byte digest", result)
	}
}

func TestSharesContentHoldsOnlyForCopiesOfOneInMemorySource(t *testing.T) {
	t.Parallel()

	data := []byte("<schema/>")
	built := Bytes("schema.xsd", data)
	miss := Resolver(func(_, _ string) (Source, error) { return Source{}, xsderrors.ErrSchemaNotFound })
	opener := Opener("schema.xsd", func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(string(data))), nil })
	for _, test := range []struct {
		name  string
		other Source
		want  bool
	}{
		{"the same value", built, true},
		{"a copy with a resolver", built.WithResolver(miss), true},
		{"a separate Bytes call over equal data", Bytes("schema.xsd", data), false},
		{"an opener over equal data", opener, false},
		{"a file", File("schema.xsd"), false},
		{"the zero source", Source{}, false},
	} {
		if got := built.SharesContent(test.other); got != test.want {
			t.Errorf("%s: SharesContent = %v, want %v", test.name, got, test.want)
		}
		if got := test.other.SharesContent(built); got != test.want {
			t.Errorf("%s, reversed: SharesContent = %v, want %v", test.name, got, test.want)
		}
	}
}

func TestBytesInputFinishCompletesIdentityAfterPartialRead(t *testing.T) {
	t.Parallel()

	input, opened := Bytes("schema.xsd", []byte("schema")).OpenInput(100)
	if input == nil || opened.Err != nil {
		t.Fatalf("OpenInput() = input %v, result %+v", input != nil, opened)
	}
	buf := make([]byte, 2)
	if n, err := input.Read(buf); n != 2 || err != nil {
		t.Fatalf("Input.Read() = %d, %v; want 2, nil", n, err)
	}
	result := input.Finish()
	if result.Err != nil || result.Bytes != 6 || result.Digest != sha256.Sum256([]byte("schema")) {
		t.Fatalf("Finish() = %+v, want complete immutable source identity", result)
	}
}

func TestBytesInputStatesItsUnreadLength(t *testing.T) {
	t.Parallel()

	statedLength := func(t *testing.T, input *Input) int {
		t.Helper()
		sized, ok := io.Reader(input).(interface{ Len() int })
		if !ok {
			t.Fatal("Input states no length")
		}
		return sized.Len()
	}

	inMemory, opened := Bytes("schema.xsd", []byte("schema")).OpenInput(100)
	if inMemory == nil || opened.Err != nil {
		t.Fatalf("OpenInput() = input %v, result %+v", inMemory != nil, opened)
	}
	if got := statedLength(t, inMemory); got != 6 {
		t.Fatalf("Len() before reading = %d, want 6", got)
	}
	if n, err := inMemory.Read(make([]byte, 2)); n != 2 || err != nil {
		t.Fatalf("Input.Read() = %d, %v; want 2, nil", n, err)
	}
	if got := statedLength(t, inMemory); got != 4 {
		t.Fatalf("Len() after reading 2 of 6 bytes = %d, want 4", got)
	}

	streamed, opened := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("schema")), nil
	}).OpenInput(100)
	if streamed == nil || opened.Err != nil {
		t.Fatalf("OpenInput() = input %v, result %+v", streamed != nil, opened)
	}
	if got := statedLength(t, streamed); got >= 0 {
		t.Fatalf("Len() of an opener's input = %d, want a negative length", got)
	}
}

func TestSourceResolve(t *testing.T) {
	t.Parallel()
	resolve := func(s Source, base, location string) (Source, string, bool, error) {
		reference, err := uriref.Parse(location)
		if err != nil {
			return Source{}, "", false, err
		}
		resolution, err := s.ResolveFrom(Bytes(base, nil).ReferenceBase(), reference)
		resolved, found := resolution.Source()
		return resolved, resolution.Target(), found, err
	}

	t.Run("missing resolver", func(t *testing.T) {
		t.Parallel()
		if _, target, found, err := resolve(Bytes("base.xsd", nil), "base.xsd", "child.xsd"); err != nil || found || target != "child.xsd" {
			t.Fatalf("Resolve() = found %v, error %v; want not found", found, err)
		}
	})

	t.Run("overrides acquired source resolver", func(t *testing.T) {
		t.Parallel()
		var locations []string
		resolver := Resolver(func(_, location string) (Source, error) {
			locations = append(locations, location)
			if location == "child.xsd" {
				return File(filepath.Join(t.TempDir(), "cached-child.xsd")), nil
			}
			return Bytes(location, nil), nil
		})
		root := Bytes("root.xsd", nil).WithResolver(resolver)
		child, target, found, err := resolve(root, "root.xsd", "child.xsd")
		if err != nil || !found {
			t.Fatalf("Resolve(child) = found %v, error %v", found, err)
		}
		if target != Key(child.Name()) {
			t.Fatalf("Resolve(child) target = %q, want returned source identity", target)
		}
		if _, _, found, err := resolve(child, child.Name(), "grandchild.xsd"); err != nil || !found {
			t.Fatalf("Resolve(grandchild) = found %v, error %v", found, err)
		}
		if want := []string{"child.xsd", "grandchild.xsd"}; !slices.Equal(locations, want) {
			t.Fatalf("resolver locations = %v, want %v", locations, want)
		}
	})

	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		s := Bytes("base.xsd", nil).WithResolver(func(_, _ string) (Source, error) {
			return Source{}, xsderrors.ErrSchemaNotFound
		})
		if _, target, found, err := resolve(s, "base.xsd", "child.xsd"); err != nil || found || target != "child.xsd" {
			t.Fatalf("Resolve() = found %v, error %v; want not found", found, err)
		}
	})

	t.Run("custom miss preserves file fallback", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		rootPath := filepath.Join(dir, "root.xsd")
		childPath := filepath.Join(dir, "child.xsd")
		if err := os.WriteFile(childPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		root := File(rootPath).WithResolver(func(_, _ string) (Source, error) {
			return Source{}, xsderrors.ErrSchemaNotFound
		})
		child, target, found, err := resolve(root, root.Name(), "child.xsd")
		if err != nil || !found || child.Name() != childPath || target != Key(childPath) {
			t.Fatalf("Resolve() = child %q target %q found %v error %v", child.Name(), target, found, err)
		}
	})

	t.Run("custom fatal error does not use file fallback", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		rootPath := filepath.Join(dir, "root.xsd")
		if err := os.WriteFile(filepath.Join(dir, "child.xsd"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		want := errors.New("resolver failed")
		root := File(rootPath).WithResolver(func(_, _ string) (Source, error) {
			return Source{}, want
		})
		if _, _, found, err := resolve(root, root.Name(), "child.xsd"); found || !errors.Is(err, want) {
			t.Fatalf("Resolve() = found %v error %v, want fatal resolver error", found, err)
		}
	})

	t.Run("resolver returned file preserves descendant fallback", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		childPath := filepath.Join(dir, "child.xsd")
		grandchildPath := filepath.Join(dir, "grandchild.xsd")
		if err := os.WriteFile(grandchildPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		root := Bytes("root.xsd", nil).WithResolver(func(_, location string) (Source, error) {
			if location == "child.xsd" {
				return File(childPath), nil
			}
			return Source{}, xsderrors.ErrSchemaNotFound
		})
		child, _, found, err := resolve(root, root.Name(), "child.xsd")
		if err != nil || !found {
			t.Fatalf("Resolve(child) = found %v error %v", found, err)
		}
		grandchild, target, found, err := resolve(child, child.Name(), "grandchild.xsd")
		if err != nil || !found || grandchild.Name() != grandchildPath || target != Key(grandchildPath) {
			t.Fatalf("Resolve(grandchild) = name %q target %q found %v error %v", grandchild.Name(), target, found, err)
		}
	})

	t.Run("opaque base leaves relative reference unavailable", func(t *testing.T) {
		t.Parallel()
		sources := []Source{
			Bytes("urn:root", nil),
			Bytes("urn:root", nil).WithResolver(func(_, _ string) (Source, error) {
				return Source{}, xsderrors.ErrSchemaNotFound
			}),
		}
		for _, s := range sources {
			if _, target, found, err := resolve(s, "urn:root", "child.xsd"); err != nil || found || target != "" {
				t.Fatalf("Resolve() = target %q found %v error %v, want unavailable", target, found, err)
			}
		}
	})

	t.Run("local backend limitations leave valid references unavailable", func(t *testing.T) {
		t.Parallel()
		sources := []Source{
			Bytes("schemas/root.xsd", nil),
			File(filepath.Join(t.TempDir(), "root.xsd")),
		}
		for _, s := range sources {
			for _, location := range []string{"child.xsd?version=1", "//example.test/child.xsd", "sub%2Fchild.xsd"} {
				if _, target, found, err := resolve(s, s.Name(), location); err != nil || found || target != "" {
					t.Fatalf("Resolve(%q) = target %q found %v error %v, want unavailable", location, target, found, err)
				}
			}
		}
	})

	t.Run("joined not found and fatal error", func(t *testing.T) {
		t.Parallel()
		fatal := errors.New("resolver cleanup failed")
		s := Bytes("base.xsd", nil).WithResolver(func(_, _ string) (Source, error) {
			return Source{}, errors.Join(xsderrors.ErrSchemaNotFound, fatal)
		})
		if _, _, found, err := resolve(s, "base.xsd", "child.xsd"); found || !errors.Is(err, fatal) {
			t.Fatalf("Resolve() = found %v, error %v; want fatal resolver error", found, err)
		}
	})

	t.Run("inherits resolver", func(t *testing.T) {
		t.Parallel()
		var bases []string
		resolver := Resolver(func(base, location string) (Source, error) {
			bases = append(bases, base)
			return Bytes(location, nil), nil
		})
		root := Bytes("root.xsd", nil).WithResolver(resolver)
		child, _, found, err := resolve(root, "root.xsd", "child.xsd")
		if err != nil || !found {
			t.Fatalf("Resolve(child) = found %v, error %v", found, err)
		}
		if _, _, found, err := resolve(child, "child.xsd", "grandchild.xsd"); err != nil || !found {
			t.Fatalf("Resolve(grandchild) = found %v, error %v", found, err)
		}
		if want := []string{"root.xsd", "child.xsd"}; !slices.Equal(bases, want) {
			t.Fatalf("resolver bases = %v, want %v", bases, want)
		}
	})

	t.Run("preserves resolver error", func(t *testing.T) {
		t.Parallel()
		want := errors.New("resolver failed")
		s := Bytes("base.xsd", nil).WithResolver(func(_, _ string) (Source, error) {
			return Source{}, want
		})
		if _, _, found, err := resolve(s, "base.xsd", "child.xsd"); found || !errors.Is(err, want) {
			t.Fatalf("Resolve() = found %v, error %v; want %v", found, err, want)
		}
	})

	t.Run("resolver returned name owns identity", func(t *testing.T) {
		t.Parallel()
		s := Bytes("urn:root", nil).WithResolver(func(_, _ string) (Source, error) {
			return Bytes("urn:cache:child#v1", nil), nil
		})
		resolved, target, found, err := resolve(s, "urn:root", "relative?query#fragment")
		if err != nil || !found || resolved.Name() != "urn:cache:child#v1" || target != "urn:cache:child#v1" {
			t.Fatalf("Resolve() = name %q target %q found %v error %v", resolved.Name(), target, found, err)
		}
	})

	t.Run("resolver returned source requires name", func(t *testing.T) {
		t.Parallel()
		s := Bytes("base.xsd", nil).WithResolver(func(_, _ string) (Source, error) {
			return Source{}, nil
		})
		if _, _, found, err := resolve(s, "base.xsd", "child.xsd"); found || err == nil || !strings.Contains(err.Error(), "without a name") {
			t.Fatalf("Resolve() = found %v error %v, want unnamed-source error", found, err)
		}
	})

	t.Run("generic fragment is unavailable", func(t *testing.T) {
		t.Parallel()
		for _, location := range []string{"child.xsd#fragment", "child.xsd#"} {
			_, target, found, err := resolve(Bytes("base.xsd", nil), "base.xsd", location)
			if found || err != nil || target != "" {
				t.Fatalf("Resolve(%q) = target %q found %v error %v, want unavailable", location, target, found, err)
			}
		}
	})

	t.Run("file fragment is unavailable", func(t *testing.T) {
		t.Parallel()
		root := File(filepath.Join(t.TempDir(), "root.xsd"))
		for _, location := range []string{"child.xsd#fragment", "child.xsd#"} {
			_, target, found, err := resolve(root, root.Name(), location)
			if found || err != nil || target != "" {
				t.Fatalf("Resolve(%q) = target %q found %v error %v, want unavailable", location, target, found, err)
			}
		}
	})

	t.Run("malformed generic fragment is rejected at lexical boundary", func(t *testing.T) {
		t.Parallel()
		_, _, found, err := resolve(Bytes("base.xsd", nil), "base.xsd", "child.xsd#%zz")
		if found || err == nil {
			t.Fatalf("Resolve() = found %v error %v, want lexical error", found, err)
		}
	})

	t.Run("malformed location is rejected before custom resolver", func(t *testing.T) {
		t.Parallel()
		called := false
		s := Bytes("base.xsd", nil).WithResolver(func(_, _ string) (Source, error) {
			called = true
			return Bytes("child.xsd", nil), nil
		})
		_, _, found, err := resolve(s, "base.xsd", "child.xsd#%zz")
		if found || err == nil {
			t.Fatalf("Resolve() = found %v error %v, want malformed reference error", found, err)
		}
		if called {
			t.Fatal("Resolve() called custom resolver for malformed schemaLocation")
		}
	})

	t.Run("encoded hash is a path character", func(t *testing.T) {
		t.Parallel()
		_, target, found, err := resolve(Bytes("base.xsd", nil), "base.xsd", "child%23part.xsd")
		if found || err != nil || target != "child#part.xsd" {
			t.Fatalf("Resolve() = target %q found %v error %v", target, found, err)
		}
	})
}

func TestFileNilResolverPreservesBuiltInResolutionContext(t *testing.T) {
	t.Parallel()

	file := File("schema.xsd")
	if got := file.WithResolver(nil); !file.SameResolutionContext(got) {
		t.Fatal("File.WithResolver(nil) split the built-in file resolution context")
	}
}

func TestFileSourceIsNamedByItsKey(t *testing.T) {
	t.Parallel()

	absolute := filepath.Join(t.TempDir(), "schema.xsd")
	for _, name := range []string{
		"schema.xsd",
		filepath.Join("schemas", "..", "types", "schema.xsd"),
		"schemas" + string(filepath.Separator) + string(filepath.Separator) + "schema.xsd",
		absolute,
		filepath.Join(filepath.Dir(absolute), "nested", "..", "schema.xsd"),
		"x:y.xsd",
		"Schema.XSD",
	} {
		file := File(name)
		if !file.ContentFixedByName() {
			t.Fatalf("File(%q).ContentFixedByName() = false, want true", name)
		}
		if key := Key(file.Name()); key != file.Name() {
			t.Fatalf("Key(File(%q).Name()) = %q, want the name %q", name, key, file.Name())
		}
	}
}

func TestSourceReadLimit(t *testing.T) {
	t.Parallel()
	input, result := Bytes("schema.xsd", []byte("1234")).OpenInput(3)
	if input != nil || !result.LimitExceeded || result.Bytes != 0 || result.Err != nil {
		t.Fatalf("OpenInput() = %v, %+v; want no input, the limit exceeded, no bytes read and no source error", input, result)
	}
}

func TestInputBeyondItsLimitReportsOnlyTheSourceFailure(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, result ReadResult, cause error) {
		t.Helper()
		if !result.LimitExceeded || result.Err != cause { //nolint:errorlint // The result holds the source's error itself.
			t.Fatalf("Finish() = %+v, want the limit exceeded and exactly the cause %v", result, cause)
		}
	}

	t.Run("read error", func(t *testing.T) {
		t.Parallel()
		readErr := errors.New("read failed at limit")
		result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
			return &dataErrorReader{data: []byte("ab"), err: readErr}, nil
		}), 1)
		check(t, result, readErr)
	})

	t.Run("close error", func(t *testing.T) {
		t.Parallel()
		closeErr := errors.New("close failed at limit")
		result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
			return &trackingReadCloser{Reader: strings.NewReader("ab"), closeErr: closeErr}, nil
		}), 1)
		check(t, result, closeErr)
	})
}

func TestSourceReadWithZeroLimitDistinguishesEmptyAndOversize(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		source   Source
		wantData string
		wantOver bool
	}{
		{name: "empty bytes", source: Bytes("empty.xsd", nil)},
		{name: "empty opener", source: Opener("empty.xsd", func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("")), nil
		})},
		{name: "non-empty bytes", source: Bytes("schema.xsd", []byte("x")), wantOver: true},
		{name: "non-empty opener", source: Opener("schema.xsd", func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("x")), nil
		}), wantOver: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := finishSource(t, tt.source, 0)
			if result.LimitExceeded != tt.wantOver {
				t.Fatalf("OpenInput().Finish() exceeded = %v, want %v", result.LimitExceeded, tt.wantOver)
			}
			if tt.wantOver {
				if result.Err != nil {
					t.Fatalf("OpenInput().Finish() error = %v, want no source error", result.Err)
				}
				return
			}
			if result.Err != nil || result.Bytes != int64(len(tt.wantData)) {
				t.Fatalf("OpenInput().Finish() = %+v; want %q, nil", result, tt.wantData)
			}
		})
	}
}

func TestSourceInputPreservesBytesBeforeReadError(t *testing.T) {
	t.Parallel()

	want := errors.New("read failed")
	s := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return &dataErrorReader{data: []byte("schema"), err: want}, nil
	})
	result := finishSource(t, s, 100)
	if result.LimitExceeded || !errors.Is(result.Err, want) || result.Bytes != int64(len("schema")) || result.Digest != sha256.Sum256([]byte("schema")) {
		t.Fatalf("OpenInput().Finish() = %+v", result)
	}
}

func TestSourceInputPreservesReadErrorAtByteLimit(t *testing.T) {
	t.Parallel()

	readErr := errors.New("read failed at limit")
	result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
		return &dataErrorReader{data: []byte("ab"), err: readErr}, nil
	}), 1)

	if !result.LimitExceeded || !errors.Is(result.Err, readErr) {
		t.Fatalf("OpenInput().Finish() = %+v, want byte limit joined with read error", result)
	}
}

func TestSourceInputRejectsRepeatedEmptyReadsAndCloses(t *testing.T) {
	t.Parallel()

	reader := &emptyReadCloser{terminal: errors.New("unbounded empty reads")}
	result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, nil
	}), 1)

	if !errors.Is(result.Err, io.ErrNoProgress) {
		t.Fatalf("OpenInput().Finish() = %+v, want io.ErrNoProgress", result)
	}
	if reader.reads != maxConsecutiveEmptySchemaReads || !reader.closed {
		t.Fatalf("reader = %d reads, closed %v; want %d, true", reader.reads, reader.closed, maxConsecutiveEmptySchemaReads)
	}
}

func TestSourceInputIgnoresReaderReturnedWithOpenError(t *testing.T) {
	t.Parallel()
	openErr := errors.New("open failed")
	closeErr := errors.New("close failed")
	reader := &trackingReadCloser{Reader: strings.NewReader("schema"), closeErr: closeErr}
	_, result := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, openErr //nolint:nilnil // A reader returned with an open error must be ignored.
	}).OpenInput(100)

	if !errors.Is(result.Err, openErr) || errors.Is(result.Err, closeErr) || result.OpenNotFound {
		t.Fatalf("OpenInput() = %+v, want open error only", result)
	}
	if reader.closes != 0 {
		t.Fatalf("OpenInput() closed reader returned with open error %d times, want 0", reader.closes)
	}
}

func TestSourceInputClassifiesOnlyPureOpenAbsence(t *testing.T) {
	t.Parallel()

	_, pure := Opener("missing.xsd", func() (io.ReadCloser, error) {
		return nil, fmt.Errorf("open missing schema: %w", os.ErrNotExist)
	}).OpenInput(100)

	if !pure.OpenNotFound {
		t.Fatalf("OpenInput(pure absence) = %+v, want OpenNotFound", pure)
	}

	closeErr := errors.New("close failed")
	reader := &trackingReadCloser{Reader: strings.NewReader("schema"), closeErr: closeErr}
	_, withReader := Opener("missing.xsd", func() (io.ReadCloser, error) {
		return reader, os.ErrNotExist //nolint:nilnil // A reader returned with an open error must be ignored.
	}).OpenInput(100)

	if !withReader.OpenNotFound || errors.Is(withReader.Err, closeErr) || reader.closes != 0 {
		t.Fatalf("OpenInput(reader with not-exist error) = %+v, closes %d; want OpenNotFound and reader ignored", withReader, reader.closes)
	}

	other := errors.New("permission check failed")
	_, mixed := Opener("missing.xsd", func() (io.ReadCloser, error) {
		return nil, errors.Join(os.ErrNotExist, other)
	}).OpenInput(100)

	if mixed.OpenNotFound || !errors.Is(mixed.Err, other) {
		t.Fatalf("OpenInput(not-exist joined with other error) = %+v, want unsuppressible error", mixed)
	}
}

func TestMissingFileSourceReturnsPureOpenAbsence(t *testing.T) {
	t.Parallel()
	_, result := File(filepath.Join(t.TempDir(), "missing.xsd")).OpenInput(100)
	if !result.OpenNotFound || !errors.Is(result.Err, os.ErrNotExist) {
		t.Fatalf("OpenInput(missing file) = %+v, want pure open absence", result)
	}
}

func TestOpenerReturningStdlibOpenFailureIsPureAbsence(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "missing.xsd")
	_, result := Opener(missing, func() (io.ReadCloser, error) {
		return os.Open(missing) //nolint:gosec // Test path is contained by t.TempDir.
	}).OpenInput(100)

	if !result.OpenNotFound || !errors.Is(result.Err, os.ErrNotExist) {
		t.Fatalf("OpenInput(os.Open failure) = %+v, want pure open absence", result)
	}
	if errors.Is(result.Err, os.ErrInvalid) {
		t.Fatalf("OpenInput(os.Open failure) error = %v, contains cleanup error", result.Err)
	}
}

func TestSourceInputReportsOpenError(t *testing.T) {
	t.Parallel()
	openErr := errors.New("open failed")
	_, result := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return nil, openErr
	}).OpenInput(10)

	if !errors.Is(result.Err, openErr) {
		t.Fatalf("OpenInput() = %+v, want open error", result)
	}
}

func TestSourceInputRejectsNilReaderWithoutError(t *testing.T) {
	t.Parallel()
	_, result := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return nil, nil //nolint:nilnil // The opener contract rejects a nil reader without an error.
	}).OpenInput(10)

	if result.OpenNotFound {
		t.Fatalf("OpenInput() = %+v, want open error without absence", result)
	}
	var diagnostic *xsderrors.Error
	if !errors.As(result.Err, &diagnostic) || diagnostic.Code() != xsderrors.CodeSchemaRead {
		t.Fatalf("OpenInput() error = %v, want %s", result.Err, xsderrors.CodeSchemaRead)
	}
}

type closeErrorReader struct {
	io.Reader

	err error
}

func (r closeErrorReader) Close() error { return r.err }

type trackingReadCloser struct {
	io.Reader

	closeErr error
	closed   bool
	closes   int
}

func (r *trackingReadCloser) Close() error {
	r.closed = true
	r.closes++
	return r.closeErr
}

type dataErrorReader struct {
	data []byte
	err  error
	done bool
}

func (r *dataErrorReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, r.err
	}
	r.done = true
	return copy(p, r.data), r.err
}

func (*dataErrorReader) Close() error { return nil }

type emptyReadCloser struct {
	terminal error
	reads    int
	closed   bool
}

func (r *emptyReadCloser) Read([]byte) (int, error) {
	if r.reads > maxConsecutiveEmptySchemaReads {
		return 0, r.terminal
	}
	r.reads++
	return 0, nil
}

func (r *emptyReadCloser) Close() error {
	r.closed = true
	return nil
}

func TestOpenerReturnsCloseErrorAfterSuccessfulRead(t *testing.T) {
	t.Parallel()
	want := errors.New("close failed")
	s := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return closeErrorReader{Reader: strings.NewReader("schema"), err: want}, nil
	})
	if err := finishSource(t, s, 100).Err; !errors.Is(err, want) {
		t.Fatalf("Read() error = %v, want %v", err, want)
	}
}

func TestSourceInputPreservesReadAndCloseErrors(t *testing.T) {
	t.Parallel()
	readErr := errors.New("read failed")
	closeErr := errors.New("close failed")
	reader := &trackingReadCloser{Reader: &dataErrorReader{data: []byte("schema"), err: readErr}, closeErr: closeErr}
	result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, nil
	}), 100)

	if !errors.Is(result.Err, readErr) || !errors.Is(result.Err, closeErr) {
		t.Fatalf("OpenInput().Finish() = %+v, want joined read and close errors", result)
	}
	if !reader.closed {
		t.Fatal("OpenInput().Finish() did not close reader after read error")
	}
}

func TestInputFinishDrainsDetachesAndIsStable(t *testing.T) {
	t.Parallel()

	reader := &trackingReadCloser{Reader: strings.NewReader("schema")}
	input, opened := Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, nil
	}).OpenInput(100)
	if input == nil || opened.Err != nil {
		t.Fatalf("OpenInput() = input %v, result %+v", input != nil, opened)
	}

	buf := make([]byte, 2)
	n, err := input.Read(buf)
	if n != 2 || err != nil || string(buf) != "sc" {
		t.Fatalf("Input.Read() = %d, %v, %q; want 2, nil, sc", n, err, buf)
	}
	first := input.Finish()
	second := input.Finish()
	if first != second {
		t.Fatalf("Finish() changed on repeat: first %+v, second %+v", first, second)
	}
	if first.Bytes != int64(len("schema")) || first.Digest != sha256.Sum256([]byte("schema")) || first.Err != nil {
		t.Fatalf("Finish() = %+v, want complete schema", first)
	}
	if reader.closes != 1 {
		t.Fatalf("reader closes = %d, want 1", reader.closes)
	}
	if n, err := input.Read(buf); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("Read() after Finish() = %d, %v; want EOF", n, err)
	}
}

func TestInputDiscardClosesOnceWithoutReading(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T, r *trackingReadCloser) *Input {
		t.Helper()
		input, opened := Opener("schema.xsd", func() (io.ReadCloser, error) { return r, nil }).OpenInput(100)
		if input == nil || opened.Err != nil {
			t.Fatalf("OpenInput() = input %v, result %+v", input != nil, opened)
		}
		return input
	}

	t.Run("unread input closes once and returns the close error", func(t *testing.T) {
		t.Parallel()
		closeErr := errors.New("close failed")
		reader := &trackingReadCloser{Reader: strings.NewReader("schema"), closeErr: closeErr}
		input := open(t, reader)
		if err := input.Discard(); !errors.Is(err, closeErr) {
			t.Fatalf("Discard() = %v, want %v", err, closeErr)
		}
		if err := input.Discard(); err != nil {
			t.Fatalf("second Discard() = %v, want nil", err)
		}
		if result := input.Finish(); !errors.Is(result.Err, closeErr) {
			t.Fatalf("Finish() after Discard() = %+v, want the close error", result)
		}
		if reader.closes != 1 {
			t.Fatalf("closes = %d, want 1", reader.closes)
		}
		if n, err := input.Read(make([]byte, 4)); n != 0 || !errors.Is(err, io.EOF) {
			t.Fatalf("Read() after Discard() = %d, %v; want EOF", n, err)
		}
	})
	t.Run("after Finish returns nil without a second close", func(t *testing.T) {
		t.Parallel()
		reader := &trackingReadCloser{Reader: strings.NewReader("schema")}
		input := open(t, reader)
		input.Finish()
		if err := input.Discard(); err != nil {
			t.Fatalf("Discard() after Finish() = %v, want nil", err)
		}
		if reader.closes != 1 {
			t.Fatalf("closes = %d, want 1", reader.closes)
		}
	})
	t.Run("after a failed read keeps both errors", func(t *testing.T) {
		t.Parallel()
		readErr := errors.New("read failed")
		closeErr := errors.New("close failed")
		reader := &trackingReadCloser{Reader: &dataErrorReader{data: []byte("schema"), err: readErr}, closeErr: closeErr}
		input := open(t, reader)
		if _, err := io.ReadAll(input); !errors.Is(err, readErr) {
			t.Fatalf("ReadAll() = %v, want %v", err, readErr)
		}
		if err := input.Discard(); !errors.Is(err, closeErr) {
			t.Fatalf("Discard() = %v, want %v", err, closeErr)
		}
		result := input.Finish()
		if !errors.Is(result.Err, readErr) || !errors.Is(result.Err, closeErr) {
			t.Fatalf("Finish() = %+v, want joined read and close errors", result)
		}
	})
}

func TestZeroInputReturnsActionableStableError(t *testing.T) {
	t.Parallel()

	var input Input
	first := input.Finish()
	second := input.Finish()
	if first.Err == nil {
		t.Fatalf("zero Input Finish() = %+v, want invalid-input error", first)
	}
	if first.Err != second.Err || //nolint:errorlint // The repeated result must retain the exact stable error.
		first.Bytes != second.Bytes || first.Digest != second.Digest {
		t.Fatalf("zero Input Finish() changed: first %+v, second %+v", first, second)
	}
	if n, err := input.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("zero Input Read() after Finish() = %d, %v; want EOF", n, err)
	}
}

func TestInputFinishProbesOnlyOneByteBeyondLimit(t *testing.T) {
	t.Parallel()

	reader := &countingReadCloser{Reader: strings.NewReader("abcdef")}
	result := finishSource(t, Opener("schema.xsd", func() (io.ReadCloser, error) {
		return reader, nil
	}), 3)
	if !result.LimitExceeded || result.Bytes != 4 || result.Err != nil {
		t.Fatalf("Finish() = %+v, want four bytes, the limit exceeded and no source error", result)
	}
	if reader.bytes != 4 {
		t.Fatalf("underlying bytes read = %d, want max+1 = 4", reader.bytes)
	}
}

type countingReadCloser struct {
	io.Reader

	bytes  int
	closed bool
}

func (r *countingReadCloser) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.bytes += n
	return n, err
}

func (r *countingReadCloser) Close() error {
	r.closed = true
	return nil
}

func TestReferenceResolutionBackendProjection(t *testing.T) {
	t.Parallel()
	type resolutionCase struct {
		name       string
		base       string
		location   string
		wantTarget string
	}
	tests := []resolutionCase{
		{name: "URL base", base: "https://example.test/a/main.xsd", location: "../types.xsd", wantTarget: "https://example.test/types.xsd"},
		{name: "URL rooted reference", base: "https://example.test/a/main.xsd", location: "/types.xsd", wantTarget: "https://example.test/types.xsd"},
		{name: "URL authority reference", base: "https://example.test/a/main.xsd", location: "//cdn.example.test/types.xsd", wantTarget: "https://cdn.example.test/types.xsd"},
		{name: "URL empty authority query reference", base: "https://example.test/a/main.xsd?old", location: "//?q", wantTarget: "https://?q"},
		{name: "URL empty authority path reference", base: "https://example.test/a/main.xsd?old", location: "///child", wantTarget: "https:///child"},
		{name: "file base", base: "schemas/main.xsd", location: "types.xsd", wantTarget: filepath.Clean("schemas/types.xsd")},
		{name: "explicit local resembling opaque URI", base: "root.xsd", location: "./urn:types", wantTarget: "." + string(filepath.Separator) + "urn:types"},
		{name: "percent decoded file", base: "schemas/main.xsd", location: "child%20name.xsd", wantTarget: filepath.Clean("schemas/child name.xsd")},
		{name: "directory base", base: "schemas/main.xsd", location: "sub/", wantTarget: filepath.Clean("schemas/sub")},
		{name: "empty reference", base: filepath.Join("schemas", "main.xsd"), location: "", wantTarget: filepath.Join("schemas", "main.xsd")},
		{name: "empty reference preserves directory base", base: filepath.Join("schemas", "sub") + string(filepath.Separator), location: "", wantTarget: filepath.Clean("schemas/sub")},
		{name: "terminal dot is directory", base: "schemas/main.xsd", location: "sub/.", wantTarget: filepath.Clean("schemas/sub")},
		{name: "terminal parent is directory", base: "schemas/main.xsd", location: "sub/..", wantTarget: filepath.Clean("schemas")},
		{name: "explicit local base permits literal percent", base: "./schemas%zz/main.xsd", location: "child.xsd", wantTarget: filepath.Clean("schemas%zz/child.xsd")},
		{name: "absolute local", base: "schemas/main.xsd", location: "/tmp/types.xsd", wantTarget: filepath.Clean("/tmp/types.xsd")},
		{name: "URL unreserved escape", base: "https://example.test/a/main.xsd", location: "%74ypes.xsd", wantTarget: "https://example.test/a/types.xsd"},
		{name: "absolute URL ignores opaque base", base: "urn:root", location: "HTTPS://EXAMPLE.test/%74ypes.xsd", wantTarget: "https://example.test/types.xsd"},
		{name: "file URI query preserved", base: "schemas/main.xsd", location: "file:///tmp/types.xsd?v=1", wantTarget: "file:///tmp/types.xsd?v=1"},
		{name: "file URI empty query preserved", base: "schemas/main.xsd", location: "file:///tmp/types.xsd?", wantTarget: "file:///tmp/types.xsd?"},
		{name: "URL encoded separator preserved", base: "https://example.test/a/main.xsd", location: "a%2fb.xsd", wantTarget: "https://example.test/a/a%2Fb.xsd"},
		{name: "URL empty segment preserved", base: "https://example.test/a/main.xsd", location: "x//y.xsd", wantTarget: "https://example.test/a/x//y.xsd"},
		{name: "URL user information", base: "https://U%7e!@EXAMPLE.test/a/main.xsd", location: "types.xsd", wantTarget: "https://U~!@example.test/a/types.xsd"},
		{name: "URL host outside ASCII", base: "https://É.test/a/main.xsd", location: "types.xsd", wantTarget: "https://%C3%89.test/a/types.xsd"},
		{name: "base path that would read as an authority", base: "foo:/a/..//b/main.xsd", location: "types.xsd", wantTarget: "foo:/.//b/types.xsd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			location := mustURIReference(t, tt.location)
			base := Bytes(tt.base, nil).ReferenceBase()
			projected, err := base.WithXMLBase(location)
			if err != nil {
				t.Fatalf("WithXMLBase() error = %v", err)
			}
			if target := builtinTargetOf(t, projected); target != tt.wantTarget {
				t.Fatalf("WithXMLBase() built-in target = %q, want %q", target, tt.wantTarget)
			}
			resolved, err := Bytes(tt.base, nil).ResolveFrom(base, location)
			if _, supplied := resolved.Source(); err != nil || supplied || resolved.Target() != tt.wantTarget {
				t.Fatalf("ResolveFrom() = target %q, supplied %v, %v; want %q without a source", resolved.Target(), supplied, err, tt.wantTarget)
			}
		})
	}
	type unavailableCase struct {
		base     string
		location string
	}
	unavailable := []unavailableCase{
		{base: "schemas/main.xsd", location: "child%2fname.xsd"},
		{base: "schemas/main.xsd", location: "child%00name.xsd"},
		{base: "schemas/main.xsd", location: "child\x00name.xsd"},
		{base: "schemas/main.xsd", location: "child.xsd?"},
		{base: "urn:root", location: "child.xsd"},
		{base: "https://example.test/%zz/root.xsd", location: "child.xsd"},
		{base: "schemas/main.xsd", location: "http://h:abc/child.xsd"},
		{base: "schemas/main.xsd", location: "http://a%41b/child.xsd"},
		{base: "schemas/main.xsd", location: "http://a%25b/child.xsd"},
		{base: "schemas/main.xsd", location: "http://a b/child.xsd"},
		{base: "schemas/main.xsd", location: "foo://a:b:80/child.xsd"},
		{base: "http://h:abc/main.xsd", location: "child.xsd"},
	}
	for _, tt := range unavailable {
		resolved, err := Bytes(tt.base, nil).ResolveFrom(Bytes(tt.base, nil).ReferenceBase(), mustURIReference(t, tt.location))
		if _, supplied := resolved.Source(); err != nil || supplied || resolved.Target() != "" {
			t.Fatalf("ResolveFrom(%q, %q) = target %q, supplied %v, %v; want unavailable", tt.base, tt.location, resolved.Target(), supplied, err)
		}
	}
	backslash := filepath.Join("schemas", "child\\name.xsd")
	resolved, err := Bytes("schemas/main.xsd", nil).ResolveFrom(Bytes("schemas/main.xsd", nil).ReferenceBase(), mustURIReference(t, "child%5cname.xsd"))
	if _, supplied := resolved.Source(); err != nil || supplied || resolved.Target() != backslash {
		t.Fatalf("ResolveFrom(backslash) = target %q, supplied %v, %v; want %q without a source", resolved.Target(), supplied, err, backslash)
	}
	for _, name := range []string{"urn:root", "https://example.test/%zz/root.xsd"} {
		base, err := Bytes(name, nil).ReferenceBase().WithXMLBase(mustURIReference(t, "child.xsd"))
		if err != nil {
			t.Fatal(err)
		}
		if resolver, target := resolverBaseOf(t, base), builtinTargetOf(t, base); resolver != "" || target != "" {
			t.Fatalf("uncomposable base %q = resolver %q built-in target %q, want both empty", name, resolver, target)
		}
		resolved, err := Bytes(name, nil).ResolveFrom(base, mustURIReference(t, "https://example.test/types.xsd"))
		if _, supplied := resolved.Source(); err != nil || supplied || resolved.Target() != "https://example.test/types.xsd" {
			t.Fatalf("ResolveFrom(absolute recovery) = target %q, supplied %v, %v; want https://example.test/types.xsd without a source", resolved.Target(), supplied, err)
		}
	}
	for _, tt := range []struct {
		base string
		want string
	}{
		{base: "/tmp/a#b/main.xsd", want: filepath.Join("/tmp", "a#b", "child.xsd")},
		{base: "/tmp/a?b/main.xsd", want: filepath.Join("/tmp", "a?b", "child.xsd")},
	} {
		resolved, err := Bytes(tt.base, nil).ResolveFrom(Bytes(tt.base, nil).ReferenceBase(), mustURIReference(t, "child.xsd"))
		if _, supplied := resolved.Source(); err != nil || supplied || resolved.Target() != tt.want {
			t.Fatalf("ResolveFrom(%q) = target %q, supplied %v, %v; want %q without a source", tt.base, resolved.Target(), supplied, err, tt.want)
		}
	}
}

func TestALocalReferenceNamesItsNormalFormUnderTheDirectoryOfItsBase(t *testing.T) {
	t.Parallel()
	segments := []string{"a", "b", ".", "..", ""}
	paths := slices.Clone(segments)
	for longest := segments; len(paths) < 5+25+125; {
		var longer []string
		for _, path := range longest {
			for _, segment := range segments {
				longer = append(longer, path+"/"+segment)
			}
		}
		paths = append(paths, longer...)
		longest = longer
	}
	for _, base := range paths {
		if base == "" {
			continue
		}
		source := Bytes(base, nil)
		for _, reference := range paths {
			if reference == "" || strings.HasPrefix(reference, "//") {
				continue
			}
			normal, above := segmentListURLDotSegmentRemoval("/" + strings.TrimPrefix(reference, "/"))
			want := filepath.Clean(normal)
			if !filepath.IsAbs(reference) {
				want = filepath.Join(filepath.Dir(base), strings.Repeat("../", above)+normal)
			}
			resolution, err := source.ResolveFrom(source.ReferenceBase(), mustURIReference(t, reference))
			if err != nil || resolution.Target() != want {
				t.Fatalf("ResolveFrom(%q) under %q = target %q, %v; want %q", reference, base, resolution.Target(), err, want)
			}
		}
	}
}

func TestDirectoryAboveIsTheCleanPathOfADirectoryUnderItsParentSegments(t *testing.T) {
	t.Parallel()
	separator := string(filepath.Separator)
	for _, path := range absoluteSegmentPaths([]string{"a", "b", ".", "..", ""}, 4) {
		for _, dir := range []string{filepath.FromSlash(path + "/"), filepath.FromSlash(path[len("/"):] + "/")} {
			for above := range 6 {
				want := filepath.Clean(dir + strings.Repeat(".."+separator, above))
				kept, parents := directoryAbove(dir, above)
				got := kept + separatorAfter(kept) + strings.Repeat(".."+separator, parents)
				if got == "" {
					got = "."
				}
				if got != want && got != want+separator {
					t.Fatalf("directoryAbove(%q, %d) = %q and %d parent segments, want the text of %q", dir, above, kept, parents, want)
				}
			}
		}
	}
}

// allocatedBytes returns the bytes f allocates. Its caller must not run in
// parallel with other tests, whose allocations it would count.
func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// allocatedBytesWithin returns the bytes f allocates, measured up to three
// times while over limit: the runtime allocates on its own account at times,
// and a run it charges with more than f allocated is not the measure of f.
func allocatedBytesWithin(limit uint64, f func()) uint64 {
	allocated := allocatedBytes(f)
	for range 2 {
		if allocated <= limit {
			break
		}
		allocated = min(allocated, allocatedBytes(f))
	}
	return allocated
}

// repeatedText returns the text template spells: its head, its unit as often
// as fits textBytes and at least once, and its tail, which "|" separates. A
// template without a "|" is its own text.
func repeatedText(template string, textBytes int) string {
	head, rest, repeats := strings.Cut(template, "|")
	if !repeats {
		return template
	}
	unit, tail, _ := strings.Cut(rest, "|")
	if unit == "" {
		return head + tail
	}
	return head + strings.Repeat(unit, max(textBytes/len(unit), 1)) + tail
}

const (
	compositionKindFile = 1 << iota
	compositionKindResolver
)

const (
	compositionLongName = 1 << iota
	compositionLongFirst
	compositionLongSecond
)

// The parts the compositions under test are built from. A value is a head, a
// repeated unit and a tail; a way of resolving a composition is reached by a
// part in these lists and not by a row for one shape.
var (
	compositionNames = []string{
		"/d/r.xsd", "s/r.xsd", "r.xsd", "./r.xsd", "/./d/r.xsd", "../r.xsd", "s/", "./a:b/r.xsd", "/d/x/y/r.xsd",
		"/|d/|r.xsd", "|d/|r.xsd", "/|d/./|r.xsd", "./a:b/|d/|r.xsd", "/|é|/r.xsd",
		"http://h/a/r.xsd", "http://h/|a/../|r.xsd", "http://|é|/r.xsd", "http://|^|/r.xsd", "http://|u^|@h/r.xsd", "http://h/r.xsd?|^",
		"file:///d/r.xsd", "file:///|%41/./|r.xsd", "file:///d/r.xsd?q", "file://localhost/|é/|r.xsd?q",
		"urn:x:r", "x:%zz|^", "",
	}
	compositionHeads   = []string{"", "./", "../", "/", "//localhost/", "//h/", "//^/", "http://h/", "HTTP://H/", "file:///", "a//", "%41/", "./a:b/", "?"}
	compositionUnits   = []string{"/", "a/", "ab/", "./", "../", "a/../", "x//../", "^/", "%5e/../", "%7e/", "é", "%2e%2e/", "x%2Fy/", "%41/./", "%41/%2e/", "%00/", "q"}
	compositionTails   = []string{"", "a.xsd", "../a.xsd", "..", "?q", "x%2Fy/", "sub/?q", "#f"}
	compositionSeconds = []string{"b.xsd", "../a.xsd", "sub/", "./sub/?q", "?q", "../../", "x%2Fy/", "/abs/a.xsd", "|../|?q", "|d/|", "a//|%2e%2e/|../b.xsd"}
	compositionSizes   = slices.Concat(
		slices.Repeat([]uint32{1100}, 12), slices.Repeat([]uint32{4 << 10}, 18), slices.Repeat([]uint32{32 << 10}, 30),
		slices.Repeat([]uint32{64 << 10}, 3), []uint32{256 << 10},
	)
	compositionKinds = []uint8{0, compositionKindFile, compositionKindResolver, compositionKindFile | compositionKindResolver}
)

// A compositionCase is one composition the allocation bound is held for: the
// kind of its source, the templates of its source name and of the two values
// composed under it (repeatedText), the size a long text is filled to, and
// which of the three texts are long.
type compositionCase struct {
	kind                uint8
	name, first, second string
	textBytes           uint32
	long                uint8
}

// enumeratedCompositions calls add with every composition the allocation
// bound is held for. Every value built from a head, a repeated unit and a
// tail is composed under one source name, before one second value, as one
// source kind and at one size, and once for every set of those three texts
// that can be long. The text of a value chooses its name, second value, kind
// and size, so a part added to a list changes those of no other value. The
// compositions that exceeded the bound at an earlier revision follow.
func enumeratedCompositions(add func(compositionCase)) {
	enumeratedValues(func(first string) { addLongTextSets(add, valueComposition(first)) })
	addExceededCompositions(add)
}

func enumeratedValues(yield func(first string)) {
	for _, head := range compositionHeads {
		for _, unit := range compositionUnits {
			for _, tail := range compositionTails {
				yield(head + "|" + unit + "|" + tail)
			}
		}
	}
}

// sampledCompositions calls add with the compositions the fuzz target
// mutates from: of enumeratedCompositions, the value each head, unit and tail
// ranks highest, the compositions that exceeded the bound, and the first
// value that chooses each source name, second value, kind and size none of
// those has. Every part is in one, and beside the compositions that exceeded
// the bound there is at most one value for each part
// (TestEveryCompositionPartIsInASampledComposition), not one for each
// product of parts: the fuzzer runs every seed before it mutates one, within
// the time make fuzz-smoke gives the target.
func sampledCompositions(add func(compositionCase)) {
	names, seconds := make(map[string]bool), make(map[string]bool)
	sizes, kinds := make(map[uint32]bool), make(map[uint8]bool)
	sample := func(c compositionCase) {
		names[c.name], seconds[c.second], sizes[c.textBytes], kinds[c.kind] = true, true, true, true
		add(c)
	}
	for _, head := range compositionHeads {
		addLongTextSets(sample, valueComposition(head+"|"+preferredText(head, compositionUnits)+"|"+preferredText(head, compositionTails)))
	}
	for _, unit := range compositionUnits {
		addLongTextSets(sample, valueComposition(preferredText(unit, compositionHeads)+"|"+unit+"|"+preferredText(unit, compositionTails)))
	}
	for _, tail := range compositionTails {
		addLongTextSets(sample, valueComposition(preferredText(tail, compositionHeads)+"|"+preferredText(tail, compositionUnits)+"|"+tail))
	}
	addExceededCompositions(sample)
	enumeratedValues(func(first string) {
		if c := valueComposition(first); !names[c.name] || !seconds[c.second] || !sizes[c.textBytes] || !kinds[c.kind] {
			addLongTextSets(sample, c)
		}
	})
}

// valueComposition returns the composition of the value first without a long
// text: under the source name, before the second value, as the source kind
// and at the size that its text chooses.
func valueComposition(first string) compositionCase {
	return compositionCase{
		kind:      compositionKinds[textRank(first, "kind")%uint64(len(compositionKinds))],
		name:      preferredText(first, compositionNames),
		first:     first,
		second:    preferredText(first, compositionSeconds),
		textBytes: compositionSizes[textRank(first, "size")%uint64(len(compositionSizes))],
	}
}

func addExceededCompositions(add func(compositionCase)) {
	for _, exceeded := range []struct{ name, first, second string }{
		{name: "r.xsd", first: "./a:b/|x//../|", second: "b.xsd"},
		{name: "./a:b/r.xsd", first: "./a:b/a/?q", second: "|d/|"},
	} {
		for _, textBytes := range slices.Compact(slices.Clone(compositionSizes)) {
			addLongTextSets(add, compositionCase{name: exceeded.name, first: exceeded.first, second: exceeded.second, textBytes: textBytes})
		}
	}
}

// addLongTextSets calls add with c once for every set of its three texts that
// can be long, the empty set included.
func addLongTextSets(add func(compositionCase), c compositionCase) {
	for long := range uint8(compositionLongSecond << 1) {
		if long&compositionLongName != 0 && !strings.Contains(c.name, "|") ||
			long&compositionLongFirst != 0 && !strings.Contains(c.first, "|") ||
			long&compositionLongSecond != 0 && !strings.Contains(c.second, "|") {
			continue
		}
		c.long = long
		add(c)
	}
}

// textRank returns the rank that text gives choice: a number that depends on
// nothing but the two.
func textRank(text, choice string) uint64 {
	sum := sha256.Sum256([]byte(text + "\x00" + choice))
	return binary.BigEndian.Uint64(sum[:])
}

// preferredText returns the item of list that text ranks highest, so an item
// added to list changes the choice of the texts that rank it highest and of
// no other.
func preferredText(text string, list []string) string {
	return slices.MaxFunc(list, func(a, b string) int {
		return cmp.Compare(textRank(text, a), textRank(text, b))
	})
}

// resolverSpellingBytes returns the part of the charge of composing value
// with base that is the spelling a custom resolver receives.
func resolverSpellingBytes(base ReferenceBase, value uriref.Reference) uint64 {
	return uint64(len(base.resolver.value)) + uint64(len(value.Raw()))
}

func TestACompositionWritesEachSpellingAsOftenAsPublished(t *testing.T) {
	const textBytes = 1 << 20
	for _, tt := range []struct {
		composition                   string
		name, xmlBase, value          string
		resolves                      bool
		resolverWrites, builtinWrites uint64
	}{
		{composition: "location in normal form beside a name without a directory", name: "r.xsd", value: "|d/|b.xsd", resolves: true, builtinWrites: 1},
		{composition: "location beside a local name", name: "/d/r.xsd", value: "|d/|b.xsd", resolves: true, builtinWrites: 2},
		{composition: "location under a composed directory that reads as a URI", name: "r.xsd", xmlBase: "./a:b/|x//../|", value: "b.xsd", resolves: true, builtinWrites: 1},
		{composition: "location beside a local name the path cleaner rewrites", name: "/d//|d/|r.xsd", value: "b.xsd", resolves: true, builtinWrites: 3},
		{composition: "location with a query beside a local name", name: "/|d/|r.xsd", value: "b.xsd?q", resolves: true},
		{composition: "location under a URI", name: "http://H/|a/|r.xsd", value: "../b.xsd", resolves: true, builtinWrites: 4},
		{composition: "location with a scheme", name: "r.xsd", value: "HTTP://H/|a/|b.xsd", resolves: true, builtinWrites: 2},
		{composition: "no location beside a local name the path cleaner rewrites", name: "./a:b//|d/|r.xsd", resolves: true, builtinWrites: 3},
		{composition: "no location under a composed directory that reads as a URI", name: "r.xsd", xmlBase: "./a:b/|x//../|", resolves: true},
		{composition: "no location beside a URI", name: "HTTP://H/|a/|r.xsd", resolves: true, builtinWrites: 2},
		{composition: "location under a local base that is long for the resolver alone", name: "/d/r.xsd", xmlBase: "|a/%2e%2e/|", value: "b.xsd", resolves: true, builtinWrites: 1},
		{composition: "location under a URI that is long for the resolver alone", name: "http://h/r.xsd", xmlBase: "|a/%2e%2e/|", value: "../b.xsd", resolves: true, builtinWrites: 4},
		{composition: "location with a scheme beside a long local name", name: "/|d/|r.xsd", value: "HTTP://H/a/b.xsd", resolves: true, builtinWrites: 2},
		{composition: "no location under a local base that is long for the resolver alone", name: "/d/r.xsd", xmlBase: "|a/%2e%2e/|", resolves: true},
		{composition: "xml:base in normal form", name: "/d/r.xsd", value: "|d/|", resolverWrites: 1, builtinWrites: 2},
		{composition: "xml:base with a dot segment", name: "/d/r.xsd", value: "x/../|d/|", resolverWrites: 4, builtinWrites: 2},
		{composition: "xml:base under a composed directory that reads as a URI", name: "r.xsd", xmlBase: "./a:b/", value: "|d/|", resolverWrites: 1, builtinWrites: 2},
		{composition: "xml:base beside a local name the path cleaner rewrites", name: "/d//|d/|r.xsd", value: "sub/", resolverWrites: 4, builtinWrites: 3},
		{composition: "xml:base with a query that climbs a local name", name: "/d/|d/|r.xsd", value: "../?q", resolverWrites: 2, builtinWrites: 1},
		{composition: "xml:base with a query that climbs a local name the path cleaner rewrites", name: "/d//|d/|r.xsd", value: "../?q", resolverWrites: 4, builtinWrites: 3},
		{composition: "xml:base with a query that climbs above a relative name the path cleaner rewrites", name: "..//|../|r.xsd", value: "../?q", resolverWrites: 4, builtinWrites: 4},
		{composition: "xml:base under the rest of a base", name: "./a:b/r.xsd", xmlBase: "./a:b/a/?q", value: "|d/|", resolverWrites: 1, builtinWrites: 2},
		{composition: "xml:base with a query under the rest of a base", name: "/d/r.xsd", xmlBase: "|d/|?q", value: "x.xsd?r", resolverWrites: 2, builtinWrites: 2},
		{composition: "xml:base that is only a query", name: "/|d/|r.xsd", value: "?q", resolverWrites: 1, builtinWrites: 1},
		{composition: "xml:base on another host", name: "/d/r.xsd", value: "//h/|a/|", builtinWrites: 1},
		{composition: "xml:base with a scheme", name: "r.xsd", value: "HTTP://H/|a/|", builtinWrites: 2},
		{composition: "xml:base under a URI", name: "http://H/|a/|r.xsd", value: "../b/", resolverWrites: 2, builtinWrites: 4},
		{composition: "xml:base with a dot segment under a local base that is long for the resolver alone", name: "/d/r.xsd", xmlBase: "|a/%2e%2e/|", value: "x/../d/", resolverWrites: 4, builtinWrites: 1},
		{composition: "xml:base with a dot segment under a local base that is long for the built-in backends alone", name: "/d/r.xsd", xmlBase: "|x//../|", value: "x/../d/", resolverWrites: 4, builtinWrites: 1},
		{composition: "xml:base under the rest of a base that is long for the built-in backends alone", name: "/d/r.xsd", xmlBase: "|x//../|?q", value: "d/", resolverWrites: 1, builtinWrites: 2},
		{composition: "xml:base under a URI that is long for the resolver alone", name: "http://h/r.xsd", xmlBase: "|a/%2e%2e/|", value: "../b/", resolverWrites: 2, builtinWrites: 4},
		{composition: "xml:base with a scheme beside a long local name", name: "/|d/|r.xsd", value: "HTTP://H/a/", builtinWrites: 2},
	} {
		source := Bytes(repeatedText(tt.name, textBytes), nil)
		base := source.ReferenceBase()
		if tt.xmlBase != "" {
			var err error
			if base, err = base.WithXMLBase(mustURIReference(t, repeatedText(tt.xmlBase, textBytes))); err != nil {
				t.Fatalf("%s: WithXMLBase(%q) error = %v", tt.composition, tt.xmlBase, err)
			}
		}
		value := mustURIReference(t, repeatedText(tt.value, textBytes))
		resolverBytes := resolverSpellingBytes(base, value)
		builtinBytes := base.CompositionBytes(value) - resolverBytes
		want := tt.resolverWrites*resolverBytes + tt.builtinWrites*builtinBytes
		slack := want/16 + 256
		allocated := allocatedBytesWithin(want+slack, func() {
			var err error
			if tt.resolves {
				_, err = source.ResolveFrom(base, value)
			} else {
				_, err = base.WithXMLBase(value)
			}
			if err != nil {
				t.Fatalf("%s: error = %v", tt.composition, err)
			}
		})
		if allocated > want+slack || allocated+slack < want {
			t.Errorf("%s allocated %d bytes, want %d: %d writes of the %d bytes of the resolver spelling and %d of the %d bytes of the built-in spelling",
				tt.composition, allocated, want, tt.resolverWrites, resolverBytes, tt.builtinWrites, builtinBytes)
		}
	}
}

func TestAnEnumeratedCompositionAllocatesInProportionToItsCharge(t *testing.T) {
	enumeratedCompositions(func(c compositionCase) {
		t.Run(fmt.Sprintf("%d,%q,%q,%q,%d,%d", c.kind, c.name, c.first, c.second, c.textBytes, c.long), c.checkAllocation)
	})
}

func FuzzACompositionAllocatesInProportionToItsCharge(f *testing.F) {
	sampledCompositions(func(c compositionCase) {
		f.Add(c.kind, c.name, c.first, c.second, c.textBytes, c.long)
	})
	f.Fuzz(func(t *testing.T, kind uint8, name, first, second string, textBytes uint32, long uint8) {
		compositionCase{kind: kind, name: name, first: first, second: second, textBytes: textBytes, long: long}.checkAllocation(t)
	})
}

func TestEveryCompositionPartIsInASampledComposition(t *testing.T) {
	type part struct{ list, text string }
	sampled := make(map[part]bool)
	values := make(map[string]bool)
	sampledCompositions(func(c compositionCase) {
		values[c.first] = true
		if head, rest, enumerated := strings.Cut(c.first, "|"); enumerated {
			unit, tail, _ := strings.Cut(rest, "|")
			sampled[part{"head", head}], sampled[part{"unit", unit}], sampled[part{"tail", tail}] = true, true, true
		}
		sampled[part{"source name", c.name}], sampled[part{"second value", c.second}] = true, true
		sampled[part{"size", fmt.Sprint(c.textBytes)}] = true
		sampled[part{"kind", fmt.Sprint(c.kind)}] = true
	})
	var sizes, kinds []string
	for _, size := range compositionSizes {
		sizes = append(sizes, fmt.Sprint(size))
	}
	for _, kind := range compositionKinds {
		kinds = append(kinds, fmt.Sprint(kind))
	}
	parts := make(map[part]bool)
	for _, list := range []struct {
		name  string
		texts []string
	}{
		{"head", compositionHeads}, {"unit", compositionUnits}, {"tail", compositionTails},
		{"source name", compositionNames}, {"second value", compositionSeconds}, {"size", sizes}, {"kind", kinds},
	} {
		for _, text := range list.texts {
			parts[part{list.name, text}] = true
			if !sampled[part{list.name, text}] {
				t.Errorf("no sampled composition has the %s %q", list.name, text)
			}
		}
	}
	if exceeded := 2; len(values) > len(parts)+exceeded {
		t.Errorf("the sample has %d values for %d parts, want at most one for each part and the %d that exceeded the bound", len(values), len(parts), exceeded)
	}
}

// checkAllocation fails t when a composition of c allocates more than
// docs/RESOURCE_LIMITS.md publishes for its charge. It composes the first
// value under the source name and the second under the base that leaves, then
// the empty location and both values under those bases.
func (c compositionCase) checkAllocation(t *testing.T) {
	t.Helper()
	const (
		bytesPerChargedByte = 5
		fixedBytes          = 256
		maxTextBytes        = 256 << 10
	)
	notFound := func(string, string) (Source, error) { return Source{}, xsderrors.ErrSchemaNotFound }
	textBytesOf := func(text uint8) int {
		if c.long&text == 0 {
			return 1
		}
		return int(c.textBytes % (maxTextBytes + 1))
	}
	name := repeatedText(c.name, textBytesOf(compositionLongName))
	values := make([]uriref.Reference, 0, 2)
	for i, template := range []string{c.first, c.second} {
		value, err := uriref.Parse(repeatedText(template, textBytesOf(compositionLongFirst<<i)))
		if err != nil {
			return
		}
		values = append(values, value)
	}
	source := Bytes(name, nil)
	if c.kind&compositionKindFile != 0 {
		source = File(name)
	}
	if c.kind&compositionKindResolver != 0 {
		source = source.WithResolver(notFound)
	}
	compose := func(base ReferenceBase, value uriref.Reference) ReferenceBase {
		var composed ReferenceBase
		charge := base.CompositionBytes(value)
		for _, composition := range []struct {
			name    string
			spelled string
			charge  uint64
			compose func() error
		}{
			{
				name: "WithXMLBase", spelled: "both spellings", charge: charge,
				compose: func() (err error) { composed, err = base.WithXMLBase(value); return err },
			},
			{
				name: "ResolveFrom", spelled: "the built-in spelling", charge: charge - resolverSpellingBytes(base, value),
				compose: func() error { _, err := source.ResolveFrom(base, value); return err },
			},
		} {
			limit := bytesPerChargedByte*composition.charge + fixedBytes
			allocated := allocatedBytesWithin(limit, func() {
				if err := composition.compose(); err != nil {
					t.Fatalf("%s() error = %v", composition.name, err)
				}
			})
			if allocated > limit {
				t.Errorf("%s(%.40q, %d bytes) under %.40q allocated %d bytes for a charge of %d for %s, want at most %d, %d for each byte charged and %d",
					composition.name, value.Raw(), len(value.Raw()), resolverBaseOf(t, base), allocated, composition.charge, composition.spelled, limit, bytesPerChargedByte, fixedBytes)
			}
		}
		return composed
	}
	base := compose(source.ReferenceBase(), values[0])
	compose(base, uriref.Reference{})
	nested := compose(base, values[1])
	compose(nested, uriref.Reference{})
	compose(nested, values[0])
	compose(nested, values[1])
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

func TestReferenceBasePreservesChainedLocalDirectoryBase(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		base      string
		reference string
		wantBase  string
		wantChild string
	}{
		{
			name:      "empty reference",
			base:      filepath.Join("schemas", "sub") + string(filepath.Separator),
			wantBase:  filepath.Clean("schemas/sub") + string(filepath.Separator),
			wantChild: filepath.Clean("schemas/sub/child.xsd"),
		},
		{
			name:      "trailing separator",
			base:      "schemas/root.xsd",
			reference: "sub/",
			wantBase:  filepath.Clean("schemas/sub") + string(filepath.Separator),
			wantChild: filepath.Clean("schemas/sub/child.xsd"),
		},
		{
			name:      "terminal dot",
			base:      "schemas/root.xsd",
			reference: "sub/.",
			wantBase:  filepath.Clean("schemas/sub") + string(filepath.Separator),
			wantChild: filepath.Clean("schemas/sub/child.xsd"),
		},
		{
			name:      "terminal parent",
			base:      "schemas/sub/root.xsd",
			reference: "..",
			wantBase:  filepath.Clean("schemas") + string(filepath.Separator),
			wantChild: filepath.Clean("schemas/child.xsd"),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			base, err := Bytes(tt.base, nil).ReferenceBase().WithXMLBase(mustURIReference(t, tt.reference))
			if err != nil {
				t.Fatal(err)
			}
			if got := resolverBaseOf(t, base); got != tt.wantBase {
				t.Fatalf("WithXMLBase() = resolver %q, want %q", got, tt.wantBase)
			}
			child, err := Bytes(tt.base, nil).ResolveFrom(base, mustURIReference(t, "child.xsd"))
			if _, supplied := child.Source(); err != nil || supplied || child.Target() != tt.wantChild {
				t.Fatalf("ResolveFrom(child) = target %q, supplied %v, %v; want %q without a source", child.Target(), supplied, err, tt.wantChild)
			}
		})
	}
}

func TestANestedXMLBaseComposesWithTheLocalPathOfItsResolverBase(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		xmlBases []string
		want     string
	}{
		{name: "schemas/root.xsd", xmlBases: []string{"./sub/", "x/"}, want: filepath.FromSlash("schemas/sub/x/")},
		{name: "schemas/root.xsd", xmlBases: []string{"./sub/?q", "x/"}, want: filepath.FromSlash("schemas/sub/x/")},
		{name: "schemas/root.xsd", xmlBases: []string{"./sub/.?q", "x.xsd?r"}, want: filepath.FromSlash("schemas/sub/x.xsd") + "?r"},
		{name: "./a:b/root.xsd", xmlBases: []string{"sub/?q", "x/"}, want: filepath.FromSlash("./a:b/sub/x/")},
		{name: "root.xsd", xmlBases: []string{"./a:b/..?q", "x/"}, want: filepath.FromSlash("x/")},
	} {
		base := Bytes(tt.name, nil).ReferenceBase()
		for _, xmlBase := range tt.xmlBases {
			var err error
			if base, err = base.WithXMLBase(mustURIReference(t, xmlBase)); err != nil {
				t.Fatalf("WithXMLBase(%q) beside %q error = %v", xmlBase, tt.name, err)
			}
		}
		if got := resolverBaseOf(t, base); got != tt.want {
			t.Errorf("xml:base values %q beside %q = resolver base %q, want %q", tt.xmlBases, tt.name, got, tt.want)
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

func TestSameResolutionContextRequiresSameResolverAndBackends(t *testing.T) {
	t.Parallel()
	resolver := Resolver(func(_, location string) (Source, error) {
		return Bytes(location, nil), nil
	})
	custom := Bytes("root.xsd", nil).WithResolver(resolver)
	resolution, err := custom.ResolveFrom(Bytes("root.xsd", nil).ReferenceBase(), mustURIReference(t, "child.xsd"))
	if err != nil {
		t.Fatal(err)
	}
	child, ok := resolution.Source()
	if !ok {
		t.Fatal("ResolveFrom() found no source")
	}
	tests := []struct {
		name        string
		left, right Source
		want        bool
	}{
		{name: "files", left: File("a.xsd"), right: File("b.xsd"), want: true},
		{name: "bytes and opener", left: Bytes("a.xsd", nil), right: Opener("b.xsd", nil), want: true},
		{name: "resolved child", left: custom, right: child, want: true},
		{name: "file and bytes", left: File("a.xsd"), right: Bytes("a.xsd", nil), want: false},
		{name: "file and custom resolver", left: File("a.xsd"), right: File("a.xsd").WithResolver(resolver), want: false},
		{name: "bytes and custom resolver", left: Bytes("a.xsd", nil), right: custom, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.left.SameResolutionContext(tt.right); got != tt.want {
				t.Fatalf("SameResolutionContext() = %v, want %v", got, tt.want)
			}
		})
	}
}

type emptyJoinError struct{}

func (emptyJoinError) Error() string { return "no causes" }

func (emptyJoinError) Unwrap() []error { return nil }

func TestResolveFromFallsBackOnlyWhenEveryResolverCauseIsNotFound(t *testing.T) {
	t.Parallel()
	other := errors.New("resolver failed")
	tests := []struct {
		name string
		err  error
		miss bool
	}{
		{name: "not found", err: xsderrors.ErrSchemaNotFound, miss: true},
		{name: "join of one not found", err: errors.Join(xsderrors.ErrSchemaNotFound), miss: true},
		{name: "wrapped join of not founds", err: fmt.Errorf("lookup: %w", errors.Join(xsderrors.ErrSchemaNotFound, fmt.Errorf("mirror: %w", xsderrors.ErrSchemaNotFound))), miss: true},
		{name: "join with another error", err: errors.Join(xsderrors.ErrSchemaNotFound, other), miss: false},
		{name: "join without causes", err: emptyJoinError{}, miss: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := Bytes("root.xsd", nil).WithResolver(func(_, _ string) (Source, error) {
				return Source{}, tt.err
			})
			resolution, err := s.ResolveFrom(Bytes("root.xsd", nil).ReferenceBase(), mustURIReference(t, "child.xsd"))
			if tt.miss {
				if err != nil || resolution.Target() != "child.xsd" {
					t.Fatalf("ResolveFrom() = target %q, error %v; want built-in fallback target", resolution.Target(), err)
				}
				return
			}
			if !errors.Is(err, tt.err) {
				t.Fatalf("ResolveFrom() error = %v, want resolver error %v", err, tt.err)
			}
		})
	}
}

func TestResolveFromMarksResolverFailuresByOrigin(t *testing.T) {
	t.Parallel()
	diagnostic := xsderrors.InternalInvariant("inner operation broke", nil)
	resolveWith := func(t *testing.T, resolver Resolver) error {
		t.Helper()
		s := Bytes("root.xsd", nil).WithResolver(resolver)
		_, err := s.ResolveFrom(Bytes("root.xsd", nil).ReferenceBase(), mustURIReference(t, "child.xsd"))
		return err
	}
	tests := []struct {
		name   string
		failed error
	}{
		{name: "plain error", failed: errors.New("catalog offline")},
		{name: "internal diagnostic", failed: diagnostic},
		{name: "wrapped internal diagnostic", failed: fmt.Errorf("catalog: %w", diagnostic)},
		{name: "miss joined with another error", failed: errors.Join(xsderrors.ErrSchemaNotFound, errors.New("catalog offline"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := resolveWith(t, func(_, _ string) (Source, error) {
				return Source{}, tt.failed
			})
			if cause := ResolverFailure(err); !errors.Is(cause, tt.failed) {
				t.Fatalf("ResolverFailure(%v) = %v, want the resolver's error %v", err, cause, tt.failed)
			}
		})
	}

	t.Run("source without a name", func(t *testing.T) {
		t.Parallel()
		err := resolveWith(t, func(_, _ string) (Source, error) {
			return Source{}, nil
		})
		if cause := ResolverFailure(err); cause == nil || !strings.Contains(cause.Error(), "without a name") {
			t.Fatalf("ResolverFailure(%v) = %v, want the unnamed-source failure", err, cause)
		}
	})

	t.Run("error of another origin", func(t *testing.T) {
		t.Parallel()
		marked := resolveWith(t, func(_, _ string) (Source, error) {
			return Source{}, diagnostic
		})
		for _, err := range []error{nil, diagnostic, fmt.Errorf("catalog: %w", diagnostic), fmt.Errorf("nested compile: %w", marked)} {
			if cause := ResolverFailure(err); cause != nil {
				t.Fatalf("ResolverFailure(%v) = %v, want no resolver failure", err, cause)
			}
		}
	})
}

func TestResolveFromFileBaseProjectsAdmittedReferences(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	base := Bytes(filepath.Join(dir, "a.xsd"), nil).ReferenceBase()
	tests := []struct {
		name      string
		reference string
		want      string
	}{
		{name: "relative", reference: "b.xsd", want: filepath.Join(dir, "b.xsd")},
		{name: "percent-escaped", reference: "b%20c.xsd", want: filepath.Join(dir, "b c.xsd")},
		{name: "invalid port", reference: "http://h:abc/x.xsd"},
		{name: "escaped host", reference: "http://a%41b/x.xsd"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			resolution, err := Bytes("a.xsd", nil).ResolveFrom(base, mustURIReference(t, test.reference))
			if err != nil {
				t.Fatalf("ResolveFrom() error = %v", err)
			}
			if got := resolution.Target(); got != test.want {
				t.Fatalf("ResolveFrom() target = %q, want %q", got, test.want)
			}
		})
	}
}

func FuzzResolveFromAdmittedReferences(f *testing.F) {
	for _, reference := range []string{
		"http://h:abc/x.xsd", "http://a%41b/x.xsd", "http://h:abc/", "b.xsd", "../c.xsd", "?q", "file:///x.xsd",
		"file:///tmp/a%2Fb/../c.xsd", "file://localhost/tmp/%00/../c.xsd", "%2E%2E/c.xsd", "a%2Fb/../c.xsd", "a//../c.xsd",
		"a/%2e%2e/../c.xsd", "//localhost/abs/c.xsd", "/abs/a%2Fb/../c.xsd",
	} {
		f.Add("a/b.xsd", reference)
		f.Add("http://h/a/b.xsd", reference)
		f.Add("file:///tmp/x%2Fy/root.xsd", reference)
		f.Add("a//../?q", reference)
		f.Add("%2e%2e/?q", reference)
		f.Add("x%2Fy/", reference)
		f.Add("/abs/x%2Fy/?q", reference)
		f.Add("a//.?", reference)
	}
	f.Fuzz(func(t *testing.T, rawBase, rawReference string) {
		reference, err := uriref.Parse(rawReference)
		if err != nil {
			return
		}
		baseReference, err := uriref.Parse(rawBase)
		if err != nil {
			return
		}
		base, err := Bytes(rawBase, nil).ReferenceBase().WithXMLBase(baseReference)
		if err != nil {
			t.Fatalf("WithXMLBase(%q) error = %v", rawBase, err)
		}
		resolution, err := Bytes("a.xsd", nil).ResolveFrom(base, reference)
		if err != nil {
			t.Fatalf("ResolveFrom(%q, %q) error = %v", rawBase, rawReference, err)
		}
		if target := resolution.Target(); target != "" && Key(target) != target {
			t.Fatalf("ResolveFrom(%q, %q) = target %q, whose key is %q", rawBase, rawReference, target, Key(target))
		}
		if err := localAndFileURITargetsDiffer(reference, baseReference); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{rawBase, rawReference} {
			if key := Key(name); Key(key) != key {
				t.Fatalf("Key(%q) = %q, whose key is %q", name, key, Key(key))
			}
		}
	})
}
