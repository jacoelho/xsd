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
	defaultNamespace valueBinding
	// prefixes is sorted by prefix and holds each prefix once.
	prefixes []valuePrefix
}

type valuePrefix struct {
	prefix  string
	binding valueBinding
}

// valueBinding is a namespace name as a namespace declaration binds it.
// declaration is the number the reader of the document gave the declaration
// (xmlstream.Reader.NamespaceDeclaration), at most
// schemaDocument.valueDeclarations, so that the namespace is told from the
// others without reading uri: two bindings with one number have one name.
// The zero binding is no namespace.
type valueBinding struct {
	uri         string
	declaration uint64
}

// valueNamespacesID names an entry of schemaDocument.valueNamespaces by its
// position plus one; zero names the empty scope.
type valueNamespacesID int

// equal reports whether v and other bind the same prefixes by the same
// declarations. It compares no namespace name.
func (v valueNamespaces) equal(other valueNamespaces) bool {
	return v.defaultNamespace.declaration == other.defaultNamespace.declaration &&
		slices.EqualFunc(v.prefixes, other.prefixes, func(a, b valuePrefix) bool {
			return a.prefix == b.prefix && a.binding.declaration == b.binding.declaration
		})
}

func (v valueNamespaces) lookup(prefix string) (valueBinding, bool) {
	if prefix == "" {
		return v.defaultNamespace, true
	}
	i, ok := slices.BinarySearchFunc(v.prefixes, prefix, func(entry valuePrefix, prefix string) int {
		return strings.Compare(entry.prefix, prefix)
	})
	if !ok {
		return valueBinding{}, false
	}
	return v.prefixes[i].binding, true
}

func (n *schemaNode) lookupValuePrefix(prefix string) (valueBinding, bool) {
	if n.valueNamespaces == 0 {
		return valueNamespaces{}.lookup(prefix)
	}
	return n.doc.valueNamespaces[n.valueNamespaces-1].lookup(prefix)
}

// deferredQNameValue reports whether attribute attr of the XSD element named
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

// valueScopeRetention copies the namespace scopes of the deferred values of
// one document while its start tags are current. It reads no namespace name:
// the reader tells the declarations apart (valueBinding).
type valueScopeRetention struct {
	// spelled is nil until a deferred value spells a bound prefix.
	spelled *spelledPrefixes
}

// retain copies into d, from scope, the reader positioned on the start tag of
// element, the bindings the deferred QName values among attrs could use. It
// returns zero when the tag has no such value. Consecutive tags with the same
// bindings, as the enumerations of one restriction usually have, share one
// entry.
func (r *valueScopeRetention) retain(d *schemaDocument, scope *xmlstream.Reader, element string, attrs []schemaAttribute) valueNamespacesID {
	deferred := false
	for _, attr := range attrs {
		if attr.Name.Space == "" && deferredQNameValue(element, attr.Name.Local) {
			deferred = true
			r.spell(d, attr.Value, scope)
		}
	}
	if !deferred {
		return 0
	}
	var prefixes []valuePrefix
	if r.spelled != nil {
		prefixes = r.spelled.take()
	}
	defaultNamespace, _ := d.readValueBinding(scope, "")
	retained := valueNamespaces{defaultNamespace: defaultNamespace, prefixes: prefixes}
	n := len(d.valueNamespaces)
	if n != 0 && d.valueNamespaces[n-1].equal(retained) {
		return valueNamespacesID(n)
	}
	retained.prefixes = slices.Clone(prefixes)
	d.valueNamespaces = append(d.valueNamespaces, retained)
	return valueNamespacesID(n + 1)
}

func (r *valueScopeRetention) spell(d *schemaDocument, value string, scope *xmlstream.Reader) {
	for field := range lex.XMLFieldsSeq(value) {
		prefix, _, prefixed := strings.Cut(field, ":")
		if !prefixed || prefix == "" {
			continue
		}
		binding, ok := d.readValueBinding(scope, prefix)
		if !ok {
			continue
		}
		if r.spelled == nil {
			r.spelled = new(spelledPrefixes)
		}
		r.spelled.add(prefix, binding)
	}
}

// readValueBinding returns the binding of prefix in scope, the reader of d
// positioned on a start tag, and reports whether the prefix is bound.
func (d *schemaDocument) readValueBinding(scope *xmlstream.Reader, prefix string) (valueBinding, bool) {
	uri, declaration, ok := scope.NamespaceDeclaration(prefix)
	d.valueDeclarations = max(d.valueDeclarations, declaration)
	return valueBinding{uri: uri, declaration: declaration}, ok
}

// spelledPrefixes collects the bindings of the prefixes that the deferred
// values of one start tag spell. Repeats are dropped whenever the collection
// doubles, so it grows with the distinct prefixes rather than with the
// fields read.
type spelledPrefixes struct {
	bindings   []valuePrefix
	distinctAt int
}

func (s *spelledPrefixes) add(prefix string, binding valueBinding) {
	s.bindings = append(s.bindings, valuePrefix{prefix: prefix, binding: binding})
	if len(s.bindings) >= max(s.distinctAt, 64) {
		s.bindings = distinctValuePrefixes(s.bindings)
		s.distinctAt = 2 * len(s.bindings)
	}
}

// take returns the distinct prefixes collected since the last call. The
// slice is valid until the next add.
func (s *spelledPrefixes) take() []valuePrefix {
	prefixes := distinctValuePrefixes(s.bindings)
	s.bindings, s.distinctAt = s.bindings[:0], 0
	return prefixes
}

func distinctValuePrefixes(prefixes []valuePrefix) []valuePrefix {
	slices.SortFunc(prefixes, func(a, b valuePrefix) int { return strings.Compare(a.prefix, b.prefix) })
	return slices.CompactFunc(prefixes, func(a, b valuePrefix) bool { return a.prefix == b.prefix })
}
