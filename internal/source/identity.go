package source

import (
	"bytes"
	"slices"
	"strings"

	"github.com/jacoelho/xsd/internal/uriref"
)

// Key canonicalizes a schema source name for loaded-document identity (see
// I-019 in docs/spec/INTERPRETATIONS.md). Scheme-less names are canonicalized
// as local paths without URI parsing. A name that is a URI reference has the
// key a reference spelled like it resolves to, so a name and a schemaLocation
// spelled alike give one key, the identity uriIdentity states. Any other name
// is its own key, and so is one whose authority the built-in backends do not
// represent. A key is its own key.
func Key(name string) string {
	if isLocalName(name) {
		return canonicalLocalPath(name)
	}
	reference, err := uriref.Parse(name)
	if err != nil {
		return name
	}
	identity := uriIdentity(reference)
	if identity == "" {
		return name
	}
	return documentKey(identity)
}

// documentKey returns the key of the document that identity names, the
// identity spelling of a reference: a local path loses the separator it keeps
// as a directory, and a URI is its own key.
func documentKey(identity string) string {
	if isLocalName(identity) {
		return canonicalLocalPath(identity)
	}
	return identity
}

// identityBufferBytes is the longest identity that uriIdentity writes without
// an allocation: PATH_MAX of Linux, the longest path a file URI can open.
const identityBufferBytes = 4096

// uriIdentity returns the identity spelling of reference, which has a scheme,
// or the empty string for an authority the built-in backends do not represent
// (I-053 in docs/spec/INTERPRETATIONS.md). It is the one writer of that
// spelling, for a source name and for a reference.
//
// The identity is the XLink-escaped spelling of reference in the normal form
// of RFC 3986 section 6.2.2. The scheme and the host are in lower case, an
// escape is in upper case or, when it spells an unreserved character,
// decoded, and a path that starts with "/" has no dot segments. An authority,
// query or fragment that is empty keeps its delimiter, which can name a
// distinct resource. A file URI whose normal form names a local file has
// that file's path as its identity (localFilePath), so which file a URI
// names is decided from its normal form and never from its spelling.
//
// It costs time and memory in proportion to the bytes of that escaped
// spelling: it writes the identity once, into the buffer it removes the dot
// segments and decodes the local path in, and returns reference's own
// spelling when that is the identity.
func uriIdentity(reference uriref.Reference) string {
	uri := reference.Parts()
	var short [identityBufferBytes]byte
	canonical := short[:0]
	if size := reference.EscapedLen() + len("/."); size > len(short) {
		canonical = make([]byte, 0, size)
	}
	canonical = appendLowerASCII(canonical, uri.Scheme)
	canonical = append(canonical, ':')
	if uri.HasAuthority {
		var representable bool
		canonical = append(canonical, "//"...)
		if canonical, representable = appendCanonicalAuthority(canonical, uri.Authority); !representable {
			return ""
		}
	}
	path := len(canonical)
	canonical = appendCanonicalPath(canonical, uri.Path)
	if local, ok := localFilePath(canonical[:path], canonical[path:], uri); ok {
		return local
	}
	if !uri.HasAuthority && bytes.HasPrefix(canonical[path:], []byte("//")) {
		// RFC 3986 section 3.3: a path cannot begin with "//" when there is
		// no authority.
		canonical = slices.Insert(canonical, path, '/', '.')
	}
	if uri.HasQuery {
		canonical = append(canonical, '?')
		canonical = appendCanonicalComponent(canonical, uri.Query)
	}
	if uri.HasFragment {
		canonical = append(canonical, '#')
		canonical = appendCanonicalComponent(canonical, uri.Fragment)
	}
	if string(canonical) == reference.Raw() {
		return reference.Raw()
	}
	return string(canonical)
}

// appendCanonicalPath appends path in its normal form, except that a path
// without dot segments may begin with "//".
func appendCanonicalPath(dst []byte, path string) []byte {
	start := len(dst)
	dst = appendCanonicalComponent(dst, path)
	if !strings.HasPrefix(path, "/") {
		return dst
	}
	normal, _ := removeURLDotSegments(dst[start:])
	return dst[:start+len(normal)]
}

