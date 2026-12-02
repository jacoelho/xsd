package uriref

import (
	"bytes"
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

// removeRelativeDotSegments removes each "." segment of path and each ".."
// segment together with the segment before it; a ".." segment with none
// before it stays. It costs time and memory in proportion to the bytes of
// path, not to its segments: the reference text budget of
// docs/RESOURCE_LIMITS.md admits a composition by its bytes, and a list of
// segments costs a string header for a segment of one byte.
func removeRelativeDotSegments(path string) string {
	result := path
	if hasDotSegment(path) {
		result = withoutDotSegments(path)
	}
	if strings.HasPrefix(path, "/") {
		return result
	}
	if first, _, _ := strings.Cut(result, "/"); strings.HasPrefix(result, "/") || strings.Contains(first, ":") {
		// RFC 3986 section 4.2: without the dot segment the path would read
		// as an authority or a scheme.
		return "./" + result
	}
	return result
}

func hasDotSegment(path string) bool {
	for segment := range strings.SplitSeq(path, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

// withoutDotSegments holds the segments that remain as the text they spell,
// joined by "/", so removing the last of them truncates that text at its last
// "/". A dot segment that ends path leaves the "/" before it.
func withoutDotSegments(path string) string {
	kept := make([]byte, 0, len(path))
	rest := path
	if strings.HasPrefix(path, "/") {
		kept = append(kept, '/')
		rest = path[1:]
	}
	first := len(kept)
	segments := 0
	last := ""
	for segment := range strings.SplitSeq(rest, "/") {
		last = segment
		switch {
		case segment == ".":
		case segment == ".." && segments > 0 && !lastSegmentIsDotDot(kept[first:]):
			kept = kept[:first+max(bytes.LastIndexByte(kept[first:], '/'), 0)]
			segments--
		default:
			kept = appendSegment(kept, segments, segment)
			segments++
		}
	}
	if (last == "." || last == "..") && len(kept) > 0 && kept[len(kept)-1] != '/' {
		kept = append(kept, '/')
	}
	return string(kept)
}

func lastSegmentIsDotDot(joined []byte) bool {
	return string(joined[bytes.LastIndexByte(joined, '/')+1:]) == ".."
}

func appendSegment(joined []byte, segments int, segment string) []byte {
	if segments > 0 {
		joined = append(joined, '/')
	}
	return append(joined, segment...)
}
