package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
)

func (s *session) simpleValueQNameResolver(input value.InputRequirements) value.Resolver {
	if !input.NeedsQName {
		return value.Resolver{}
	}
	if s.valueResolver.Notation == nil {
		s.valueResolver = value.Resolver{Namespace: s.namespaceResolver(), Notation: s.rt.NotationDeclared}
	}
	return s.valueResolver
}

func (s *session) namespaceResolver() value.NamespaceResolver {
	if s.valueResolver.Namespace == nil {
		s.valueResolver.Namespace = s.lookupNamespace
	}
	return s.valueResolver.Namespace
}

// lookupNamespace identifies a namespace the schema names by its symbol and
// any other by its number among the namespaces in scope, so that a value
// compares the namespaces of its names without reading them.
func (s *session) lookupNamespace(prefix string) (value.Namespace, error) {
	uri, id, ok := s.reader.LookupNamespace(prefix)
	if !ok {
		return value.Namespace{}, value.ErrUnresolvedQName
	}
	if !schema.NamespaceInterned(id) {
		id = s.rt.ScopedNamespaceID(s.reader.ScopedNamespace(prefix))
	}
	return value.Namespace{URI: uri, ID: id}, nil
}