// localFilePath returns the canonical local path of the file that an
// identity names, and false when it names none. prefix and path are the
// identity in its normal form, up to its path and that path, and uri is the
// reference as spelled. A local file has the scheme file, no host but
// localhost, no query or fragment, not even an empty one, and an absolute
// path in which no escape spells a "/" or a NUL, which separate none of its
// segments (decodedLocalPath). It decodes path in place and returns the path
// uri spells when that is the path.
func localFilePath(prefix, path []byte, uri uriref.Parts) (string, bool) {
	if !namesLocalHost(prefix) || uri.HasQuery || uri.HasFragment || !bytes.HasPrefix(path, []byte("/")) {
		return "", false
	}
	return absoluteLocalPath(path, uri.Path)
}

// namesLocalHost reports whether prefix, the scheme and the authority of an
// identity, is that of a file on this host: no host, or localhost.
func namesLocalHost(prefix []byte) bool {
	switch string(prefix) {
	case "file:", "file://", "file://localhost":
		return true
	}
	return false
}

// absoluteLocalPath returns the canonical local path that path, an absolute
// path in normal form, spells, decoding it in place, and false when it spells
// none (decodedLocalPath). It returns spelled when that is the path.
func absoluteLocalPath(path []byte, spelled string) (string, bool) {
	local, ok := decodedLocalPath(path)
	if !ok {
		return "", false
	}
	name := spelled
	if string(local) != name {
		name = string(local)
	}
	return canonicalLocalReference(name, name).String(), true
}

// decodedLocalPath decodes path, a path in normal form, in place into the
// local path it spells, without the empty segments a local path does not
// have. It reports false for a path that spells no local path: one in which
// an escape spells a "/" or a NUL. It is the one place that refuses a path
// for what an escape spells, so only what the normal form keeps is judged.
func decodedLocalPath(path []byte) ([]byte, bool) {
	if hasEncodedPathSeparator(path) {
		return nil, false
	}
	local := path[:0]
	for i := 0; i < len(path); i++ {
		b := path[i]
		switch {
		case b == '%':
			b = hexValue(path[i+1])<<4 | hexValue(path[i+2])
			i += 2
		case b == '/' && len(local) > 0 && local[len(local)-1] == '/':
			continue
		}
		local = append(local, b)
	}
	return local, true
}

// appendCanonicalAuthority appends authority with its user information
// normalized like any other component and its host in lower case. It reports
// false for what I-053 names: a port that is not decimal digits, and a host
// that holds a colon outside an IP literal or an escape of an ASCII
// character, which XLink escaping also writes for one RFC 2396 excludes.
func appendCanonicalAuthority(dst []byte, authority string) ([]byte, bool) {
	hostport := authority
	if userinfo, rest, found := strings.CutLast(authority, "@"); found {
		dst = appendCanonicalComponent(dst, userinfo)
		dst = append(dst, '@')
		hostport = rest
	}
	host, port := splitPort(hostport)
	if strings.TrimLeft(port, "0123456789") != "" {
		return dst, false
	}
	start := len(dst)
	dst = uriref.AppendEscaped(dst, host)
	if !canonicalizeHost(dst[start:]) {
		return dst, false
	}
	if len(host) < len(hostport) {
		dst = append(dst, ':')
		dst = append(dst, port...)
	}
	return dst, true
}

// splitPort splits hostport at the colon that starts its port. An IP
// literal, which uriref admits only as a bracketed IPv6 address, holds
// colons of its own and ends the host with its bracket.
func splitPort(hostport string) (host, port string) {
	colon := strings.LastIndexByte(hostport, ':')
	if colon < 0 || strings.HasSuffix(hostport, "]") {
		return hostport, ""
	}
	return hostport[:colon], hostport[colon+1:]
}

// canonicalizeHost rewrites host, an XLink-escaped host, in place and reports
// whether the built-in backends represent it.
func canonicalizeHost(host []byte) bool {
	literal := bytes.HasPrefix(host, []byte("["))
	for i := 0; i < len(host); i++ {
		switch b := host[i]; {
		case b == '%':
			if hexValue(host[i+1]) < 8 {
				return false
			}
			host[i+1], host[i+2] = upperHex[hexValue(host[i+1])], upperHex[hexValue(host[i+2])]
			i += 2
		case b == ':' && !literal:
			return false
		default:
			host[i] = lowerASCII(b)
		}
	}
	return true
}

