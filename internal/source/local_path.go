package source

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/jacoelho/xsd/internal/uriref"
)

// resolveLocalDocument returns the local file that location, which has no
// scheme, names beside base, or none: a query, another host, or an escaped
// "/" or NUL that its normal form keeps names no local file.
func resolveLocalDocument(base fallbackBase, location uriref.Reference) fallbackBase {
	if location.Parts().HasQuery {
		return fallbackBase{}
	}
	var short [identityBufferBytes]byte
	normal, ok := normalLocalReference(&short, base, location)
	if !ok {
		return fallbackBase{}
	}
	local, ok := normal.localPath(base, location)
	if !ok {
		return fallbackBase{}
	}
	return namedFallbackBase(local)
}

// resolveLocalBase returns the base that xmlBase, which has no scheme, leaves
// beside base, or none when it names another host or no path of this one.
// Its path goes through the normal form of a location whether or not a query
// follows it, and what is no local file stays a base (fallbackBase). Without
// a path it changes only the query of base.
func resolveLocalBase(base fallbackBase, xmlBase uriref.Reference) fallbackBase {
	ref := xmlBase.Parts()
	query := ""
	if ref.HasQuery {
		query = "?"
	}
	if ref.Path == "" && !ref.HasAuthority {
		if base.rest() != "" {
			return base
		}
		return fallbackBase{text: base.name() + query, local: len(base.name())}
	}
	var short [identityBufferBytes]byte
	normal, ok := normalLocalReference(&short, base, xmlBase)
	if !ok {
		return fallbackBase{}
	}
	if query == "" {
		if local, ok := normal.localPath(base, xmlBase); ok {
			return namedFallbackBase(local)
		}
	}
	return normal.unspelledBase(base, query)
}

// localNormalForm is a reference without a scheme beside a base beside a
// local file, as the file URI it is there: path is the path of that URI in
// normal form, under the root of this host when absolute is set and else
// under the directory above levels over the directory of the base. Beside a
// local file a reference names what it names beside the file URI of the
// base, so this form decides what it names and its spelling never does.
type localNormalForm struct {
	path     []byte
	above    int
	absolute bool
}

// normalLocalReference writes the normal form of reference beside base into
// short, or into a buffer it allocates when the escaped text is longer, and
// reports false when the reference names no path of this host. With an
// authority or an absolute path a reference is the file URI it spells. A
// relative path is judged as the path uriref composes and uriIdentity
// normalizes: it follows the rest of base, the dot segments it spells are
// removed, then the ones its escapes spell.
func normalLocalReference(short *[identityBufferBytes]byte, base fallbackBase, reference uriref.Reference) (localNormalForm, bool) {
	ref := reference.Parts()
	under := base.restDirectory()
	canonical := short[:0]
	if size := reference.EscapedLen() + len("file:/") + len(under); size > len(short) {
		canonical = make([]byte, 0, size)
	}
	if ref.HasAuthority || strings.HasPrefix(ref.Path, "/") {
		path, local := appendLocalHostPath(canonical, ref)
		return localNormalForm{path: path, absolute: true}, local
	}
	canonical = append(canonical, '/')
	canonical = append(canonical, under...)
	composed, above := removeURLDotSegments(uriref.AppendEscaped(canonical, ref.Path))
	normal, more := removeURLDotSegments(canonicalEscapes(composed))
	return localNormalForm{path: normal, above: above + more}, true
}

// appendLocalHostPath appends the normal form of the file URI that ref, the
// parts of a reference with an authority or an absolute path, spells, and
// returns its path. It reports false unless that is an absolute path of this
// host.
func appendLocalHostPath(canonical []byte, ref uriref.Parts) ([]byte, bool) {
	canonical = append(canonical, "file:"...)
	if ref.HasAuthority {
		var representable bool
		canonical = append(canonical, "//"...)
		if canonical, representable = appendCanonicalAuthority(canonical, ref.Authority); !representable {
			return nil, false
		}
	}
	path := len(canonical)
	canonical = appendCanonicalPath(canonical, ref.Path)
	return canonical[path:], namesLocalHost(canonical[:path]) && bytes.HasPrefix(canonical[path:], []byte("/"))
}

// localPath returns the canonical local path that n, the normal form of
// reference beside base, names, decoding its path in place, and false when
// it names none (decodedLocalPath), which leaves the path as it is. Only the
// directory of the local name of base stays a local path, which a parent
// segment that leaves the reference and the rest of base climbs.
func (n localNormalForm) localPath(base fallbackBase, reference uriref.Reference) (string, bool) {
	spelled := reference.Parts().Path
	if n.absolute {
		return absoluteLocalPath(n.path, spelled)
	}
	local, ok := decodedLocalPath(n.path)
	if !ok {
		return "", false
	}
	return localReferenceAbove(localDirectory(base.name()), n.above, local[len("/"):], spelled).String(), true
}

