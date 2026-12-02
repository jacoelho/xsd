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
	"net/url"
	"os"
	"path/filepath"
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
	fallback string
	resolver resolverBase
}

type resolverBaseKind uint8

const (
	resolverBaseNone resolverBaseKind = iota
	resolverBaseURI
	resolverBaseLocal
)

type resolverBase struct {
	value     string
	localPath string
	kind      resolverBaseKind
}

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
		fallback: s.name,
	}
}

func newResolverBase(value string) resolverBase {
	if value == "" {
		return resolverBase{}
	}
	if isLocalName(value) {
		return localResolverBase(value, resolverQuery{})
	}
	return resolverBase{value: value, kind: resolverBaseURI}
}

// TextBytes returns the bytes a composition against b reads: its
// custom-resolver spelling and its built-in fallback spelling.
func (b ReferenceBase) TextBytes() uint64 {
	return uint64(len(b.resolver.value)) + uint64(len(b.fallback))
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
	fallback, err := resolveFallbackBase(b, reference)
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

func fallbackWithoutFragment(fallback string) string {
	if fallback != "" && !isLocalName(fallback) {
		return withoutFragment(fallback)
	}
	return fallback
}

// builtinTarget returns the spelling the built-in backends give location, a
// reference without a fragment, under b, or the empty string when they cannot
// represent it. The custom-resolver spelling of b is not composed.
func (b ReferenceBase) builtinTarget(location uriref.Reference) (string, error) {
	if location.Raw() == "" {
		return fallbackWithoutFragment(b.fallback), nil
	}
	fallback, err := resolveFallbackBase(b, location)
	if err != nil {
		return "", err
	}
	return fallbackWithoutFragment(fallback), nil
}

func resolveFallbackBase(base ReferenceBase, reference uriref.Reference) (string, error) {
	if base.fallback == "" {
		return resolveFallbackWithoutBase(base, reference)
	}
	return resolveFallbackAgainst(base.fallback, reference)
}

func resolveFallbackWithoutBase(base ReferenceBase, reference uriref.Reference) (string, error) {
	parts := reference.Parts()
	if parts.HasScheme {
		return resolveLocalFallback("", reference), nil
	}
	if base.resolver.kind != resolverBaseLocal || parts.Path == "" {
		return "", nil
	}
	return resolveFallbackAgainst(base.resolver.localPath, reference)
}

func resolveFallbackAgainst(fallbackBase string, reference uriref.Reference) (string, error) {
	if isLocalName(fallbackBase) {
		return resolveLocalFallback(fallbackBase, reference), nil
	}
	if reference.Parts().HasScheme {
		return resolveLocalFallback("", reference), nil
	}
	baseReference, err := uriref.Parse(fallbackBase)
	if err != nil {
		return "", nil //nolint:nilerr // Arbitrary source names are identities, not schema-provided URI syntax.
	}
	resolved, err := uriref.Resolve(baseReference, reference)
	if errors.Is(err, uriref.ErrOpaqueBase) {
		return "", nil
	}
	if err != nil {
		return "", uriResolveInvariant(err)
	}
	return resolveLocalFallback("", resolved), nil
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
	if target == "" {
		return Resolution{}, nil
	}
	if s.context.localFileFallback {
		if file, ok := localSchemaFile(target); ok {
			resolved := File(file)
			resolved.context.resolver = s.context.resolver
			return Resolution{source: resolved, target: Key(resolved.name), supplied: true}, nil
		}
	}
	return Resolution{target: Key(target)}, nil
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

// StaticContent returns the complete content identity of an immutable
// in-memory source, available without opening it. ok is false for file, opener and
// invalid sources. No byte limit is applied.
func (s Source) StaticContent() (size int64, digest [sha256.Size]byte, ok bool) {
	if s.kind != sourceBytes {
		return 0, [sha256.Size]byte{}, false
	}
	return int64(len(s.data)), s.digest, true
}

// ContentFixedByName reports whether the source's content is determined by its
// name alone for the duration of one compilation. It is true only for built-in
// File sources: two of them with the same name open the same file, and File
// names each by its Key, so content read through one need not be reread
// through another with that key. It is false for Bytes
// sources (their identity is StaticContent) and for Opener sources, whose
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
// as local paths without URI parsing. A URI name is canonicalized from its
// escaped spelling, the one a reference to it resolves to, so a name and a
// schemaLocation spelled alike give one key. URI names keep an explicit empty
// authority, query, or fragment delimiter and the case of an IPv6 zone
// identifier, because those spellings can name distinct resources.
func Key(name string) string {
	if isLocalName(name) {
		return canonicalLocalPath(name)
	}
	spelling := name
	if reference, err := uriref.Parse(name); err == nil {
		spelling = reference.Escaped()
	}
	u, err := url.Parse(spelling)
	if err != nil {
		return name
	}
	syntax := uriReferenceSyntaxFor(spelling, u)
	if file, ok := localFileURIPath(u, syntax); ok {
		return file
	}
	if canonical, ok := canonicalURL(u, syntax); ok {
		return canonical
	}
	return name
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
	path := parts.Path
	if path == "" {
		return localResolverBase(base.localPath, query)
	}
	if filepath.IsAbs(filepath.FromSlash(path)) {
		path = filepath.FromSlash(path)
	} else {
		dir := filepath.Dir(base.localPath)
		if localPathNamesDirectory(base.localPath) {
			dir = base.localPath
		}
		path = filepath.Join(dir, filepath.FromSlash(path))
	}
	path = canonicalLocalReference(path, parts.Path)
	return localResolverBase(path, query)
}

func localResolverBase(path string, query resolverQuery) resolverBase {
	value := path
	if query.present {
		value += "?" + query.value
	}
	if value == "" {
		return resolverBase{}
	}
	return resolverBase{
		value: value, localPath: path, kind: resolverBaseLocal,
	}
}

// resolveLocalFallback receives a nonempty, fragmentless admitted reference.
// URI-base composition belongs to uriref; this path only projects local and
// absolute references into the built-in backend's escaped identity spelling.
// net/url narrows what the backend represents and never rejects: the empty
// result means the reference is unavailable to the backend.
func resolveLocalFallback(base string, reference uriref.Reference) string {
	escaped := reference.Escaped()
	ref, err := url.Parse(escaped)
	if err != nil {
		return ""
	}
	authority := parseURIAuthoritySyntax(escaped, ref.Scheme)
	if ref.Scheme != "" {
		return resolveAbsoluteReference(ref, authority)
	}
	return resolveLocalReference(base, ref, authority)
}

func resolveAbsoluteReference(ref *url.URL, authority uriAuthoritySyntax) string {
	syntax := uriReferenceSyntax{authority: authority}
	if strings.EqualFold(ref.Scheme, "file") {
		ref.Scheme = "file"
		if !hasEncodedPathSeparator(ref.EscapedPath()) {
			if file, ok := localFileURIPath(ref, syntax); ok {
				return canonicalLocalReference(file, ref.Path)
			}
		}
	}
	canonical, ok := canonicalURL(ref, syntax)
	if !ok {
		return ""
	}
	return canonical
}

func resolveLocalReference(base string, ref *url.URL, authority uriAuthoritySyntax) string {
	if authority.kind != uriAuthorityAbsent && (authority.kind != uriAuthorityEmpty || authority.escapedPath == "") {
		return ""
	}
	if hasEncodedPathSeparator(ref.EscapedPath()) {
		return ""
	}
	if ref.Host != "" || ref.RawQuery != "" || ref.ForceQuery {
		return ""
	}
	refPath, err := url.PathUnescape(ref.EscapedPath())
	if err != nil || strings.IndexByte(refPath, 0) >= 0 {
		return ""
	}
	return resolveLocalReferencePath(base, refPath)
}

func resolveLocalReferencePath(base, refPath string) string {
	resolved := filepath.FromSlash(refPath)
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(base), resolved)
	}
	return canonicalLocalReference(resolved, refPath)
}