// removeURLDotSegments applies RFC 3986 path resolution to path in place
// without collapsing empty segments, which remain identity-significant for
// hierarchical URIs. It also returns how many parent segments had no segment
// to remove, which RFC 3986 drops. It costs time in proportion to the bytes
// of path, not to its segments, and no memory: it holds the segments that
// remain as the text they spell at the start of path, joined by "/", so
// removing the last of them truncates that text at its last "/".
func removeURLDotSegments(path []byte) (kept []byte, above int) {
	first := uriref.IndexDotSegment(path)
	if first < 0 {
		return path, 0
	}
	segments := 0
	kept = path[:0]
	if first > 0 {
		// The segments before the first dot segment stay where they are.
		kept = path[:first-1]
		segments = bytes.Count(kept, []byte("/")) + 1
	}
	endsInDotSegment := false
	for start := first; start <= len(path); {
		end := len(path)
		if next := bytes.IndexByte(path[start:], '/'); next >= 0 {
			end = start + next
		}
		segment := path[start:end]
		start = end + 1
		endsInDotSegment = string(segment) == "." || string(segment) == ".."
		switch {
		case string(segment) == ".":
		case string(segment) != "..":
			kept = appendURLSegment(kept, segments, segment)
			segments++
		case segments > 1 || len(kept) > 0:
			kept = kept[:max(bytes.LastIndexByte(kept, '/'), 0)]
			segments--
		default:
			above++
		}
	}
	if endsInDotSegment {
		kept = appendURLSegment(kept, segments, nil)
	}
	return kept, above
}

// appendURLSegment appends segment, which may be a later part of the array
// kept is in: the text kept holds is shorter than the text read before
// segment.
func appendURLSegment(kept []byte, segments int, segment []byte) []byte {
	if segments > 0 {
		kept = append(kept, '/')
	}
	return append(kept, segment...)
}

// appendCanonicalComponent appends component, a part of a Reference, as XLink
// escaping spells it, with each escape in upper case or, when it spells an
// unreserved character, decoded.
func appendCanonicalComponent(dst []byte, component string) []byte {
	start := len(dst)
	dst = uriref.AppendEscaped(dst, component)
	return dst[:start+len(canonicalEscapes(dst[start:]))]
}

// canonicalEscapes rewrites escaped, XLink-escaped text, in place with each
// escape in upper case or, when it spells an unreserved character, decoded.
func canonicalEscapes(escaped []byte) []byte {
	if bytes.IndexByte(escaped, '%') < 0 {
		return escaped
	}
	canonical := escaped[:0]
	for i := 0; i < len(escaped); i++ {
		if escaped[i] != '%' {
			canonical = append(canonical, escaped[i])
			continue
		}
		value := hexValue(escaped[i+1])<<4 | hexValue(escaped[i+2])
		i += 2
		if isURIUnreserved(value) {
			canonical = append(canonical, value)
			continue
		}
		canonical = append(canonical, '%', upperHex[value>>4], upperHex[value&0xf])
	}
	return canonical
}

const upperHex = "0123456789ABCDEF"

// hexValue returns the value of b, a hexadecimal digit of an escape that
// uriref validated.
func hexValue(b byte) byte {
	switch {
	case b <= '9':
		return b - '0'
	case b <= 'F':
		return b - 'A' + 10
	default:
		return b - 'a' + 10
	}
}

func isURIUnreserved(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' ||
		b >= '0' && b <= '9' || b == '-' || b == '.' || b == '_' || b == '~'
}

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func appendLowerASCII(dst []byte, text string) []byte {
	for i := range len(text) {
		dst = append(dst, lowerASCII(text[i]))
	}
	return dst
}

// hasEncodedPathSeparator reports whether path, a part of a Reference, spells
// a "/" or a NUL that separates none of its segments: as an escape or, for a
// NUL, as itself.
func hasEncodedPathSeparator(path []byte) bool {
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case 0:
			return true
		case '%':
			if value := hexValue(path[i+1])<<4 | hexValue(path[i+2]); value == '/' || value == 0 {
				return true
			}
			i += 2
		}
	}
	return false
}
