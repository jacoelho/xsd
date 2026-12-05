package corpus

import (
	"slices"
)

// Provider is a cross-validator oracle key, as the tests/README.md
// Cross-validator Diagnosis table defines.
type Provider string

// The cross-validator providers.
const (
	Xerces    Provider = "xerces"
	DotNet    Provider = "dotnet"
	XMLSchema Provider = "xmlschema"
	LibXML2   Provider = "libxml2"
)

// Providers returns every provider in tie-break order.
func Providers() []Provider {
	return []Provider{Xerces, DotNet, LibXML2, XMLSchema}
}

// Known reports whether p is a cross-validator provider.
func (p Provider) Known() bool {
	return slices.Contains(Providers(), p)
}
