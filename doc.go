// Package xsd compiles XML Schema 1.0 documents into a concurrently reusable
// Engine and validates XML instance documents with isolated streaming state.
//
// File resolves local xs:include and xs:import schemaLocation values relative
// to the referencing file. Bytes copies caller-owned schema bytes. Open defers
// repeatable stream acquisition until compilation, where compilation limits
// apply.
//
// Compile reads only the sources passed to it, the local files a File source
// reaches through xs:include and xs:import, and the sources a Resolver attached
// with SchemaSource.WithResolver returns. The package performs no network I/O;
// what a Resolver fetches is the caller's choice.
//
// Compilation and validation are synchronous. Callers that need interruption
// must provide resolver, opener, and reader implementations they can unblock.
//
// Instance validation uses the compiled component set; location hints cannot
// supply missing declarations or types. On assessed elements each hint item must
// be a valid anyURI; MaxInstanceTokenBytes bounds each hint attribute.
// Validation is streaming. Engine.Validate consumes an io.Reader with
// a low-level byte XML parser, rejects DTD declarations, rejects non-UTF-8
// instance documents, and resets document state before retaining bounded scratch
// for a later call.
//
// Diagnostics are the types and codes of package
// [github.com/jacoelho/xsd/xsderrors]; this package defines none.
package xsd
