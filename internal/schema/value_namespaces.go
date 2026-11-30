package schema

import (
	"slices"
	"strings"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/internal/xmlstream"
)

// valueNamespaces is the part of a start tag's namespace scope that a QName
// in one of its deferred values can name: the default namespace and the
// binding of each prefix the values spell. Whether a default, fixed or
// enumeration value holds QNames is known only when its type compiles, after
// the scope of its start tag has closed, so the bindings it could use are
// copied while the tag is current. Reading one costs a search of the prefixes
// the value spells, whatever the number of declarations in scope.
type valueNamespaces struct {
	defaultNamespace string
	// prefixes is sorted by prefix and holds each prefix once.
	prefixes []valuePrefix
}

type valuePrefix struct {
	prefix string
	uri    string
}

// valueNamespacesID names an entry of schemaDocument.valueNamespaces by its
// position plus one; zero names the empty scope.
type valueNamespacesID uint32

func (v valueNamespaces) equal(other valueNamespaces) bool {
	return v.defaultNamespace == other.defaultNamespace && slices.Equal(v.prefixes, other.prefixes)
}

func (v valueNamespaces) lookup(prefix string) (string, bool) {
	if prefix == "" {
		return v.defaultNamespace, true
	}
	i, ok := slices.BinarySearchFunc(v.prefixes, prefix, func(entry valuePrefix, prefix string) int {
		return strings.Compare(entry.prefix, prefix)
	})
	if !ok {
		return "", false
	}
	return v.prefixes[i].uri, true
}

func (n *schemaNode) lookupValuePrefix(prefix string) (string, bool) {
	if n.valueNamespaces == 0 {
		return valueNamespaces{}.lookup(prefix)
	}
	return n.doc.valueNamespaces[n.valueNamespaces-1].lookup(prefix)
}

// deferredQNameValue reports whether attribute attr of an xs:element named
// element holds a value whose QName interpretation waits for the owning type:
// a value constraint or an enumeration value.
func deferredQNameValue(element, attr string) bool {
	switch element {
	case vocab.XSDElemElement, vocab.XSDElemAttribute:
		return attr == vocab.XSDAttrDefault || attr == vocab.XSDAttrFixed
	case vocab.XSDFacetEnumeration:
		return attr == vocab.XSDAttrValue
	default:
		return false
	}
}

// retainValueNamespaces copies from scope, the reader positioned on the start
// tag of element, the bindings the deferred QName values among attrs could
// use. It returns zero when the tag has no such value. Consecutive tags with
// the same bindings, as the enumerations of one restriction usually have,
// share one entry.
func (d *schemaDocument) retainValueNamespaces(scope *xmlstream.Reader, element string, attrs []schemaAttribute) valueNamespacesID {
	var spelled spelledPrefixes
	deferred := false
	for _, attr := range attrs {
		if attr.Name.Space == "" && deferredQNameValue(element, attr.Name.Local) {
			deferred = true
			spelled.add(attr.Value, scope)
		}
	}
	if !deferred {
		return 0
	}
	retained := valueNamespaces{prefixes: slices.Clip(distinctValuePrefixes(spelled.bindings))}
	retained.defaultNamespace, _ = scope.Lookup("")
	if n := len(d.valueNamespaces); n == 0 || !d.valueNamespaces[n-1].equal(retained) {
		d.valueNamespaces = append(d.valueNamespaces, retained)
	}
	return valueNamespacesID(len(d.valueNamespaces)) //nolint:gosec // The table holds at most one entry per node, and node IDs fit uint32.
}

// spelledPrefixes collects the bindings of the prefixes that values spell.
// Repeats are dropped whenever the collection doubles, so it grows with the
// distinct prefixes rather than with the fields read.
type spelledPrefixes struct {
	bindings   []valuePrefix
	distinctAt int
}

func (s *spelledPrefixes) add(value string, scope *xmlstream.Reader) {
	for field := range lex.XMLFieldsSeq(value) {
		prefix, _, prefixed := strings.Cut(field, ":")
		if !prefixed || prefix == "" {
			continue
		}
		uri, ok := scope.Lookup(prefix)
		if !ok {
			continue
		}
		s.bindings = append(s.bindings, valuePrefix{prefix: prefix, uri: uri})
		if len(s.bindings) >= max(s.distinctAt, 64) {
			s.bindings = distinctValuePrefixes(s.bindings)
			s.distinctAt = 2 * len(s.bindings)
		}
	}
}

func distinctValuePrefixes(prefixes []valuePrefix) []valuePrefix {
	slices.SortFunc(prefixes, func(a, b valuePrefix) int { return strings.Compare(a.prefix, b.prefix) })
	return slices.CompactFunc(prefixes, func(a, b valuePrefix) bool { return a.prefix == b.prefix })
}
