// Package source defines internal schema source and resolver primitives.
//
// Source names are identities, not schema-provided URI syntax. Local names
// (absolute paths and scheme-less names) are handled as paths and never parsed
// as uriref.Reference values, so '#' and '?' in a file name are not
// reinterpreted. A scheme-bearing name serves as a URI base only when it parses
// as a reference; otherwise it remains an opaque identity.
package source

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

// Source identifies a schema document passed to compilation.
type Source struct {
	open    func() (io.ReadCloser, error)
	context resolutionContext
	name    string
	data    []byte
	digest  [sha256.Size]byte
	kind    sourceKind
}

type sourceKind uint8

const (
	sourceInvalid sourceKind = iota
	sourceBytes
	sourceOpener
	sourceFile
)

type resolutionContext struct {
	resolver          *resolverOwner
	localFileFallback bool
}

// ReferenceBase keeps the spelling presented to a custom resolver separate
// from the base that the built-in identity and file backends can represent.
// Applying xml:base may preserve a valid resolver base while making built-in
// fallback unavailable. The resolver spelling is empty when an xml:base could
// not be composed with the base in scope.
type ReferenceBase struct {
	fallback fallbackBase
	resolver resolverBase
}

// fallbackBase is the base the built-in backends compose a reference with: a
// local name or the identity of a URI, and none when text is empty.
//
// Beside a local file an xml:base can leave a base that is no local file: it
// holds a query, or an escape in the normal form of its path spells a "/" or
// a NUL. Beside the file URI of that file such a base stays a URI, and here
// it is held as that URI has it: text is a local name and, from local on,
// the rest of the base, which is the escaped path it has under the directory
// of that name, in normal form with its empty segments, and a "?" for a
// query. The rest has no path when the name is the whole path of the base.
// Such a base is the document of no reference and the base of every
// reference with a path, which replaces its last segment and its query.
type fallbackBase struct {
	text  string
	local int
}

func namedFallbackBase(name string) fallbackBase {
	return fallbackBase{text: name, local: len(name)}
}

func (b fallbackBase) name() string { return b.text[:b.local] }

func (b fallbackBase) rest() string { return b.text[b.local:] }

// restDirectory returns the rest of b through its last "/": the path a
// reference with a path keeps of it.
func (b fallbackBase) restDirectory() string {
	rest := b.rest()
	return rest[:strings.LastIndexByte(rest, '/')+1]
}

// document returns the name of the document that b is, or the empty string
// when it is none.
func (b fallbackBase) document() string {
	if b.local < len(b.text) {
		return ""
	}
	return b.text
}

type resolverBaseKind uint8

const (
	resolverBaseNone resolverBaseKind = iota
	resolverBaseURI
	resolverBaseLocal
)

// resolverBase is the base a custom resolver receives. A local base starts
// with a local path of path bytes, which a query can follow.
type resolverBase struct {
	value string
	path  int
	kind  resolverBaseKind
}

func (b resolverBase) localPath() string { return b.value[:b.path] }

type resolverQuery struct {
	value   string
	present bool
}

// ReferenceBase returns the base that references in the document of s resolve
// against before any xml:base is applied. The source name is preserved exactly
// for custom resolver callbacks until an xml:base value is applied.
func (s Source) ReferenceBase() ReferenceBase {
	return ReferenceBase{
		resolver: newResolverBase(s.name),
		fallback: namedFallbackBase(s.name),
	}
}

func newResolverBase(value string) resolverBase {
	if value == "" {
		return resolverBase{}
	}
	if isLocalName(value) {
		return localResolverBase(localPathText{path: value}, resolverQuery{})
	}
	return resolverBase{value: value, kind: resolverBaseURI}
}

// CompositionBytes returns the bytes that composing reference with b reads:
// the base and the reference in the spelling a custom resolver receives, and
// again in the spelling the built-in backends compose, which XLink escaping
// lengthens: the reference and the base they compose it with (builtinBase).
func (b ReferenceBase) CompositionBytes(reference uriref.Reference) uint64 {
	resolverBytes := uint64(len(b.resolver.value)) + uint64(len(reference.Raw()))
	return resolverBytes + builtinBaseBytes(b.builtinBase(reference.Parts())) + escapedBytes(reference)
}

