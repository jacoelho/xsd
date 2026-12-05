package source

import (
	"path/filepath"
	"testing"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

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