type uriAuthorityKind uint8

const (
	uriAuthorityAbsent uriAuthorityKind = iota
	uriAuthorityNonEmpty
	uriAuthorityEmpty
)

type uriAuthoritySyntax struct {
	escapedPath string
	kind        uriAuthorityKind
}

func (a uriAuthoritySyntax) present() bool {
	return a.kind == uriAuthorityNonEmpty || a.kind == uriAuthorityEmpty
}

// uriReferenceSyntax carries the delimiters of a URI that net/url does not
// retain: an empty authority and the '#' of an empty fragment.
type uriReferenceSyntax struct {
	authority   uriAuthoritySyntax
	hasFragment bool
}

func uriReferenceSyntaxFor(raw string, parsed *url.URL) uriReferenceSyntax {
	return uriReferenceSyntax{
		authority:   parseURIAuthoritySyntax(raw, parsed.Scheme),
		hasFragment: strings.IndexByte(raw, '#') >= 0,
	}
}

func canonicalURL(parsed *url.URL, syntax uriReferenceSyntax) (string, bool) {
	u := *parsed
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = canonicalURIHost(u.Host)
	if !canonicalizeURLPath(&u) {
		return "", false
	}
	query, ok := canonicalEscapedComponent(u.RawQuery)
	if !ok {
		return "", false
	}
	u.RawQuery = query
	if !canonicalizeURLFragment(&u) {
		return "", false
	}
	canonical := preserveAuthoritySyntax(u.String(), &u, syntax.authority)
	if syntax.hasFragment && u.Fragment == "" {
		canonical += "#"
	}
	return canonical, true
}

