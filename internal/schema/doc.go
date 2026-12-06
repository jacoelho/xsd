// Package schema compiles a set of XSD 1.0 schema documents into an immutable
// [Schema] that validation reads.
//
// It owns schema document syntax and its diagnostics, loading and planning
// the closed graph of schema documents, chameleon target namespaces, the
// compilation of every component under the [Options] work budgets, and the
// published read surface: element and type starts, content-model steps,
// attribute uses, wildcards, substitution groups, type derivation and
// identity-constraint dispatch.
//
// It does not own source acquisition or resolution (internal/source), XML
// tokenization and namespace scopes (internal/xmlstream), simple-type values,
// effective facets and lexical admission (internal/value), pattern facet
// regular expressions (internal/xsdregex), or the assessment of instance
// documents (internal/validate).
package schema
