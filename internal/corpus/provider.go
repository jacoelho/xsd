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

// Verdict is the raw verdict tools/oracles/run.sh prints for one provider.
type Verdict string

// The verdicts tools/oracles/run.sh documents. It prints schema-valid and
// schema-invalid for a schema, valid, invalid and unassessed for an instance,
// and blocked and error for either.
const (
	SchemaValid   Verdict = "schema-valid"
	SchemaInvalid Verdict = "schema-invalid"
	Valid         Verdict = "valid"   //nolint:goconst // A verdict, not an Expectation; the two vocabularies share this spelling.
	Invalid       Verdict = "invalid" //nolint:goconst // A verdict, not an Expectation; the two vocabularies share this spelling.
	Unassessed    Verdict = "unassessed"
	Blocked       Verdict = "blocked"
	Error         Verdict = "error"
)

// Expectation returns the project expectation that the verdict's validity
// matches, and false when the verdict measured no validity: the provider did
// not assess the phase, was blocked or failed.
func (v Verdict) Expectation() (Expectation, bool) {
	switch v {
	case SchemaValid, Valid:
		return ExpectedValid, true
	case SchemaInvalid, Invalid:
		return ExpectedInvalid, true
	case Unassessed, Blocked, Error:
	}
	return "", false
}