// unspelledBase returns the base that n, a normal form beside base, is when
// no local name spells it (fallbackBase), which holds a query when query is
// "?".
func (n localNormalForm) unspelledBase(base fallbackBase, query string) fallbackBase {
	name := localPathText{path: localDirectory(base.name())}
	switch {
	case n.absolute:
		name = canonicalJoinedReference("/", 0)
	case n.above > 0:
		name = localReferenceAbove(name.path, n.above, nil, "")
	}
	rest := n.path[len("/"):]
	var text strings.Builder
	text.Grow(name.len() + len(rest) + len(query))
	text.WriteString(name.prefix)
	text.WriteString(name.path)
	text.WriteString(name.directory)
	text.Write(rest)
	text.WriteString(query)
	return fallbackBase{text: text.String(), local: name.len()}
}

// localReferenceAbove returns the canonical local path that path, a decoded
// relative path in normal form, names under the directory above levels over
// dir. It writes that path once, behind the text directoryAbove keeps of dir
// (joinedLocalPath), and not at all where nothing is kept and the start of
// spelled, the reference path, spells the parent segments and path.
func localReferenceAbove(dir string, above int, path []byte, spelled string) localPathText {
	kept, parents := directoryAbove(dir, above)
	if parents == 0 && len(path) == 0 {
		if kept == "" {
			kept = "."
		}
		return canonicalLocalReference(kept, ".")
	}
	levels := parents * len("../")
	if normal := levels + len(path); kept == "" && len(spelled) >= normal && spellsParentSegments(spelled[:levels]) && spelled[levels:normal] == string(path) {
		return canonicalJoinedReference(spelled[:normal], 0)
	}
	return canonicalJoinedReference(joinedLocalPath(kept, levels, path))
}

// joinedLocalPath returns, in one write, the text of path behind kept and
// levels bytes of parent segments, and where what follows kept starts in it.
// A path that needs the marker of a local name is written behind it, and so
// not written again to get it.
func joinedLocalPath(kept string, levels int, path []byte) (joined string, start int) {
	marker := ""
	if kept != "" && readsAsURI(kept) || kept == "" && levels == 0 && uriref.HasScheme(path) {
		marker = localNameMarker
	}
	separator := separatorAfter(kept)
	start = len(marker) + len(kept) + len(separator)
	var text strings.Builder
	text.Grow(start + levels + len(path))
	text.WriteString(marker)
	text.WriteString(kept)
	text.WriteString(separator)
	for i := range levels {
		text.WriteByte("../"[i%len("../")])
	}
	text.Write(path)
	return text.String(), start
}

// directoryAbove returns the directory above levels over dir, which is empty
// or ends in a separator, as the path cleaner names it: the clean path kept
// of dir, empty for the directory a relative path starts from, and the
// parent segments that follow it, which only a relative path has where it
// has no segment left to remove. It cleans dir alone, without the marker of a
// local name, which the cleaner would copy dir to remove, and climbs by its
// separators, so a level costs no write.
func directoryAbove(dir string, above int) (kept string, parents int) {
	if dir == "" {
		return "", above
	}
	clean := filepath.Clean(dir[localNameMarkerBytes(dir):])
	if clean == "." {
		return "", above
	}
	root := 0
	if os.IsPathSeparator(clean[0]) {
		root = 1
	}
	end := len(clean)
	for ; above > 0 && end > root; above-- {
		start := len(localDirectory(clean[:end]))
		if clean[start:end] == ".." {
			break
		}
		end = max(start-1, root)
	}
	if root > 0 {
		above = 0
	}
	return clean[:end], above
}

// spellsParentSegments reports whether text is parent segments and nothing
// else.
func spellsParentSegments(text string) bool {
	for i := range len(text) {
		if text[i] != "../"[i%len("../")] {
			return false
		}
	}
	return true
}

// localDirectory returns the text of name through its last separator, which
// is empty when name holds no directory.
func localDirectory(name string) string {
	end := len(name)
	for end > 0 && !os.IsPathSeparator(name[end-1]) {
		end--
	}
	return name[:end]
}

// localReferenceUnder returns the canonical local path that ref, a
// slash-separated path that is not empty, names under dir as it is spelled.
// An absolute ref names itself.
//
// It joins into one string, which filepath.Clean copies only when it changes
// it, so with what the caller writes of the result it allocates at most four
// times the bytes of dir and ref, and once when they are clean.
func localReferenceUnder(dir, ref string) localPathText {
	if dir == "" || filepath.IsAbs(filepath.FromSlash(ref)) {
		return canonicalJoinedReference(ref, 0)
	}
	separator := separatorAfter(dir)
	return canonicalJoinedReference(dir+separator+ref, len(dir)+len(separator))
}

