package validate

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
)

func (s *session) runtimeName(n xml.Name) schema.RuntimeName {
	return s.rt.ResolveName(n.Space, n.Local)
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
