// Package uriref validates and resolves the extended URI references used by
// XML Schema 1.0 and XML Base. It does not open, name or identify sources,
// which internal/source does from a Reference and its escaped spelling, and it
// does not collapse the white space of an anyURI literal, which is the
// caller's.
package uriref

import "errors"

// errInvalid is returned when applying the XLink escaping procedure would
// not produce an RFC 2396 URI reference, as amended by RFC 2732.
var errInvalid = errors.New("invalid anyURI")

// Reference is a validated URI reference. The zero value is the valid empty
// reference. Every Reference is one that [Parse] returns for its Raw spelling.
//
// Raw is the anyURI value and the spelling presented to custom resolvers.
// [AppendEscaped] gives the spelling that source identity and the built-in
// generic and file fallback canonicalize, so the characters it encodes decide
// which source names are one identity. The fallback may be unable to
// represent a reference that a resolver accepts.
type Reference struct {
	raw                  string
	layout               layout
	escapedLen           int
	escapedFragmentStart int
}

// Parse validates text as an RFC 2396 URI reference, as amended by RFC 2732,
// after XLink escaping, and returns its immutable reference representation.
// It reads text as it is, white space included, which XLink escaping encodes:
// collapsing the white space of an anyURI literal is the caller's.
func Parse(text string) (Reference, error) {
	s, l, err := analyze(text)
	if err != nil {
		return Reference{}, err
	}
	return Reference{raw: text, layout: l, escapedLen: s.escapedLen, escapedFragmentStart: s.escapedFragmentStart}, nil
}

// Check validates text as [Parse] does and returns its number of Unicode
// characters. It does not allocate.
func Check[T byteText](text T) (int, error) {
	s, _, err := analyze(text)
	if err != nil {
		return 0, err
	}
	return s.characters, nil
}

// Raw returns the reference as written, before XLink escaping.
func (r Reference) Raw() string { return r.raw }

// EscapedLen returns the length of the RFC 2396 spelling that XLink escaping
// gives r, the bytes [AppendEscaped] appends for Raw.
func (r Reference) EscapedLen() int { return r.escapedLen }

// HasFragment reports whether the fragment separator is present, including
// when the fragment is empty.
func (r Reference) HasFragment() bool {
	return r.layout.hasFragment
}

// WithoutFragment removes the fragment separator and fragment, if present.
// The result keeps every other component span: RFC 2396 section 4 makes a URI
// reference an absolute or relative URI followed by an optional fragment, so
// the prefix before '#' is a valid reference with the same components.
func (r Reference) WithoutFragment() Reference {
	if !r.layout.hasFragment {
		return r
	}
	l := r.layout
	l.hasFragment = false
	return Reference{
		raw:                  r.raw[:l.fragmentStart],
		layout:               l,
		escapedLen:           r.escapedFragmentStart,
		escapedFragmentStart: r.escapedFragmentStart,
	}
}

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

// AppendEscaped appends text, a Reference's Raw or one of its Parts, to dst
// as XLink escaping spells it: each byte of a character outside ASCII and
// each ASCII character RFC 2396 excludes becomes an escape.
func AppendEscaped(dst []byte, text string) []byte {
	const hex = "0123456789ABCDEF"
	for i := range len(text) {
		b := text[i]
		if b < 0x80 && !escapedASCII.contains(b) {
			dst = append(dst, b)
			continue
		}
		dst = append(dst, '%', hex[b>>4], hex[b&0x0f])
	}
	return dst
}
