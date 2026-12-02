package uriref

import (
	"errors"
	"strings"
)

// ErrOpaqueBase is returned when a non-empty relative path cannot be resolved
// against a non-hierarchical base URI.
var ErrOpaqueBase = errors.New("relative URI reference cannot be resolved against an opaque base")

// Parts is the parsed component view of a validated Reference. Presence flags
// preserve the distinction between absent and explicitly empty components.
type Parts struct {
	Path      string
	Query     string
	scheme    string
	authority string
	fragment  string

	HasScheme    bool
	HasAuthority bool
	HasQuery     bool
	hasFragment  bool
}

// Parts returns a copy of the reference's parsed components.
func (r Reference) Parts() Parts {
	return r.layout.parts(r.raw)
}

// Resolve resolves ref against base using the validating RFC 2396 section 5.2
// algorithm with the repairs that I-058 in docs/spec/INTERPRETATIONS.md lists.
// One of them changes an RFC 2396 Appendix C result: a reference with an empty
// path keeps the base path, so "?y" against "http://a/b/c/d;p?q" is
// "http://a/b/c/d;p?y". It retains excess leading ".." segments, as shown in
// RFC 2396 Appendix C, and does not normalize dot segments in absolute-path
// or scheme-bearing references. Resolve fails only with ErrOpaqueBase.
func Resolve(base, ref Reference) (Reference, error) {
	b := base.Parts()
	r := ref.Parts()
	if isSameDocumentReference(r) {
		return resolveSameDocumentReference(base, r)
	}
	if r.HasScheme {
		return ref, nil
	}
	if r.HasAuthority {
		r.scheme, r.HasScheme = b.scheme, b.HasScheme
		return compose(r)
	}
	if r.Path != "" && r.Path[0] == '/' {
		r.scheme, r.HasScheme = b.scheme, b.HasScheme
		r.authority, r.HasAuthority = b.authority, b.HasAuthority
		return compose(r)
	}
	switch {
	case r.Path == "":
		r.Path = b.Path
	case opaque(b):
		return Reference{}, ErrOpaqueBase
	default:
		r.Path = resolvePath(b, r.Path)
	}
	r.scheme, r.HasScheme = b.scheme, b.HasScheme
	r.authority, r.HasAuthority = b.authority, b.HasAuthority
	return compose(r)
}

func isSameDocumentReference(c Parts) bool {
	return c.Path == "" && !c.HasScheme && !c.HasAuthority && !c.HasQuery
}

func resolveSameDocumentReference(base Reference, ref Parts) (Reference, error) {
	without := base.WithoutFragment()
	if !ref.hasFragment {
		return without, nil
	}
	b := base.Parts()
	return compose(Parts{
		scheme: b.scheme, authority: b.authority, Path: b.Path, Query: b.Query,
		fragment: ref.fragment, HasScheme: b.HasScheme, HasAuthority: b.HasAuthority,
		HasQuery: b.HasQuery, hasFragment: true,
	})
}

func compose(c Parts) (Reference, error) {
	return Parse(spell(c))
}

func spell(c Parts) string {
	size := len(c.Path)
	if c.HasScheme {
		size += len(c.scheme) + 1
	}
	if c.HasAuthority {
		size += len(c.authority) + 2
	}
	if c.HasQuery {
		size += len(c.Query) + 1
	}
	if c.hasFragment {
		size += len(c.fragment) + 1
	}
	var out strings.Builder
	out.Grow(size)
	if c.HasScheme {
		out.WriteString(c.scheme)
		out.WriteByte(':')
	}
	if c.HasAuthority {
		out.WriteString("//")
		out.WriteString(c.authority)
	}
	out.WriteString(c.Path)
	if c.HasQuery {
		out.WriteByte('?')
		out.WriteString(c.Query)
	}
	if c.hasFragment {
		out.WriteByte('#')
		out.WriteString(c.fragment)
	}
	return out.String()
}

func opaque(c Parts) bool {
	return c.HasScheme && !c.HasAuthority && (c.Path == "" || c.Path[0] != '/')
}

func resolvePath(base Parts, ref string) string {
	path := removeRelativeDotSegments(mergePath(base, ref))
	// RFC 3986 section 3.3: a path cannot begin with "//" when there is no
	// authority.
	if !base.HasAuthority && strings.HasPrefix(path, "//") {
		return "/." + path
	}
	return path
}

func mergePath(base Parts, ref string) string {
	if i := strings.LastIndexByte(base.Path, '/'); i >= 0 {
		return base.Path[:i+1] + ref
	}
	if base.HasAuthority {
		return "/" + ref
	}
	return ref
}

func removeRelativeDotSegments(path string) string {
	absolute := strings.HasPrefix(path, "/")
	trailing := strings.HasSuffix(path, "/") || strings.HasSuffix(path, "/.") || strings.HasSuffix(path, "/..") || path == "." || path == ".."
	parts := strings.Split(path, "/")
	stack := make([]string, 0, len(parts))
	start := 0
	if absolute {
		start = 1
	}
	for _, part := range parts[start:] {
		stack = applyRelativeDotSegment(stack, part)
	}
	result := strings.Join(stack, "/")
	if absolute {
		result = "/" + result
	} else if first, _, _ := strings.Cut(result, "/"); strings.HasPrefix(result, "/") || strings.ContainsRune(first, ':') {
		// RFC 3986 section 4.2: without the dot segment the path would read
		// as an authority or a scheme.
		result = "./" + result
	}
	if trailing && result != "" && !strings.HasSuffix(result, "/") {
		result += "/"
	}
	return result
}

func applyRelativeDotSegment(stack []string, part string) []string {
	switch part {
	case ".":
		return stack
	case "..":
		if len(stack) > 0 && stack[len(stack)-1] != ".." {
			return stack[:len(stack)-1]
		}
	}
	return append(stack, part)
}