func canonicalizeURLPath(u *url.URL) bool {
	if u.Opaque != "" {
		opaque, ok := canonicalEscapedComponent(u.Opaque)
		if !ok {
			return false
		}
		u.Opaque = opaque
		return true
	}
	escaped, ok := canonicalEscapedComponent(u.EscapedPath())
	if !ok {
		return false
	}
	escaped = removeURLDotSegments(escaped)
	decoded, err := url.PathUnescape(escaped)
	if err != nil {
		return false
	}
	u.Path = decoded
	u.RawPath = escaped
	if (&url.URL{Path: decoded}).EscapedPath() == escaped {
		u.RawPath = ""
	}
	return true
}

func canonicalizeURLFragment(u *url.URL) bool {
	escapedFragment, ok := canonicalEscapedComponent(u.EscapedFragment())
	if !ok {
		return false
	}
	fragment, err := url.PathUnescape(escapedFragment)
	if err != nil {
		return false
	}
	u.Fragment = fragment
	u.RawFragment = escapedFragment
	if (&url.URL{Fragment: fragment}).EscapedFragment() == escapedFragment {
		u.RawFragment = ""
	}
	return true
}

func preserveAuthoritySyntax(canonical string, u *url.URL, authority uriAuthoritySyntax) string {
	if !authority.present() || u.Opaque != "" || u.Host != "" || u.User != nil {
		return canonical
	}
	start := 0
	if u.Scheme != "" {
		start = len(u.Scheme) + 1
	}
	if strings.HasPrefix(canonical[start:], "//") {
		return canonical
	}
	return canonical[:start] + "//" + canonical[start:]
}

func canonicalURIHost(host string) string {
	if !strings.HasPrefix(host, "[") {
		return strings.ToLower(host)
	}
	closingBracket := strings.LastIndexByte(host, ']')
	if closingBracket < 0 {
		return strings.ToLower(host)
	}
	literal := host[1:closingBracket]
	zone := strings.IndexByte(literal, '%')
	if zone < 0 {
		return strings.ToLower(host)
	}
	return "[" + strings.ToLower(literal[:zone]) + literal[zone:] + host[closingBracket:]
}

// parseURIAuthoritySyntax reads the authority delimiter of raw. scheme is the
// scheme net/url parsed from raw, so raw starts with it and a colon.
func parseURIAuthoritySyntax(raw, scheme string) uriAuthoritySyntax {
	rest := raw
	if scheme != "" {
		rest = raw[len(scheme)+len(":"):]
	}
	if !strings.HasPrefix(rest, "//") {
		return uriAuthoritySyntax{kind: uriAuthorityAbsent}
	}
	hierarchy := rest[2:]
	if end := strings.IndexAny(hierarchy, "?#"); end >= 0 {
		hierarchy = hierarchy[:end]
	}
	if hierarchy == "" {
		return uriAuthoritySyntax{kind: uriAuthorityEmpty}
	}
	if hierarchy[0] == '/' {
		return uriAuthoritySyntax{kind: uriAuthorityEmpty, escapedPath: hierarchy}
	}
	return uriAuthoritySyntax{kind: uriAuthorityNonEmpty}
}

