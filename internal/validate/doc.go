// Package validate assesses XML instance documents against a compiled
// schema.
//
// It owns validation options and limits, sessions and the session pool,
// reader error classification, element selection and start and end
// assessment, attributes, content models, simple-content values, xsi
// attributes, and the document-local identity evaluation of IDs, IDREFs and
// key, unique and keyref constraints.
//
// It does not compile or load schemas: it reads only the sealed
// [schema.Schema], never fetches schema-location hints, and leaves XML
// tokenizing to internal/xmlstream and value parsing to internal/value.
package validate
