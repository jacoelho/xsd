package uriref

import (
	"bytes"
	"errors"
	"slices"
	"strings"
)

// ErrOpaqueBase is returned when a non-empty relative path cannot be resolved
// against a non-hierarchical base URI.
var ErrOpaqueBase = errors.New("relative URI reference cannot be resolved against an opaque base")

// Parts is the parsed component view of a validated Reference, each component
// spelled as Raw spells it. Presence flags preserve the distinction between
// absent and explicitly empty components.
type Parts struct {
	Scheme    string
	Authority string
	Path      string
	Query     string
	Fragment  string

	HasScheme    bool
	HasAuthority bool
	HasQuery     bool
	HasFragment  bool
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
	r.Scheme, r.HasScheme = b.Scheme, b.HasScheme
	if r.HasAuthority {
		return compose(r)
	}
	r.Authority, r.HasAuthority = b.Authority, b.HasAuthority
	switch {
	case r.Path == "":
		r.Path = b.Path
	case r.Path[0] == '/':
	case opaque(b):
		return Reference{}, ErrOpaqueBase
	default:
		return Parse(spellMerged(r, mergeDirectory(b)))
	}
	return compose(r)
}

func isSameDocumentReference(c Parts) bool {
	return c.Path == "" && !c.HasScheme && !c.HasAuthority && !c.HasQuery
}

func resolveSameDocumentReference(base Reference, ref Parts) (Reference, error) {
	without := base.WithoutFragment()
	if !ref.HasFragment {
		return without, nil
	}
	b := base.Parts()
	return compose(Parts{
		Scheme: b.Scheme, Authority: b.Authority, Path: b.Path, Query: b.Query,
		Fragment: ref.Fragment, HasScheme: b.HasScheme, HasAuthority: b.HasAuthority,
		HasQuery: b.HasQuery, HasFragment: true,
	})
}

func compose(c Parts) (Reference, error) {
	return Parse(spell(c, ""))
}

// spell spells c with dir written before its path.
func spell(c Parts, dir string) string {
	var out strings.Builder
	out.Grow(spelledLen(c) + len(dir))
	if c.HasScheme {
		out.WriteString(c.Scheme)
		out.WriteByte(':')
	}
	if c.HasAuthority {
		out.WriteString("//")
		out.WriteString(c.Authority)
	}
	out.WriteString(dir)
	out.WriteString(c.Path)
	if c.HasQuery {
		out.WriteByte('?')
		out.WriteString(c.Query)
	}
	if c.HasFragment {
		out.WriteByte('#')
		out.WriteString(c.Fragment)
	}
	return out.String()
}

func spelledLen(c Parts) int {
	size := len(c.Path)
	if c.HasScheme {
		size += len(c.Scheme) + len(":")
	}
	if c.HasAuthority {
		size += len("//") + len(c.Authority)
	}
	if c.HasQuery {
		size += len("?") + len(c.Query)
	}
	if c.HasFragment {
		size += len("#") + len(c.Fragment)
	}
	return size
}

func opaque(c Parts) bool {
	return c.HasScheme && !c.HasAuthority && (c.Path == "" || c.Path[0] != '/')
}

// mergeDirectory returns what RFC 2396 section 5.2 step 6 keeps of the path of
// base, its text up to the last "/". A base with an authority and no path
// gives "/", a repair I-058 lists.
func mergeDirectory(base Parts) string {
	if i := strings.LastIndexByte(base.Path, '/'); i >= 0 {
		return base.Path[:i+1]
	}
	if base.HasAuthority {
		return "/"
	}
	return ""
}

// spellMerged spells c with its relative path merged under dir. It costs time
// and memory in proportion to the bytes it spells, not to the segments of the
// path: the reference text budget of docs/RESOURCE_LIMITS.md admits a
// composition by its bytes, and a list of segments costs a string header for
// a segment of one byte. The spelling is written once, into the buffer the
// dot segments are removed in.
func spellMerged(c Parts, dir string) string {
	if mergesAsSpelled(dir, c.Path, c.HasAuthority) {
		return spell(c, dir)
	}
	out := make([]byte, 0, spelledLen(c)+len(dir)+len("./"))
	if c.HasScheme {
		out = append(out, c.Scheme...)
		out = append(out, ':')
	}
	if c.HasAuthority {
		out = append(out, "//"...)
		out = append(out, c.Authority...)
	}
	out = appendMergedPath(out, dir, c.Path, c.HasAuthority)
	if c.HasQuery {
		out = append(out, '?')
		out = append(out, c.Query...)
	}
	if c.HasFragment {
		out = append(out, '#')
		out = append(out, c.Fragment...)
	}
	return string(out)
}

