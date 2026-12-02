package xsd

import (
	"io"

	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/xsderrors"
)

// SchemaSource identifies a schema document passed to Compile. Its name is the
// document's identity. Names are compared after normalization (I-019 in
// docs/spec/INTERPRETATIONS.md), so "dir/../s.xsd" and "s.xsd" name one
// document. A document is compiled once however many sources and references
// name it, and sources that serve different content under one name fail
// compilation with [xsderrors.CodeSchemaReference]. An include or import
// whose schemaLocation, resolved against the name of the document that holds
// it, is the name of a source passed to Compile is satisfied by that source.
//
// The zero SchemaSource has no name. Compile rejects it, and any source whose
// name is empty, with [xsderrors.CodeSchemaRead].
type SchemaSource struct {
	src source.Source
}

// Resolver resolves schema include/import locations during compilation. It is
// consulted for every include and import that has a schemaLocation. location
// is the schemaLocation value after whitespace normalization. base is the
// referring document's source name with the xml:base values in scope applied.
// An xml:base that is only a query keeps the path it is applied to:
// xml:base="?v=2" in a document named "http://h/dir/main.xsd" gives
// "http://h/dir/main.xsd?v=2" (I-058 in docs/spec/INTERPRETATIONS.md).
// base is empty when an xml:base cannot be composed with it, for example a
// relative xml:base in a document named by an opaque URI such as "urn:root".
//
// Returning [xsderrors.ErrSchemaNotFound], wrapped or joined only with other
// misses, reports an unavailable location and permits normal fallback resolution.
// Any other failure, including one joined with a miss, stops compilation:
// Compile reports [xsderrors.CodeSchemaRead] at the include or import, with
// the returned error as its cause, whatever that error is or wraps.
// A successful result must have a non-empty source name; one without a name
// is reported the same way.
//
// A resolver should build each source once and return that value for every
// reference to the document. [Bytes] copies and hashes its data on every
// call, and compilation charges an in-memory source built for a document it
// has already loaded against MaxSchemaTotalBytes again.
type Resolver interface {
	ResolveSchema(base, location string) (SchemaSource, error)
}

// ResolverFunc adapts a function to Resolver.
type ResolverFunc func(base, location string) (SchemaSource, error)

// ResolveSchema resolves one schema include/import location.
func (f ResolverFunc) ResolveSchema(base, location string) (SchemaSource, error) {
	if f == nil {
		return SchemaSource{}, xsderrors.ErrSchemaNotFound
	}
	return f(base, location)
}

// File returns a file schema source and resolves local schemaLocation refs. A
// relative path is made absolute when File is called so its identity and
// include base remain stable if the process working directory changes. The
// source is named by that cleaned absolute path.
func File(path string) SchemaSource {
	return SchemaSource{src: source.File(path)}
}

// Bytes returns an in-memory schema source named name. It copies and hashes
// data, so later changes to data do not reach the source, and a caller that
// needs the same document more than once should keep the returned value
// instead of calling Bytes again.
func Bytes(name string, data []byte) SchemaSource {
	return SchemaSource{src: source.Bytes(name, data)}
}

// Open returns a reusable schema source named name and backed by open. The
// function must return a new independent reader on every call. If open returns a non-nil
// error, compilation ignores the reader without closing it; open must release
// any resource it acquired before returning an error. Compilation reports the
// error, except that for an include/import target an error matching only
// [os.ErrNotExist] marks the location unavailable. Otherwise compilation owns
// the returned reader, closes it exactly once on every exit, a panic of the
// reader included, and reports close errors; a nil reader is reported as a
// schema read error. The caller must not reuse a reader returned without an
// error.
func Open(name string, open func() (io.ReadCloser, error)) SchemaSource {
	return SchemaSource{src: source.Opener(name, open)}
}

// WithResolver returns s with r used for every schema include/import reached
// from s. A source returned by r remains in that resolver-owned graph regardless
// of its own resolver, and its non-empty name is the authoritative document
// identity for deduplication and descendant resolution. A nil resolver,
// including a nil ResolverFunc or *ResolverFunc, removes custom resolution
// from s; a File source keeps its built-in local schemaLocation resolution.
//
// Each call creates a distinct resolution context, even for the same r;
// resolvers are not compared. Copies of the result, and sources r returns,
// share its context. A document reached from several contexts is compiled once,
// keyed by its identity, but each context that reaches it resolves its
// references through its own resolver. A document reached again through an
// opener source is reopened and its bytes are charged against the compile
// limits again; a File source is read once per compilation; an in-memory
// source is charged again unless it is the SchemaSource value already loaded
// for the document, or a copy of that value.
// Different content under the same identity is a schema reference error.
func (s SchemaSource) WithResolver(r Resolver) SchemaSource {
	s.src = s.src.WithResolver(adaptPublicResolver(r))
	return s
}

func internalSchemaSources(sources []SchemaSource) []source.Source {
	internal := make([]source.Source, len(sources))
	for i, s := range sources {
		internal[i] = s.src
	}
	return internal
}

func adaptPublicResolver(r Resolver) source.Resolver {
	if r == nil {
		return nil
	}
	switch resolver := r.(type) {
	case ResolverFunc:
		if resolver == nil {
			return nil
		}
	case *ResolverFunc:
		if resolver == nil || *resolver == nil {
			return nil
		}
	}
	return func(base, location string) (source.Source, error) {
		src, err := r.ResolveSchema(base, location)
		return src.src, err
	}
}