// builtinBase returns the base the built-in backends compose reference with,
// which is none for a reference with a scheme: it stands alone. It is the one
// decision of which base text a composition reads, for the composition and
// for its charge.
func (b ReferenceBase) builtinBase(reference uriref.Parts) fallbackBase {
	if reference.HasScheme {
		return fallbackBase{}
	}
	return b.fallback
}

func escapedBytes(reference uriref.Reference) uint64 {
	return uint64(reference.EscapedLen()) //nolint:gosec // A length is never negative.
}

func builtinBaseBytes(builtinBase fallbackBase) uint64 {
	if isLocalName(builtinBase.name()) {
		return uint64(len(builtinBase.text))
	}
	base, err := uriref.Parse(builtinBase.text)
	if err != nil {
		// Nothing composes with a name that is no URI reference.
		return uint64(len(builtinBase.text))
	}
	return escapedBytes(base)
}

// WithXMLBase applies one xml:base value. Syntactically valid URI forms that
// cannot be represented by the built-in local backend remain available to a
// custom resolver without becoming document identities themselves.
// WithXMLBase fails only when uriref breaks its Resolve contract; the error is
// internal.invariant.
func (b ReferenceBase) WithXMLBase(reference uriref.Reference) (ReferenceBase, error) {
	reference = reference.WithoutFragment()
	if reference.Raw() == "" {
		return b.withoutFragment(), nil
	}
	resolver, err := resolveResolverBase(b, reference)
	if err != nil {
		return ReferenceBase{}, err
	}
	fallback, err := resolveFallbackBase(b, reference, resolveLocalBase)
	if err != nil {
		return ReferenceBase{}, err
	}
	return (ReferenceBase{resolver: resolver, fallback: fallback}).withoutFragment(), nil
}

func (b ReferenceBase) withoutFragment() ReferenceBase {
	if b.resolver.kind == resolverBaseURI {
		b.resolver = uriResolverBaseValue(withoutFragment(b.resolver.value))
	}
	b.fallback = fallbackWithoutFragment(b.fallback)
	return b
}

func fallbackWithoutFragment(fallback fallbackBase) fallbackBase {
	if fallback.text != "" && !isLocalName(fallback.name()) {
		return namedFallbackBase(withoutFragment(fallback.text))
	}
	return fallback
}

