package source

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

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