// mergesAsSpelled reports whether appendMergedPath would append dir and ref
// unchanged: an absolute path without dot segments that cannot be read as an
// authority.
func mergesAsSpelled(dir, ref string, hasAuthority bool) bool {
	readsAsAuthority := !hasAuthority && (strings.HasPrefix(dir, "//") || dir == "/" && strings.HasPrefix(ref, "/"))
	return strings.HasPrefix(dir, "/") && !readsAsAuthority && IndexDotSegment(dir) < 0 && IndexDotSegment(ref) < 0
}

// IndexDotSegment returns the offset of the first "." or ".." segment of
// path, or -1 when path has none.
func IndexDotSegment[T byteText](path T) int {
	for i := range len(path) {
		if path[i] == '.' && (i == 0 || path[i-1] == '/') && endsSegment(path, i+1) {
			return i
		}
	}
	return -1
}

// endsSegment reports whether the segment of path that holds the offset i
// ends there or after one more ".".
func endsSegment[T byteText](path T, i int) bool {
	if i < len(path) && path[i] == '.' {
		i++
	}
	return i == len(path) || path[i] == '/'
}

// appendMergedPath appends the path that ref has under dir, which is empty or
// ends in "/": each "." segment is removed, and each ".." segment together
// with the segment before it; a ".." segment with none before it stays.
func appendMergedPath(dst []byte, dir, ref string, hasAuthority bool) []byte {
	start := len(dst)
	absolute := strings.HasPrefix(dir, "/")
	if absolute {
		dst = append(dst, '/')
		dir = dir[1:]
	}
	kept := keptSegments{joined: dst, first: len(dst)}
	if dir != "" {
		kept.addEach(dir[:len(dir)-1])
	}
	kept.addEach(ref)
	dst = kept.joined
	path := dst[start:]
	if kept.endsInDotSegment && len(path) > 0 && path[len(path)-1] != '/' {
		dst = append(dst, '/')
	}
	switch {
	case absolute && !hasAuthority && bytes.HasPrefix(path, []byte("//")):
		// RFC 3986 section 3.3: a path cannot begin with "//" when there is
		// no authority.
		return slices.Insert(dst, start, '/', '.')
	case !absolute && readsAsAuthorityOrScheme(path):
		// RFC 3986 section 4.2: without the dot segment the path would read
		// as an authority or a scheme.
		return slices.Insert(dst, start, '.', '/')
	}
	return dst
}

func readsAsAuthorityOrScheme(relative []byte) bool {
	for i, b := range relative {
		switch b {
		case ':':
			return true
		case '/':
			return i == 0
		}
	}
	return false
}

// keptSegments holds the segments that remain as the text they spell, joined
// by "/" from the offset first of joined, so removing the last of them
// truncates that text at its last "/".
type keptSegments struct {
	joined           []byte
	first            int
	count            int
	endsInDotSegment bool
}

func (k *keptSegments) addEach(path string) {
	for segment := range strings.SplitSeq(path, "/") {
		k.add(segment)
	}
}

func (k *keptSegments) add(segment string) {
	k.endsInDotSegment = segment == "." || segment == ".."
	switch {
	case segment == ".":
	case segment == ".." && k.count > 0 && !k.lastIsDotDot():
		k.joined = k.joined[:k.first+max(bytes.LastIndexByte(k.joined[k.first:], '/'), 0)]
		k.count--
	default:
		if k.count > 0 {
			k.joined = append(k.joined, '/')
		}
		k.joined = append(k.joined, segment...)
		k.count++
	}
}

func (k *keptSegments) lastIsDotDot() bool {
	kept := k.joined[k.first:]
	return string(kept[bytes.LastIndexByte(kept, '/')+1:]) == ".."
}
