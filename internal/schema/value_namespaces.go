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
// declaration numbers, from 1, the declarations the deferred values of a
// document can name (schemaDocument.valueDeclarations), so that the
// namespace is told from the others without reading uri: two bindings with
// one number have one name. Declarations of one name can have two numbers.
// The zero binding is no namespace.
type valueBinding struct {
	uri         string
	declaration int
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

// valueScopeRetention copies the namespace scopes of the deferred values of
// one document while its start tags are current, and numbers the namespace
// declarations they can name (valueBinding).
//
// The reader returns one string for a declaration, and comparing a string
// with itself reads none of it, so a tag in the scope of a declaration
// already retained finds its number without reading the namespace name. The
// name is read when another declaration of that length binds the prefix,
// which a schema does once for each declaration it makes and once more when
// the declaration goes out of scope.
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
			r.spell(attr.Value, scope)
		}
	}
	if !deferred {
		return 0
	}
	var prefixes []valuePrefix
	if r.spelled != nil {
		prefixes = r.spelled.number(d)
	}
	n := len(d.valueNamespaces)
	var last valueBinding
	if n != 0 {
		last = d.valueNamespaces[n-1].defaultNamespace
	}
	defaultNamespace, _ := scope.Lookup("")
	retained := valueNamespaces{defaultNamespace: d.numberValueBinding(last, defaultNamespace), prefixes: prefixes}
	if n != 0 && d.valueNamespaces[n-1].equal(retained) {
		d.valueNamespaces[n-1].defaultNamespace = retained.defaultNamespace
		return valueNamespacesID(n)
	}
	retained.prefixes = slices.Clone(prefixes)
	d.valueNamespaces = append(d.valueNamespaces, retained)
	return valueNamespacesID(n + 1)
}

func (r *valueScopeRetention) spell(value string, scope *xmlstream.Reader) {
	for field := range lex.XMLFieldsSeq(value) {
		prefix, _, prefixed := strings.Cut(field, ":")
		if !prefixed || prefix == "" {
			continue
		}
		uri, ok := scope.Lookup(prefix)
		if !ok {
			continue
		}
		if r.spelled == nil {
			r.spelled = &spelledPrefixes{last: make(map[string]valueBinding)}
		}
		r.spelled.add(prefix, uri)
	}
}

// numberValueBinding returns the binding of a prefix to uri, given the
// binding last retained for that prefix: it has the number of last when it
// has that name, and the next number of d otherwise. It holds the string
// passed, so that the next tag under the same declaration compares the
// string with itself. The empty name is no namespace.
func (d *schemaDocument) numberValueBinding(last valueBinding, uri string) valueBinding {
	if uri == "" {
		return valueBinding{}
	}
	if last.uri != uri {
		d.valueDeclarations++
		last.declaration = d.valueDeclarations
	}
	last.uri = uri
	return last
}

// spelledPrefixes collects the bindings of the prefixes that the deferred
// values of one start tag spell. Repeats are dropped whenever the collection
// doubles, so it grows with the distinct prefixes rather than with the
// fields read. last holds the binding last retained for each prefix.
type spelledPrefixes struct {
	last       map[string]valueBinding
	bindings   []valuePrefix
	distinctAt int
}

func (s *spelledPrefixes) add(prefix, uri string) {
	s.bindings = append(s.bindings, valuePrefix{prefix: prefix, binding: valueBinding{uri: uri}})
	if len(s.bindings) >= max(s.distinctAt, 64) {
		s.bindings = distinctValuePrefixes(s.bindings)
		s.distinctAt = 2 * len(s.bindings)
	}
}

// number returns the distinct prefixes collected since the last call, each
// with the number of its declaration in d. The slice is valid until the next
// add.
func (s *spelledPrefixes) number(d *schemaDocument) []valuePrefix {
	prefixes := distinctValuePrefixes(s.bindings)
	for i := range prefixes {
		binding := d.numberValueBinding(s.last[prefixes[i].prefix], prefixes[i].binding.uri)
		s.last[prefixes[i].prefix] = binding
		prefixes[i].binding = binding
	}
	s.bindings, s.distinctAt = s.bindings[:0], 0
	return prefixes
}

func distinctValuePrefixes(prefixes []valuePrefix) []valuePrefix {
	slices.SortFunc(prefixes, func(a, b valuePrefix) int { return strings.Compare(a.prefix, b.prefix) })
	return slices.CompactFunc(prefixes, func(a, b valuePrefix) bool { return a.prefix == b.prefix })
}