// builtinTarget returns the key of the document that location, a reference
// without a fragment, names to the built-in backends under b, or the empty
// string when they cannot represent it. The custom-resolver spelling of b is
// not composed.
func (b ReferenceBase) builtinTarget(location uriref.Reference) (string, error) {
	if location.Raw() == "" {
		document := fallbackWithoutFragment(b.builtinBase(location.Parts())).document()
		if document == "" {
			return "", nil
		}
		return Key(document), nil
	}
	target, err := resolveFallbackBase(b, location, resolveLocalDocument)
	if err != nil || target.document() == "" {
		return "", err
	}
	return documentKey(target.document()), nil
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

// resolveFallbackBase receives a nonempty, fragmentless admitted reference
// and returns what the built-in backends make of it under base. Beside a
// local file that is the result of beside: resolveLocalBase for an xml:base,
// resolveLocalDocument for a location. URI-base composition belongs to
// uriref. It rejects nothing of its own: the empty result means the reference
// is unavailable to the built-in backends.
func resolveFallbackBase(base ReferenceBase, reference uriref.Reference, beside func(fallbackBase, uriref.Reference) fallbackBase) (fallbackBase, error) {
	parts := reference.Parts()
	if parts.HasScheme {
		return namedFallbackBase(uriIdentity(reference)), nil
	}
	builtinBase := base.builtinBase(parts)
	switch {
	case builtinBase.text == "":
		return fallbackBase{}, nil
	case isLocalName(builtinBase.name()):
		return beside(builtinBase, reference), nil
	}
	baseReference, err := uriref.Parse(builtinBase.text)
	if err != nil {
		return fallbackBase{}, nil //nolint:nilerr // Arbitrary source names are identities, not schema-provided URI syntax.
	}
	resolved, err := uriref.Resolve(baseReference, reference)
	if errors.Is(err, uriref.ErrOpaqueBase) {
		return fallbackBase{}, nil
	}
	if err != nil {
		return fallbackBase{}, uriResolveInvariant(err)
	}
	return namedFallbackBase(uriIdentity(resolved)), nil
}

func uriResolveInvariant(err error) error {
	return xsderrors.InternalInvariant("uriref.Resolve rejected admitted references", err)
}

func withoutFragment(uri string) string {
	if withoutFragment, _, present := strings.Cut(uri, "#"); present {
		return withoutFragment
	}
	return uri
}

type resolverOwner struct {
	resolve Resolver
}

// Resolver resolves schema include/import locations during compilation.
type Resolver func(base, location string) (Source, error)

// File returns a file schema source and resolves local schemaLocation refs.
// The source is named by its Key: Key(s.Name()) is s.Name(), so two File
// sources with one key have one name and open one file.
func File(file string) Source {
	file = filepath.Clean(file)
	absolute, absoluteErr := filepath.Abs(file)
	if absoluteErr == nil {
		file = absolute
	}
	return Source{
		name: file,
		kind: sourceFile,
		open: func() (io.ReadCloser, error) {
			if absoluteErr != nil {
				return nil, absoluteErr
			}
			reader, err := os.Open(file)
			if err != nil {
				return nil, err
			}
			return reader, nil
		},
		context: resolutionContext{localFileFallback: true},
	}
}

// Bytes returns an in-memory schema source.
func Bytes(name string, data []byte) Source {
	if data == nil {
		data = []byte{}
	}
	data = bytes.Clone(data)
	return Source{name: name, data: data, digest: sha256.Sum256(data), kind: sourceBytes}
}

// Opener returns a schema source backed by an opener.
func Opener(name string, open func() (io.ReadCloser, error)) Source {
	return Source{name: name, open: open, kind: sourceOpener}
}

// WithResolver returns s with r used for schema include/import resolution. A
// nil r removes the custom resolver and keeps the built-in backends of s.
func (s Source) WithResolver(r Resolver) Source {
	s.context.resolver = nil
	if r != nil {
		s.context.resolver = &resolverOwner{resolve: r}
	}
	return s
}

// Name returns the source name.
func (s Source) Name() string {
	return s.name
}

// SameResolutionContext reports whether s and other resolve descendants with
// the same resolver owner and built-in backend capabilities.
func (s Source) SameResolutionContext(other Source) bool {
	return s.context == other.context
}

// Resolution is the result of resolving one schema reference. It contains a
// source when a backend supplied the referenced document, only a target when a
// generic document identity is representable, and neither when the valid
// reference is unavailable to the configured backends.
type Resolution struct {
	target   string
	source   Source
	supplied bool
}

// Source returns the resolved source and whether a backend supplied it.
func (r Resolution) Source() (Source, bool) {
	return r.source, r.supplied
}

// Target returns the singular referenced document identity, when one is
// representable independently of a backend.
func (r Resolution) Target() string {
	return r.target
}

// ResolveFrom resolves location from a base whose custom-resolver spelling and
// built-in fallback capability have been tracked independently.
//
// A custom resolver is consulted for every location. It receives the raw
// whitespace-normalized location and the raw composed base even when the local
// backend cannot represent them; the base is empty when an xml:base in scope
// could not be composed. A custom resolver failure stops resolution unless it
// is exclusively not-found, in which case the built-in backends are tried. A
// reference those backends cannot represent yields an empty Resolution, an
// unavailable optional hint rather than an error.
//
// ResolverFailure tells the two origins of the error apart: a failure of the
// custom resolver, or internal.invariant when uriref breaks its Resolve
// contract.
func (s Source) ResolveFrom(base ReferenceBase, location uriref.Reference) (Resolution, error) {
	resolved, err := s.resolveWithCustomResolver(base, location)
	if err != nil {
		return Resolution{}, err
	}
	if resolved.supplied {
		return resolved, nil
	}
	return s.resolveWithBuiltins(base, location)
}

func (s Source) resolveWithCustomResolver(base ReferenceBase, location uriref.Reference) (Resolution, error) {
	if s.context.resolver == nil {
		return Resolution{}, nil
	}
	resolved, err := s.context.resolver.resolve(base.resolver.value, location.Raw())
	if err != nil {
		if errorIsOnly(err, xsderrors.ErrSchemaNotFound) {
			return Resolution{}, nil
		}
		return Resolution{}, &resolverError{cause: err}
	}
	if resolved.name == "" {
		return Resolution{}, &resolverError{cause: errors.New("schema resolver returned a source without a name")}
	}
	resolved.context.resolver = s.context.resolver
	return Resolution{source: resolved, target: Key(resolved.name), supplied: true}, nil
}

// resolverError marks a failure of the custom resolver: the error it
// returned, or its answer of a source without a name. Only
// resolveWithCustomResolver builds one, so nothing a resolver returns can pass
// for another failure of ResolveFrom, whatever its chain holds.
type resolverError struct{ cause error }

func (e *resolverError) Error() string { return e.cause.Error() }
func (e *resolverError) Unwrap() error { return e.cause }

// ResolverFailure returns the failure of the custom resolver that err, an
// error of ResolveFrom, reports, and nil for every other error. Only err
// itself is tested, never an error it wraps.
func ResolverFailure(err error) error {
	failure, ok := err.(*resolverError) //nolint:errorlint // origin boundary: the chain below is the resolver's.
	if !ok {
		return nil
	}
	return failure.cause
}

func (s Source) resolveWithBuiltins(base ReferenceBase, location uriref.Reference) (Resolution, error) {
	if location.HasFragment() {
		return Resolution{}, nil
	}
	target, err := base.builtinTarget(location)
	if err != nil {
		return Resolution{}, err
	}
	if s.context.localFileFallback && target != "" && isLocalName(target) {
		resolved := File(target)
		resolved.context.resolver = s.context.resolver
		return Resolution{source: resolved, target: Key(resolved.name), supplied: true}, nil
	}
	return Resolution{target: target}, nil
}

// ReadResult reports a bounded source acquisition. Bytes and Digest describe
// the raw source bytes consumed, including a first byte beyond maxBytes when
// a streamed source exceeds the limit, the only case in which Bytes exceeds
// maxBytes. An in-memory source longer than
// maxBytes is refused unread: LimitExceeded is set and Bytes is zero.
// Together Bytes and Digest are the content identity callers
// compare across reopenings; equality relies on SHA-256 collision resistance,
// not an exact byte comparison. Err holds only what the source's opener,
// reader and closer returned; crossing maxBytes sets LimitExceeded and is not
// an error of the source.
type ReadResult struct {
	Err           error
	Bytes         int64
	Digest        [32]byte
	LimitExceeded bool
	// OpenNotFound reports an exclusively not-found opener error.
	OpenNotFound bool
}

// SharesContent reports whether s and other are in-memory sources over the
// same bytes, as a source and a copy of it are. It proves equal content
// without reading it. Non-empty sources built by separate Bytes calls share
// nothing, even when built from equal data.
func (s Source) SharesContent(other Source) bool {
	if s.kind != sourceBytes || other.kind != sourceBytes || len(s.data) != len(other.data) {
		return false
	}
	return len(s.data) == 0 || &s.data[0] == &other.data[0]
}

// ContentFixedByName reports whether the source's content is determined by its
// name alone for the duration of one compilation. It is true only for built-in
// File sources: two of them with the same name open the same file, and File
// names each by its Key, so content read through one need not be reread
// through another with that key. It is false for Bytes
// sources (SharesContent is their proof) and for Opener sources, whose
// content is whatever the opener returns. The resolution context is
// irrelevant: WithResolver does not change what a File source opens.
func (s Source) ContentFixedByName() bool { return s.kind == sourceFile }

// OpenInput opens s for bounded streaming. A non-nil Input owns the opened
// source until Finish or Discard is called. The returned result is non-zero only when
// opening or source admission fails before an Input can be returned. maxBytes
// is a normalized limit and is never negative.
func (s Source) OpenInput(maxBytes int64) (*Input, ReadResult) {
	switch s.kind {
	case sourceBytes:
		if int64(len(s.data)) > maxBytes {
			return nil, ReadResult{LimitExceeded: true}
		}
		return newBytesInput(s.data, s.digest, maxBytes), ReadResult{}
	case sourceOpener, sourceFile:
		if s.open == nil {
			return nil, ReadResult{
				Err: xsderrors.New(xsderrors.CodeSchemaRead, "schema source opener is nil", nil),
			}
		}
		return s.openSourceInput(maxBytes)
	case sourceInvalid:
	}
	return nil, ReadResult{
		Err: xsderrors.New(xsderrors.CodeSchemaRead, "schema source is invalid", nil),
	}
}

func (s Source) openSourceInput(maxBytes int64) (*Input, ReadResult) {
	r, err := s.open()
	if err != nil {
		// An opener error makes the reader meaningless; the opener owns any
		// resource it acquired before failing.
		return nil, ReadResult{Err: err, OpenNotFound: errorIsOnly(err, os.ErrNotExist)}
	}
	if r == nil {
		return nil, ReadResult{
			Err: xsderrors.New(xsderrors.CodeSchemaRead, "schema opener returned a nil reader", nil),
		}
	}
	return newInput(r, maxBytes), ReadResult{}
}

const maxConsecutiveEmptySchemaReads = 100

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

func resolveResolverBase(base ReferenceBase, reference uriref.Reference) (resolverBase, error) {
	if base.resolver.kind != resolverBaseNone {
		return resolveComposableResolverBase(base.resolver, reference)
	}
	if reference.Parts().HasScheme {
		return uriResolverBase(reference), nil
	}
	return resolverBase{}, nil
}

func resolveComposableResolverBase(base resolverBase, reference uriref.Reference) (resolverBase, error) {
	if base.kind == resolverBaseLocal {
		return resolveLocalResolverBase(base, reference), nil
	}
	baseReference, err := uriref.Parse(base.value)
	if err != nil {
		if reference.Parts().HasScheme {
			return uriResolverBase(reference), nil
		}
		return resolverBase{}, nil
	}
	resolved, err := uriref.Resolve(baseReference, reference)
	if errors.Is(err, uriref.ErrOpaqueBase) {
		return resolverBase{}, nil
	}
	if err != nil {
		return resolverBase{}, uriResolveInvariant(err)
	}
	return uriResolverBase(resolved), nil
}

func uriResolverBase(reference uriref.Reference) resolverBase {
	return uriResolverBaseValue(reference.Raw())
}

func uriResolverBaseValue(value string) resolverBase {
	if value == "" {
		return resolverBase{}
	}
	return resolverBase{value: value, kind: resolverBaseURI}
}

func resolveLocalResolverBase(base resolverBase, reference uriref.Reference) resolverBase {
	parts := reference.Parts()
	if parts.HasScheme || parts.HasAuthority {
		return uriResolverBase(reference)
	}
	query := resolverQuery{value: parts.Query, present: parts.HasQuery}
	if parts.Path == "" {
		return localResolverBase(localPathText{path: base.localPath()}, query)
	}
	dir := base.localPath()
	if !localPathNamesDirectory(dir) {
		dir = localDirectory(dir)
	}
	return localResolverBase(localReferenceUnder(dir, parts.Path), query)
}

func localResolverBase(path localPathText, query resolverQuery) resolverBase {
	mark := ""
	if query.present {
		mark = "?"
	}
	value := path.followedBy(mark, query.value)
	if value == "" {
		return resolverBase{}
	}
	return resolverBase{
		value: value, path: path.len(), kind: resolverBaseLocal,
	}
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

// namesLocalHost reports whether prefix, the scheme and the authority of an
// identity, is that of a file on this host: no host, or localhost.
func namesLocalHost(prefix []byte) bool {
	switch string(prefix) {
	case "file:", "file://", "file://localhost":
		return true
	}
	return false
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
	return canonicalJoinedReference(name, 0).String(), true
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

func errorIsOnly(err, target error) bool {
	if err == nil {
		return false
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		return errorsAreOnly(joined.Unwrap(), target)
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		if cause := wrapped.Unwrap(); cause != nil {
			return errorIsOnly(cause, target)
		}
	}
	return errors.Is(err, target)
}

func errorsAreOnly(causes []error, target error) bool {
	if len(causes) == 0 {
		return false
	}
	for _, cause := range causes {
		if !errorIsOnly(cause, target) {
			return false
		}
	}
	return true
}
