// Package validate assesses XML instance documents against a compiled
// schema.
//
// It owns validation options and limits, sessions and the session pool,
// reader error classification, schema-free well-formedness checking,
// diagnostic instance paths, element selection and start and end assessment,
// attributes, element content, simple-content values, xsi attributes, and the
// document-local identity evaluation of IDs, IDREFs and key, unique and keyref
// constraints. Content models themselves belong to internal/schema.
//
// It does not compile or load schemas: it reads only the sealed
// [schema.Schema], never fetches schema-location hints, and leaves XML
// tokenizing to internal/xmlstream and value parsing to internal/value.
package validate
