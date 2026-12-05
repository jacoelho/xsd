package source

import (
	"errors"
	"strings"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

// ReferenceBase keeps the spelling presented to a custom resolver separate
// from the base that the built-in identity and file backends can represent.
// Applying xml:base may preserve a valid resolver base while making built-in
// fallback unavailable. The resolver spelling is empty when an xml:base could
// not be composed with the base in scope.
type ReferenceBase struct {
	fallback fallbackBase
	resolver resolverBase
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

// CompositionBytes returns the bytes that composing reference with b reads:
// the base and the reference in the spelling a custom resolver receives, and
// again in the spelling the built-in backends compose, which XLink escaping
// lengthens: the reference and the base they compose it with (builtinBase).
func (b ReferenceBase) CompositionBytes(reference uriref.Reference) uint64 {
	resolverBytes := uint64(len(b.resolver.value)) + uint64(len(reference.Raw()))
	return resolverBytes + builtinBaseBytes(b.builtinBase(reference.Parts())) + escapedBytes(reference)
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

func (b ReferenceBase) withoutFragment() ReferenceBase {
	if b.resolver.kind == resolverBaseURI {
		b.resolver = uriResolverBaseValue(withoutFragment(b.resolver.value))
	}
	b.fallback = fallbackWithoutFragment(b.fallback)
	return b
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

func newResolverBase(value string) resolverBase {
	if value == "" {
		return resolverBase{}
	}
	if isLocalName(value) {
		return localResolverBase(localPathText{path: value}, resolverQuery{})
	}
	return resolverBase{value: value, kind: resolverBaseURI}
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

func fallbackWithoutFragment(fallback fallbackBase) fallbackBase {
	if fallback.text != "" && !isLocalName(fallback.name()) {
		return namedFallbackBase(withoutFragment(fallback.text))
	}
	return fallback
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
