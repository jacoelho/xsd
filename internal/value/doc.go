// Package value owns the XSD simple-value semantic kernel.
//
// It parses normalized lexical text once into typed values, applies the
// constraining facets of a sealed type program, and returns canonical and
// document-identity projections. A [Builder] defines simple types, admits
// their facet literals and seals them into an immutable [Program], whose
// Validate, ValidateBytes and AdmitBytes evaluate instance values under
// caller-supplied work limits.
//
// It does not own XML character admission or tokenizing (pkg/xmlstream),
// whitespace and name classes (internal/lex), regular-expression syntax and
// matching (internal/xsdregex), or schema documents and component references
// (internal/schema). Callers provide namespace and notation resolution
// through a [Resolver].
package value
