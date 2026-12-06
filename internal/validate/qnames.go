package validate

import (
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
)

// namespaceLookup resolves an XML namespace prefix to its URI and the
// value.ExpandedName NamespaceID of the namespace.
type namespaceLookup func(prefix string) (uri string, id uint32, ok bool)

// resolveLexicalQName resolves a lexical QName after XML whitespace collapse.
func resolveLexicalQName(lexical string, lookup namespaceLookup) (value.ExpandedName, bool) {
	v := lex.CollapseXMLWhitespace(lexical)
	parts, ok := lex.SplitQName(v)
	if !ok {
		return value.ExpandedName{}, false
	}
	uri, id, ok := lookup(parts.Prefix)
	if !ok {
		return value.ExpandedName{}, false
	}
	return value.ExpandedName{Namespace: uri, Local: parts.Local, NamespaceID: id}, true
}

func (s *session) simpleValueQNameResolver(input value.InputRequirements) value.Resolver {
	if !input.NeedsQName {
		return value.Resolver{}
	}
	if s.valueResolver.Notation == nil {
		s.valueResolver.QName = s.qnameResolver()
		s.valueResolver.Notation = s.rt.NotationDeclared
	}
	return s.valueResolver
}

func (s *session) qnameResolver() value.QNameResolver {
	if s.valueResolver.QName == nil {
		s.valueResolver.QName = s.resolveLexicalQName
	}
	return s.valueResolver.QName
}

func (s *session) resolveLexicalQName(v string) (value.ExpandedName, bool) {
	return resolveLexicalQName(v, s.lookupNamespace)
}

// lookupNamespace identifies a namespace the schema names by its symbol and
// any other by its number among the namespaces in scope, so that a value
// compares the namespaces of its names without reading them.
func (s *session) lookupNamespace(prefix string) (uri string, id uint32, ok bool) {
	uri, id, ok = s.reader.LookupNamespace(prefix)
	if ok && !schema.NamespaceInterned(id) {
		id = s.rt.ScopedNamespaceID(s.reader.ScopedNamespace(prefix))
	}
	return uri, id, ok
}