// removeURLDotSegments applies RFC 3986 path resolution without collapsing
// empty segments, which remain identity-significant for hierarchical URIs. It
// costs time and memory in proportion to the bytes of escaped, not to its
// segments, for the reason uriref gives for its own removal: it holds the
// segments that remain as the text they spell, joined by "/", so removing the
// last of them truncates that text at its last "/".
func removeURLDotSegments(escaped string) string {
	if !hasDotSegment(escaped) {
		return escaped
	}
	kept := make([]byte, 0, len(escaped))
	segments := 0
	last := ""
	for segment := range strings.SplitSeq(escaped, "/") {
		last = segment
		switch segment {
		case ".":
		case "..":
			// A lone empty segment is the root, which ".." does not leave.
			if segments > 1 || len(kept) > 0 {
				kept = kept[:max(bytes.LastIndexByte(kept, '/'), 0)]
				segments--
			}
		default:
			kept = appendURLSegment(kept, segments, segment)
			segments++
		}
	}
	if last == "." || last == ".." {
		kept = appendURLSegment(kept, segments, "")
	}
	return string(kept)
}

func hasDotSegment(path string) bool {
	for segment := range strings.SplitSeq(path, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

func appendURLSegment(kept []byte, segments int, segment string) []byte {
	if segments > 0 {
		kept = append(kept, '/')
	}
	return append(kept, segment...)
}

func canonicalEscapedComponent(escaped string) (string, bool) {
	if !strings.Contains(escaped, "%") {
		return escaped, true
	}
	var b strings.Builder
	b.Grow(len(escaped))
	for i := 0; i < len(escaped); i++ {
		if escaped[i] != '%' {
			b.WriteByte(escaped[i])
			continue
		}
		ok := appendCanonicalEscape(&b, escaped[i:])
		if !ok {
			return "", false
		}
		i += 2
	}
	return b.String(), true
}

func appendCanonicalEscape(b *strings.Builder, escaped string) bool {
	if len(escaped) < 3 {
		return false
	}
	hi, hiOK := hexValue(escaped[1])
	lo, loOK := hexValue(escaped[2])
	if !hiOK || !loOK {
		return false
	}
	value := hi<<4 | lo
	if isURIUnreserved(value) {
		b.WriteByte(value)
		return true
	}
	const upperHex = "0123456789ABCDEF"
	b.WriteByte('%')
	b.WriteByte(upperHex[value>>4])
	b.WriteByte(upperHex[value&0xf])
	return true
}

func hexValue(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func isURIUnreserved(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' ||
		b >= '0' && b <= '9' || b == '-' || b == '.' || b == '_' || b == '~'
}

func hasEncodedPathSeparator(path string) bool {
	lower := strings.ToLower(path)
	return strings.Contains(lower, "%2f") || strings.Contains(lower, "%00")
}

func canonicalLocalPath(name string) string {
	cleaned := filepath.Clean(name)
	if filepath.IsAbs(cleaned) {
		return cleaned
	}
	if uriref.HasScheme(filepath.ToSlash(cleaned)) {
		return "." + string(filepath.Separator) + cleaned
	}
	return cleaned
}

// canonicalLocalReference canonicalizes name, the path a reference spelled
// spelling resolved to. A spelling that names a directory keeps a trailing
// separator, which filepath.Clean removes, so a later relative reference
// resolves inside it.
func canonicalLocalReference(name, spelling string) string {
	cleaned := canonicalLocalPath(name)
	if localPathNamesDirectory(spelling) && !os.IsPathSeparator(cleaned[len(cleaned)-1]) {
		cleaned += string(filepath.Separator)
	}
	return cleaned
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

func localSchemaFile(resolved string) (string, bool) {
	if isLocalName(resolved) {
		return canonicalLocalPath(resolved), true
	}
	u, err := url.Parse(resolved)
	if err != nil {
		return "", false
	}
	return localFileURIPath(u, uriReferenceSyntaxFor(resolved, u))
}

// localFileURIPath returns the local filesystem path represented by u.
// syntax carries the trailing '#' that net/url does not retain.
func localFileURIPath(u *url.URL, syntax uriReferenceSyntax) (string, bool) {
	if !strings.EqualFold(u.Scheme, "file") || u.User != nil || u.RawQuery != "" || u.ForceQuery || syntax.hasFragment || u.Fragment != "" {
		return "", false
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "", false
	}
	if hasEncodedPathSeparator(u.EscapedPath()) || u.Path == "" || strings.IndexByte(u.Path, 0) >= 0 {
		return "", false
	}
	return filepath.Clean(filepath.FromSlash(u.Path)), true
}