// separatorAfter returns the separator that joins a path to dir, which is
// none when dir is empty or ends in one.
func separatorAfter(dir string) string {
	if dir == "" || os.IsPathSeparator(dir[len(dir)-1]) {
		return ""
	}
	return string(filepath.Separator)
}

// canonicalJoinedReference canonicalizes joined, a slash-separated path whose
// text from start is the reference that names it.
func canonicalJoinedReference(joined string, start int) localPathText {
	joined = filepath.FromSlash(joined)
	return canonicalLocalReference(joined, joined[start:])
}

// localPathText is a local path as the texts that spell it in order. They
// stay apart until the path is written, so what follows the path is written
// with it, once.
type localPathText struct {
	prefix, path, directory string
}

func (t localPathText) len() int { return len(t.prefix) + len(t.path) + len(t.directory) }

func (t localPathText) String() string { return t.followedBy("", "") }

// followedBy returns the path and the two texts after it. It copies nothing
// when one text of them all is not empty.
func (t localPathText) followedBy(first, second string) string {
	return t.prefix + t.path + t.directory + first + second
}

func canonicalLocalPath(name string) string {
	canonical, _ := canonicalLocalName(name)
	return canonical.String()
}

// localNameMarker is the dot segment that keeps a relative path whose first
// segment reads as a scheme a local name.
const localNameMarker = "." + string(filepath.Separator)

// readsAsURI reports whether cleaned, a clean local path, needs the marker of
// a local name: it is relative and its first segment reads as a scheme.
func readsAsURI(cleaned string) bool {
	return !filepath.IsAbs(cleaned) && uriref.HasScheme(filepath.ToSlash(cleaned))
}

// localNameMarkerBytes returns the length of the marker name starts with, and
// zero unless a relative path follows it: that path names what name names.
func localNameMarkerBytes(name string) int {
	rest, marked := strings.CutPrefix(name, localNameMarker)
	if !marked || rest == "" || os.IsPathSeparator(rest[0]) || filepath.IsAbs(rest) {
		return 0
	}
	return len(localNameMarker)
}

// canonicalLocalName returns the canonical local path of name, its clean path
// behind the marker of a local name when it would read as a URI, and where
// that path ends in name: zero when name does not spell it.
//
// A canonical path is canonicalized again without a write. The path cleaner
// reads name without its marker, which it would copy name to remove, and the
// result is the text of name where name spells it, the marker included.
func canonicalLocalName(name string) (canonical localPathText, end int) {
	start := localNameMarkerBytes(name)
	canonical.path = filepath.Clean(name[start:])
	if spelled := start + len(canonical.path); spelled <= len(name) && name[start:spelled] == canonical.path {
		end = spelled
	}
	if readsAsURI(canonical.path) {
		if start > 0 && end > 0 {
			canonical.path = name[:end]
		} else {
			canonical.prefix = localNameMarker
		}
	}
	return canonical, end
}

// canonicalLocalReference canonicalizes name, the path a reference spelled
// spelling resolved to (canonicalLocalName). A spelling that names a
// directory keeps a trailing separator, which filepath.Clean removes, so a
// later relative reference resolves inside it. It copies nothing to keep a
// separator that follows the canonical path in name, and leaves what it adds
// to that path to the one write of its caller.
func canonicalLocalReference(name, spelling string) localPathText {
	canonical, end := canonicalLocalName(name)
	if !localPathNamesDirectory(spelling) || os.IsPathSeparator(canonical.path[len(canonical.path)-1]) {
		return canonical
	}
	if 0 < end && end < len(name) && os.IsPathSeparator(name[end]) {
		canonical.path = name[end-len(canonical.path) : end+1]
	} else {
		canonical.directory = string(filepath.Separator)
	}
	return canonical
}

// localPathNamesDirectory reports whether name is spelled as a directory: it
// ends in a separator or its last segment is "." or "..".
func localPathNamesDirectory(name string) bool {
	if name == "" {
		return false
	}
	if os.IsPathSeparator(name[len(name)-1]) {
		return true
	}
	start := len(name)
	for start > 0 && !os.IsPathSeparator(name[start-1]) {
		start--
	}
	last := name[start:]
	return last == "." || last == ".."
}

func isLocalName(name string) bool {
	return filepath.IsAbs(name) || !uriref.HasScheme(name)
}
